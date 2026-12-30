// 접두사를 떼지 않고 다른 라우터에 올린 라우터(`outer.Handle("/v1/", inner)`)의 경로 — 바깥 라우터가 넘겨주는 것만 남긴다.
package source

import (
	"fmt"
	"slices"
	"strings"
)

// outerMount는 등록의 경로를 거르는 바깥 등록 하나다. rest는 그 등록을 받은 라우터부터 꼭대기까지의 사슬이다.
type outerMount struct {
	reg  registration
	rest nodeChain
}

// outerMounts는 사슬에서 요청 경로를 바꾸지 않고 넘겨받는 간선들의 바깥 등록이다.
func (s *routeScan) outerMounts(chain nodeChain) []outerMount {
	var out []outerMount
	for i, e := range chain.edges {
		if e.kind == edgePass && e.outer > 0 {
			out = append(out, outerMount{reg: s.flow.regs[e.outer-1], rest: nodeChain{edges: chain.edges[i+1:], top: chain.top, tree: chain.tree}})
		}
	}
	return out
}

// mountKey는 라우터를 다른 라우터에 올린 뒤의 사슬을 가르는 키다. 같은 라우터를 여러 곳에 올리면 자리마다 닿는 경로가
// 달라, 어느 핸들러가 요청을 받는지는 같은 자리의 등록끼리만 견준다.
func (c nodeChain) mountKey() string {
	var b strings.Builder
	for _, e := range c.edges {
		if b.Len() > 0 || e.kind == edgePass || e.kind == edgeStrip {
			fmt.Fprintf(&b, "%d:%d:%d:%q;", e.kind, e.parent, e.outer, e.prefix)
		}
	}
	return b.String()
}

// throughMounts는 바깥 등록이 모두 넘겨주는 템플릿만 남긴다. `/v1/`에 올린 라우터의 `/list`에는 요청이 닿지 않으므로 내지
// 않고, 안쪽의 더 넓은 catch-all(`/{**}`)은 바깥이 넘겨주는 범위(`/v1/{**}`)로 좁힌다.
func (s *routeScan) throughMounts(ctx routeContext, shapes []contextShape) []contextShape {
	if ctx.anchor != "root" {
		return shapes
	}
	for _, mount := range ctx.outer {
		passed, ok := s.passedShapes(mount)
		if !ok {
			continue
		}
		var kept []contextShape
		for _, cs := range shapes {
			kept = append(kept, narrowed(cs, passed, ctx.fw == fwEcho)...)
		}
		shapes = kept
	}
	return withoutOrphanPrefixes(shapes)
}

// withoutOrphanPrefixes는 catch-all 본체가 좁혀져 짝을 잃은 접두사 선언(`/{**}`의 `/`)을 좁혀진 정확 경로로 바꾼다 — 짝 없는
// 접두사 선언은 계약 위반이라 문서 전체가 거부된다.
func withoutOrphanPrefixes(shapes []contextShape) []contextShape {
	for i := range shapes {
		if shapes[i].shape.catchAllPrefix && !slices.ContainsFunc(shapes, func(cs contextShape) bool {
			return cs.shape.template() == catchAllTemplate(shapes[i].shape.template())
		}) {
			shapes[i].shape.catchAllPrefix, shapes[i].narrowed = false, true
		}
	}
	return shapes
}

// catchAllTemplate은 접두사 선언의 원본 템플릿이다.
func catchAllTemplate(prefix string) string {
	return strings.TrimSuffix(prefix, "/") + "/{**}"
}

// passedShapes는 바깥 등록이 넘겨주는 전체 경로의 템플릿들이다. 패턴이 상수가 아니거나 템플릿으로 다 적을 수 없으면 모른다(false).
func (s *routeScan) passedShapes(mount outerMount) ([]routeShape, bool) {
	r := mount.reg
	pattern, _, ok := s.registrationPattern(r)
	if !ok || r.spec.fw == fwEcho { // echo의 끝 파라미터는 나머지 경로 전체를 받기도 한다
		return nil, false
	}
	ctx := s.applyChain(r.spec.fw, initialPatterns(r, pattern), mount.rest)
	if ctx.anchor != "root" {
		return nil, false
	}
	var out []routeShape
	for _, mp := range ctx.patterns {
		parsed, _, _, ok := s.parsePattern(ctx.fw, mp.pattern)
		if !ok || parsed.dynamic || parsed.anySuffixUnder != "" {
			return nil, false
		}
		for _, shape := range parsed.shapes {
			out = append(out, withStrips(shape, ctx.strips))
		}
	}
	return out, len(out) > 0
}

// narrowed는 안쪽 템플릿 가운데 바깥 템플릿들이 넘겨주는 부분이다. 바깥이 안쪽을 다 넘겨주면 그대로 두고, 아니면 겹치는
// 바깥 템플릿마다 그 교집합으로 바꾼다. echo의 끝 파라미터는 자식 노드가 없으면 나머지 경로 전체를 받는다 — 좁히지 않고,
// 그렇게만 겹치면 표시해 두어 자식이 없는지 다 본 뒤에 정한다(finish).
func narrowed(cs contextShape, passed []routeShape, echo bool) []contextShape {
	if echo && cs.leafPrefix != "" {
		return throughLeaf(cs, passed)
	}
	var out []contextShape
	for _, outer := range passed {
		if !segmentsOverlap(cs.shape.segments, outer.segments) {
			continue
		}
		next := cs
		next.shape = intersected(cs.shape, outer)
		switch template := next.shape.template(); {
		case template == cs.shape.template():
			return []contextShape{cs}
		case !slices.ContainsFunc(out, func(o contextShape) bool { return o.shape.template() == template }):
			next.shape.variant, next.narrowed = false, true
			out = append(out, next)
		}
	}
	return out
}

// throughLeaf는 echo의 끝 파라미터 템플릿이 바깥 템플릿을 거쳐 닿는지 본다.
func throughLeaf(cs contextShape, passed []routeShape) []contextShape {
	n := len(cs.shape.segments)
	for _, outer := range passed {
		if segmentsOverlap(cs.shape.segments, outer.segments) {
			return []contextShape{cs}
		}
		cs.leafOnly = cs.leafOnly || (len(outer.segments) > n && segmentsOverlap(cs.shape.segments, outer.segments[:n]))
	}
	if cs.leafOnly {
		return []contextShape{cs}
	}
	return nil
}

// intersected는 겹치는 두 템플릿이 함께 받는 템플릿이다. 자리마다 더 좁은 쪽을 고르고, 제약은 고른 쪽의 것을 싣는다.
func intersected(inner, outer routeShape) routeShape {
	out := inner
	out.segments, out.constraints = nil, nil
	take := func(from routeShape, start, end int) {
		out.segments = append(out.segments, from.segments[start:end]...)
		for _, c := range from.constraints {
			if c.Segment >= start && c.Segment < end {
				out.constraints = append(out.constraints, c)
			}
		}
	}
	for i := range inner.segments {
		switch {
		case i >= len(outer.segments): // 끝 슬래시만 다른 겹침이다 — 앞자리만 좁히면 바깥보다 넓은 템플릿이 된다
			return inner
		case outer.segments[i].kind == segCatchAll:
			take(inner, i, len(inner.segments))
			return out
		case inner.segments[i].kind == segCatchAll:
			take(outer, i, len(outer.segments))
			return out
		case segmentRank[outer.segments[i].kind] > segmentRank[inner.segments[i].kind]:
			take(outer, i, i+1)
		default:
			take(inner, i, i+1)
		}
	}
	return out
}

// mountedFacts는 바깥 등록을 거친 선언을 자리(인스턴스와 마운트)별로 모은 것이다. 경로를 좁히면 원래 더 구체적인 등록과 같은
// 경로가 되어 둘 다 처리자로 보이므로, 같은 자리의 선언끼리 견준다.
type mountedFacts struct {
	sites map[string][]pendingFact
	// echoLeaf는 선언이 나머지 경로 전체를 받는 echo 끝 파라미터인지다.
	echoLeaf func(pendingFact) bool
}

// newMountedFacts는 바깥 등록을 거친 선언만 모은다.
func newMountedFacts(pending []pendingFact, echoLeaf func(pendingFact) bool) mountedFacts {
	m := mountedFacts{sites: map[string][]pendingFact{}, echoLeaf: echoLeaf}
	for _, pf := range pending {
		if pf.mount != "" && (!pf.shape.leafOnly || echoLeaf(pf)) {
			m.sites[pf.site()] = append(m.sites[pf.site()], pf)
		}
	}
	return m
}

// site는 선언이 놓인 자리의 키다.
func (pf pendingFact) site() string { return pf.instance + "|" + pf.mount }

// shadowed는 좁힌 선언의 경로를 같은 자리의 더 구체적인 등록이 모두 받는지 본다. 파라미터 제약이 있으면 일부만 받을 수 있어
// 템플릿과 제약이 같을 때만 그렇다고 본다.
func (m mountedFacts) shadowed(pf pendingFact) bool {
	return pf.shape.narrowed && slices.ContainsFunc(m.sites[pf.site()], func(other pendingFact) bool {
		if other.fact.Method != pf.fact.Method && other.fact.Method != "ANY" || !moreSpecific(other.shape.origin, pf.shape.origin) {
			return false
		}
		if len(other.fact.ParamConstraints) > 0 {
			return other.fact.Channel == pf.fact.Channel && slices.Equal(other.fact.ParamConstraints, pf.fact.ParamConstraints)
		}
		return segmentsCover(other.shape.shape.segments, pf.shape.shape.segments, m.echoLeaf(other))
	})
}

// segmentRank는 라우터가 고르는 순서다: 리터럴, 접두사가 있는 파라미터, 파라미터, catch-all.
var segmentRank = map[string]int{segLiteral: 3, segPartial: 2, segParam: 1, segCatchAll: 0}

// moreSpecific은 같은 경로를 받는 두 등록 가운데 a가 먼저인지 본다. ServeMux가 충돌 없이 받아들이는 패턴과 chi·gin·echo의
// 트리 탐색은 모두 왼쪽 세그먼트부터 견준 순서와 같다.
func moreSpecific(a, b []templateSegment) bool {
	for i := range min(len(a), len(b)) {
		if ra, rb := segmentRank[a[i].kind], segmentRank[b[i].kind]; ra != rb {
			return ra > rb
		}
	}
	return len(a) < len(b) // 남은 것은 빈 나머지를 받는 catch-all이다
}

// segmentsCover는 템플릿 a가 b의 모든 경로를 받는지 본다. 증명하지 못하면 거짓이다. leaf면 a의 끝 파라미터가 나머지 경로 전체를
// 받는다.
func segmentsCover(a, b []templateSegment, leaf bool) bool {
	for i, seg := range a {
		switch {
		case i >= len(b):
			return false
		case seg.kind == segCatchAll:
			return true
		case b[i].kind == segCatchAll, segmentRank[b[i].kind] < segmentRank[seg.kind], !segmentMeets(seg, b[i]):
			return false
		case seg.kind == segPartial && b[i].kind == segPartial && seg != b[i]:
			return false
		}
	}
	return len(a) == len(b) || (leaf && len(b) > len(a))
}

// segmentsOverlap은 두 템플릿이 함께 받는 경로가 있을 수 있는지 본다. 증명하지 못하면 참이다.
func segmentsOverlap(a, b []templateSegment) bool {
	for i := 0; ; i++ {
		switch {
		case i == len(a) || i == len(b):
			rest := append(append([]templateSegment(nil), a[i:]...), b[i:]...)
			// 끝 슬래시 하나는 라우터가 리다이렉트로 잇기도 하고, catch-all은 빈 나머지도 받는다.
			return len(rest) == 0 || (len(rest) == 1 && (rest[0].kind == segCatchAll || rest[0].value == "" && rest[0].kind == segLiteral))
		case a[i].kind == segCatchAll || b[i].kind == segCatchAll:
			return true
		case !segmentMeets(a[i], b[i]):
			return false
		}
	}
}

// segmentMeets는 두 세그먼트가 같은 값을 받을 수 있는지 본다. 파라미터는 빈 값(끝 슬래시 뒤)을 받지 않는다 — 받는 자리는
// 빈 값 변형이 따로 있다.
func segmentMeets(a, b templateSegment) bool {
	if a.kind != segLiteral {
		a, b = b, a
	}
	switch {
	case a.kind != segLiteral:
		return true
	case b.kind == segParam:
		return a.value != ""
	case b.kind == segLiteral:
		return a.value == b.value
	}
	return strings.HasPrefix(a.value, b.prefix) && strings.HasSuffix(a.value, b.suffix)
}
