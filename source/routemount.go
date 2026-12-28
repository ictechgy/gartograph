// 접두사를 떼지 않고 다른 라우터에 올린 라우터(`outer.Handle("/v1/", inner)`)의 경로 — 바깥 라우터가 넘겨주는 것만 남긴다.
package source

import (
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
			kept = append(kept, narrowed(cs, passed)...)
		}
		shapes = kept
	}
	return shapes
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

// narrowed는 안쪽 템플릿 가운데 바깥 템플릿들이 넘겨주는 부분이다. 겹치면 안쪽을 그대로 두고, 안쪽이 더 넓은 catch-all이면
// 겹치는 바깥 템플릿마다 그 범위로 바꾼다.
func narrowed(cs contextShape, passed []routeShape) []contextShape {
	var wider []contextShape
	for _, outer := range passed {
		if !segmentsOverlap(cs.shape.segments, outer.segments) {
			continue
		}
		at := len(cs.shape.segments) - 1
		if !cs.shape.endsWithCatchAll() || len(outer.segments) <= at || outer.segments[at].kind == segCatchAll {
			return []contextShape{cs}
		}
		next := cs
		next.shape.segments = append(append([]templateSegment(nil), cs.shape.segments[:at]...), outer.segments[at:]...)
		next.shape.constraints = append([]paramConstraint(nil), cs.shape.constraints...)
		for _, c := range outer.constraints {
			if c.Segment >= at {
				next.shape.constraints = append(next.shape.constraints, c)
			}
		}
		next.shape.variant = outer.variant
		wider = append(wider, next)
	}
	return wider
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

// segmentMeets는 두 세그먼트가 같은 값을 받을 수 있는지 본다.
func segmentMeets(a, b templateSegment) bool {
	if a.kind != segLiteral {
		a, b = b, a
	}
	switch {
	case a.kind != segLiteral || b.kind == segParam:
		return true
	case b.kind == segLiteral:
		return a.value == b.value
	}
	return strings.HasPrefix(a.value, b.prefix) && strings.HasSuffix(a.value, b.suffix)
}
