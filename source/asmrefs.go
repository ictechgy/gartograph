// Go 어셈블리(.s)가 부르는 심볼 수확.
//
// 어셈블리는 go/packages가 파싱하지 않는다. `CALL ·helper(SB)`처럼 어셈블리에서만 불리는 Go 함수는 호출 지점이
// 그래프에 없어 unreachable로 나온다. //go:linkname과 같은 정책을 쓴다 — 참조된 함수는 보존 루트로 두고(본문 없는
// 선언의 호출은 SSA에서 끝나므로 RTA도 같은 결론을 낸다), 참조한 어셈블리 함수의 선언에서 후보 간선을 그어
// impact가 이어지게 한다. 매크로와 #include는 펴지 않고 글자 그대로 읽는다.
package source

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ictechgy/gartograph/graph"
	"golang.org/x/tools/go/packages"
)

// maxAssemblyBytes는 어셈블리 파일 하나에서 읽는 상한이다.
const maxAssemblyBytes = 16 << 20

// asmSymbol은 `pkg∕path·name(SB)` 꼴의 심볼 참조다. 패키지 경로의 빗금은 U+2215, 이름 앞의 점은 U+00B7이다.
// 이름 뒤의 `<>`(파일 안 심볼)과 `+8` 같은 상수 오프셋도 읽는다.
var asmSymbol = regexp.MustCompile(`([\pL\pN_./∕\-~%]*)·([\pL_][\pL\pN_]*)(<>)?(?:[+-][\w()*+\-]+)?\(SB\)`)

// asmComment는 어셈블리의 줄·블록 주석이다.
var asmComment = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)

// asmIndirect는 레지스터·메모리에 담긴 주소로 부르는 명령이다. 분기(JMP·B)의 피연산자는 라벨과 구분되지 않아, 괄호로
// 감싼 레지스터만 본다. `(PC)`는 같은 함수 안의 상대 분기다.
var asmIndirect = regexp.MustCompile(`^(?:[\pL_][\pL\pN_]*:\s*)?(?:(?:CALL|BL|BLR|JAL|JALR)\s|(?:JMP|B|BR)\s+[^,]*\([A-Z][A-Z0-9]*\)\s*$)`)

// asmRef는 어셈블리가 참조한 심볼 하나다. from은 참조를 담은 TEXT 심볼 이름이다(없으면 빈 문자열).
type asmRef struct {
	from, pkg, name string
	line            int
}

// assemblyRefs는 어셈블리 원문에서 정의가 아닌 심볼 참조와, 대상을 알 수 없는 간접 호출의 수를 읽는다. pkg가 비면
// 자기 패키지다.
func assemblyRefs(text string) ([]asmRef, int) {
	// 주석은 줄 수를 유지한 채 지운다.
	text = asmComment.ReplaceAllStringFunc(text, func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) + " " })
	var out []asmRef
	from, indirect := "", 0
	for i, line := range strings.Split(text, "\n") {
		for _, statement := range strings.Split(line, ";") {
			statement = strings.TrimSpace(statement)
			op, operands, _ := strings.Cut(statement, " ")
			if at := strings.IndexByte(op, '\t'); at >= 0 {
				op, operands = statement[:at], statement[at+1:]
			}
			user := from
			switch op {
			case "TEXT", "GLOBL", "DATA":
				// 첫 피연산자는 정의다 — 심볼 모양이 아닌 파일 안 이름(`table<>`)이어도 나머지는 참조로 읽는다. DATA의
				// 나머지는 값으로 담긴 심볼 주소이고, 어느 함수의 것도 아니다.
				var defined string
				defined, operands, _ = strings.Cut(operands, ",")
				user = ""
				if op == "TEXT" {
					from = ""
					if m := asmSymbol.FindStringSubmatch(defined); m != nil && m[3] == "" {
						from = m[2]
					}
					user = from
				}
			default:
				operands = statement
				if asmIndirect.MatchString(statement) && !strings.Contains(statement, "(SB)") && !strings.Contains(statement, "(PC)") {
					indirect++
				}
			}
			for _, m := range asmSymbol.FindAllStringSubmatch(operands, -1) {
				if m[3] == "" { // `name<>`은 이 파일 안의 어셈블리 심볼이다
					out = append(out, asmRef{from: user, pkg: strings.ReplaceAll(m[1], "∕", "/"), name: m[2], line: i + 1})
				}
			}
		}
	}
	return out, indirect
}

// assemblyEdges는 패키지의 어셈블리 파일이 참조하는 모듈 심볼을 루트와 후보 간선으로 옮긴다. 읽지 못한 파일은
// 센다 — 그 파일만 부르는 함수가 unreachable로 나올 수 있다.
func (h *harvester) assemblyEdges(p *packages.Package) {
	for _, file := range p.OtherFiles {
		if filepath.Ext(file) != ".s" || h.asmFiles[file] {
			continue
		}
		h.asmFiles[file] = true // 테스트 변형은 원 패키지의 파일을 다시 싣는다
		data, err := graph.ReadRegularFile(file, maxAssemblyBytes)
		if err != nil {
			h.asmUnread++
			continue
		}
		refs, indirect := assemblyRefs(string(data))
		h.asmIndirect += indirect
		for _, ref := range refs {
			h.assemblyEdge(p, file, ref)
		}
	}
}

// assemblyEdge는 참조 하나를 옮긴다. 모듈 밖 심볼(runtime·memmove)과 정점이 없는 이름은 살릴 대상이 없다.
func (h *harvester) assemblyEdge(p *packages.Package, file string, ref asmRef) {
	pkgPath := ref.pkg
	if pkgPath == "" {
		pkgPath = p.PkgPath
	}
	target, ok := h.packageSymbolID(h.moduleTypes[pkgPath], ref.name)
	if !ok {
		return
	}
	h.root(target)
	if from, ok := h.packageSymbolID(h.moduleTypes[p.PkgPath], ref.from); ok {
		h.candidateEdge(from, target, graph.EdgeReferences, &graph.Position{File: file, Line: ref.line})
	}
}
