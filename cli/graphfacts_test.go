package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/analysis"
	"github.com/ictechgy/gartograph/internal/testutil"
)

const fixMod = "example.com/fixture"

// deadIDs는 dead --format json의 미도달 ID와 원문이다.
func deadIDs(t *testing.T, args ...string) ([]string, string) {
	t.Helper()
	code, out, errb := run(t, append([]string{"dead", "--format", "json"}, args...)...)
	if code != 0 {
		t.Fatalf("dead %q: %d %s", args, code, errb)
	}
	var rep struct {
		Unreachable []analysis.Finding `json:"unreachable"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var ids []string
	for _, f := range rep.Unreachable {
		ids = append(ids, f.ID)
	}
	return ids, out
}

// TestDeadKeepsRuntimeDispatchTargets는 실제로 실행되는 메서드가 CHA dead에 나오지 않는지 본다. 리뷰에서 확인한
// 네 갈래다: 철자가 같은 이름 없는 인터페이스가 다른 패키지의 비공개 메서드를 가리킬 때의 캐시 충돌, 이름 없는
// struct의 승격, 제네릭 타입의 인스턴스가 만족하는 모듈 밖 인터페이스, 별칭 포인터로 임베드한 승격 필드.
// want는 끝까지 미도달이어야 하는 대조군이다.
func TestDeadKeepsRuntimeDispatchTargets(t *testing.T) {
	sealed := func(pkg string) string {
		return "package " + pkg + "\n\ntype T struct{}\n\nfunc (T) M() {}\nfunc (T) seal() {}\n\nfunc Run(v any) { v.(interface{ M(); seal() }).M() }\n"
	}
	for name, tc := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"same spelling, different package": {files: map[string]string{
			"main.go": "package main\n\nimport (\n\t\"example.com/fixture/a\"\n\t\"example.com/fixture/b\"\n)\n\nfunc main() { a.Run(a.T{}); b.Run(b.T{}) }\n",
			"a/a.go":  sealed("a"), "b/b.go": sealed("b"),
		}, want: []string{fixMod + "/a.(T).seal", fixMod + "/b.(T).seal"}},
		"anonymous composite": {files: map[string]string{"main.go": `package main

type I interface{ A(); B() }
type X struct{}
type Y struct{}

func (X) A() {}
func (Y) B() {}
func (Y) Unused() {}

func main() {
	var v I = struct{ X; Y }{}
	v.A()
	v.B()
}
`}, want: []string{fixMod + ".(Y).Unused"}},
		"generic instance": {files: map[string]string{"main.go": `package main

import "io"

type R[T any] struct{}

func (R[T]) Read([]T) (int, error) { return 0, nil }

func main() {
	var r io.Reader = R[byte]{}
	r.Read(nil)
}
`}},
		"generic instance that cannot match": {files: map[string]string{"main.go": `package main

type R[T any] struct{}

func (R[T]) Read([]T) (int, error) { return 0, nil }

func main() { _ = R[string]{} }
`}, want: []string{fixMod + ".(R).Read"}},
		"alias pointer embed": {files: map[string]string{"main.go": `package main

type S struct{ V int }
type P = *S
type U struct{ P }

func main() { println(U{&S{}}.V) }
`}},
	} {
		t.Run(name, func(t *testing.T) {
			got, out := deadIDs(t, "--dir", testutil.WriteModule(t, tc.files))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("want %q, got %q\n%s", tc.want, got, out)
			}
		})
	}
}

// TestDeadSeesTestOnlyDependencyDispatch는 _test.go만 import한 모듈의 인터페이스 호출이 메서드를 살리는지 본다.
func TestDeadSeesTestOnlyDependencyDispatch(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"go.mod":     "module example.com/fixture\n\ngo 1.27\n\nrequire x.test/dep v0.0.0\n\nreplace x.test/dep => ./dep\n",
		"s.go":       "package fixture\n\ntype S struct{}\n\nfunc (S) RunTestOnly() {}\nfunc (S) Never() {}\n",
		"s_test.go":  "package fixture\n\nimport (\n\t\"testing\"\n\n\t\"x.test/dep\"\n)\n\nfunc TestUse(t *testing.T) { dep.Use(S{}) }\n",
		"dep/go.mod": "module x.test/dep\n\ngo 1.27\n",
		"dep/dep.go": "package dep\n\ntype I interface{ RunTestOnly() }\n\nfunc Use(i I) { i.RunTestOnly() }\n",
	})
	if got, out := deadIDs(t, "--dir", dir, "--tests"); !slices.Equal(got, []string{fixMod + ".(S).Never"}) {
		t.Fatalf("only Never is unreachable: %q\n%s", got, out)
	}
}

// TestDeadIgnoresExternalMethodsAndInitMethods는 --deps가 표준 라이브러리 메서드를 정리 후보로 만들지 않고, init이라는
// 이름의 메서드가 초기화 루트가 되지 않는지 본다. 진짜 init은 여전히 루트다.
func TestDeadIgnoresExternalMethodsAndInitMethods(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"main.go": `package main

import "sync"

type holder struct{ sync.Mutex }

type T struct{}

func (T) init() { hidden() }
func hidden()   {}
func init()     { seen() }
func seen()     {}

func main() {
	var h holder
	h.Lock()
	h.Unlock()
	_ = T{}
}
`})
	want := []string{fixMod + ".(T).init", fixMod + ".hidden"}
	for _, args := range [][]string{{"--dir", dir}, {"--dir", dir, "--deps"}, {"--dir", dir, "--algo", "rta"}} {
		if got, out := deadIDs(t, args...); !slices.Equal(got, want) {
			t.Errorf("%q: want %q, got %q\n%s", args, want, got, out)
		}
	}
}

// TestAssemblyCallersKeepGoFunctions는 어셈블리만 부르는 함수가 CHA·RTA 모두에서 살고, 어셈블리 함수의 선언에서
// impact가 이어지며, 파일 안 심볼과 주석 속 이름은 아무것도 살리지 않는지 본다.
func TestAssemblyCallersKeepGoFunctions(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": "package main\n\nfunc entry()\n\nfunc helper() {}\nfunc local() {}\nfunc commented() {}\n\nfunc main() { entry() }\n",
		"asm.s": "// CALL ·commented(SB)\n/* CALL ·commented(SB)\n*/\nTEXT local<>(SB), $0\n\tRET\n\nTEXT ·entry(SB), $0-0\n" +
			"\tCALL ·helper(SB)\n\tCALL ·local<>(SB)\n\tJMP example·com∕fixture·missing(SB)\n\tRET\n",
	})
	want := []string{fixMod + ".commented", fixMod + ".local"}
	for _, algo := range []string{"cha", "rta"} {
		if got, out := deadIDs(t, "--dir", dir, "--algo", algo); !slices.Equal(got, want) {
			t.Errorf("%s: want %q, got %q\n%s", algo, want, got, out)
		}
	}
	if code, out, errb := run(t, "impact", fixMod+".helper", "--dir", dir); code != 0 || !strings.Contains(out, fixMod+".entry") {
		t.Fatalf("impact must reach the assembly function: %d %s%s", code, out, errb)
	}
}

// TestAssemblyTablesKeepGoFunctions는 데이터 표에만 적힌 함수가 살고, 레지스터를 거친 호출을 한계로 세는지 본다.
func TestAssemblyTablesKeepGoFunctions(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": "package main\n\nfunc entry()\n\nfunc helper() {}\nfunc second() {}\nfunc unused() {}\n\nfunc main() { entry() }\n",
		"asm.s": "DATA table<>+0(SB)/8, $·helper(SB)\nDATA table<>+8(SB)/8, $·second+0(SB)\nGLOBL table<>(SB), 8, $16\n\n" +
			"TEXT ·entry(SB), $0-0\n\tMOVD table<>(SB), R0\n\tCALL (R0)\n\tRET\n",
	})
	for _, algo := range []string{"cha", "rta"} {
		got, out := deadIDs(t, "--dir", dir, "--algo", algo)
		if !slices.Equal(got, []string{fixMod + ".unused"}) {
			t.Errorf("%s: got %q\n%s", algo, got, out)
		}
		if !strings.Contains(out, "1 Go assembly calls or jumps have targets that could not be resolved") {
			t.Errorf("%s: the indirect call must be counted:\n%s", algo, out)
		}
	}
}

// TestAssemblyCallSpacing은 심볼과 (SB) 사이에 공백이 있어도 호출을 읽고, 풀지 못한 대상을 세는지 본다.
func TestAssemblyCallSpacing(t *testing.T) {
	const head = "package main\n\nfunc entry()\n\nfunc helper() {}\n\nfunc main() { entry() }\n"
	for name, tc := range map[string]struct {
		body       string
		dead       []string
		unresolved string
	}{
		"space before the pseudo register": {body: "\tCALL ·helper (SB)\n"},
		"tabs and offset":                  {body: "\tCALL\t·helper + 0 \t( SB )\n"},
		"dotted package path":              {body: "\tCALL example·com∕fixture·helper(SB)\n"},
		"label before the call":            {body: "again: CALL ·helper(SB)\n\tJMP again\n\tJMP 2(PC)\n\tJMP done\ndone:\n"},
		"macro body":                       {body: "#define DO(x) \\\n\tCALL ·helper (SB)\n\tDO(1)\n"},
		"register":                         {body: "\tCALL AX\n", dead: []string{fixMod + ".helper"}, unresolved: "1 Go"},
		"memory and jump":                  {body: "\tCALL 8(AX)\n\tJMP (R0)\n\tJMP tbl<>(SB)(AX*8)\n", dead: []string{fixMod + ".helper"}, unresolved: "3 Go"},
		"macro name":                       {body: "#define FN ·helper\n\tCALL FN(SB)\n"},
		"macro operand":                    {body: "#define TARGET ·helper(SB)\n\tCALL TARGET\n"},
		"macro operand with arguments":     {body: "#define SYM(f) f(SB)\n\tMOVQ $SYM(·helper), AX\n"},
		"macro operand for a register":     {body: "#define TMP AX\n\tCALL TMP\n", dead: []string{fixMod + ".helper"}, unresolved: "1 Go"},
		"unused macro":                     {body: "#define NEVER CALL ·helper(SB)\n", dead: []string{fixMod + ".helper"}},
		"unused macro in a condition":      {body: "#define NEVER CALL ·helper(SB)\n#ifdef NEVER\n\tNOP\n#endif\n", dead: []string{fixMod + ".helper"}},
		"macro reached by an unused one":   {body: "#define INNER CALL ·helper(SB)\n#define NEVER INNER\n", dead: []string{fixMod + ".helper"}},
		"macro body calling itself":        {body: "#define LOOP CALL ·helper(SB); LOOP\n\tLOOP\n", unresolved: "1 Go"},
		"body of a macro that failed":      {body: "#define ONE(x) CALL ·helper(SB)\n\tONE\n", unresolved: "1 Go"},
		"foreign header":                   {body: "#include \"names.h\"\n\tCALL FN(SB)\n", dead: []string{fixMod + ".helper"}, unresolved: "2 Go"},
		"macro arguments":                  {body: "#define INVOKE(op,target) op target\n\tINVOKE(CALL,·helper(SB))\n"},
		"macro arguments with spaces":      {body: "#define INVOKE(op, target) \\\n\tNOP; \\\n\top target\n\tINVOKE (CALL, ·helper(SB))\n"},
		"macro register argument":          {body: "#define INVOKE(op,target) op target\n\tINVOKE(CALL,AX)\n", dead: []string{fixMod + ".helper"}, unresolved: "1 Go"},
		"macro for the instruction":        {body: "#define DO CALL\n\tDO ·helper(SB)\n"},
		"nested macros":                    {body: "#define ONE(op,target) op target\n#define TWO(target) ONE(CALL,target)\n\tTWO(·helper(SB))\n"},
		"macros calling each other":        {body: "#define ONE(x) TWO(x)\n#define TWO(x) ONE(x)\n\tONE(·helper(SB))\n", unresolved: "1 Go"},
		"wrong macro arity":                {body: "#define ONE(x, y) CALL x\n\tONE(·helper(SB))\n", unresolved: "1 Go"},
		"macro from a header":              {body: "#include \"names.h\"\n\tINVOKE(CALL,·helper(SB))\n", unresolved: "1 Go"},
		"bare macro from a missing header": {body: "#include \"names.h\"\n\tINVOKE\n", dead: []string{fixMod + ".helper"}, unresolved: "1 Go"},
		"known header macros":              {body: "#include \"textflag.h\"\n\tNO_LOCAL_POINTERS\n\tCALL ·helper(SB)\n"},
		"call without a space":             {body: "\tCALL(AX)\n", dead: []string{fixMod + ".helper"}, unresolved: "1 Go"},
		"macro name with a middle dot":     {body: "#define CALL·GO CALL ·helper(SB)\n\tCALL·GO\n"},
		"macro name starting with a dot":   {body: "#define ·INVOKE CALL ·helper(SB)\n\t·INVOKE\n"},
		"macro name with a slash":          {body: "#define DO∕IT(x) CALL x\n\tDO∕IT(·helper(SB))\n"},
		"unused macro with a middle dot":   {body: "#define CALL·GO CALL ·helper(SB)\n\tNOP\n", dead: []string{fixMod + ".helper"}},
		"empty argument":                   {body: "#define RUN CALL ·helper(SB)\n#define INVOKE(RUN) RUN\n\tINVOKE()\n"},
		"one empty argument of two":        {body: "#define RUN CALL\n#define INVOKE(RUN,target) RUN target\n\tINVOKE( ,·helper(SB))\n"},
		"filled argument hides a macro":    {body: "#define RUN CALL ·helper(SB)\n#define INVOKE(RUN) RUN\n\tINVOKE(NOP)\n", dead: []string{fixMod + ".helper"}},
		"macro name in a string":           {body: "#define NEVER CALL FN(SB)\n#define FN ·helper\nDATA data<>+0(SB)/5, $\"NEVER\"\n", dead: []string{fixMod + ".helper"}},
		"symbol in a string":               {body: "DATA data<>+0(SB)/8, $\"·helper(SB)\"\n", dead: []string{fixMod + ".helper"}},
		"comment marks in a string":        {body: "DATA data<>+0(SB)/2, $\"//\"; CALL ·helper(SB)\nDATA data<>+2(SB)/4, $\"/*;\\\"\"\n"},
		"quotes in a comment":              {body: "\t// don't \"\n\tCALL ·helper(SB) /* ' \" */\n"},
		"string in a macro body":           {body: "#define LOG(x) MOVQ $\"x;(\", AX; CALL x\n\tLOG(·helper(SB))\n"},
		"raw string and character":         {body: "#define NEVER CALL ·helper(SB)\n\tMOVQ $`NEVER`, AX\n\tMOVB $'(', AX\n", dead: []string{fixMod + ".helper"}},
		"defined after the call":           {body: "\tCALL ·helper(SB)\n\tRET\n#define ·helper ·decoy\n"},
		"undefined before the call":        {body: "#define ·helper ·decoy\n#undef ·helper\n\tCALL ·helper(SB)\n"},
		"defined at the call":              {body: "#define ·helper ·decoy\n\tCALL ·helper(SB)\n#undef ·helper\n", dead: []string{fixMod + ".helper"}},
		"defined again":                    {body: "#define DO NOP\n\tDO\n#undef DO\n#define DO CALL ·helper(SB)\n\tDO\n"},
		"replaced before the call":         {body: "#define DO CALL ·helper(SB)\n#undef DO\n#define DO NOP\n\tDO\n", dead: []string{fixMod + ".helper"}},
		"body follows the call":            {body: "#define DO INNER\n#define INNER NOP\n\tDO\n#undef INNER\n#define INNER CALL ·helper(SB)\n", dead: []string{fixMod + ".helper"}},
		"defined in one branch":            {body: "#ifdef FLAG\n#define ·helper ·decoy\n#endif\n\tCALL ·helper(SB)\n"},
		"undefined in one branch":          {body: "#define ·helper ·decoy\n#ifndef FLAG\n#undef ·helper\n#endif\n\tCALL ·helper(SB)\n"},
		"defined in both branches":         {body: "#ifdef FLAG\n#define DO CALL ·helper(SB)\n#else\n#define DO NOP\n#endif\n\tDO\n"},
		"operand macro in one branch":      {body: "#ifdef FLAG\n#define FN ·helper\n#endif\n\tCALL FN(SB)\n"},
		"default definition":               {body: "#define DO CALL ·helper(SB)\n#ifndef DO\n#define DO NOP\n#endif\n\tDO\n"},
		"branch that cannot be taken":      {body: "#define FLAG\n#ifndef FLAG\n\tCALL ·helper(SB)\n#ifdef OTHER\n#endif\n#else\n\tNOP\n#endif\n", dead: []string{fixMod + ".helper"}},
		"undefined flag":                   {body: "#define FLAG\n#undef FLAG\n#ifdef FLAG\n\tCALL ·helper(SB)\n#endif\n", dead: []string{fixMod + ".helper"}},
		"comment in a directive":           {body: "#define /* note */ DO /* note */ CALL ·helper(SB)\n\tDO\n"},
		"comment across lines":             {body: "\tCALL /* a\n\tb */ ·helper(SB)\n"},
		"malformed include":                {body: "#include DEFS\n\tNOP\n", dead: []string{fixMod + ".helper"}, unresolved: "1 Go"},
		"assembly symbol":                  {body: "\tCALL libc_f(SB)\n\tJMP local<>(SB)\n", dead: []string{fixMod + ".helper"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := testutil.WriteModule(t, map[string]string{"main.go": head, "asm.s": "TEXT ·entry(SB), $0-0\n" + tc.body + "\tRET\n"})
			for _, algo := range []string{"cha", "rta"} {
				got, out := deadIDs(t, "--dir", dir, "--algo", algo)
				if !slices.Equal(got, tc.dead) {
					t.Errorf("%s: want %q, got %q", algo, tc.dead, got)
				}
				const text = " assembly calls or jumps have targets"
				if strings.Contains(out, text) != (tc.unresolved != "") || !strings.Contains(out, tc.unresolved) {
					t.Errorf("%s: unresolved %q:\n%s", algo, tc.unresolved, out)
				}
			}
		})
	}
}

// TestAssemblyHeaders는 패키지의 헤더에 정의한 매크로를 펴고, 정의만 하는 TEXT는 호출로 세지 않는지 본다.
func TestAssemblyHeaders(t *testing.T) {
	const head = "package main\n\nfunc entry()\nfunc unused()\n\nfunc helper() {}\n\nfunc main() { entry() }\n"
	const text = "TEXT ·entry(SB), $0-0\n\tINVOKE\n\tRET\n"
	const include = "#include \"textflag.h\"\n#include \"defs.h\"\n"
	helper, unused := fixMod+".helper", fixMod+".unused"
	for name, tc := range map[string]struct {
		files map[string]string
		dead  []string
		count string
	}{
		"header":            {files: map[string]string{"asm.s": include + text, "defs.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{unused}},
		"commented include": {files: map[string]string{"asm.s": "#include /* note */ \"defs.h\" // more\n" + text, "defs.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{unused}},
		"missing include":   {files: map[string]string{"asm.s": "#include /* note */ \"defs.h\"\n" + text}, dead: []string{helper, unused}, count: "1 Go assembly calls"},
		"escaped name":      {files: map[string]string{"asm.s": "#include \"def\\x73.h\"\n" + text, "defs.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{unused}},
		"after the call":    {files: map[string]string{"asm.s": text + "#include \"defs.h\"\n", "defs.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{helper, unused}},
		"read twice":        {files: map[string]string{"asm.s": "#define ITEM(f) NOP\n#include \"list.h\"\n#undef ITEM\n#define ITEM(f) CALL f(SB)\n#define INVOKE NOP\n" + text + "TEXT ·entry(SB), $0-0\n#include \"list.h\"\n\tRET\n", "list.h": "\tITEM(·helper)\n"}, dead: []string{unused}},
		"guarded header":    {files: map[string]string{"asm.s": "#include \"defs.h\"\n" + include + text, "defs.h": "#ifndef DEFS\n#define DEFS\n#include \"defs.h\"\n#define INVOKE CALL ·helper(SB)\n#endif\n"}, dead: []string{unused}},
		"undefined header":  {files: map[string]string{"asm.s": include + "#undef INVOKE\n#define INVOKE NOP\n" + text, "defs.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{helper, unused}},
		"nested headers":    {files: map[string]string{"asm.s": include + text, "defs.h": "#include \"inc/more.h\"\n", "inc/more.h": "#include \"last.h\"\n#include \"../defs.h\"\n", "inc/last.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{unused}, count: "1 Go assembly calls"},
		"reentered header":  {files: map[string]string{"asm.s": "#define FIRST 1\n" + include + text, "defs.h": "#ifdef FIRST\n#undef FIRST\n#include \"defs.h\"\n#else\n#define INVOKE CALL ·helper(SB)\n#endif\n"}, dead: []string{unused}},
		"reentered cycle":   {files: map[string]string{"asm.s": "#define FIRST 1\n" + include + text, "defs.h": "#ifdef FIRST\n#undef FIRST\n#include \"more.h\"\n#else\n#define INVOKE CALL ·helper(SB)\n#endif\n", "more.h": "#include \"defs.h\"\n"}, dead: []string{unused}},
		"reentered by body": {files: map[string]string{"asm.s": include + text, "defs.h": "#ifdef TWICE\n#define INVOKE CALL ·helper(SB)\n#else\n#ifdef ONCE\n#define TWICE\n#endif\n#define ONCE\n#include \"defs.h\"\n#endif\n"}, dead: []string{unused}},
		"endless header":    {files: map[string]string{"asm.s": include + text, "defs.h": "#define INVOKE CALL ·helper(SB)\n#include \"defs.h\"\n"}, dead: []string{unused}, count: "1 Go assembly calls"},
		"endless source":    {files: map[string]string{"asm.s": "#define INVOKE CALL ·helper(SB)\n" + text + "#include \"asm.s\"\n"}, dead: []string{unused}, count: "1 Go assembly calls"},
		"toolchain name":    {files: map[string]string{"asm.s": "#include \"asm_amd64.h\"\n" + text, "asm_amd64.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{unused}},
		"local textflag":    {files: map[string]string{"asm.s": "#include \"textflag.h\"\n" + text, "textflag.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{unused}},
		"unused in header":  {files: map[string]string{"asm.s": include + text, "defs.h": "#define INVOKE CALL ·helper(SB)\n#define NEVER CALL ·unused(SB)\n"}, dead: []string{unused}},
		"package dir first": {files: map[string]string{"asm.s": "#include \"inc/wrapper.h\"\n" + text, "inc/wrapper.h": "#include \"defs.h\"\n", "inc/defs.h": "#define INVOKE NOP\n", "defs.h": "#define INVOKE CALL ·helper(SB)\n"}, dead: []string{unused}},
		"package dir only":  {files: map[string]string{"asm.s": "#include \"inc/wrapper.h\"\n" + text, "inc/wrapper.h": "#include \"defs.h\"\n", "inc/defs.h": "#define INVOKE CALL ·helper(SB)\n", "defs.h": "#define INVOKE NOP\n"}, dead: []string{helper, unused}},
		"register macro":    {files: map[string]string{"asm.s": include + text, "defs.h": "#define INVOKE CALL AX\n"}, dead: []string{helper, unused}, count: "1 Go assembly calls"},
		"definition macro":  {files: map[string]string{"asm.s": "#define INVOKE CALL ·helper(SB)\n#define HEAD TEXT ·unused(SB), $0-0\n" + text + "HEAD\n\tRET\n"}, dead: []string{unused}},
		"definition by arg": {files: map[string]string{"asm.s": "#define INVOKE CALL ·helper(SB)\n#define HEAD(f) TEXT f, $0-0\n" + text + "HEAD(·unused(SB))\n\tRET\n"}, dead: []string{unused}},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"main.go": head}
			maps.Copy(files, tc.files)
			dir := testutil.WriteModule(t, files)
			for _, algo := range []string{"cha", "rta"} {
				got, out := deadIDs(t, "--dir", dir, "--algo", algo)
				if !slices.Equal(got, tc.dead) || strings.Contains(out, "Go assembly") != (tc.count != "") || !strings.Contains(out, tc.count) {
					t.Errorf("%s: want %q and %q, got %q\n%s", algo, tc.dead, tc.count, got, out)
				}
			}
		})
	}
}

// TestDiffStrictSeparatesPackageFields는 이름 없는 struct의 비공개 필드를 패키지마다 다른 이름으로 견주고, 포인터 별칭의
// 메서드 집합을 놓치지 않는지 두 레벨에서 본다.
func TestDiffStrictSeparatesPackageFields(t *testing.T) {
	const dep = "package dep\n\ntype Base struct{}\n\nfunc (Base) M(struct{ x int }) {}\n\nfunc (Base) N(struct{ X int }) {}\n"
	const app = "package app\n\nimport \"example.com/fixture/dep\"\n\ntype T struct{ dep.Base }\n"
	const pointer = "package app\n\ntype T = *inner\n\n"
	const alias = "package app\n\ntype T = inner\n\n"
	for name, tc := range map[string]struct {
		old, new string
		breaking bool
	}{
		"unexported field of another package": {app + "\nfunc (T) M(struct{ x int }) {}\n", app, true},
		"exported field":                      {app + "\nfunc (T) N(struct{ X int }) {}\n", app, false},
		"pointer alias loses a method":        {pointer + "type inner struct{ error }\n", pointer + "type inner struct{}\n", true},
		"interface alias loses a method":      {alias + "type inner interface{ error }\n", alias + "type inner interface{}\n", true},
		"interface alias gains a method":      {alias + "type inner interface{ M() }\n", alias + "type inner interface{ M(); N() }\n", true},
		"interface alias keeps its methods":   {alias + "type inner interface{ error }\n", alias + "type inner interface{ Error() string }\n", false},
		"interface alias narrows its types":   {alias + "type inner interface{ ~int | ~string }\n", alias + "type inner interface{ ~int }\n", true},
		"unexported interface alias":          {"package app\n\ntype t = inner\n\ntype inner interface{ error }\n", "package app\n\ntype t = inner\n\ntype inner interface{}\n", false},
		"alias becomes a defined type":        {alias + "type inner interface{ error }\n", "package app\n\ntype T interface{ error }\n\ntype inner interface{ error }\n", true},
		"alias turns into an interface":       {alias + "type inner struct{ error }\n", alias + "type inner interface{}\n", true},
		"alias of an empty struct changes":    {alias + "type inner struct{}\n", alias + "type inner interface{}\n", true},
		"alias of an interface turns struct":  {alias + "type inner interface{}\n", alias + "type inner struct{}\n", true},
		"alias changes its underlying type":   {alias + "type inner []int\n", alias + "type inner map[int]int\n", true},
		"alias of a slice turns struct":       {alias + "type inner []int\n", alias + "type inner struct{}\n", true},
		"alias of a slice turns interface":    {alias + "type inner []int\n", alias + "type inner interface{}\n", true},
		"alias keeps its underlying type":     {alias + "type inner []octet\n\ntype octet = byte\n", alias + "type inner []uint8\n", false},
		"alias loses a field":                 {alias + "type inner struct{ X, y int }\n", alias + "type inner struct{ y int }\n", true},
		"alias field changes type":            {alias + "type inner struct{ X, y int }\n", alias + "type inner struct{ X string; y int }\n", true},
		"alias loses a promoted field":        {alias + "type inner struct{ base }\n\ntype base struct{ X int }\n", alias + "type inner struct{ base }\n\ntype base struct{}\n", true},
		"alias loses an unexported field":     {alias + "type inner struct{ X, y int }\n", alias + "type inner struct{ X int; z string }\n", false},
		"alias keeps its fields":              {alias + "type inner struct{ X, y int }\n", alias + "type inner struct{ X, y, z int }\n", false},
		"generic alias loses a field":         {"package app\n\ntype T[P any] = inner[P]\n\ntype inner[P any] struct{ X P; y int }\n", "package app\n\ntype T[P any] = inner[P]\n\ntype inner[P any] struct{ y int }\n", true},
		"generic alias renames its parameter": {"package app\n\ntype T[P any] = inner[P]\n\ntype inner[P any] struct{ X P; y int }\n", "package app\n\ntype T[Q any] = inner[Q]\n\ntype inner[R any] struct{ X R; y int }\n", false},
		"pointer alias loses a field":         {pointer + "type inner struct{ X, y int }\n", pointer + "type inner struct{ y int }\n", true},
		"pointer alias loses an embed field":  {pointer + "type inner struct{ base }\n\ntype base struct{ X int }\n", pointer + "type inner struct{ base }\n\ntype base struct{}\n", true},
		"pointer alias declares its field":    {pointer + "type inner struct{ base }\n\ntype base struct{ X int }\n", pointer + "type inner struct{ base; X int }\n\ntype base struct{ X int }\n", false},
		"pointer alias changes its target":    {pointer + "type inner struct{}\n", pointer + "type inner int\n", true},
		"alias of a pointer loses a field":    {alias + "type inner *struct{ X int }\n", alias + "type inner *struct{}\n", true},
		"alias of a pointer changes it":       {alias + "type inner *int\n", alias + "type inner *string\n", true},
		"alias of a pointer turns slice":      {alias + "type inner *int\n", alias + "type inner []int\n", true},
		"alias of a pointer changes its name": {alias + "type inner *A\n\ntype A struct{}\n\ntype B struct{}\n", alias + "type inner *B\n\ntype A struct{}\n\ntype B struct{}\n", true},
		"alias of a pointer keeps its target": {alias + "type inner *[]octet\n\ntype octet = byte\n", alias + "type inner *[]uint8\n", false},
		"pointed interface loses a method":    {pointer + "type inner interface{ error }\n", pointer + "type inner interface{}\n", true},
		"pointed interface gains a method":    {pointer + "type inner interface{ M() }\n", pointer + "type inner interface{ M(); N() }\n", true},
		"pointed interface keeps its methods": {pointer + "type inner interface{ error }\n", pointer + "type inner interface{ Error() string }\n", false},
		"defined pointer to an interface":     {"package app\n\ntype T *inner\n\ntype inner interface{ error }\n", "package app\n\ntype T *inner\n\ntype inner interface{}\n", true},
		"alias of a pointer to an interface":  {alias + "type inner *base\n\ntype base interface{ error }\n", alias + "type inner *base\n\ntype base interface{}\n", true},
		"defined pointer loses a field":       {"package app\n\ntype T *inner\n\ntype inner struct{ X, y int }\n", "package app\n\ntype T *inner\n\ntype inner struct{ y int }\n", true},
		"alias of a pointer loses a method":   {alias + "type inner *elem\n\ntype elem struct{ error }\n", alias + "type inner *elem\n\ntype elem struct{}\n", true},
		"defined pointer loses a method":      {"package app\n\ntype T *elem\n\ntype elem struct{ error }\n", "package app\n\ntype T *elem\n\ntype elem struct{}\n", true},
		"defined pointer gains a method":      {"package app\n\ntype T *elem\n\ntype elem struct{}\n", "package app\n\ntype T *elem\n\ntype elem struct{ error }\n", false},
		"defined pointer declares its method": {"package app\n\ntype T *elem\n\ntype elem struct{ error }\n", "package app\n\ntype T *elem\n\ntype elem struct{}\n\nfunc (elem) Error() string { return \"\" }\n", false},
		"defined pointer narrows its value":   {"package app\n\ntype T *elem\n\ntype elem struct{ error }\n", "package app\n\ntype T *elem\n\ntype elem struct{}\n\nfunc (*elem) Error() string { return \"\" }\n", true},
		"defined pointer to a slice":          {"package app\n\ntype T *elem\n\ntype elem []base\n\ntype base struct{}\n\nfunc (elem) M(int) {}\n", "package app\n\ntype T *elem\n\ntype elem []base\n\ntype base struct{}\n\nfunc (elem) M(string) {}\n", true},
		"unexported alias changes its type":   {"package app\n\ntype t = inner\n\ntype inner []int\n", "package app\n\ntype t = inner\n\ntype inner struct{}\n", false},
		"pointer alias keeps a method":        {pointer + "type inner struct{ error }\n", pointer + "type inner struct{}\n\nfunc (*inner) Error() string { return \"\" }\n", false},
	} {
		for _, level := range []string{"type", "symbol"} {
			t.Run(name+"/"+level, func(t *testing.T) {
				code, d := diffModules(t, level, map[string]string{"dep/a.go": dep, "app/a.go": tc.old}, map[string]string{"dep/a.go": dep, "app/a.go": tc.new})
				if want := map[bool]int{false: 0, true: 1}[tc.breaking]; code != want || (len(d.Breaking) > 0) != tc.breaking {
					t.Fatalf("exit code = %d, want breaking %v: %q", code, tc.breaking, d.Breaking)
				}
			})
		}
	}
}

// TestDiffAliasesAgainstLegacyDocuments는 별칭이 가리키는 타입의 형태(aliasShapes)가 없던 문서와 견줄 때 같은 코드를 어느
// 순서로도 깨진 변경으로 적지 않고, 비교하지 못했다고 알리는지 본다.
func TestDiffAliasesAgainstLegacyDocuments(t *testing.T) {
	const notice = "lacks the shapes behind type aliases (aliasShapes)"
	const inner = "\n\ntype inner "
	for name, tc := range map[string]struct {
		source string
		notice bool
	}{
		"interface":       {"type T = inner" + inner + "interface{ error }", true},
		"empty interface": {"type T = inner" + inner + "interface{}", true},
		"generic":         {"type T[P any] = inner[P]" + inner + "[P any] interface{ M(P) }", true},
		"struct":          {"type T = inner" + inner + "struct{ X int; error }", true},
		"slice":           {"type T = inner" + inner + "[]int", true},
		"pointer":         {"type T = *inner" + inner + "struct{ X int }", true},
		"defined pointer": {"type T *inner" + inner + "struct{ X int }", true},
		"no alias":        {"type T struct{ X int; inner }" + inner + "interface{ M() }", false},
	} {
		for _, level := range []string{"type", "symbol"} {
			for _, shapes := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/shapes=%v", name, level, shapes), func(t *testing.T) {
					now := filepath.Join(t.TempDir(), "now.json")
					dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n\n" + tc.source + "\n"})
					if code, _, errb := run(t, "graph", "--dir", dir, "--level", level, "--out", now); code != 0 {
						t.Fatalf("graph: %s", errb)
					}
					legacy := legacyAliases(t, now, shapes)
					for _, order := range [][]string{{legacy, now}, {now, legacy}} {
						code, out, errb := run(t, "diff", order[0], order[1], "--strict")
						if code != 0 || strings.Contains(out, notice) != tc.notice {
							t.Errorf("want notice %v and no breaking change: %d %s%s", tc.notice, code, out, errb)
						}
					}
					if code, out, _ := run(t, "diff", now, now, "--strict"); code != 0 || strings.Contains(out, notice) {
						t.Errorf("the same document must not differ: %d %s", code, out)
					}
				})
			}
		}
	}
}

// TestDiffAcrossRecordedVersions는 별칭의 형태를 적은 정도가 다른 실제 문서들(testdata/legacy_aliases.json — 0.11 뒤의 main과
// 재검토 5·6·7차 커밋이 만든 것에서 위치만 뺐다)과 지금 문서를 짝마다 견준다. 바뀌지 않은 코드는 어느 순서로도 깨진 변경이
// 아니고, 두 문서가 다 적은 변경은 놓치지 않으며, 한쪽만 적은 것은 견주지 못했다고 알린다.
func TestDiffAcrossRecordedVersions(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "legacy_aliases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[string]json.RawMessage
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	const notice = "lacks the shapes behind type aliases (aliasShapes)"
	const tag = "type T[P ~struct{ A int `doc:\"a[i]= x\"` }] struct{ X "
	sources := map[string]string{
		"alias": "type T = inner\n\ntype inner interface{ error }\n", "alias without Error": "type T = inner\n\ntype inner interface{}\n",
		"alias of a struct with M": "type T = inner\n\ntype inner struct{}\n\nfunc (inner) M() {}\n",
		"tag":                      tag + "int }\n", "tag with a string field": tag + "string }\n",
	}
	versions := []string{"main", "round 5", "round 6", "round 7", "now"}
	knows := map[string]bool{"round 6": true, "round 7": true, "now": true} // 별칭이 인터페이스임을 적은 문서
	shaped := map[string]bool{"round 7": true, "now": true}                 // 별칭이 struct임도 적은 문서
	for _, level := range []string{"type", "symbol"} {
		paths := map[string]string{}
		for state, source := range sources {
			for _, version := range versions {
				path := filepath.Join(t.TempDir(), "doc.json")
				paths[version+"/"+state] = path
				if version == "now" {
					dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n\n" + source})
					if code, _, errb := run(t, "graph", "--dir", dir, "--level", level, "--out", path); code != 0 {
						t.Fatalf("graph: %s", errb)
					}
				} else if doc := recorded[version+"/"+level+"/"+state]; doc == nil {
					t.Fatalf("no recorded document for %s/%s/%s", version, level, state)
				} else if err := os.WriteFile(path, doc, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, old := range versions {
			for _, now := range versions {
				check := func(from, to string, breaking, noted bool) {
					t.Helper()
					want := 0
					if breaking {
						want = 1
					}
					code, out, errb := run(t, "diff", paths[old+"/"+from], paths[now+"/"+to], "--strict")
					if code != want || strings.Contains(out, notice) != noted || strings.Contains(out, "innerinterface") {
						t.Errorf("%s: %s %q -> %s %q: want breaking %v and notice %v: %d %s%s", level, old, from, now, to, breaking, noted, code, out, errb)
					}
				}
				both, one := knows[old] && knows[now], knows[old] != knows[now]
				check("alias", "alias", false, one)
				check("alias", "alias without Error", both, one)
				check("alias without Error", "alias", both, one)
				// 메서드 집합은 구체 타입에만 적으므로(apiShapes) 종류를 적지 않던 문서에서도 인터페이스가 아님을 안다.
				concrete := knows[old] && now != "main"
				check("alias", "alias of a struct with M", concrete, !concrete && (knows[old] || shaped[now]))
				check("alias of a struct with M", "alias of a struct with M", false, shaped[old] != shaped[now])
				check("tag", "tag", false, false)
				check("tag", "tag with a string field", true, false)
				check("tag with a string field", "tag", true, false)
			}
		}
	}
}

// TestDiffComparesShapesSeparately는 모듈 경로가 타입 이름으로 시작해도 가리키는 타입의 변경을 놓치지 않는지 본다.
func TestDiffComparesShapesSeparately(t *testing.T) {
	source := func(hidden string) map[string]string {
		return map[string]string{"go.mod": "module int32.example/app\n\ngo 1.27\n", "a.go": "package app\n\ntype T = inner\n\ntype inner *hidden\n\ntype hidden " + hidden + "\n"}
	}
	for _, level := range []string{"type", "symbol"} {
		for _, tc := range []struct {
			old, new string
			want     int
		}{{"int", "int32", 1}, {"int32", "int", 1}, {"int", "int", 0}} {
			if code, d := diffModules(t, level, source(tc.old), source(tc.new)); code != tc.want {
				t.Errorf("%s: %s -> %s: want exit code %d, got %d: %q", level, tc.old, tc.new, tc.want, code, d.Breaking)
			}
		}
	}
}

// TestDiffPointeeMethodsAgainstOlderDocuments는 포인터 너머의 메서드를 적지 않은 문서(pointeeShapes는 있다)와 견줄 때 메서드를
// 잃었다고 하지 않고 견주지 못했다고 알리는지 본다.
func TestDiffPointeeMethodsAgainstOlderDocuments(t *testing.T) {
	now := filepath.Join(t.TempDir(), "now.json")
	dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n\ntype T *elem\n\ntype elem struct{ error }\n"})
	if code, _, errb := run(t, "graph", "--dir", dir, "--level", "type", "--out", now); code != 0 {
		t.Fatalf("graph: %s", errb)
	}
	older := rewriteDocument(t, now, func(doc map[string]any) {
		for _, item := range doc["vertices"].([]any) {
			delete(item.(map[string]any), "pointeeMethods")
		}
	})
	for _, tc := range []struct {
		old, new string
		noted    bool
	}{{older, now, true}, {now, older, true}, {now, now, false}, {older, older, false}} {
		code, out, errb := run(t, "diff", tc.old, tc.new, "--strict")
		if code != 0 || strings.Contains(out, "lacks the types behind pointers") != tc.noted {
			t.Errorf("want no breaking change and notice %v: %d %s%s", tc.noted, code, out, errb)
		}
	}
}

// TestDiffPointeesAgainstOlderDocuments는 포인터가 가리키는 타입(pointee)을 적지 않던 문서와 견줄 때 같은 코드를 바뀐 것으로
// 적지 않고, 견주지 못했다고 알리는지 본다.
func TestDiffPointeesAgainstOlderDocuments(t *testing.T) {
	const notice = "lacks the types behind pointers (pointeeShapes)"
	for name, tc := range map[string]struct {
		source string
		notice bool
	}{
		"alias of a pointer":  {"type T = inner\n\ntype inner *struct{ X int }\n", true},
		"pointed interface":   {"type T = *inner\n\ntype inner interface{ error }\n", true},
		"alias of a struct":   {"type T = inner\n\ntype inner struct{ X int }\n", false},
		"defined pointer":     {"type T *inner\n\ntype inner struct{ X int }\n", true},
		"alias of an address": {"type T = *struct{ X int }\n", false},
	} {
		for _, level := range []string{"type", "symbol"} {
			now := filepath.Join(t.TempDir(), "now.json")
			dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n\n" + tc.source})
			if code, _, errb := run(t, "graph", "--dir", dir, "--level", level, "--out", now); code != 0 {
				t.Fatalf("graph: %s", errb)
			}
			older := rewriteDocument(t, now, func(doc map[string]any) {
				if doc["pointeeShapes"] != true {
					t.Fatal("the document must carry pointeeShapes")
				}
				delete(doc, "pointeeShapes")
				for _, item := range doc["vertices"].([]any) {
					delete(item.(map[string]any), "pointee")
					delete(item.(map[string]any), "pointeeMethods")
				}
			})
			for _, order := range [][]string{{older, now}, {now, older}} {
				if code, out, errb := run(t, "diff", order[0], order[1], "--strict"); code != 0 || strings.Contains(out, notice) != tc.notice {
					t.Errorf("%s/%s: want notice %v and no breaking change: %d %s%s", name, level, tc.notice, code, out, errb)
				}
			}
		}
	}
}

// legacyAliases는 별칭·포인터 정점의 형태가 없는 문서 사본의 경로다. shapes가 거짓이면 그보다 옛 문서처럼 선언의 형태도 뺀다.
func legacyAliases(t *testing.T, path string, shapes bool) string {
	t.Helper()
	return rewriteDocument(t, path, func(doc map[string]any) { dropAliasShapes(t, doc, shapes) })
}

// dropAliasShapes는 문서에서 별칭·포인터 정점의 형태를 뺀다.
func dropAliasShapes(t *testing.T, doc map[string]any, shapes bool) {
	t.Helper()
	if doc["aliasShapes"] != true || doc["apiShapes"] != true {
		t.Fatal("the document must carry aliasShapes and apiShapes")
	}
	delete(doc, "aliasShapes")
	delete(doc, "pointeeShapes")
	for _, item := range doc["vertices"].([]any) {
		v := item.(map[string]any)
		if v["alias"] == true {
			for _, key := range []string{"struct", "interface", "fields", "embedded", "methods", "typeSet"} {
				delete(v, key)
			}
		}
		if v["alias"] == true || v["underlying"] != nil {
			delete(v, "promoted")
		}
		delete(v, "alias")
		delete(v, "underlying")
		delete(v, "pointee")
		delete(v, "pointeeMethods")
		if !shapes {
			for _, key := range []string{"struct", "embedded", "promoted", "methodSet", "pointerReceiver", "signature"} {
				delete(v, key)
			}
		}
	}
	if !shapes {
		delete(doc, "apiShapes")
	}
}

// rewriteDocument는 저장한 문서를 고쳐 쓴 사본의 경로다.
func rewriteDocument(t *testing.T, path string, edit func(map[string]any)) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	edit(doc)
	if data, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(legacy, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return legacy
}

// TestDiffStrictKeepsTagsAgainstLegacyDocuments는 형태 사실(apiShapes)이 없는 옛 문서와 견줄 때 임베드·패키지 표지만 떼고
// 태그의 글자는 남기는지 본다.
func TestDiffStrictKeepsTagsAgainstLegacyDocuments(t *testing.T) {
	source := func(tag string) map[string]string {
		return map[string]string{"a.go": "package fixture\n\ntype I interface{ M(struct{ A int `doc:\"" + tag + "\"` }) }\n"}
	}
	for _, level := range []string{"type", "symbol"} {
		saved := make([]string, 2)
		for i, tag := range []string{"(package p) title", "title"} {
			saved[i] = filepath.Join(t.TempDir(), "g.json")
			if code, _, errb := run(t, "graph", "--dir", testutil.WriteModule(t, source(tag)), "--level", level, "--out", saved[i]); code != 0 {
				t.Fatalf("graph: %s", errb)
			}
		}
		data, err := os.ReadFile(saved[0])
		if err != nil {
			t.Fatal(err)
		}
		legacy := strings.Replace(string(data), "\"apiShapes\": true", "\"apiShapes\": false", 1)
		if legacy == string(data) {
			t.Fatal("the document must carry apiShapes")
		}
		if err := os.WriteFile(saved[0], []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out, errb := run(t, "diff", saved[0], saved[1], "--strict"); code != 1 || !strings.Contains(out, "changed method M signature") {
			t.Errorf("%s: a tag change must break implementers: %d %s%s", level, code, out, errb)
		}
		if code, out, errb := run(t, "diff", saved[0], saved[0], "--strict"); code != 0 {
			t.Errorf("%s: the same document must not differ: %d %s%s", level, code, out, errb)
		}
	}
}

// TestSignatureRuleSeesTypeParameterConstraints는 공개 제네릭 타입의 제약이 드러낸 의존을 signature 규칙이 잡는지 본다.
func TestSignatureRuleSeesTypeParameterConstraints(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"api/api.go":      "package api\n\nimport \"example.com/fixture/db\"\n\ntype Box[T db.C] struct{}\n",
		"db/db.go":        "package db\n\ntype C interface{ ~int }\n",
		".gartograph.yml": "components:\n  api: [api]\n  db: [db]\nsignature:\n  api: []\n",
	})
	if code, out, errb := run(t, "rules", "--dir", dir, "--strict"); code != 1 || !strings.Contains(out, "Box") {
		t.Fatalf("a constraint leak must violate the signature rule: %d %s%s", code, out, errb)
	}
}

// TestImpossibleGenericImplementationIsNoCycle은 어떤 타입 인자로도 만족할 수 없는 구현을 확정 순환으로 세지 않는지 본다.
func TestImpossibleGenericImplementationIsNoCycle(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"a.go": `package fixture

type A[T any] struct{}

func (A[T]) M(string) {}

type I interface{ M(A[int]) }
`})
	if code, out, errb := run(t, "cycles", "--level", "type", "--strict", "--dir", dir); code != 0 {
		t.Fatalf("no instance of A implements I: %d %s%s", code, out, errb)
	}
}

// TestGenericConstraintDecidesImplementation은 타입 인자가 제약을 어기면 구현으로 세지 않고, 지키면 세는지 본다.
func TestGenericConstraintDecidesImplementation(t *testing.T) {
	for name, tc := range map[string]struct {
		constraint string
		code       int
	}{"violated": {"~int", 0}, "satisfied": {"any", 1}} {
		t.Run(name, func(t *testing.T) {
			dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n\ntype A[T " + tc.constraint +
				"] struct{}\n\nfunc (A[T]) M(T) {}\n\ntype I interface{ M(A[int]) }\n\ntype J interface{ M(int); N(A[int]) }\n\nvar _ I\n"})
			// A[A[int]]만 I를 구현할 수 있다. A[int]의 밑 타입은 struct라 ~int를 만족하지 않는다.
			if code, out, errb := run(t, "cycles", "--level", "type", "--strict", "--dir", dir); code != tc.code {
				t.Fatalf("code = %d, want %d: %s%s", code, tc.code, out, errb)
			}
		})
	}
}

// reached는 순회 문서의 도달 ID → 근거 등급이다.
func reached(t *testing.T, args ...string) map[string]string {
	t.Helper()
	code, out, errb := run(t, append(args, "--revision", "fixture")...)
	if code != 0 {
		t.Fatalf("%q: %d %s", args, code, errb)
	}
	var doc struct {
		Reached []struct {
			Symbol struct {
				USR string `json:"usr"`
			} `json:"symbol"`
			Evidence string `json:"evidence"`
		} `json:"reached"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := map[string]string{}
	for _, r := range doc.Reached {
		got[r.Symbol.USR] = r.Evidence
	}
	return got
}

// TestReachFollowsDeclaredFieldTypes는 members 순회가 표기 문자열이 아니라 필드 선언의 타입 참조를 따르는지 본다:
// 별칭 필드는 별칭으로 이어지고 필드를 쓰지 않는 메서드로는 번지지 않으며, 태그 안의 이름은 타입이 아니다. 선언을
// 공유하는 다른 타입의 필드는 후보로만 닿고, 실제로 읽으면 확정이다.
func TestReachFollowsDeclaredFieldTypes(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"a.go": `package fixture

type Row struct{ ID int }
type Alias = Row
type H struct{ User Alias }

func (H) Health() {}

type Order struct{}
type Store struct {
	Meta struct {
		X int ` + "`note:\"example.com/fixture.Order\"`" + `
	}
	Last Order
}

func Get(s Store) { _ = s.Meta }

type A struct{ X Order }
type B A

func Read(a A) { _ = a.X }
func Both(a A, b B) { _, _ = a.X, b.X }
`})
	if got := reached(t, "reach", fixMod+".(H).Health", "--dir", dir); got[fixMod+".Alias"] != "" || got[fixMod+".Row"] != "" {
		t.Errorf("Health does not use the User field: %v", got)
	}
	if got := reached(t, "reach", fixMod+".(H).User", "--dir", dir); got[fixMod+".Alias"] != "direct" || got[fixMod+".Row"] != "direct" {
		t.Errorf("the User field names Alias, which is Row: %v", got)
	}
	if got := reached(t, "reach", fixMod+".Get", "--dir", dir); got[fixMod+".(Store).Meta"] != "direct" || got[fixMod+".Order"] != "" {
		t.Errorf("a name inside a struct tag is not a type reference: %v", got)
	}
	if got := reached(t, "reach", fixMod+".Read", "--dir", dir); got[fixMod+".(A).X"] != "direct" || got[fixMod+".(B).X"] != "candidate" {
		t.Errorf("only A's field is read: %v", got)
	}
	if got := reached(t, "reach", fixMod+".Both", "--dir", dir); got[fixMod+".(B).X"] != "direct" {
		t.Errorf("a real read of B's field must restore direct evidence: %v", got)
	}
	if got := reached(t, "reach", fixMod+".(B).X", "--dir", dir); got[fixMod+".Order"] != "direct" {
		t.Errorf("a field that shares a declaration still has its declared type: %v", got)
	}
}

// TestReachFollowsArrayLengthTypes는 배열 길이 상수식에 적힌 타입이 그 필드의 참조이고, 같은 타입의 메서드로는 번지지
// 않는지 본다. 타입 정보에는 계산한 길이만 남는다.
func TestReachFollowsArrayLengthTypes(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"a.go": `package fixture

type Row [4]byte
type H struct{ Data [len(Row{})]byte }

func (H) Health() {}
`})
	if got := reached(t, "reach", fixMod+".(H).Data", "--dir", dir, "--type-edges", "members"); got[fixMod+".Row"] != "direct" {
		t.Errorf("the length of Data names Row: %v", got)
	}
	if got := reached(t, "reach", fixMod+".(H).Health", "--dir", dir, "--type-edges", "members"); got[fixMod+".Row"] != "" {
		t.Errorf("Health does not use Data: %v", got)
	}
}

// TestExplainRTAThroughClosures는 클로저 안에서만 불리는 함수의 RTA 설명이 판정과 같은지 본다.
func TestExplainRTAThroughClosures(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"main.go": `package main

func live() {}
func dead() {}

func main() { func() { func() { live() }() }() }
`})
	args := []string{"dead", "--dir", dir, "--algo", "rta", "--explain"}
	if code, out, errb := run(t, append(args, fixMod+".live")...); code != 0 || !strings.Contains(out, "root: "+fixMod+".main") ||
		!strings.Contains(out, "-> "+fixMod+".live") {
		t.Errorf("live is called through closures: %d %s%s", code, out, errb)
	}
	if code, out, errb := run(t, append(args, fixMod+".dead")...); code != 0 || !strings.Contains(out, "no path from") {
		t.Errorf("dead has no path: %d %s%s", code, out, errb)
	}
}

// TestRulesMatchNestedExternalModuleByFullPath는 단일 모듈에서도 외부 중첩 모듈이 전체 경로 패턴에 맞는지 본다.
func TestRulesMatchNestedExternalModuleByFullPath(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"go.mod":          "module example.com/m\n\ngo 1.27\n\nrequire example.com/m/lib v0.0.0\n\nreplace example.com/m/lib => ./lib\n",
		"app/app.go":      "package app\n\nimport _ \"example.com/m/lib\"\n",
		"lib/go.mod":      "module example.com/m/lib\n\ngo 1.27\n",
		"lib/lib.go":      "package lib\n",
		".gartograph.yml": "components:\n  app: [app]\n  lib: [example.com/m/lib]\ndeny:\n  app: [lib]\n",
	})
	if code, out, errb := run(t, "rules", "--dir", dir, "--deps", "--strict"); code != 1 || !strings.Contains(out, "example.com/m/lib") {
		t.Fatalf("the deny rule must match the external module: %d %s%s", code, out, errb)
	}
}

// TestImpactFilesResolveRealPaths는 심볼릭 링크로 적은 --dir과 실제 경로가 같은 파일로 풀리는지, 경로로 만든 패키지 ID가
// 같은 이름의 함수로 새지 않는지 본다.
func TestImpactFilesResolveRealPaths(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"pkg/pkg.go":     "package pkg\n\nfunc F() {}\n\nfunc G() { F() }\n",
		"pkg.F/other.go": "package other\n",
	})
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	type affected struct {
		Roots         []string `json:"roots"`
		UnmappedFiles []string `json:"unmappedFiles"`
	}
	impact := func(from, file string) affected {
		t.Helper()
		code, out, errb := run(t, "impact", "--dir", from, "--pattern", "./pkg", "--files", file, "--format", "json")
		var got affected
		if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil {
			t.Fatalf("impact --files %s: %d %v %s%s", file, code, err, out, errb)
		}
		return got
	}
	for _, from := range []string{link, real} {
		for _, base := range []string{link, real} {
			got := impact(from, filepath.Join(base, "pkg/pkg.go"))
			if !slices.Contains(got.Roots, fixMod+"/pkg.F") || !slices.Contains(got.Roots, fixMod+"/pkg") || len(got.UnmappedFiles) != 0 {
				t.Errorf("--dir %s, file under %s: %+v", from, base, got)
			}
		}
	}
	if got := impact(real, "pkg.F/other.go"); len(got.Roots) != 0 || len(got.UnmappedFiles) != 1 {
		t.Errorf("a directory named like a function must stay unmapped: %+v", got)
	}
}

// diffSources는 두 원문을 level로 수확해 `diff --strict`로 견준 종료 코드와 결과다.
func diffSources(t *testing.T, level, old, new string) (int, analysis.Diff) {
	t.Helper()
	return diffModules(t, level, map[string]string{"a.go": "package fixture\n\n" + old + "\n"}, map[string]string{"a.go": "package fixture\n\n" + new + "\n"})
}

// diffModules는 두 모듈을 level로 수확해 `diff --strict`로 견준 종료 코드와 결과다.
func diffModules(t *testing.T, level string, old, new map[string]string) (int, analysis.Diff) {
	t.Helper()
	saved := make([]string, 2)
	for i, files := range []map[string]string{old, new} {
		dir := testutil.WriteModule(t, files)
		saved[i] = filepath.Join(t.TempDir(), "g.json")
		if code, _, errb := run(t, "graph", "--dir", dir, "--level", level, "--out", saved[i]); code != 0 {
			t.Fatalf("graph: %s", errb)
		}
	}
	code, out, errb := run(t, "diff", saved[0], saved[1], "--strict", "--format", "json")
	var d analysis.Diff
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("%v: %s%s", err, out, errb)
	}
	return code, d
}

// TestDiffStrictComparesMethodSetsAtTypeLevel은 메서드 정점이 없는 타입 레벨 문서에서도 메서드 집합의 변화를 같은 결론으로
// 판정하는지 본다.
func TestDiffStrictComparesMethodSetsAtTypeLevel(t *testing.T) {
	const declared = "\n\nfunc (T) Error() string { return \"\" }"
	const pointer = "\n\nfunc (*T) Error() string { return \"\" }"
	for name, tc := range map[string]struct{ old, new, want string }{
		"embed replaced by a declaration": {"type T struct{ error }", "type T struct{}" + declared, ""},
		"declaration replaced by embed":   {"type T struct{ x int }" + declared, "type T struct{ error }", ""},
		"embed shadowed by a pointer":     {"type T struct{ error }", "type T struct{ error }" + pointer, "Error() string (now only on the pointer type)"},
		"embed removed":                   {"type T struct{ error }", "type T struct{}", "Error() string"},
		"method removed":                  {"type T int" + declared, "type T int", "Error() string"},
		"value to pointer receiver":       {"type T int" + declared, "type T int" + pointer, "now only on the pointer type"},
		"pointer to value receiver":       {"type T int" + pointer, "type T int" + declared, ""},
		"method type":                     {"type T int\n\nfunc (T) M(int) {}", "type T int\n\nfunc (T) M(int64) {}", "M(int)"},
		"alias of a type losing a method": {"type T = u\n\ntype u int\n\nfunc (u) Error() string { return \"\" }", "type T = u\n\ntype u int", "Error() string"},
		"promoted field removed":          {"type in struct{ A, B int }\n\ntype T struct{ in }", "type in struct{ A int }\n\ntype T struct{ in }", "B:int"},
		"unexported method":               {"type T int\n\nfunc (T) m() {}", "type T int", ""},
		"unexported type":                 {"type t struct{ error }", "type t struct{}", ""},
	} {
		t.Run(name, func(t *testing.T) {
			code, d := diffSources(t, "type", tc.old, tc.new)
			if tc.want == "" && (code != 0 || len(d.Breaking) != 0) {
				t.Fatalf("compatible change reported: %d %q", code, d.Breaking)
			}
			if tc.want != "" && (code != 1 || len(d.Breaking) != 1 || !strings.Contains(d.Breaking[0], tc.want)) {
				t.Fatalf("want one breaking entry with %q: %d %q", tc.want, code, d.Breaking)
			}
		})
	}
}

// TestDiffStrictComparesDeclarationShapes는 저장 문서(JSON 왕복)의 diff --strict가 선언 형태로 판정하는지 본다: 빈
// struct는 여전히 struct이고, 임베드 해제·기본 타입 서명·제약·변수 타입 변경은 breaking이며, 파라미터나 타입
// 파라미터 이름만 바꾼 것은 변경이 아니다.
func TestDiffStrictComparesDeclarationShapes(t *testing.T) {
	const base = "type Base struct{}\n\nfunc (Base) Do() {}\n"
	for name, tc := range map[string]struct{ old, new, want string }{
		"empty struct stays a struct": {"type T struct{ x int }", "type T struct{}", ""},
		"empty struct gains fields":   {"type T struct{}", "type T struct{ X int }", ""},
		"struct becomes int":          {"type T struct{}", "type T int", "is no longer a struct"},
		"int becomes struct":          {"type T int", "type T struct{}", "int -> struct"},
		"unembed":                     {base + "type U struct{ Base }", base + "type U struct{ Base Base }", "is no longer embedded"},
		"unembed in a nested struct":  {base + "type T struct{ In struct{ Base } }", base + "type T struct{ In struct{ Base Base } }", "changed type"},
		"unembed in a variable":       {base + "var V struct{ Base }", base + "var V struct{ Base Base }", "changed signature"},
		"embedded error removed":      {"type T struct{ error }", "type T struct{}", "Error() string"},
		"embedded error replaced":     {"type T struct{ error }", "type T struct{}\n\nfunc (T) Error() string { return \"\" }", ""},
		"embedded error by pointer":   {"type T struct{ error }", "type T struct{}\n\nfunc (*T) Error() string { return \"\" }", "Error() string"},
		"embedded error shadowed":     {"type T struct{ error }", "type T struct{ error }\n\nfunc (*T) Error() string { return \"\" }", "Error() string (now only on the pointer type)"},
		"declared becomes embedded":   {"type T struct{ x int }\n\nfunc (T) Error() string { return \"\" }", "type T struct{ error }", ""},
		"method removed":              {"type T struct{}\n\nfunc (T) M() {}", "type T struct{}", "M"},
		"value to pointer receiver":   {"type T struct{}\n\nfunc (T) M() {}", "type T struct{}\n\nfunc (*T) M() {}", "now has a pointer receiver"},
		"pointer to value receiver":   {"type T struct{}\n\nfunc (*T) M() {}", "type T struct{}\n\nfunc (T) M() {}", ""},
		"unexported receiver change":  {"type T struct{}\n\nfunc (T) m() {}", "type T struct{}\n\nfunc (*T) m() {}", ""},
		"embed":                       {base + "type U struct{ Base Base }", base + "type U struct{ Base }", ""},
		"parameter type":              {"func F(int) {}", "func F(string) {}", "(int) -> (string)"},
		"parameter name":              {"func F(a int) {}", "func F(b int) {}", ""},
		"result added":                {"func F() {}", "func F() error { return nil }", "() -> () error"},
		"method type":                 {"type T struct{}\n\nfunc (T) M(int) {}", "type T struct{}\n\nfunc (T) M(int64) {}", "(int) -> (int64)"},
		"interface method once":       {"type I interface{ M(int) }", "type I interface{ M(string) }", "changed method M signature"},
		"variable type":               {"var V int", "var V string", "int -> string"},
		"defined type":                {"type T int", "type T string", "int -> string"},
		"constraint":                  {"func F[T any](T) {}", "func F[T ~int](T) {}", "changed signature"},
		"type parameter name":         {"func F[S interface{ ~[]E }, E any](S) {}", "func F[A interface{ ~[]B }, B any](A) {}", ""},
		"unexported":                  {"func f(int) {}", "func f(string) {}", ""},
	} {
		t.Run(name, func(t *testing.T) {
			code, d := diffSources(t, "symbol", tc.old, tc.new)
			if tc.want == "" {
				if code != 0 || len(d.Breaking) != 0 {
					t.Fatalf("compatible change reported: %d %q", code, d.Breaking)
				}
				return
			}
			if code != 1 || len(d.Breaking) != 1 || !strings.Contains(d.Breaking[0], tc.want) {
				t.Fatalf("want one breaking entry with %q: %d %q", tc.want, code, d.Breaking)
			}
		})
	}
}
