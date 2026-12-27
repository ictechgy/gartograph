// 별칭과 포인터 타입의 형태를 견줄 수 있게 맞추기 — 그 형태를 적은 정도가 다른 문서끼리의 diff.
//
// `type T = inner`의 정점이 무엇을 적었는지는 문서를 만든 버전마다 다르다: 표기만 적은 것, 인터페이스의 메서드까지 적은 것,
// 가리키는 타입의 종류와 필드까지 적은 것(aliasShapes), 포인터가 가리키는 타입까지 적은 것(pointeeShapes)이 있다. 문서
// 전체의 표시만 보면 두 문서가 다 아는 정점의 변경을 버리거나, 한쪽이 몰랐던 것을 바뀐 것으로 적는다. 그래서 정점
// 짝마다 양쪽이 다 적은 것만 견주고, 한쪽만 적은 것은 양쪽에서 뗀 뒤 견주지 못했다고 알린다.
package analysis

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ictechgy/gartograph/graph"
)

// alignShapes는 별칭과 포인터 타입의 정점을 두 문서가 다 아는 형태로 맞춘 문서들이다. 떼어 낸 것이 있으면 노트로 적는다.
func alignShapes(d *Diff, old, new *graph.Document) (*graph.Document, *graph.Document) {
	exact := old.PointeeShapes && new.PointeeShapes
	oldCopy, newCopy := *old, *new
	oldCopy.Vertices, newCopy.Vertices = slices.Clone(old.Vertices), slices.Clone(new.Vertices)
	newV := indexVertices(&newCopy)
	aliases, pointees := false, false
	for key, ov := range indexVertices(&oldCopy) {
		nv := newV[key]
		if nv == nil || ov.Kind != graph.KindType || nv.Kind != graph.KindType {
			continue
		}
		pointees = pointees || (ov.Signature == nv.Signature && ov.Underlying == nv.Underlying &&
			(ov.PointeeMethods == nil) != (nv.PointeeMethods == nil))
		if exact {
			continue
		}
		ov.Alias, nv.Alias = isAlias(&oldCopy, ov), isAlias(&newCopy, nv)
		targets := ov.Alias || nv.Alias || ov.Underlying != "" || nv.Underlying != ""
		if targets && !(knowsShape(&oldCopy, ov) && knowsShape(&newCopy, nv)) && !provesKindChange(ov, nv) {
			o, n := dropShape(ov), dropShape(nv)
			aliases = aliases || o || n
		}
		pointees = pointees || ov.Pointee != nv.Pointee
		ov.Pointee, nv.Pointee = "", ""
	}
	switch {
	case aliases:
		d.Notes = append(d.Notes, "one document lacks the shapes behind type aliases (aliasShapes) — fields, methods, and "+
			"kinds that an alias or pointer type gained or lost through its target were not compared; re-harvest both to compare them")
	case pointees:
		d.Notes = append(d.Notes, "one document lacks the types behind pointers (pointeeShapes) — changes to the type that "+
			"an alias or pointer type points to were not compared; re-harvest both to compare them")
	}
	return &oldCopy, &newCopy
}

// isAlias는 type 정점이 별칭 선언인지 본다. 표시(Alias)를 싣지 않던 문서에서는 표기로 가린다.
func isAlias(d *graph.Document, v *graph.Vertex) bool {
	return v.Alias || (!d.AliasShapes && isAliasText(v.Signature))
}

// knowsShape는 정점이 밑 타입의 형태를 적었는지 본다. aliasShapes가 없는 문서는 별칭이 인터페이스일 때만 적었거나 아예 적지
// 않았고, 어느 쪽인지 표시가 없다 — 적은 것이 없으면 모르는 것이다.
func knowsShape(d *graph.Document, v *graph.Vertex) bool {
	return d.AliasShapes || v.Struct || v.Interface || len(v.Fields) > 0
}

// provesKindChange는 형태를 다 적지 않은 문서가 끼어도 한쪽은 인터페이스이고 한쪽은 구체 타입임이 증명되는지 본다. 인터페이스의
// 메서드는 어느 버전에서도 MethodSet에 적지 않으므로, MethodSet이 있으면 구체 타입이다.
func provesKindChange(ov, nv *graph.Vertex) bool {
	concrete := func(v *graph.Vertex) bool {
		return !v.Interface && (v.Struct || v.Underlying != "" || len(v.Fields) > 0 || len(v.MethodSet) > 0)
	}
	return ov.Interface && concrete(nv) || nv.Interface && concrete(ov)
}

// dropShape는 정점에서 밑 타입의 형태를 떼고, 뗀 것이 있는지를 돌려준다. *T에서 고르는 메서드 집합(MethodSet)은 옛 문서도
// 실으므로 남긴다.
func dropShape(v *graph.Vertex) bool {
	found := v.Struct || v.Interface || v.Underlying != "" || v.Pointee != "" || len(v.Fields) > 0
	v.Struct, v.Interface, v.Underlying, v.Pointee = false, false, "", ""
	v.Fields, v.Embedded, v.Promoted, v.Methods, v.TypeSet = nil, nil, nil, nil, nil
	return found
}

// constraintToken은 표기의 대괄호와, 대괄호가 들 수 있는 문자열 리터럴(struct 태그)이다. 상한을 넘어 줄인 표기는 리터럴이나
// 괄호 가운데서 잘리고 해시로 끝나므로 먼저 찾는다.
var constraintToken = regexp.MustCompile(`(` + `(?:"(?:[^"\\]|\\.)*?|` + "`[^`]*?" + `)?` + regexp.QuoteMeta(graph.SpellingDigestMarker) + `[0-9a-f]{64})|` +
	`"(?:[^"\\]|\\.)*"|` + "`[^`]*`" + `|[\[\]]`)

// isAliasText는 type 정점의 표기가 별칭의 것(`= 타입`, 제네릭이면 `[제약]= 타입`)인지 본다. 맨 앞 제약 목록이 닫힌 바로 뒤만
// 본다 — 제약 안의 태그에도 `]= `가 들 수 있다.
func isAliasText(signature string) bool {
	if !strings.HasPrefix(signature, "[") {
		return strings.HasPrefix(signature, "= ")
	}
	depth := 0
	for _, m := range constraintToken.FindAllStringSubmatchIndex(signature, -1) {
		switch {
		case m[2] >= 0:
			depth = 1 // 줄인 표기는 제약 하나이므로 그 끝은 제약 목록 바로 안이다
		case signature[m[0]] == '[':
			depth++
		case signature[m[0]] == ']':
			depth--
		}
		if depth == 0 {
			return strings.HasPrefix(signature[m[1]:], "= ")
		}
	}
	return false
}
