package analysis

import "github.com/ictechgy/gartograph/graph"

// PromotionOnlyFields는 도달한 필드 중 승격 간선으로만 도달한 것의 수다 — dead limitation의 재료다.
// 수확은 구체 타입이 인터페이스 메서드를 임베드 필드에서 승격해 구현하면 소유 타입에서 그 필드로
// references를 긋는다(source/promotion.go). 그 필드는 타입이 도달하는 동안 살아 있는 것으로 보이지만,
// 그 타입을 실제로 그 인터페이스로 쓰는 코드가 없으면 필드는 쓰이지 않는다 — 보고에서 빠진 몫을
// 세어 알린다. 승격 간선은 "타입 → 자기 필드" references다(수확이 필드 ID를 소유 타입에서 만든다): 다른
// 수확 경로(필드 이름을 적은 접근)는 함수·메서드·변수의 본문이나 다른 타입의 선언에서 나오고, 타입 선언이
// 자기 필드를 이름으로 읽으면 재귀 타입 오류라 그런 간선이 생기지 않는다. 필드는 나가는 간선이 없어 승격 간선을 빼도
// 다른 정점의 도달은 바뀌지 않으므로, 도달한 출발점에서 오는 다른 의존 간선이 없고 루트도 아닌
// 필드가 정확히 이 규칙으로만 산 필드다.
func PromotionOnlyFields(d *graph.Document, reachable map[string]bool, roots []string) int {
	kinds := make(map[string]graph.VertexKind, len(d.Vertices))
	for _, v := range d.Vertices {
		kinds[v.ID] = v.Kind
	}
	promoted := map[string]bool{}
	named := map[string]bool{}
	for _, e := range d.Edges {
		if e.Kind == graph.EdgeContains || kinds[e.To] != graph.KindField || !reachable[e.From] {
			continue
		}
		if isOwnFieldEdge(kinds, e) {
			promoted[e.To] = true
		} else {
			named[e.To] = true
		}
	}
	for _, r := range roots {
		named[r] = true
	}
	n := 0
	for id := range promoted {
		if reachable[id] && !named[id] {
			n++
		}
	}
	return n
}

// isOwnFieldEdge는 간선이 타입 정점에서 그 타입 자신의 필드 정점으로 가는 references인지 본다.
// 필드 ID("경로.(T).F")의 소유 타입은 문서에서 패키지와 겹치면 충돌 접미사가 붙어 있어 두 형태를 다 본다.
func isOwnFieldEdge(kinds map[string]graph.VertexKind, e graph.Edge) bool {
	if e.Kind != graph.EdgeReferences || kinds[e.From] != graph.KindType {
		return false
	}
	owner, ok := graph.MemberOwner(e.To)
	return ok && (e.From == owner || e.From == owner+graph.CollisionSuffix)
}

// IsPromotionStep은 경로의 한 걸음(from→to)이 승격 간선(타입 → 자기 필드 references)인지 본다 — dead --explain이
// 그 걸음을 이름 있는 접근이 아니라 인터페이스 구현 규칙에서 온 것으로 표시해, 소비자가 필드 이름을 적은 코드를
// 찾지 않게 한다. 외부 디스패치 걸음과 달리 문서 간선이 있는 걸음이다.
func IsPromotionStep(d *graph.Document, from, to string) bool {
	src, ok := d.VertexByID(from)
	if !ok {
		return false
	}
	dst, ok := d.VertexByID(to)
	if !ok {
		return false
	}
	kinds := map[string]graph.VertexKind{from: src.Kind, to: dst.Kind}
	for _, e := range d.Edges {
		if e.From == from && e.To == to && isOwnFieldEdge(kinds, e) {
			return true
		}
	}
	return false
}
