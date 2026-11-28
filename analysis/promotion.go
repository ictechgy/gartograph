package analysis

import "github.com/ictechgy/gartograph/graph"

// FieldRetention은 이름 있는 접근 없이 규칙으로만 도달한 필드 수다 — dead limitation의 재료다. 한 필드는 한 수에만
// 든다(InferredFieldRetention).
type FieldRetention struct {
	// Promotion은 승격 간선으로 산 필드다. 수확은 구체 타입이 인터페이스 메서드를 임베드 필드에서 승격해 구현하면
	// 소유 타입에서 그 필드로 references를 긋는다(source/promotion.go). 그 타입을 실제로 그 인터페이스로 쓰는 코드가
	// 없으면 필드는 쓰이지 않는다.
	Promotion int
	// Shared는 선언을 공유하는 다른 타입의 필드를 읽은 지점(Edge.Shared)으로만 산 필드다 — type T2 T1에서 T1으로만
	// 읽힌 선언의 (T2).x. 그 줄은 지울 수 없지만 자기 타입으로 읽은 코드는 없다.
	Shared int
}

// InferredFieldRetention은 도달한 필드 중 자기 타입으로 이름 있게 읽힌 적 없이 두 규칙으로만 산 것을 센다. 필드는
// 나가는 간선이 없어 들어오는 간선만 도달을 정하므로, 도달한 출발점에서 오는 간선을 세 가지로 가른다: 승격 간선
// ("타입 → 자기 필드" references — 수확이 필드 ID를 소유 타입에서 만들고, 타입 선언이 자기 필드를 이름으로 읽으면
// 재귀 타입 오류라 다른 경로로는 생기지 않는다), 공유 선언 간선(Edge.Shared), 나머지(자기 타입으로 읽은 이름 있는
// 접근). 나머지가 있거나 루트인 필드는 세지 않고, 승격 간선이 있으면 Promotion(승격도 자기 타입의 메서드 집합이
// 쓰는 것이다), 공유 선언 간선만 있으면 Shared로 센다 — 두 수는 겹치지 않는다.
func InferredFieldRetention(d *graph.Document, reachable map[string]bool, roots []string) FieldRetention {
	kinds := make(map[string]graph.VertexKind, len(d.Vertices))
	for _, v := range d.Vertices {
		kinds[v.ID] = v.Kind
	}
	promoted := map[string]bool{}
	shared := map[string]bool{}
	named := map[string]bool{}
	for _, e := range d.Edges {
		if e.Kind == graph.EdgeContains || kinds[e.To] != graph.KindField || !reachable[e.From] {
			continue
		}
		switch {
		case isOwnFieldEdge(kinds, e):
			promoted[e.To] = true
		case e.Shared:
			shared[e.To] = true
		default:
			named[e.To] = true
		}
	}
	for _, r := range roots {
		named[r] = true
	}
	var out FieldRetention
	for id := range promoted {
		if reachable[id] && !named[id] {
			out.Promotion++
		}
	}
	for id := range shared {
		if reachable[id] && !named[id] && !promoted[id] {
			out.Shared++
		}
	}
	return out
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

// IsSharedStep은 경로의 한 걸음(from→to)이 공유 선언 간선(Edge.Shared)인지 본다 — dead --explain이 이 걸음의
// 출발점은 선언을 공유하는 다른 타입으로 그 필드를 읽었다는 것을 표시한다. 그 걸음 하나의 사실이다: 다른 도달
// 경로에서는 자기 타입으로 읽힐 수 있다.
func IsSharedStep(d *graph.Document, from, to string) bool {
	for _, e := range d.Edges {
		if e.From == from && e.To == to && e.Shared {
			return true
		}
	}
	return false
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
