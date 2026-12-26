// 공개 API 비교(diff)와 필드 순회(--type-edges members)의 재료가 되는 정점 사실.
//
// 간선은 모듈 안 타입만 가리키고 필드 표기는 별칭을 푼 문자열이라, `func F(int)`가 `func F(string)`이 된 변경과
// `User Alias` 필드가 Alias를 이름 부른다는 사실이 둘 다 보이지 않는다. go/types에서 직접 읽어 싣는다.
package source

import (
	"go/types"
	"sort"
	"strings"

	"github.com/ictechgy/gartograph/graph"
)

// sign은 정점에 선언의 정규 타입 표기를 싣고, 축약했으면 센다. 심볼 레벨이 아니어도 type 정점에는 싣는다.
func (h *harvester) sign(v *graph.Vertex, obj types.Object) {
	text, abbreviated := h.spell.declSignature(obj)
	v.Signature = text
	if abbreviated {
		h.abbreviated++
	}
}

// declSignature는 선언 하나의 정규 타입 표기와 축약 여부다. struct·인터페이스 타입의 형태는 Fields·Methods·
// TypeSet이 따로 담으므로 타입 파라미터 제약만 적는다 — 제약이 없으면 빈 문자열이다.
func (s *typeSpeller) declSignature(obj types.Object) (string, bool) {
	switch o := obj.(type) {
	case *types.Func:
		prefix, a := s.constraintList(o.Signature().TypeParams())
		text, b := s.canonicalSignature(o.Signature())
		return prefix + text, a || b
	case *types.Var, *types.Const:
		return s.canonicalType(obj.Type())
	case *types.TypeName:
		switch t := o.Type().(type) {
		case *types.Alias:
			prefix, a := s.constraintList(t.TypeParams())
			text, b := s.canonicalType(t.Rhs())
			return prefix + "= " + text, a || b
		case *types.Named:
			prefix, a := s.constraintList(t.TypeParams())
			switch u := t.Underlying().(type) {
			case *types.Struct, *types.Interface:
				return prefix, a
			default:
				text, b := s.canonicalType(u)
				return prefix + text, a || b
			}
		}
	}
	return "", false
}

// constraintList는 타입 파라미터 제약을 "[C0, C1]"로 적는다. 이름 없는 제약은 메서드 집합과 타입 집합으로 편다 —
// go/types 표기를 그대로 쓰면 타입 파라미터 이름만 바꿔도 다른 서명이 된다.
func (s *typeSpeller) constraintList(params *types.TypeParamList) (string, bool) {
	if params.Len() == 0 {
		return "", false
	}
	texts := make([]string, params.Len())
	abbreviated := false
	for i := range texts {
		constraint := types.Unalias(params.At(i).Constraint())
		iface, anonymous := constraint.(*types.Interface)
		if !anonymous {
			var abbr bool
			texts[i], abbr = s.canonicalType(constraint)
			abbreviated = abbreviated || abbr
			continue
		}
		methods, m := s.interfaceMethods(iface)
		elements, e := s.interfaceTypeSet(iface)
		texts[i] = "interface{" + strings.Join(append(methods, elements...), "; ") + "}"
		abbreviated = abbreviated || m+e > 0
	}
	return "[" + strings.Join(texts, ", ") + "]", abbreviated
}

// fillFieldTypeRefs는 필드 정점마다 선언 타입이 이름 부른 모듈 타입 정점을 싣는다(graph.Vertex.TypeRefs). 타입
// 정점이 모두 만들어진 뒤여야 앞에서 뒤쪽 타입을 가리키는 필드도 이어진다. 필드 객체마다 읽으므로 선언을
// 공유하는 필드(type T2 T1)와 제네릭 인스턴스로 정의한 타입의 필드(type H G[X])도 자기 타입 그대로다.
func (h *harvester) fillFieldTypeRefs() {
	refs := map[string][]string{}
	for obj, ids := range h.fieldIDs {
		var named []string
		for _, tn := range namedInType(obj.Type()) {
			if tn.Pkg() == nil || !isPackageLevel(tn) {
				continue
			}
			if id := h.id(tn); h.vertices[id] {
				named = append(named, id)
			}
		}
		for _, id := range ids {
			refs[id] = append(refs[id], named...) // 테스트 변형은 같은 필드를 다른 객체로 다시 싣는다
		}
	}
	for i := range h.doc.Vertices {
		if v := &h.doc.Vertices[i]; v.Kind == graph.KindField && len(refs[v.ID]) > 0 {
			sort.Strings(refs[v.ID])
			v.TypeRefs = uniqueSorted(refs[v.ID])
		}
	}
}

// namedInType은 타입 표현이 직접 이름 부르는 타입 이름들이다. 명명 타입과 별칭에서 멈추되 타입 인자로는 내려간다.
// 재귀 대신 스택이다(cycles 자기 분석) — 방문 집합은 별칭 사슬의 지수적 중복을 막는다.
func namedInType(root types.Type) []*types.TypeName {
	var out []*types.TypeName
	seen := map[types.Type]bool{}
	stack := []types.Type{root}
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t == nil || seen[t] {
			continue
		}
		seen[t] = true
		switch u := t.(type) {
		case *types.Named:
			out = append(out, u.Obj())
		case *types.Alias:
			out = append(out, u.Obj())
		}
		stack = append(stack, namedComponents(t)...)
	}
	return out
}

// namedComponents는 타입 표현의 바로 아래 타입들이다. typeComponents와 달리 별칭을 풀지 않고 타입 인자만 보며,
// 인터페이스의 임베드 원소와 유니언 항도 담는다 — 선언이 이름 부른 것을 그대로 옮기기 위해서다.
func namedComponents(t types.Type) []types.Type {
	switch u := t.(type) {
	case *types.Alias:
		return typeListTypes(u.TypeArgs())
	case *types.Interface:
		out := methodSignatures(u)
		for i := range u.NumEmbeddeds() {
			out = append(out, u.EmbeddedType(i))
		}
		return out
	case *types.Union:
		out := make([]types.Type, u.Len())
		for i := range out {
			out[i] = u.Term(i).Type()
		}
		return out
	}
	return typeComponents(t)
}
