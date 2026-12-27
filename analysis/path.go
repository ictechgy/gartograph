// 정점 간 경로 질의 — "왜 A가 B를 아는가"의 답이다.
// query가 한 정점의 이웃을 넓히는 것과 달리, path는 두 정점을 잇는
// 최단 의존 사슬 하나를 보여준다.
package analysis

import (
	"fmt"
	"slices"

	"github.com/ictechgy/gartograph/graph"
)

// PathHop은 경로 위의 정점 하나다.
// Kinds는 바로 앞 정점에서 이 정점으로 이어지는 의존 간선 종류다 —
// 첫 정점(from)에는 앞 정점이 없어 비어 있다.
type PathHop struct {
	ID    string           `json:"id"`
	Kinds []graph.EdgeKind `json:"edges,omitempty"`
}

// PathResult는 from→to 최단 의존 경로 질의의 결과다.
// Found가 false면 두 정점 사이에 의존 경로가 없다는 그래프 사실이다 —
// 정점이 문서에 없는 것(ErrNotFound)과 구분해야 소비자가 "없는 정점"과
// "끊긴 의존"을 혼동하지 않는다.
type PathResult struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	Found bool      `json:"found"`
	Hops  []PathHop `json:"hops,omitempty"`
	// Limitations은 수확이 보지 못한 영역이다 — found:false가
	// 부분 수확의 산물일 수 있음을 소비자에게 남긴다.
	Limitations []string `json:"limitations,omitempty"`
}

// Path는 from에서 to로 가는 최단 의존 경로를 BFS로 찾는다.
// contains는 소유 관계라 경로에 쓰지 않는다(Adjacency가 걸러 준다).
// 한 번만 묻는 경로라 두 정점은 목록에서 찾는다 — 정점 둘을 찾자고 정점 수만큼의 색인을 만들지 않는다.
func Path(d *graph.Document, from, to string) (*PathResult, error) {
	for _, id := range []string{from, to} {
		if !d.HasVertex(id) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
	}
	return shortestPath(d, graph.Adjacency(d), from, to), nil
}

// Path는 색인 위의 Path다 — 같은 Index로 거듭 물으면 ID 색인과 의존 인접 맵을 다시 만들지 않는다.
func (x *Index) Path(from, to string) (*PathResult, error) {
	for _, id := range []string{from, to} {
		if x.vertices()[id] == nil {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
	}
	return shortestPath(x.doc, x.adjacency(), from, to), nil
}

// shortestPath는 Path의 본체다 — 의존 인접 맵(adj) 위에서 from→to 최단 경로를 BFS로 찾고 홉마다 관계
// 종류를 싣는다. 한 번짜리 Path와 색인 위의 Path가 이 함수를 함께 써서 답이 갈라지지 않는다.
func shortestPath(d *graph.Document, adj map[string][]string, from, to string) *PathResult {
	parent := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == to {
			break
		}
		for _, next := range adj[cur] {
			if _, seen := parent[next]; seen {
				continue
			}
			parent[next] = cur
			queue = append(queue, next)
		}
	}
	res := &PathResult{From: from, To: to, Limitations: d.Limitations}
	if _, ok := parent[to]; !ok {
		return res
	}
	var ids []string
	for cur := to; ; cur = parent[cur] {
		ids = append(ids, cur)
		if cur == from {
			break
		}
	}
	slices.Reverse(ids)
	res.Found = true
	res.Hops = make([]PathHop, len(ids))
	for i, id := range ids {
		res.Hops[i] = PathHop{ID: id}
	}
	fillHopKinds(d, res.Hops)
	return res
}

// fillHopKinds는 경로의 홉마다 앞 정점과의 의존 관계 종류를 정렬해 싣는다. 간선 목록을 한 번만 훑는다 — 홉마다
// 훑으면 긴 사슬에서 비용이 경로 길이 × 간선 수가 된다. 최단 경로라 같은 정점이 두 번 나오지 않으므로 도착
// 정점이 홉을 정한다. contains는 소유 관계라 뺀다.
func fillHopKinds(d *graph.Document, hops []PathHop) {
	position := make(map[string]int, len(hops))
	for i, hop := range hops {
		position[hop.ID] = i
	}
	for _, e := range d.Edges {
		i, ok := position[e.To]
		if !ok || i == 0 || hops[i-1].ID != e.From || e.Kind == graph.EdgeContains {
			continue
		}
		hops[i].Kinds = append(hops[i].Kinds, e.Kind)
	}
	for i := range hops {
		slices.Sort(hops[i].Kinds)
	}
}
