// Go 어셈블리(.s)가 부르는 심볼 수확.
//
// 어셈블리는 go/packages가 파싱하지 않는다. `CALL ·helper(SB)`처럼 어셈블리에서만 불리는 Go 함수는 호출 지점이
// 그래프에 없어 unreachable로 나온다. //go:linkname과 같은 정책을 쓴다 — 참조된 함수는 보존 루트로 두고(본문 없는
// 선언의 호출은 SSA에서 끝나므로 RTA도 같은 결론을 낸다), 참조한 어셈블리 함수의 선언에서 후보 간선을 그어
// impact가 이어지게 한다. 파일과 #include한 헤더에 정의한 매크로는 부르는 자리에서 편다. 읽지 못한 헤더는 한계로 센다.
package source

import (
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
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

// asmOpaque는 문장으로 읽지 않는 글이다: 줄·블록 주석과 문자열·문자 리터럴. 한 번에 왼쪽부터 찾아야 문자열 안의 `//`와
// 주석 안의 따옴표를 가린다. #include의 파일 이름은 따로 잡아 남긴다.
var asmOpaque = regexp.MustCompile("(?s)(#[ \\t]*include[ \\t]*\"[^\"\\n]*\")|/\\*.*?\\*/|//[^\\n]*|" +
	"(\"(?:\\\\.|[^\"\\\\\\n])*\"|'(?:\\\\.|[^'\\\\\\n])*'|`[^`]*`)")

// asmSpace는 구두점 둘레의 공백이다. 어셈블러는 토큰 사이 공백을 무시하므로 `·helper (SB)`도 `·helper(SB)`다.
var asmSpace = regexp.MustCompile(`[ \t]*([()<>+\-*,])[ \t]*`)

// asmLabel은 문장 앞의 라벨이다.
var asmLabel = regexp.MustCompile(`^(` + asmIdent + `)[ \t]*:[ \t]*`)

// asmDefine은 매크로 정의의 머리다(이름과 파라미터 목록). 뒤에 남는 것이 본문의 첫 문장이다.
var asmDefine = regexp.MustCompile(`^#[ \t]*define[ \t]+(` + asmIdent + `)(\([^)]*\))?[ \t]*`)

// asmInclude는 헤더를 읽는 줄이다. asmHeaders는 부를 이름을 매크로로 만들지 않는 Go 도구의 헤더다 — 패키지에 같은 이름의
// 파일이 없을 때만 건너뛴다.
var (
	asmInclude = regexp.MustCompile(`^#[ \t]*include[ \t]*[<"]([^>"]+)[>"]`)
	asmHeaders = map[string]bool{"textflag.h": true, "funcdata.h": true, "go_asm.h": true, "go_tls.h": true,
		"asm_amd64.h": true, "asm_ppc64x.h": true, "asm_riscv64.h": true}
)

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
	line               int
}

// asmMacro는 매크로 정의 하나다. params가 nil이면 인자를 받지 않는 매크로다.
type asmMacro struct {
	params []string
	body   []string
}

// asmFile은 어셈블리 파일 하나의 문장과 이름들이다. 같은 이름의 매크로를 #ifdef 갈래마다 정의할 수 있어 정의를 모두 둔다.
type asmFile struct {
	statements []asmStatement
	labels     map[string]bool
	macros     map[string][]*asmMacro
	// unread는 읽지 못한 헤더 수다. 그 헤더의 매크로 이름은 모르고, 명령처럼 쓴 매크로는 명령과 가릴 수 없다.
	unread int
}

// maxAsmExpansion은 문장 하나를 펴는 상한이다. 서로를 부르는 매크로와 지수로 커지는 본문을 끊는다.
const maxAsmExpansion = 4096

// assemblyRefs는 어셈블리 원문에서 정의가 아닌 심볼 참조와, 대상을 심볼 하나로 풀지 못한 호출·분기·매크로의 수를 읽는다.
// 읽지 못한 헤더도 하나로 센다. pkg가 비면 자기 패키지다. 매크로 본문은 부른 자리에서 편 것만 읽는다 — 부르지 않는 매크로가
// 적은 함수는 불리지 않는다. 펴지 못한 매크로는 부르는 글자와 그 매크로들의 본문에서 참조를 읽어 함수를 잃지 않는다. path는
// 헤더를 찾는 기준이다.
func assemblyRefs(path, text string) ([]asmRef, int) {
	file := parseAssembly(path, text)
	var out []asmRef
	from, unresolved := "", file.unread
	for _, s := range file.statements {
		expanded, complete := file.expand(s)
		if !complete {
			for _, text := range file.reachable(s.text) {
				out = appendAsmRefs(out, from, text, s.line)
			}
		}
		resolved := complete
		for _, e := range expanded {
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
				resolved = resolved && file.resolved(e)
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

// asmSource는 읽는 중인 원문 하나다. line은 헤더면 처음 #include한 줄로 고정한다 — 위치는 늘 .s 파일의 줄이다.
type asmSource struct {
	path  string
	lines []string
	next  int
	line  int
}

// newAsmSource는 주석을 지우고 리터럴의 내용을 비운 원문이다. 어셈블러는 리터럴을 토큰 하나로 읽어 그 안의 낱말을 매크로로
// 펴지 않고 심볼로도 보지 않는다. 줄 수는 그대로 둔다.
func newAsmSource(path, text string, line int) *asmSource {
	var out strings.Builder
	last := 0
	for _, m := range asmOpaque.FindAllStringSubmatchIndex(text, -1) {
		if m[2] >= 0 {
			continue // #include 줄이다
		}
		out.WriteString(text[last:m[0]])
		if m[4] >= 0 {
			out.WriteString(`""`)
		} else {
			out.WriteString(" ")
		}
		out.WriteString(strings.Repeat("\n", strings.Count(text[m[0]:m[1]], "\n")))
		last = m[1]
	}
	out.WriteString(text[last:])
	return &asmSource{path: path, lines: strings.Split(out.String(), "\n"), line: line}
}

// parseAssembly는 원문과 그 원문이 #include한 헤더를 문장으로 나누고, 라벨과 매크로를 모은다. 헤더는 어셈블러처럼 놓인
// 자리에 이어 읽되 파일마다 한 번만 읽는다 — 서로를 읽는 헤더와 읽는 크기를 끊는다.
func parseAssembly(path, text string) *asmFile {
	file := &asmFile{labels: map[string]bool{}, macros: map[string][]*asmMacro{}}
	seen, budget := map[string]bool{path: true}, int64(maxAssemblyBytes)
	var defining *asmMacro
	stack := []*asmSource{newAsmSource(path, text, 0)}
	for len(stack) > 0 {
		src := stack[len(stack)-1]
		if src.next == len(src.lines) {
			stack, defining = stack[:len(stack)-1], nil
			continue
		}
		body, continues := strings.CutSuffix(strings.TrimSpace(src.lines[src.next]), "\\")
		src.next++
		at := src.line
		if at == 0 {
			at = src.next
		}
		if m := asmDefine.FindStringSubmatch(body); m != nil && defining == nil {
			defining = &asmMacro{}
			if m[2] != "" {
				defining.params = asmArguments(m[2])
			}
			file.macros[m[1]] = append(file.macros[m[1]], defining)
			body = body[len(m[0]):]
		}
		if m := asmInclude.FindStringSubmatch(body); m != nil {
			header, data, err := readAsmHeader(path, src.path, m[1], budget)
			switch {
			case errors.Is(err, fs.ErrNotExist) && asmHeaders[m[1]]:
				// 패키지에 없으면 도구가 주는 헤더다.
			case err != nil:
				file.unread++
			case !seen[header]:
				seen[header] = true
				budget -= int64(len(data))
				stack = append(stack, newAsmSource(header, data, at))
			}
			continue
		}
		for _, statement := range strings.Split(body, ";") {
			s := file.statement(statement)
			switch {
			case s.text == "":
			case defining != nil:
				defining.body = append(defining.body, s.text)
			case !strings.HasPrefix(s.op, "#"): // `#ifdef NAME`의 이름은 매크로를 부르지 않는다
				s.line = at
				file.statements = append(file.statements, s)
			}
		}
		if !continues {
			defining = nil
		}
	}
	return file
}

// errAsmHeaderPath는 패키지 안에서 찾지 않는 절대 경로의 헤더다.
var errAsmHeaderPath = errors.New("absolute #include path")

// readAsmHeader는 #include한 헤더를 .s 파일(패키지)의 디렉터리, 그다음 읽는 헤더의 디렉터리에서 찾아 읽는다. 어셈블러는
// 패키지 디렉터리에서 돌며 이름을 거기서 먼저 연다 — 같은 이름의 파일이 둘이면 패키지 쪽이 이긴다. 있는데 읽지 못한 파일은
// 건너뛰지 않고 오류로 돌려준다(다른 파일의 매크로로 바꿔 읽지 않는다). 절대 경로와 상한을 넘는 파일은 읽지 않는다.
func readAsmHeader(root, from, name string, budget int64) (string, string, error) {
	name = filepath.FromSlash(name)
	if filepath.IsAbs(name) {
		return "", "", errAsmHeaderPath
	}
	var missing error
	for _, base := range []string{root, from} {
		header := filepath.Join(filepath.Dir(base), name)
		data, err := graph.ReadRegularFile(header, budget)
		if err == nil {
			return header, string(data), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", "", err
		}
		missing = err
	}
	return "", "", missing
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

// asmArguments는 `(a,b(c),d)`의 맨 바깥 쉼표로 나눈 인자들이다. 빈 괄호는 인자가 없다(nil이 아닌 빈 목록).
func asmArguments(list string) []string {
	out := []string{}
	depth, start := 0, 1
	for i, r := range list {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		}
		if (r == ',' && depth == 1) || (r == ')' && depth == 0) {
			out = append(out, strings.TrimSpace(list[start:i]))
			start = i + 1
		}
	}
	if len(out) == 1 && out[0] == "" {
		return []string{}
	}
	return out
}

// asmCallEnd는 여는 괄호로 시작하는 글에서 짝이 맞는 닫는 괄호의 다음 위치다(없으면 -1).
func asmCallEnd(text string) int {
	depth := 0
	for i, r := range text {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 {
			return i + 1
		}
	}
	return -1
}

// expand는 문장에서 부른 매크로를 본문으로 바꾼다. 어셈블러처럼 명령 자리든 피연산자 자리든(`CALL TARGET`) 이름마다 편다.
// 정의가 여럿이면 모두 편다. 인자를 나누지 못하거나(여러 줄에 걸친 인자, 개수가 다른 인자) 상한을 넘으면 두 번째 값이
// 거짓이다.
func (file *asmFile) expand(s asmStatement) ([]asmStatement, bool) {
	var out []asmStatement
	complete, size := true, 0
	stack := []asmStatement{s}
	for len(stack) > 0 {
		now := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		start, end := file.invocation(now.text)
		if start < 0 {
			out = append(out, now)
			continue
		}
		var bodies []string
		for _, macro := range file.macros[now.text[start:end]] {
			body, ok := macro.apply(strings.TrimSpace(now.text[end:]))
			complete = complete && ok
			if len(body) == 0 {
				body = []string{""}
			}
			body[0] = now.text[:start] + body[0]
			bodies = append(bodies, body...)
		}
		for i := len(bodies) - 1; i >= 0; i-- { // 스택이라 거꾸로 넣어야 본문 순서대로 나온다
			next := file.statement(bodies[i])
			if size += len(next.text) + 1; size > maxAsmExpansion {
				return out, false
			}
			if next.text != "" {
				stack = append(stack, next)
			}
		}
	}
	return out, complete
}

// asmNames는 글에 나오는 이름들의 범위다. 숫자에 붙은 글자(`0x1F`)는 이름이 아니다.
func asmNames(text string) [][]int {
	return slices.DeleteFunc(asmName.FindAllStringIndex(text, -1), func(at []int) bool {
		return at[0] > 0 && text[at[0]-1] >= '0' && text[at[0]-1] <= '9'
	})
}

// invocation은 글에서 처음 나오는 매크로 이름의 범위다(없으면 -1).
func (file *asmFile) invocation(text string) (int, int) {
	if len(file.macros) == 0 {
		return -1, -1
	}
	for _, at := range asmNames(text) {
		if len(file.macros[text[at[0]:at[1]]]) > 0 {
			return at[0], at[1]
		}
	}
	return -1, -1
}

// reachable은 글과, 그 글에서 이름으로 닿는 매크로들의 본문이다. 매크로마다 한 번만 담으므로 서로를 부르는 매크로도 끝난다.
func (file *asmFile) reachable(text string) []string {
	out := []string{text}
	seen := map[string]bool{}
	for i := 0; i < len(out); i++ {
		for _, at := range asmNames(out[i]) {
			name := out[i][at[0]:at[1]]
			if seen[name] {
				continue
			}
			seen[name] = true
			for _, macro := range file.macros[name] {
				out = append(out, macro.body...)
			}
		}
	}
	return out
}

// apply는 매크로 본문의 파라미터를 피연산자의 인자로 바꾼 문장들이다. 매크로가 쓰지 않은 나머지 피연산자는 마지막 문장에
// 붙는다(`#define C CALL` 뒤의 `C ·f(SB)`). 빈 인자는 어셈블러가 바꾸지 않는다 — 파라미터 이름이 본문에 남아, 같은 이름의
// 매크로가 있으면 그것을 부른다.
func (m *asmMacro) apply(operands string) ([]string, bool) {
	values := map[string]string{}
	if m.params != nil {
		end := -1
		if strings.HasPrefix(operands, "(") {
			end = asmCallEnd(operands)
		}
		if end < 0 {
			return nil, false
		}
		args := asmArguments(operands[:end])
		if len(args) == 0 && len(m.params) == 1 {
			args = []string{""}
		}
		if len(args) != len(m.params) {
			return nil, false
		}
		for i, param := range m.params {
			if args[i] != "" {
				values[param] = args[i]
			}
		}
		operands = strings.TrimSpace(operands[end:])
	}
	out := make([]string, len(m.body), len(m.body)+1)
	for i, text := range m.body {
		out[i] = substituteAsm(text, values)
	}
	switch {
	case operands == "":
	case len(out) == 0:
		out = append(out, operands)
	default:
		out[len(out)-1] += " " + operands
	}
	return out, true
}

// substituteAsm은 글의 이름을 값으로 바꾼다. 바꾼 글은 다시 바꾸지 않는다.
func substituteAsm(text string, values map[string]string) string {
	var out strings.Builder
	last := 0
	for _, at := range asmNames(text) {
		if value, ok := values[text[at[0]:at[1]]]; ok {
			out.WriteString(text[last:at[0]] + value)
			last = at[1]
		}
	}
	return out.String() + text[last:]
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
	return m != nil && (m[4] == "" || (len(file.macros[m[4]]) == 0 && file.unread == 0))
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
