// Go 어셈블리의 전처리 — 어셈블러(cmd/asm)처럼 위에서 아래로 한 번 읽으며 그 줄에 살아 있는 매크로만 편다.
//
// `#define`은 그 줄부터, `#undef`는 그 줄부터 아니고, `#include`는 헤더를 그 자리에 이어 읽는다. 그래서 부른 뒤에 정의한
// 매크로나 이미 지운 매크로는 문장을 바꾸지 않는다. `#ifdef`의 조건은 빌드가 주는 이름(`GOARCH_amd64`)이면 모르므로 두
// 갈래를 다 읽고 `#endif`에서 상태를 합친다 — 정의됐을 수도 있는 이름은 편 것과 그대로 둔 것을 모두 본다.
package source

import (
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ictechgy/gartograph/graph"
)

// asmOpaque는 문장으로 읽지 않는 글이다: 줄·블록 주석과 문자열·문자 리터럴. 한 번에 왼쪽부터 찾아야 문자열 안의 `//`와
// 주석 안의 따옴표를 가린다.
var asmOpaque = regexp.MustCompile("(?s)/\\*.*?\\*/|//[^\\n]*|" +
	"(\"(?:\\\\.|[^\"\\\\\\n])*\"|'(?:\\\\.|[^'\\\\\\n])*'|`[^`]*`)")

// asmDirective는 전처리 줄의 이름과 나머지, asmIncluding은 헤더 이름을 적을 자리 앞까지의 글이다.
var (
	asmDirective = regexp.MustCompile(`^#[ \t]*(\w+)[ \t]*(.*)$`)
	asmIncluding = regexp.MustCompile(`(?:^|\n)[ \t\r]*#[ \t]*include[ \t]*$`)
)

// asmDefine은 매크로 정의의 머리다(이름과 파라미터 목록). 뒤에 남는 것이 본문의 첫 문장이다. 괄호는 이름에 붙어야 목록이다.
var asmDefine = regexp.MustCompile(`^(` + asmIdent + `)(\([^)]*\))?[ \t]*`)

// asmHeaders는 부를 이름을 매크로로 만들지 않는 Go 도구의 헤더다 — 패키지에 같은 이름의 파일이 없을 때만 건너뛴다.
var asmHeaders = map[string]bool{"textflag.h": true, "funcdata.h": true, "go_asm.h": true, "go_tls.h": true,
	"asm_amd64.h": true, "asm_ppc64x.h": true, "asm_riscv64.h": true}

// maxAsmExpansion은 문장 하나를 펴는 상한이다. 서로를 부르는 매크로와 지수로 커지는 본문을 끊는다. maxAsmHeaders는 파일
// 하나가 헤더를 읽는 횟수, maxAsmDepth는 헤더가 헤더를 읽는 깊이의 상한이다 — 같은 헤더를 여러 번 읽을 수 있어 겹친
// #include는 지수로 는다.
const (
	maxAsmExpansion = 4096
	maxAsmHeaders   = 4096
	maxAsmDepth     = 200
)

// asmMacro는 매크로 정의 하나다. params가 nil이면 인자를 받지 않는 매크로다.
type asmMacro struct {
	params []string
	body   []string
}

// asmDefs는 이름 하나가 지금 가질 수 있는 정의다. undefined는 정의되지 않았을 수 있음, external은 빌드 플래그나 읽지 못한
// 헤더가 정의해 본문을 모를 수 있음이다.
type asmDefs struct {
	macros              []*asmMacro
	undefined, external bool
}

// defined는 정의됐을 수 있는지다.
func (d asmDefs) defined() bool { return d.external || len(d.macros) > 0 }

// same은 두 정의가 같은지다. 매크로는 내용이 같으면 한 포인터다(asmFile.finish).
func (d asmDefs) same(other asmDefs) bool {
	return d.undefined == other.undefined && d.external == other.external && slices.Equal(d.macros, other.macros)
}

// asmState는 지금 줄의 매크로 이름표다. 없는 이름은 아직 아무것도 모르는 이름이다.
type asmState map[string]asmDefs

// of는 이름이 가질 수 있는 정의다.
func (s asmState) of(name string) asmDefs {
	if d, ok := s[name]; ok {
		return d
	}
	return asmDefs{undefined: true, external: true}
}

// same은 두 이름표에서 모든 이름의 정의가 같은지다.
func (s asmState) same(other asmState) bool {
	for name, d := range s {
		if !d.same(other.of(name)) {
			return false
		}
	}
	for name, d := range other {
		if !d.same(s.of(name)) {
			return false
		}
	}
	return true
}

// assume은 이름이 정의됐다고(또는 아니라고) 본 상태의 사본이다. 그럴 수 없으면 거짓이다.
func (s asmState) assume(name string, defined bool) (asmState, bool) {
	d := s.of(name)
	if defined && !d.defined() || !defined && !d.undefined {
		return nil, false
	}
	out := maps.Clone(s)
	if defined {
		d.undefined = false
		out[name] = d
	} else {
		out[name] = asmDefs{undefined: true}
	}
	return out, true
}

// mergeAsmStates는 갈래들의 끝 상태를 합친다.
func mergeAsmStates(states []asmState) asmState {
	out := maps.Clone(states[0])
	for _, state := range states[1:] {
		for name := range state {
			if _, ok := out[name]; !ok {
				out[name] = asmDefs{undefined: true, external: true}
			}
		}
		for name, d := range out {
			other := state.of(name)
			merged := asmDefs{macros: slices.Clone(d.macros), undefined: d.undefined || other.undefined, external: d.external || other.external}
			for _, macro := range other.macros {
				if !slices.Contains(merged.macros, macro) {
					merged.macros = append(merged.macros, macro)
				}
			}
			out[name] = merged
		}
	}
	return out
}

// asmBranch는 열린 #ifdef 하나다. ends는 읽은 갈래들의 끝 상태, other는 남은 갈래의 시작 상태다(그 갈래로 갈 수 없으면 nil).
type asmBranch struct {
	ends   []asmState
	other  asmState
	parent asmState
}

// asmLine은 문장 하나를 그 줄의 매크로로 편 것이다. 펴지 못했으면 reachable에 그 매크로들의 본문이 있다.
type asmLine struct {
	expanded  []asmStatement
	complete  bool
	reachable []string
	line      int
}

// asmFile은 어셈블리 파일 하나의 문장과 이름들이다. 읽는 동안 defs는 지금 줄의 매크로이고, 갈 수 없는 갈래면 nil이다.
type asmFile struct {
	statements []asmLine
	labels     map[string]bool
	defs       asmState
	branches   []asmBranch
	// macros는 내용으로 찾는 매크로 정의다. 같은 헤더를 다시 읽어도 정의가 같은지 포인터로 견준다.
	macros map[string]*asmMacro
	// unread는 읽지 못했거나 끝없이 겹쳐 그만 읽은 헤더 수다. 그 헤더의 매크로 이름은 모르고, 명령처럼 쓴 매크로는 명령과 가릴 수 없다.
	unread int
}

// asmSource는 읽는 중인 원문 하나다. line은 헤더면 처음 #include한 줄로 고정한다 — 위치는 늘 .s 파일의 줄이다.
// entry는 읽기 시작할 때의 매크로다.
type asmSource struct {
	path  string
	entry asmState
	lines []string
	next  int
	line  int
}

// newAsmSource는 주석을 공백으로 바꾸고 리터럴의 내용을 비운 원문이다. 어셈블러는 리터럴을 토큰 하나로 읽어 그 안의 낱말을
// 매크로로 펴지 않고 심볼로도 보지 않는다. #include의 파일 이름만 남긴다. 여러 줄에 걸친 주석은 줄을 끝내지 않으므로 그만큼의
// 빈 줄을 문장 뒤로 미뤄 줄 수를 맞춘다.
func newAsmSource(path, text string, line int) *asmSource {
	var out strings.Builder
	last, owed := 0, 0
	copyText := func(part string) {
		if at := strings.IndexByte(part, '\n'); at >= 0 && owed > 0 {
			part, owed = part[:at]+strings.Repeat("\n", owed)+part[at:], 0
		}
		out.WriteString(part)
	}
	lineStart := 0
	for _, m := range asmOpaque.FindAllStringSubmatchIndex(text, -1) {
		copyText(text[last:m[0]])
		last = m[1]
		if at := strings.LastIndexByte(out.String()[lineStart:], '\n'); at >= 0 {
			lineStart += at + 1
		}
		switch {
		case m[2] < 0:
			out.WriteString(" ")
		case asmIncluding.MatchString(out.String()[lineStart:]):
			out.WriteString(text[m[0]:m[1]])
			continue
		default:
			out.WriteString(`""`)
		}
		owed += strings.Count(text[m[0]:m[1]], "\n")
	}
	copyText(text[last:])
	return &asmSource{path: path, lines: strings.Split(out.String(), "\n"), line: line}
}

// recurses는 읽는 중인 헤더를 같은 매크로로 다시 읽으려는지 본다. 어셈블러도 끝내지 못하는 되읽기다. 매크로가 달라졌으면
// (`#ifdef FIRST`를 `#undef FIRST`하고 다시 읽는 헤더) 다른 갈래를 읽으므로 이어서 읽는다.
func (file *asmFile) recurses(stack []*asmSource, header string) bool {
	return slices.ContainsFunc(stack, func(s *asmSource) bool { return s.path == header && s.entry.same(file.defs) })
}

// finish는 본문을 다 읽은 매크로를 내용이 같은 앞의 정의로 바꾼다.
func (file *asmFile) finish(name string, macro *asmMacro) {
	key := strings.Join([]string{strconv.FormatBool(macro.params == nil), strings.Join(macro.params, ","), strings.Join(macro.body, "\n")}, "\x00")
	if known, ok := file.macros[key]; ok {
		file.defs[name] = asmDefs{macros: []*asmMacro{known}}
		return
	}
	file.macros[key] = macro
}

// parseAssembly는 원문과 그 원문이 #include한 헤더를 문장으로 나누고, 문장마다 그 줄에 살아 있는 매크로로 편다. 라벨은 뒤에서
// 정의한 것으로도 분기하므로 파일을 다 읽은 뒤에 본다.
func parseAssembly(path, text string) *asmFile {
	file := &asmFile{labels: map[string]bool{}, defs: asmState{}, macros: map[string]*asmMacro{}}
	budget, headers := int64(maxAssemblyBytes), 0
	var defining *asmMacro
	var defined string
	stack := []*asmSource{newAsmSource(path, text, 0)}
	stack[0].entry = asmState{}
	for len(stack) > 0 {
		src := stack[len(stack)-1]
		if src.next == len(src.lines) {
			if defining != nil {
				file.finish(defined, defining) // 이어진다는 표시로 끝난 헤더
			}
			stack, defining = stack[:len(stack)-1], nil
			continue
		}
		body, continues := strings.CutSuffix(strings.TrimSpace(src.lines[src.next]), "\\")
		src.next++
		at := src.line
		if at == 0 {
			at = src.next
		}
		if m := asmDirective.FindStringSubmatch(body); m != nil && defining == nil {
			switch {
			case file.defs == nil || (m[1] != "define" && m[1] != "include"):
				file.condition(m[1], strings.TrimSpace(m[2]))
				continue
			case m[1] == "include":
				headers++
				header, data, err := openAsmHeader(path, src.path, m[2], budget)
				switch {
				case errors.Is(err, errAsmToolHeader):
				case err != nil || headers > maxAsmHeaders || len(stack) > maxAsmDepth || file.recurses(stack, header):
					file.unread++
				default:
					budget -= int64(len(data))
					next := newAsmSource(header, data, at)
					next.entry = maps.Clone(file.defs)
					stack = append(stack, next)
				}
				continue
			}
			head := asmDefine.FindStringSubmatch(m[2])
			if head == nil {
				continue
			}
			defining, defined = &asmMacro{}, head[1]
			if head[2] != "" {
				defining.params = asmArguments(head[2])
			}
			// 이미 있는 이름을 다시 정의하면 조립되지 않으므로, 여기까지 왔다면 이 정의 하나뿐이다.
			file.defs[head[1]] = asmDefs{macros: []*asmMacro{defining}}
			body = m[2][len(head[0]):]
		}
		if file.defs == nil {
			continue
		}
		for _, text := range strings.Split(body, ";") {
			if defining == nil {
				file.read(text, at)
			} else if text = file.statement(text).text; text != "" {
				defining.body = append(defining.body, text)
			}
		}
		if !continues && defining != nil {
			file.finish(defined, defining)
			defining = nil
		}
	}
	return file
}

// read는 문장 하나를 지금의 매크로로 펴서 적는다.
func (file *asmFile) read(text string, line int) {
	s := file.statement(text)
	if s.text == "" {
		return
	}
	expanded, complete := file.expand(s)
	out := asmLine{expanded: expanded, complete: complete, line: line}
	if !complete {
		out.reachable = file.reachable(s.text)
	}
	file.statements = append(file.statements, out)
}

// condition은 매크로 이름표를 바꾸는 나머지 전처리 줄이다. 조건을 알 수 없으면 두 갈래를 모두 읽는다. 갈 수 없는 갈래에서는
// 안쪽 조건의 짝만 맞춘다.
func (file *asmFile) condition(directive, name string) {
	switch directive {
	case "undef":
		if file.defs != nil {
			file.defs[name] = asmDefs{undefined: true}
		}
	case "ifdef", "ifndef":
		branch := asmBranch{parent: file.defs}
		if file.defs != nil {
			taken, _ := file.defs.assume(name, directive == "ifdef")
			branch.other, _ = file.defs.assume(name, directive != "ifdef")
			file.defs = taken
		}
		file.branches = append(file.branches, branch)
	case "else", "endif":
		if len(file.branches) == 0 {
			return
		}
		branch := &file.branches[len(file.branches)-1]
		if file.defs != nil {
			branch.ends = append(branch.ends, file.defs)
		}
		file.defs, branch.other = branch.other, nil
		if directive == "else" {
			return
		}
		if file.defs != nil {
			branch.ends = append(branch.ends, file.defs) // #else가 없으면 건너뛴 갈래도 여기로 온다
		}
		if file.defs = nil; branch.parent != nil {
			file.defs = mergeAsmStates(branch.ends)
		}
		file.branches = file.branches[:len(file.branches)-1]
	}
}

// 헤더를 읽지 못한 까닭이다. errAsmToolHeader는 읽지 않아도 되는 도구의 헤더다.
var (
	errAsmHeaderPath = errors.New("absolute #include path")
	errAsmHeaderName = errors.New("malformed #include")
	errAsmToolHeader = errors.New("toolchain header")
)

// openAsmHeader는 `#include` 뒤의 글이 가리키는 헤더를 읽는다. 이름은 Go 문자열 리터럴이다(`<이름>`은 C 헤더 꼴).
func openAsmHeader(root, from, operand string, budget int64) (string, string, error) {
	operand = strings.TrimSpace(operand)
	name, err := strconv.Unquote(operand)
	if inner, ok := strings.CutPrefix(operand, "<"); ok {
		if inner, ok = strings.CutSuffix(inner, ">"); ok {
			name, err = inner, nil
		}
	}
	if err != nil || name == "" {
		return "", "", errAsmHeaderName
	}
	header, data, err := readAsmHeader(root, from, name, budget)
	if errors.Is(err, fs.ErrNotExist) && asmHeaders[name] {
		return "", "", errAsmToolHeader
	}
	return header, data, err
}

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

// asmKept는 매크로로 펴지 않기로 한 이름 앞에 두는 표시다. 어셈블리 원문에는 나오지 않는 글자다.
const asmKept = "\x00"

// expand는 문장에서 부른 매크로를 지금 있는 정의의 본문으로 바꾼다. 어셈블러처럼 명령 자리든 피연산자 자리든(`CALL TARGET`)
// 이름마다 편다. 조건에 따라 정의가 여럿이면 모두 펴고, 정의되지 않았을 수도 있으면 이름을 그대로 둔 문장도 낸다. 인자를
// 나누지 못하거나(여러 줄에 걸친 인자, 개수가 다른 인자) 상한을 넘으면 두 번째 값이 거짓이다.
func (file *asmFile) expand(s asmStatement) ([]asmStatement, bool) {
	var out []asmStatement
	complete, size := true, 0
	stack := []asmStatement{s}
	for len(stack) > 0 {
		now := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		start, end := file.invocation(now.text)
		if start < 0 {
			plain := file.statement(strings.ReplaceAll(now.text, asmKept, ""))
			plain.maybe = now.maybe
			out = append(out, plain)
			continue
		}
		called := file.defs.of(now.text[start:end])
		var next []asmStatement
		if called.undefined || called.external {
			kept := file.statement(now.text[:start] + asmKept + now.text[start:])
			kept.maybe = true
			next = append(next, kept)
		}
		for _, macro := range called.macros {
			body, ok := macro.apply(strings.TrimSpace(now.text[end:]))
			complete = complete && ok
			if len(body) == 0 {
				body = []string{""}
			}
			body[0] = now.text[:start] + body[0]
			for _, text := range body {
				statement := file.statement(text)
				statement.maybe = now.maybe
				next = append(next, statement)
			}
		}
		for i := len(next) - 1; i >= 0; i-- { // 스택이라 거꾸로 넣어야 본문 순서대로 나온다
			if size += len(next[i].text) + 1; size > maxAsmExpansion {
				return out, false
			}
			if next[i].text != "" {
				stack = append(stack, next[i])
			}
		}
	}
	return out, complete
}

// asmNames는 글에 나오는 이름들의 범위다. 숫자에 붙은 글자(`0x1F`)와 펴지 않기로 한 이름은 뺀다.
func asmNames(text string) [][]int {
	return slices.DeleteFunc(asmName.FindAllStringIndex(text, -1), func(at []int) bool {
		return at[0] > 0 && ((text[at[0]-1] >= '0' && text[at[0]-1] <= '9') || strings.HasSuffix(text[:at[0]], asmKept))
	})
}

// invocation은 글에서 처음 나오는 매크로 이름의 범위다(없으면 -1).
func (file *asmFile) invocation(text string) (int, int) {
	for _, at := range asmNames(text) {
		if len(file.defs[text[at[0]:at[1]]].macros) > 0 {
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
			for _, macro := range file.defs[name].macros {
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
