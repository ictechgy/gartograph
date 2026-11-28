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
// 읽은 타입의 정점은 확정 관계, 다른 정점은 공유 관계(Edge.Shared)라 dead가 "자기 타입으로는 읽히지 않는" 몫을 센다.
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
	both()
}

// both는 같은 선언을 두 타입으로 읽는다 — 정점마다 자기 타입으로 읽은 지점이 있어 공유 표시가 남지 않는다.
func both() {
	a, b := T1{}, T2{}
	_, _ = a.key, b.key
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
			to := e.To
			if e.Shared {
				to += " (shared)"
			}
			got = append(got, to)
		}
	}
	sort.Strings(got)
	// 읽은 타입의 정점은 확정, 선언을 공유하는 다른 타입의 정점은 공유 관계다.
	want := []string{m + "(G).v", m + "(H).v (shared)", m + "(P1).a", m + "(P1).b", m + "(P2).a (shared)",
		m + "(P2).b (shared)", m + "(T1).key", m + "(T1).x", m + "(T2).key (shared)", m + "(T2).x (shared)",
		m + "(W1).inner", m + "(W2).inner (shared)", m + "(inner).y"}
	if !slices.Equal(got, want) {
		t.Fatalf("field references from main:\n got %q\nwant %q", got, want)
	}
	var bothEdges []string
	for _, e := range doc.Edges {
		if e.From == m+"both" && strings.Contains(e.To, ").") {
			bothEdges = append(bothEdges, e.To+map[bool]string{true: " (shared)"}[e.Shared])
		}
	}
	sort.Strings(bothEdges)
	if want := []string{m + "(T1).key", m + "(T2).key"}; !slices.Equal(bothEdges, want) {
		t.Fatalf("a site through the field's own type must clear the shared mark:\n got %q\nwant %q", bothEdges, want)
	}
	for _, root := range []string{m + "(T1).kept", m + "(T2).kept"} {
		if !slices.Contains(doc.Roots, root) {
			t.Fatalf("a keep marker on a shared declaration must root %s: %q", root, doc.Roots)
		}
	}
}

// TestFunctionLocalDefinedTypeIsNotThePackageType는 함수 안에서 패키지 타입과 같은 이름·같은 struct로 정의한 타입
// (func localRead() { type A2 B1 })으로 읽은 필드가 패키지 A2의 정점을 확정 관계로 가리키지 않는지 본다. 그 지역
// 타입은 B1·패키지 A2와 필드 객체를 공유하고 ID 문자열도 같아, 소유 타입 ID를 만들 때 선언 위치를 보지 않으면
// localRead → (A2).s가 확정 간선이 돼 dead가 그 필드를 세지 않은 채 보고에서 뺐다. 이제 두 패키지 정점 모두 공유
// 관계다(지역 타입은 정점이 없다).
func TestFunctionLocalDefinedTypeIsNotThePackageType(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": `package main

type B1 struct{ s int }

type A2 B1

func localRead() int {
	type A2 B1
	return A2{}.s
}

func main() {
	_ = localRead()
	_, _ = A2{}, B1{}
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
		if e.From == m+"localRead" && strings.Contains(e.To, ").") {
			got = append(got, e.To+map[bool]string{true: " (shared)"}[e.Shared])
		}
	}
	sort.Strings(got)
	if want := []string{m + "(A2).s (shared)", m + "(B1).s (shared)"}; !slices.Equal(got, want) {
		t.Fatalf("a function-local type must not stand for the package type:\n got %q\nwant %q", got, want)
	}
}
