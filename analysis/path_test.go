package analysis

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/ictechgy/gartograph/graph"
)

// TestPath는 최단 경로와 홉별 간선 종류를 확인한다.
// doc()의 d→a→b→c 체인에서 d→c는 3홉이다.
func TestPath(t *testing.T) {
	res, err := Path(doc(), "d", "c")
	if err != nil {
		t.Fatalf("path failed: %v", err)
	}
	if !res.Found || len(res.Hops) != 4 {
		t.Fatalf("expected d->a->b->c, got %+v", res)
	}
	if res.Hops[0].ID != "d" || len(res.Hops[0].Kinds) != 0 {
		t.Fatalf("first hop must be the source without kinds: %+v", res.Hops[0])
	}
	if res.Hops[3].ID != "c" || res.Hops[3].Kinds[0] != graph.EdgeImport {
		t.Fatalf("last hop must carry the incoming edge kind: %+v", res.Hops[3])
	}
}

// TestPathNotFound는 도달 불가능한 쌍이 found:false로 오는지 확인한다.
// 경로 부재는 그래프 사실이라 에러가 아니다 — 정점 부재만 에러다.
func TestPathNotFound(t *testing.T) {
	res, err := Path(doc(), "c", "d")
	if err != nil {
		t.Fatalf("unreachable pair is a fact, not an error: %v", err)
	}
	if res.Found {
		t.Fatalf("c->d must not be found: %+v", res)
	}
	for _, id := range []string{"ghost", "c"} {
		if _, err := Path(doc(), id, "ghost2"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("missing vertex must be ErrNotFound: %v", err)
		}
	}
}

// TestPathSelf는 from==to가 한 홉짜리 경로인지 확인한다.
func TestPathSelf(t *testing.T) {
	res, err := Path(doc(), "a", "a")
	if err != nil || !res.Found || len(res.Hops) != 1 {
		t.Fatalf("self path must be a single hop: %v %+v", err, res)
	}
}

// TestPathSkipsContains는 contains 간선이 경로에 쓰이지 않는지 확인한다.
// 소유 관계를 의존으로 세면 패키지→심볼→패키지 같은 가짜 경로가 생긴다.
func TestPathSkipsContains(t *testing.T) {
	d := &graph.Document{
		Vertices: []graph.Vertex{{ID: "pkg"}, {ID: "pkg.F"}, {ID: "other"}},
		Edges: []graph.Edge{
			{From: "pkg", To: "pkg.F", Kind: graph.EdgeContains},
			{From: "pkg.F", To: "other", Kind: graph.EdgeContains},
		},
	}
	res, err := Path(d, "pkg", "other")
	if err != nil {
		t.Fatalf("path failed: %v", err)
	}
	if res.Found {
		t.Fatalf("contains-only chain must not form a dependency path: %+v", res)
	}
}

// chainDocument는 0→1→…→n 사슬 문서다. 정점 쌍마다 관계가 둘이고 소유 간선도 섞는다.
func chainDocument(n int) *graph.Document {
	d := &graph.Document{Vertices: []graph.Vertex{{ID: "0"}}}
	for i := range n {
		from, to := strconv.Itoa(i), strconv.Itoa(i+1)
		d.Vertices = append(d.Vertices, graph.Vertex{ID: to})
		for _, kind := range []graph.EdgeKind{graph.EdgeSignature, graph.EdgeContains, graph.EdgeReferences} {
			d.Edges = append(d.Edges, graph.Edge{From: from, To: to, Kind: kind})
		}
	}
	return d
}

// TestPathHopKinds는 홉의 관계 종류가 정렬되고 소유 간선이 빠지며, 경로의 정점 사이를 건너뛰는 간선이 섞이지 않는지 본다.
func TestPathHopKinds(t *testing.T) {
	d := chainDocument(3)
	d.Edges = append(d.Edges, graph.Edge{From: "3", To: "1", Kind: graph.EdgeCall})
	res, err := Path(d, "0", "3")
	if err != nil || !res.Found || len(res.Hops) != 4 || res.Hops[0].Kinds != nil {
		t.Fatalf("%+v %v", res, err)
	}
	for _, hop := range res.Hops[1:] {
		if !slices.Equal(hop.Kinds, []graph.EdgeKind{graph.EdgeReferences, graph.EdgeSignature}) {
			t.Errorf("hop %s: %v", hop.ID, hop.Kinds)
		}
	}
}

// BenchmarkPathChain은 긴 사슬의 경로 복원 비용이 간선 수에 비례하는지 재는 자리다(홉마다 전체 간선을 훑으면 이차다).
func BenchmarkPathChain(b *testing.B) {
	for _, n := range []int{1000, 8000} {
		d := chainDocument(n)
		adj := graph.Adjacency(d)
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			for b.Loop() {
				if res := shortestPath(d, adj, "0", strconv.Itoa(n)); len(res.Hops) != n+1 {
					b.Fatal(len(res.Hops))
				}
			}
		})
	}
}
