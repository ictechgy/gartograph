// 제네릭 타입의 비교 가능성 판정이 소비자의 컴파일 결과와 같은지 보는 회귀 테스트.
package source

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/analysis"
	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/internal/testutil"
)

// comparableChange는 타입 선언의 변경과, 맵 키로 쓰는 소비자의 타입 표기다. broken은 그 소비자가 새로 깨지는지다.
type comparableChange struct {
	name, old, new, key string
	broken              bool
}

// comparableChanges의 broken은 TestComparabilityMatchesConsumers가 타입 검사로도 확인한다.
var comparableChanges = []comparableChange{
	{"constraint excludes comparable arguments", "type K[T ~[]byte] struct{ x T }", "type K[T ~[]byte] struct{ x []byte }", "K[[]byte]", false},
	{"generic alias of a hidden type", "type K[T any] = hidden[T]\ntype hidden[T any] struct{ x T }", "type K[T any] = hidden[T]\ntype hidden[T any] struct{ x []T }", "K[int]", true},
	{"pointer to the argument itself", "type K[T any] struct{ x *T }", "type K[T any] struct{ x T }", "K[[]byte]", true},
	{"argument to its pointer", "type K[T any] struct{ x T }", "type K[T any] struct{ x *T }", "K[int]", false},
	{"argument to its slice", "type K[T any] struct{ x T }", "type K[T any] struct{ x []T }", "K[int]", true},
	{"comparable constraint", "type K[T comparable] struct{ x *T }", "type K[T comparable] struct{ x T }", "K[int]", false},
	{"comparable type set", "type K[T ~int | ~string] struct{ x *T }", "type K[T ~int | ~string] struct{ x T }", "K[int]", false},
	{"mixed type set", "type K[T ~int | ~[]byte] struct{ x *T }", "type K[T ~int | ~[]byte] struct{ x T }", "K[[]byte]", true},
	{"named set without comparable types", "type S interface{ ~[]int | ~map[int]int }\ntype K[T S] struct{ x *T }", "type S interface{ ~[]int | ~map[int]int }\ntype K[T S] struct{ x T }", "K[[]int]", true},
	{"second parameter", "type K[T, U any] struct{ x T; y *U }", "type K[T, U any] struct{ x T; y U }", "K[int, []int]", true},
	{"parameter in a constraint", "type K[E any, T ~[4]E] struct{ x *T }", "type K[E any, T ~[4]E] struct{ x T }", "K[[]int, [4][]int]", true},
	{"instantiated alias", "type K = hidden[int]\ntype hidden[T any] struct{ x T }", "type K = hidden[int]\ntype hidden[T any] struct{ x []T }", "K", true},
	{"nested in an array", "type K[T any] struct{ x [2]T }", "type K[T any] struct{ x [2]struct{ y T } }", "K[int]", false},
	{"recursive pointer", "type K[T any] struct{ next *K[T]; x any }", "type K[T any] struct{ next *K[T]; x interface{ M() } }", "K[int]", false},
}

// usableAsKey는 선언을 쓰는 소비자의 `map[key]int`가 타입 검사를 통과하는지 본다.
func usableAsKey(t *testing.T, decl, key string) bool {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "lib.go", "package lib\n\n"+decl+"\n\nvar _ map["+key+"]int\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = new(types.Config).Check("lib", fset, []*ast.File{f}, nil)
	if err != nil && !strings.Contains(err.Error(), "invalid map key type") {
		t.Fatalf("%s: %v", decl, err)
	}
	return err == nil
}

// TestComparabilityMatchesConsumers는 두 버전의 문서를 견준 breaking 판정이 소비자 컴파일의 앞뒤와 같은지 본다.
func TestComparabilityMatchesConsumers(t *testing.T) {
	load := func(pick func(comparableChange) string) map[graph.Level]*graph.Document {
		files := map[string]string{}
		for i, c := range comparableChanges {
			files[string(rune('a'+i))+"/lib.go"] = "package lib\n\n" + pick(c) + "\n"
		}
		dir, docs := testutil.WriteModule(t, files), map[graph.Level]*graph.Document{}
		for _, level := range []graph.Level{graph.LevelType, graph.LevelSymbol} {
			doc, err := Load(Options{Dir: dir, Level: level})
			if err != nil {
				t.Fatal(err)
			}
			docs[level] = doc
		}
		return docs
	}
	before := load(func(c comparableChange) string { return c.old })
	after := load(func(c comparableChange) string { return c.new })
	for i, c := range comparableChanges {
		if broken := usableAsKey(t, c.old, c.key) && !usableAsKey(t, c.new, c.key); broken != c.broken {
			t.Errorf("%s: the consumer breaks = %v, want %v", c.name, broken, c.broken)
		}
		id := "example.com/fixture/" + string(rune('a'+i)) + ".K "
		for level := range before {
			d := analysis.DiffDocuments(before[level], after[level])
			broken := slices.ContainsFunc(d.Breaking, func(b string) bool { return strings.Contains(b, id) && strings.Contains(b, "comparable") })
			if broken != c.broken {
				t.Errorf("%s (%s): breaking = %v, want %v: %q", c.name, level, broken, c.broken, d.Breaking)
			}
		}
	}
}

// TestComparableArgs는 비교 가능성이 달린 타입 파라미터의 번호를 싣고, 제약이 이미 정한 파라미터는 싣지 않는지 본다.
func TestComparableArgs(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"lib.go": `package lib

type Pair[K comparable, V any] struct { k K; v V }
type Refs[K, V any] struct { k *K; v V }
type Swap[A, B any] = Refs[B, A]
type None[T any] struct{ p *T; f interface{ M(T) } }
type Never[T any] struct{ x T; f func() }
type Bytes[T interface{ ~[]byte; Len() int }] struct{ x T }
type Both[A, B any] struct{ a A; b [1]struct{ b B } }
type slices interface{ ~[]int }
type maps interface{ ~map[int]int }
type open interface{ String() string }
type Union[T slices | maps] struct{ x T }
type Mixed[T slices | ~int] struct{ x T }
type Embed[T interface{ slices; open }] struct{ x T }
type Open[T open] struct{ x T }
`})
	doc, err := Load(Options{Dir: dir, Level: graph.LevelType})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]int{"Pair": {1}, "Refs": {1}, "Swap": {0}, "None": nil, "Never": nil, "Bytes": nil, "Both": {0, 1},
		"Union": nil, "Mixed": {0}, "Embed": nil, "Open": {0}}
	never := map[string]bool{"Never": true, "Bytes": true, "Union": true, "Embed": true}
	for _, v := range doc.Vertices {
		args, ok := want[v.Name]
		if !ok {
			continue
		}
		delete(want, v.Name)
		if !slices.Equal(v.ComparableArgs, args) || v.NotComparable != never[v.Name] {
			t.Errorf("%s: comparableArgs %v, notComparable %v; want %v, %v", v.Name, v.ComparableArgs, v.NotComparable, args, never[v.Name])
		}
	}
	if len(want) != 0 {
		t.Errorf("missing type vertices: %v", want)
	}
}
