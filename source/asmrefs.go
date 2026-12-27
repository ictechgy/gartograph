// Go 어셈블리(.s)가 부르는 심볼 수확.
//
// 어셈블리는 go/packages가 파싱하지 않는다. `CALL ·helper(SB)`처럼 어셈블리에서만 불리는 Go 함수는 호출 지점이
// 그래프에 없어 unreachable로 나온다. //go:linkname과 같은 정책을 쓴다 — 참조된 함수는 보존 루트로 두고(본문 없는
// 선언의 호출은 SSA에서 끝나므로 RTA도 같은 결론을 낸다), 참조한 어셈블리 함수의 선언에서 후보 간선을 그어
// impact가 이어지게 한다. 파일과 #include한 헤더에 정의한 매크로는 부르는 자리에서 편다(asmmacro.go). 읽지 못한 헤더는
// 한계로 센다.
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
// 토큰 사이 공백은 asmFile.statement가 먼저 지운다.
var asmSymbol = regexp.MustCompile(`((?:[\pL\pN_./∕\-~%]|·)*)·([\pL_][\pL\pN_]*)(<\w*>)?(?:[+-][\w()*+\-]+)?\(SB\)`)

// asmIdent는 어셈블러가 낱말로 읽는 글자들이다. 매크로를 정의하는 이름과 부르는 이름이 같은 규칙이어야 `CALL·GO`나
// `·INVOKE`라는 매크로를 찾는다.
const asmIdent = `[\pL_·∕][\pL\p{Nd}_·∕]*`

// asmSpace는 구두점 둘레의 공백이다. 어셈블러는 토큰 사이 공백을 무시하므로 `·helper (SB)`도 `·helper(SB)`다.
var asmSpace = regexp.MustCompile(`[ \t]*([()<>+\-*,])[ \t]*`)

// asmLabel은 문장 앞의 라벨이다.
var asmLabel = regexp.MustCompile(`^(` + asmIdent + `)[ \t]*:[ \t]*`)

// asmName은 어셈블러가 한 낱말로 읽는 이름이다. 가운뎃점도 이름의 일부라 `·name`의 name은 매크로 파라미터가 아니다.
var asmName = regexp.MustCompile(asmIdent)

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

// asmStatement는 라벨을 뗀 문장 하나다. text는 구두점 둘레 공백을 지운 원문이고, op은 그 첫 낱말이다. 매크로 호출은
// `INVOKE(CALL,…)`처럼 괄호가 이름에 붙어도 이름만 op이고 괄호부터 operands다.
type asmStatement struct {
	text, op, operands string
	// maybe는 매크로일 수도 있는 이름을 그대로 둔 갈래다. 조립되는 설정이 아닐 수 있어 풀지 못한 호출로 세지 않는다.
	maybe bool
}

// assemblyRefs는 어셈블리 원문에서 정의가 아닌 심볼 참조와, 대상을 심볼 하나로 풀지 못한 호출·분기·매크로의 수를 읽는다.
// 읽지 못한 헤더도 하나로 센다. pkg가 비면 자기 패키지다. 매크로 본문은 부른 자리에서 편 것만 읽는다 — 부르지 않는 매크로가
// 적은 함수는 불리지 않는다. 펴지 못한 매크로는 부르는 글자와 그 매크로들의 본문에서 참조를 읽어 함수를 잃지 않는다. path는
// 헤더를 찾는 기준이다.
func assemblyRefs(path, text string) ([]asmRef, int) {
	file := parseAssembly(path, text)
	var out []asmRef
	from, unresolved := "", file.unread
	for _, s := range file.statements {
		for _, text := range s.reachable {
			out = appendAsmRefs(out, from, text, s.line)
		}
		resolved := s.complete
		for _, e := range s.expanded {
			defined, used := e.definition()
			user := from
			switch e.op {
			case "TEXT":
				from = ""
				if m := asmSymbol.FindStringSubmatch(defined); m != nil && m[3] != "<>" {
					from = m[2]
				}
				user = from
			case "GLOBL", "DATA":
				user = "" // DATA의 나머지는 값으로 담긴 심볼 주소이고, 어느 함수의 것도 아니다
			default:
				resolved = resolved && (e.maybe || file.resolved(e))
			}
			out = appendAsmRefs(out, user, used, s.line)
		}
		if !resolved {
			unresolved++
		}
	}
	return out, unresolved
}

// definition은 문장을 정의하는 피연산자와 참조를 읽을 나머지로 나눈다. TEXT·GLOBL·DATA의 첫 피연산자는 정의다 — 심볼
// 모양이 아닌 파일 안 이름(`table<>`)이어도 나머지는 참조로 읽는다.
func (s asmStatement) definition() (defined, used string) {
	switch s.op {
	case "TEXT", "GLOBL", "DATA":
		defined, used, _ = strings.Cut(s.operands, ",")
		return defined, used
	}
	return "", s.text
}

// appendAsmRefs는 글 안의 심볼 참조를 더한다.
func appendAsmRefs(out []asmRef, from, text string, line int) []asmRef {
	for _, m := range asmSymbol.FindAllStringSubmatch(text, -1) {
		if m[3] != "<>" { // `name<>`은 이 파일 안의 어셈블리 심볼이다
			pkg := strings.NewReplacer("∕", "/", "·", ".").Replace(m[1])
			out = append(out, asmRef{from: from, pkg: pkg, name: m[2], line: line})
		}
	}
	return out
}

// statement는 글 한 조각에서 라벨을 떼어 적고 op과 피연산자를 나눈다.
func (file *asmFile) statement(text string) asmStatement {
	text = strings.TrimSpace(text)
	for m := asmLabel.FindStringSubmatch(text); m != nil; m = asmLabel.FindStringSubmatch(text) {
		file.labels[m[1]] = true
		text = text[len(m[0]):]
	}
	s := asmStatement{op: text}
	if at := strings.IndexAny(text, " \t("); at >= 0 {
		s.op, s.operands = text[:at], asmSpace.ReplaceAllString(strings.TrimSpace(text[at:]), "$1")
	}
	s.text = strings.TrimSpace(s.op + " " + s.operands)
	return s
}

// resolved는 문장이 호출·분기가 아니거나, 그 대상을 심볼·라벨·상대 위치 하나로 풀었는지 본다. 레지스터·메모리에 담긴
// 주소와 매크로가 만드는 이름은 풀지 못한다. `BL R1, f(SB)`처럼 연결 레지스터를 앞에 두는 아키텍처가 있어 마지막
// 피연산자를 본다.
func (file *asmFile) resolved(s asmStatement) bool {
	if !asmCalls[s.op] && !asmJumps[s.op] {
		return true
	}
	target := s.operands[strings.LastIndexByte(s.operands, ',')+1:]
	if file.labels[target] || asmRelative.MatchString(target) {
		return true
	}
	m := asmDirect.FindStringSubmatch(target)
	return m != nil && (m[4] == "" || file.unread == 0)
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
		refs, unresolved := assemblyRefs(file, string(data))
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
