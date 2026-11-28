// 인터페이스 구현에 쓰이는 임베드 필드 수확.
//
// 구체 타입이 인터페이스 메서드를 임베드 필드에서 승격해 구현하면, 그 타입을 인터페이스로
// 쓰는 코드는 필드 이름을 적지 않고도 그 필드를 거쳐 메서드를 부른다(컴파일러가 만드는 승격
// 래퍼가 필드를 읽는다). 이름 있는 접근만 세면 gRPC `Unimplemented…Server`·`transform.NopResetter`
// 같은 임베드가 unreachable로 나오는데, 지우면 인터페이스 만족이 깨져 컴파일되지 않는다.
package source

import (
	"go/types"

	"github.com/ictechgy/gartograph/graph"
)

// interfacePromotions는 포인터 메서드 집합 mset을 가진 구체 타입이 인터페이스 iface를 구현한다고
// 판정된 뒤, iface의 메서드마다 그 타입이 고른 구현을 찾아 promotionEdges에 넘긴다. universe error의
// Error처럼 패키지 없는 메서드도 이름으로 찾는다 — 공개 이름이라 Lookup에 패키지가 필요 없다.
// 모듈 명명 인터페이스(implementsEdges), 모듈 밖 인터페이스(markTypeDispatch), 이름 없는 모듈
// 인터페이스(instanceImplementers — 그 인터페이스로 메서드를 부르는 지점이 있을 때)가 같이 쓴다.
func (h *harvester) interfacePromotions(mset *types.MethodSet, iface *types.Interface) {
	for j := 0; j < iface.NumMethods(); j++ {
		m := iface.Method(j)
		if sel := mset.Lookup(m.Pkg(), m.Name()); sel != nil {
			h.promotionEdges(sel)
		}
	}
}

// promotionEdges는 메서드 집합 선택 sel(구체 타입이 인터페이스 메서드를 구현하는 메서드)이 임베드
// 필드를 거쳐 승격됐으면, 경로의 임베드 필드마다 그 필드를 선언한 명명 타입에서 필드로 references를
// 긋는다 — 승격 래퍼는 정점이 없어 그 래퍼의 필드 읽기를 소유 타입에 붙인다. 여러 단계 승격
// (X{Y}, Y{*A})은 X → X.Y, Y → Y.A로 각 단계의 소유 타입에서 긋는다: X가 도달하면 필드 타입
// 참조(X → Y)로 Y가 도달하므로 경로 전체가 함께 도달한다. 필드 ID를 필드 객체가 아니라 그 단계의
// 소유 타입에서 만들므로(ownFieldEdge → fieldOf) 간선은 필드 객체를 공유하는 타입(type T2 T1,
// type H G[int])에서도 늘 "타입 → 자기 필드" 모양이고, dead가 이 규칙으로만 살아난 필드를 셀 수 있다
// (analysis.InferredFieldRetention).
// 위치는 싣지 않는다 — implements처럼 메서드 집합 계산의 산물이라 사용 지점이 없다.
// 필드는 나가는 간선이 없어 이 간선은 순환을 만들지 않는다. 정점이 없는 필드(모듈 밖 타입,
// 이름 없는 struct, type 레벨)나 소유 타입은 건너뛴다 — 유령 정점도, 생략 참조 계수도 만들지 않는다.
func (h *harvester) promotionEdges(sel *types.Selection) {
	path := sel.Index()
	if len(path) < 2 {
		return
	}
	t := sel.Recv()
	for _, i := range path[:len(path)-1] {
		t = types.Unalias(t)
		if ptr, ok := t.(*types.Pointer); ok {
			t = types.Unalias(ptr.Elem())
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return
		}
		f := st.Field(i)
		if named, ok := t.(*types.Named); ok {
			h.ownFieldEdge(named, f)
		}
		t = f.Type()
	}
}

// ownFieldEdge는 명명 타입 owner에서 자기 필드 f로 references 간선 하나를 긋는다. 필드 ID는 필드 객체가
// 아니라 owner에서 만든다(fieldOf) — type T2 T1·type H G[int]은 필드 객체를 공유해, 객체로 찾으면 다른
// 타입의 필드((T2).F)를 가리켜 "자기 필드" 모양이 깨지고 dead가 그 필드를 세지 못한 채 보고에서 뺐다.
// 양쪽 정점이 있을 때만 긋는다 — addEdge는 없는 대상을 생략 참조로 세므로 그 앞에서 거른다.
func (h *harvester) ownFieldEdge(owner *types.Named, f *types.Var) {
	field, ok := h.fieldOf(owner, f)
	if !ok || !h.vertices[field] {
		return
	}
	from := h.id(owner.Origin().Obj())
	if !h.vertices[from] {
		return
	}
	h.edge(from, field, graph.EdgeReferences, nil)
}
