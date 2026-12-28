// 암시적으로 되풀이된 상수의 참조와 타입의 비교 가능성 사실의 회귀 테스트.
package source

import (
	"slices"
	"testing"

	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/internal/testutil"
)

// TestRepeatedConstReferences는 값을 적지 않은 상수가 앞 항목의 타입과 같은 자리의 식을 쓰는지, 없는 참조를 만들거나 외부
// 참조를 두 번 세지 않는지 본다.
func TestRepeatedConstReferences(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"main.go": `package main

import "math"

type level int

const off, other = 1, 2

const (
	none level = iota
	low
	_
	high
)

const (
	kb, kc = 1 << (10 * (iota + off)), iota * other
	mb, mc
)

const (
	limit = math.MaxInt8
	again
)

const (
	typed level = 1
	plain       = 2
	last
)

func main() { println(low, mb, again) }
`})
	doc, err := Load(Options{Dir: dir, Level: graph.LevelSymbol})
	if err != nil {
		t.Fatal(err)
	}
	const pkg = "example.com/fixture."
	refs := func(name string) []string {
		var out []string
		for _, e := range doc.Edges {
			if e.From == pkg+name && e.Kind != graph.EdgeContains && !slices.Contains(out, e.To[len(pkg):]) {
				out = append(out, e.To[len(pkg):])
			}
		}
		slices.Sort(out)
		return out
	}
	for name, want := range map[string][]string{
		"none": {"level"}, "low": {"level"}, "high": {"level"}, "mb": {"off"}, "mc": {"other"}, "last": nil, "again": nil,
	} {
		if got := refs(name); !slices.Equal(got, want) {
			t.Errorf("%s refers to %q, want %q", name, got, want)
		}
	}
	if slices.ContainsFunc(doc.Vertices, func(v graph.Vertex) bool { return v.ID == pkg+"_" }) {
		t.Error("a repeated blank constant must not create an initializer root")
	}
	single, err := Load(Options{Dir: testutil.WriteModule(t, map[string]string{
		"main.go": "package main\n\nimport \"math\"\n\nconst limit = math.MaxInt8\n\nfunc main() { println(limit) }\n"}), Level: graph.LevelSymbol})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(doc.Limitations, single.Limitations) {
		t.Errorf("repeating an expression must not count its external reference again: %q, want %q", doc.Limitations, single.Limitations)
	}
}

// TestNotComparable은 타입마다 `==`와 맵 키로 쓸 수 있는지를 싣는지 본다. 제네릭 타입은 비교할 수 있는 인자를 넣어 본다.
func TestNotComparable(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"lib.go": `package lib

type Plain struct{ a int }
type Hidden struct{ a []int }
type Nested struct{ h Hidden }
type Slice []int
type Func func()
type Iface interface{ M() }
type Holder struct{ i Iface }
type Box[T any] struct{ v T }
type Boxes[T any] struct{ v []T }
type Alias = Hidden
type Pointer *Hidden
`})
	for _, level := range []graph.Level{graph.LevelType, graph.LevelSymbol} {
		doc, err := Load(Options{Dir: dir, Level: level})
		if err != nil {
			t.Fatal(err)
		}
		if !doc.Comparability {
			t.Errorf("%s: the document must say it carries comparability", level)
		}
		var got []string
		for _, v := range doc.Vertices {
			if v.NotComparable {
				got = append(got, v.Name)
			}
		}
		slices.Sort(got)
		if want := []string{"Alias", "Boxes", "Func", "Hidden", "Nested", "Slice"}; !slices.Equal(got, want) {
			t.Errorf("%s: not comparable = %q, want %q", level, got, want)
		}
	}
}
