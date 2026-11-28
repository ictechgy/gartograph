package source

import (
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/internal/testutil"
)

// TestSharedFieldDeclarationsReachEveryVertex는 필드 선언을 공유하는 타입(type T2 T1, type H G[int])의 이름 있는
// 접근이 그 선언을 공유하는 필드 정점 모두를 가리키는지 본다. 필드 객체 하나에 정점 ID 하나만 남기던 때는 나중에
// 쓴 타입의 ID만 남아, T1 값으로 읽은 t.x가 (T2).x만 가리켰고 dead가 실제로 읽힌 (T1).x를 unreachable로 냈다.
// 선택자, 키 리터럴의 키, 위치 리터럴(P1{1, 2}), 승격 선택자의 경유 임베드(w.y의 W1.inner), 제네릭 인스턴스 경유
// 선택자와 필드 keep 표지(그 선언 줄을 공유하는 정점 모두가 루트)를 본다.
func TestSharedFieldDeclarationsReachEveryVertex(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": `package main

type T1 struct {
	x   int
	key int
	//gartograph:keep
	kept int
}

type T2 T1

type G[T any] struct{ v T }

type H G[int]

type P1 struct{ a, b int }

type P2 P1

type inner struct{ y int }

type W1 struct{ inner }

type W2 W1

func main() {
	t := T1{}
	_ = t.x
	_ = T1{key: 1}
	var u G[int]
	_ = u.v
	_ = P1{1, 2}
	w := W1{}
	_ = w.y
	_, _, _, _ = T2{}, H{}, P2{}, W2{}
}
`,
	})
	doc, err := Load(Options{Dir: dir, Level: graph.LevelSymbol})
	if err != nil {
		t.Fatal(err)
	}
	m := "example.com/fixture."
	var got []string
	for _, e := range doc.Edges {
		if e.From == m+"main" && e.Kind == graph.EdgeReferences && strings.Contains(e.To, ").") {
			got = append(got, e.To)
		}
	}
	sort.Strings(got)
	want := []string{m + "(G).v", m + "(H).v", m + "(P1).a", m + "(P1).b", m + "(P2).a", m + "(P2).b",
		m + "(T1).key", m + "(T1).x", m + "(T2).key", m + "(T2).x", m + "(W1).inner", m + "(W2).inner", m + "(inner).y"}
	if !slices.Equal(got, want) {
		t.Fatalf("field references from main:\n got %q\nwant %q", got, want)
	}
	for _, root := range []string{m + "(T1).kept", m + "(T2).kept"} {
		if !slices.Contains(doc.Roots, root) {
			t.Fatalf("a keep marker on a shared declaration must root %s: %q", root, doc.Roots)
		}
	}
}
