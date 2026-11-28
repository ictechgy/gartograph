package analysis

import (
	"testing"

	"github.com/ictechgy/gartograph/graph"
)

// TestInferredFieldRetention은 승격 간선(타입 → 자기 필드 references)이나 공유 선언 간선(Edge.Shared)으로만 도달한
// 필드를 한 번씩만 세는지 본다. 승격 쪽: 도달한 다른 출발점이 이름으로 읽은 필드(b — 함수, h — 다른 타입의 선언),
// 루트인 필드(e), 소유 타입이 도달하지 못한 필드(c)는 세지 않고, 도달하지 못한 함수만 이름으로 읽은 필드(d)와 충돌
// 접미사가 붙은 소유 타입의 필드(k)는 센다. 공유 쪽: 공유 간선만 있는 필드(s1)는 세고, 자기 타입으로도 읽힌 필드(s2),
// 도달하지 못한 함수만 공유로 읽은 필드(s3), 루트(s5)는 세지 않으며, 승격 간선도 있는 필드(s4)는 승격 수에만 든다.
// 자기 타입으로 읽은 곳이 도달하지 못한 함수뿐인 필드(s6)는 공유 수에 든다("no reachable code").
// 패키지 루트의 contains는 의존이 아니라 이름 있는 접근으로 치지 않는다.
func TestInferredFieldRetention(t *testing.T) {
	ref := func(from, to string) graph.Edge { return graph.Edge{From: from, To: to, Kind: graph.EdgeReferences} }
	shared := func(from, to string) graph.Edge {
		return graph.Edge{From: from, To: to, Kind: graph.EdgeReferences, Shared: true}
	}
	contains := func(to string) graph.Edge { return graph.Edge{From: "ex/p", To: to, Kind: graph.EdgeContains} }
	fields := []string{"ex/p.(T).a", "ex/p.(T).b", "ex/p.(T).d", "ex/p.(T).e", "ex/p.(T).h", "ex/p.(U).c",
		"ex/p.(C).k", "ex/p.(T).s1", "ex/p.(T).s2", "ex/p.(T).s3", "ex/p.(T).s4", "ex/p.(T).s5", "ex/p.(T).s6"}
	d := &graph.Document{Level: graph.LevelSymbol, Vertices: []graph.Vertex{
		{ID: "ex/p", Kind: graph.KindPackage},
		{ID: "ex/p.main", Kind: graph.KindFunc},
		{ID: "ex/p.g", Kind: graph.KindFunc},
		{ID: "ex/p.T", Kind: graph.KindType},
		{ID: "ex/p.U", Kind: graph.KindType},
		{ID: "ex/p.R", Kind: graph.KindType},
		{ID: "ex/p.C" + graph.CollisionSuffix, Kind: graph.KindType},
	}}
	for _, f := range fields {
		d.Vertices = append(d.Vertices, graph.Vertex{ID: f, Kind: graph.KindField})
		d.Edges = append(d.Edges, contains(f))
	}
	d.Edges = append(d.Edges,
		ref("ex/p.main", "ex/p.T"), ref("ex/p.main", "ex/p.R"), ref("ex/p.main", "ex/p.C"+graph.CollisionSuffix),
		ref("ex/p.main", "ex/p.(T).b"), ref("ex/p.g", "ex/p.(T).d"), ref("ex/p.R", "ex/p.(T).h"),
		ref("ex/p.T", "ex/p.(T).a"), ref("ex/p.T", "ex/p.(T).b"), ref("ex/p.T", "ex/p.(T).d"),
		ref("ex/p.T", "ex/p.(T).e"), ref("ex/p.T", "ex/p.(T).h"), ref("ex/p.U", "ex/p.(U).c"),
		ref("ex/p.C"+graph.CollisionSuffix, "ex/p.(C).k"),
		shared("ex/p.main", "ex/p.(T).s1"), shared("ex/p.main", "ex/p.(T).s2"), ref("ex/p.R", "ex/p.(T).s2"),
		shared("ex/p.g", "ex/p.(T).s3"), shared("ex/p.main", "ex/p.(T).s4"), ref("ex/p.T", "ex/p.(T).s4"),
		shared("ex/p.main", "ex/p.(T).s5"),
		shared("ex/p.main", "ex/p.(T).s6"), ref("ex/p.g", "ex/p.(T).s6"),
	)
	roots := []string{"ex/p", "ex/p.main", "ex/p.(T).e", "ex/p.(T).s5"}
	reachable := Reachable(d, roots)
	if reachable["ex/p.(U).c"] || reachable["ex/p.g"] {
		t.Fatalf("fixture: U's field and g must be unreachable: %v", reachable)
	}
	if reachable["ex/p.(T).s3"] {
		t.Fatalf("fixture: s3 is read only by the unreachable g")
	}
	want := FieldRetention{Promotion: 4, Shared: 2} // 승격 a, d, k, s4; 공유 s1, s6
	if got := InferredFieldRetention(d, reachable, roots); got != want {
		t.Fatalf("InferredFieldRetention = %+v, want %+v", got, want)
	}
}
