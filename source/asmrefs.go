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

// asmSymbol은 `pkg∕path·name(SB)` 꼴의 심볼 참조다. 패키지 경로의 빗금은 U+2215, 이름 앞의 점은 U+00B7이고, 경로 안의
// 점도 U+00B7로 적는다(`example·com∕m·f`). 이름 뒤의 `<>`(파일 안 심볼)·`<ABIInternal>`과 `+8` 같은 상수 오프셋도 읽는다.
// 토큰 사이 공백은 asmStatements가 먼저 지운다.
var asmSymbol = regexp.MustCompile(`((?:[\pL\pN_./∕\-~%]|·)*)·([\pL_][\pL\pN_]*)(<\w*>)?(?:[+-][\w()*+\-]+)?\(SB\)`)

// asmComment는 어셈블리의 줄·블록 주석이다.
var asmComment = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)

// asmSpace는 구두점 둘레의 공백이다. 어셈블러는 토큰 사이 공백을 무시하므로 `·helper (SB)`도 `·helper(SB)`다.
var asmSpace = regexp.MustCompile(`[ \t]*([()<>+\-*,])[ \t]*`)

// asmLabel은 문장 앞의 라벨이다.
var asmLabel = regexp.MustCompile(`^([\pL_][\pL\pN_]*)[ \t]*:[ \t]*`)

// asmDefine은 매크로 정의의 머리다. 뒤에 남는 것이 본문의 첫 문장이다.
var asmDefine = regexp.MustCompile(`^#[ \t]*define[ \t]+([\pL_][\pL\pN_]*)(?:\([^)]*\))?[ \t]*`)

// asmInclude는 헤더를 읽는 줄이다. asmHeaders는 부를 이름을 매크로로 만들지 않는 Go 도구의 헤더다.
var (
	asmInclude = regexp.MustCompile(`^#[ \t]*include[ \t]*[<"]([^>"]+)[>"]`)
	asmHeaders = map[string]bool{"textflag.h": true, "funcdata.h": true, "go_asm.h": true, "go_tls.h": true}
)

// foreignHeader는 읽지 않은 헤더가 있다는 매크로 집합의 표시다. 그 헤더의 매크로 이름은 모른다.
const foreignHeader = "#include"

// asmDirect는 호출 대상이 심볼 하나로 풀리는 피연산자다: Go 심볼, 또는 Go 이름이 아닌(가운뎃점 없는) 어셈블리 심볼.
var asmDirect = regexp.MustCompile(`^(?:` + asmSymbol.String() + `|([\pL_][\pL\pN_]*)(?:<\w*>)?(?:[+-]\w+)?\(SB\))$`)

// asmRelative는 같은 함수 안의 상대 분기(`2(PC)`)다.
var asmRelative = regexp.MustCompile(`^[+-]?\d+\(PC\)$`)

// asmCalls는 부르는 명령, asmJumps는 조건 없는 분기 명령이다(아키텍처마다 이름이 다르다). 조건 분기는 라벨로만 간다.
var (
	asmCalls = map[string]bool{"CALL": true, "BL": true, "BLR": true, "JAL": true, "JALR": true,
		"Call": true, "CALLNORESUME": true, "CallIndirect": true}
	asmJumps = map[string]bool{"JMP": true, "B": true, "BR": true, "JR": true}
)

// asmRef는 어셈블리가 참조한 심볼 하나다. from은 참조를 담은 TEXT 심볼 이름이다(없으면 빈 문자열).
type asmRef struct {
	from, pkg, name string
	line            int
}

// asmStatement는 라벨과 매크로 머리를 뗀 문장 하나다. operands의 구두점 둘레 공백은 지워져 있다.
type asmStatement struct {
	op, operands string
	line         int
}

// assemblyRefs는 어셈블리 원문에서 정의가 아닌 심볼 참조와, 대상을 심볼 하나로 풀지 못한 호출·분기의 수를 읽는다. pkg가
// 비면 자기 패키지다.
func assemblyRefs(text string) ([]asmRef, int) {
	statements, labels, macros := asmStatements(text)
	var out []asmRef
	from, unresolved := "", 0
	for _, s := range statements {
		user, operands := from, s.operands
		switch s.op {
		case "TEXT", "GLOBL", "DATA":
			// 첫 피연산자는 정의다 — 심볼 모양이 아닌 파일 안 이름(`table<>`)이어도 나머지는 참조로 읽는다. DATA의
			// 나머지는 값으로 담긴 심볼 주소이고, 어느 함수의 것도 아니다.
			var defined string
			defined, operands, _ = strings.Cut(operands, ",")
			user = ""
			if s.op == "TEXT" {
				from = ""
				if m := asmSymbol.FindStringSubmatch(defined); m != nil && m[3] != "<>" {
					from = m[2]
				}
				user = from
			}
		default:
			if !asmResolved(s, labels, macros) {
				unresolved++
			}
		}
		for _, m := range asmSymbol.FindAllStringSubmatch(operands, -1) {
			if m[3] != "<>" { // `name<>`은 이 파일 안의 어셈블리 심볼이다
				pkg := strings.NewReplacer("∕", "/", "·", ".").Replace(m[1])
				out = append(out, asmRef{from: user, pkg: pkg, name: m[2], line: s.line})
			}
		}
	}
	return out, unresolved
}

// asmStatements는 원문을 문장으로 나누고, 파일에 있는 라벨과 매크로 이름을 모은다.
func asmStatements(text string) (out []asmStatement, labels, macros map[string]bool) {
	labels, macros = map[string]bool{}, map[string]bool{}
	// 주석은 줄 수를 유지한 채 지운다.
	text = asmComment.ReplaceAllStringFunc(text, func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) + " " })
	for i, line := range strings.Split(text, "\n") {
		for _, statement := range strings.Split(line, ";") {
			statement = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(statement), "\\"))
			if m := asmDefine.FindStringSubmatch(statement); m != nil {
				macros[m[1]] = true
				statement = statement[len(m[0]):]
			}
			if m := asmInclude.FindStringSubmatch(statement); m != nil && !asmHeaders[m[1]] {
				macros[foreignHeader] = true
			}
			for m := asmLabel.FindStringSubmatch(statement); m != nil; m = asmLabel.FindStringSubmatch(statement) {
				labels[m[1]] = true
				statement = statement[len(m[0]):]
			}
			op, operands := statement, ""
			if at := strings.IndexAny(statement, " \t"); at >= 0 {
				op, operands = statement[:at], asmSpace.ReplaceAllString(strings.TrimSpace(statement[at:]), "$1")
			}
			if op != "" {
				out = append(out, asmStatement{op: op, operands: operands, line: i + 1})
			}
		}
	}
	return out, labels, macros
}

// asmResolved는 문장이 호출·분기가 아니거나, 그 대상을 심볼·라벨·상대 위치 하나로 풀었는지 본다. 레지스터·메모리에 담긴
// 주소와 매크로가 만드는 이름은 풀지 못한다. `BL R1, f(SB)`처럼 연결 레지스터를 앞에 두는 아키텍처가 있어 마지막
// 피연산자를 본다.
func asmResolved(s asmStatement, labels, macros map[string]bool) bool {
	if !asmCalls[s.op] && !asmJumps[s.op] {
		return true
	}
	target := s.operands[strings.LastIndexByte(s.operands, ',')+1:]
	if labels[target] || asmRelative.MatchString(target) {
		return true
	}
	m := asmDirect.FindStringSubmatch(target)
	return m != nil && (m[4] == "" || (!macros[m[4]] && !macros[foreignHeader]))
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
		refs, unresolved := assemblyRefs(string(data))
		h.asmUnresolved += unresolved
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
