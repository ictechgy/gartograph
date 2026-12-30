// 타입의 값을 `==`로 견주고 맵 키로 쓸 수 있는지 — 제네릭 타입은 어느 타입 인자에 달렸는지까지 본다.
//
// 타입 인자 하나를 골라 넣어 보면(`int`) 제약이 허용하지 않는 인자로 판정하거나(`T ~[]byte`), 인자에 따라 갈리는 변경
// (`*T` → `T`)을 놓친다. 그래서 인자를 넣지 않고 타입의 구조에서 조건을 구한다.
package source

import (
	"go/types"
	"slices"

	"github.com/ictechgy/gartograph/graph"
)

// comparability는 타입의 비교 가능성이다. never면 어떤 타입 인자로도 견줄 수 없다. 아니면 needs의 타입 파라미터에 넣은
// 인자가 모두 비교할 수 있을 때 견줄 수 있다(비면 늘 견줄 수 있다).
type comparability struct {
	never bool
	needs []*types.TypeParam
}

// fillComparability는 타입 정점에 비교 가능성 사실을 싣는다.
func fillComparability(v *graph.Vertex, tn *types.TypeName) {
	c := comparabilityOf(tn.Type())
	v.NotComparable = c.never
	if c.never {
		return
	}
	for i, p := range declaredTypeParams(tn) {
		if slices.Contains(c.needs, p) {
			v.ComparableArgs = append(v.ComparableArgs, i)
		}
	}
}

// declaredTypeParams는 타입 선언(별칭 포함)의 타입 파라미터다.
func declaredTypeParams(tn *types.TypeName) []*types.TypeParam {
	var list *types.TypeParamList
	switch t := tn.Type().(type) {
	case *types.Alias:
		list = t.TypeParams()
	case *types.Named:
		list = t.TypeParams()
	}
	return slices.Collect(list.TypeParams())
}

// comparabilityOf는 타입의 비교 가능성을 구한다. 타입 파라미터 자리의 값은 제약을 따른다: 제약이 비교할 수 있는 타입만
// 받으면 조건이 없고, 비교할 수 없는 타입만 받으면 never이며, 그 밖에는 인자에 달렸다.
func comparabilityOf(t types.Type) comparability {
	out := comparedParts(t)
	if out.never {
		return out
	}
	excluded := excludedParams(out.needs)
	var needs []*types.TypeParam
	for _, p := range out.needs {
		if excluded[p] {
			return comparability{never: true}
		}
		if iface, ok := p.Constraint().Underlying().(*types.Interface); !ok || !iface.IsComparable() {
			needs = append(needs, p)
		}
	}
	return comparability{needs: needs}
}

// comparedParts는 `==`가 견주는 부분(struct 필드와 배열 원소를 편 것)에 비교할 수 없는 타입이 있는지와, 그 가운데 타입
// 파라미터를 구한다. 재귀 대신 작업 목록이다(cycles 자기 분석).
func comparedParts(t types.Type) comparability {
	var out comparability
	seen := map[types.Type]bool{}
	for queue := []types.Type{t}; len(queue) > 0; {
		part := types.Unalias(queue[0])
		queue = queue[1:]
		if seen[part] {
			continue
		}
		seen[part] = true
		if p, ok := part.(*types.TypeParam); ok {
			out.needs = append(out.needs, p)
			continue
		}
		switch u := part.Underlying().(type) {
		case *types.Struct:
			for field := range u.Fields() {
				queue = append(queue, field.Type())
			}
		case *types.Array:
			queue = append(queue, u.Elem())
		default:
			if !types.Comparable(part) {
				return comparability{never: true}
			}
		}
	}
	return out
}

// excludedParams는 제약이 비교할 수 없는 타입만 받는 타입 파라미터다. 제약의 항이 다른 타입 파라미터를 담을 수 있어
// (`T ~[4]E`) 바뀌지 않을 때까지 되풀이한다.
func excludedParams(params []*types.TypeParam) map[*types.TypeParam]bool {
	unions := map[*types.TypeParam][][]comparability{}
	for queue := slices.Clone(params); len(queue) > 0; queue = queue[1:] {
		p := queue[0]
		if _, ok := unions[p]; ok {
			continue
		}
		unions[p] = nil
		for _, terms := range constraintUnions(p.Constraint()) {
			parts := make([]comparability, len(terms))
			for i, term := range terms {
				parts[i] = comparedParts(term)
				queue = append(queue, parts[i].needs...)
			}
			unions[p] = append(unions[p], parts)
		}
	}
	excluded := map[*types.TypeParam]bool{}
	comparableTerm := func(c comparability) bool {
		return !c.never && !slices.ContainsFunc(c.needs, func(p *types.TypeParam) bool { return excluded[p] })
	}
	for changed := true; changed; {
		changed = false
		for p, list := range unions {
			if !excluded[p] && slices.ContainsFunc(list, func(terms []comparability) bool { return !slices.ContainsFunc(terms, comparableTerm) }) {
				excluded[p], changed = true, true
			}
		}
	}
	return excluded
}

// maxConstraintSteps는 제약 하나를 펴는 횟수의 상한이다. 유니언 속 인터페이스는 곱으로 늘고 잘못된 선언은 자기를 임베드한다.
// 넘으면 남은 원소를 빼며, 그만큼 덜 단정할 뿐이다.
const maxConstraintSteps = 256

// constraintUnions는 제약의 타입 집합을 담는 항 목록들이다. 집합은 임베드한 원소의 교집합이라 목록마다 집합 전체를 담는다.
// 목록 속 인터페이스는 그 원소마다 바꿔 넣어 펴고, 원소가 없어 어떤 타입이든 받을 수 있으면 목록을 뺀다.
func constraintUnions(constraint types.Type) [][]types.Type {
	var out [][]types.Type
	queue := [][]types.Type{{constraint}}
	for step := 0; len(queue) > 0 && step < maxConstraintSteps; step++ {
		terms := queue[0]
		queue = queue[1:]
		at := slices.IndexFunc(terms, func(t types.Type) bool { return types.IsInterface(t) && !isTypeParam(t) })
		if at < 0 {
			out = append(out, terms)
			continue
		}
		for element := range terms[at].Underlying().(*types.Interface).EmbeddedTypes() {
			next := slices.Clone(terms[:at])
			if union, ok := types.Unalias(element).(*types.Union); ok {
				for term := range union.Terms() {
					next = append(next, term.Type())
				}
			} else {
				next = append(next, element)
			}
			queue = append(queue, append(next, terms[at+1:]...))
		}
	}
	return out
}

// isTypeParam은 타입이 타입 파라미터인지 본다.
func isTypeParam(t types.Type) bool {
	_, ok := types.Unalias(t).(*types.TypeParam)
	return ok
}
