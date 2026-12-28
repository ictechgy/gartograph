// 공개 API 비교(diff)와 필드 순회(--type-edges members)의 재료가 되는 정점 사실.
//
// 간선은 모듈 안 타입만 가리키고 필드 표기는 별칭을 푼 문자열이라, `func F(int)`가 `func F(string)`이 된 변경과
// `User Alias` 필드가 Alias를 이름 부른다는 사실이 둘 다 보이지 않는다. go/types에서 직접 읽어 싣는다.
package source

import (
	"go/ast"
	"go/types"
	"sort"
	"strings"

	"github.com/ictechgy/gartograph/graph"
	"golang.org/x/tools/go/packages"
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

// comparableValues는 타입의 값을 `==`로 견주고 맵 키로 쓸 수 있는지 본다. 제네릭 타입은 비교할 수 있는 타입 인자를 넣어
// 본다 — 원형 그대로 보면 `T any` 필드 하나로 늘 거짓이라, `v T`가 `v []T`가 된 변경이 보이지 않는다.
func comparableValues(t types.Type) bool {
	if types.IsInterface(t) {
		return true
	}
	if named, ok := types.Unalias(t).(*types.Named); ok && named.TypeParams().Len() > 0 && named.TypeArgs().Len() == 0 {
		args := make([]types.Type, named.TypeParams().Len())
		for i := range args {
			args[i] = types.Typ[types.Int]
		}
		if inst, err := types.Instantiate(nil, named, args, false); err == nil {
			t = inst
		}
	}
	return types.Comparable(t)
}

// promotedMembers는 struct 타입 t가 임베드 필드에서 승격해 내보내는 공개 필드·메서드다(graph.Vertex.Promoted). 가려졌거나
// 모호한 이름은 go/types의 선택 규칙대로 빠진다. 축약한 항목 수도 돌려준다.
func (s *typeSpeller) promotedMembers(t types.Type, st *types.Struct) ([]string, int) {
	var methods []string
	abbreviated := 0
	for _, m := range exportedMethods(t) {
		if m.promoted {
			text, abbr := s.setEntry(m)
			methods = append(methods, text)
			if abbr {
				abbreviated++
			}
		}
	}
	fields, n := s.selectedFields(t, embeddedFieldNames(st), 2)
	out := append(methods, fields...)
	sort.Strings(out)
	return out, abbreviated + n
}

// selectedFields는 타입 t의 값에서 이름으로 고르는 필드 가운데 depth단계 이상 들어간 것의 "이름:타입"이다(1이면 자기 필드
// 부터). 축약한 항목 수도 돌려준다.
func (s *typeSpeller) selectedFields(t types.Type, names []string, depth int) ([]string, int) {
	var out []string
	abbreviated := 0
	for _, name := range names {
		obj, index, _ := types.LookupFieldOrMethod(t, true, nil, name)
		field, ok := obj.(*types.Var)
		if !ok || len(index) < depth {
			continue
		}
		text, abbr := s.canonicalType(field.Type())
		out = append(out, field.Name()+":"+text)
		if abbr {
			abbreviated++
		}
	}
	return out, abbreviated
}

// fillPointerShape는 이름 있는 타입을 가리키는 포인터 타입 t의 밑 종류와, struct를 가리킬 때 `t.X`로 고르는 공개 필드를
// 채운다. 표기는 `*inner`뿐이라 비공개 inner가 필드를 잃어도 같다. 별칭의 표기는 포인터 타입의 이름(`= inner`)뿐일 수도 있어
// 그때는 포인터의 표기도 적는다. 축약한 항목 수를 돌려준다.
func (s *typeSpeller) fillPointerShape(v *graph.Vertex, t types.Type, ptr *types.Pointer) int {
	pointee, count := s.pointee(v, t, ptr)
	v.Pointee = pointee
	named, ok := types.Unalias(ptr.Elem()).(*types.Named)
	if !ok {
		return count
	}
	return count + s.fillPointedShape(v, t, named)
}

// pointee는 graph.Vertex.Pointee의 값과 축약한 항목 수(0 또는 1)다.
func (s *typeSpeller) pointee(v *graph.Vertex, t types.Type, ptr *types.Pointer) (string, int) {
	var parts []string
	shortened := false
	if _, named := t.(*types.Named); named && v.Alias {
		text, abbr := s.canonicalType(ptr)
		parts, shortened = append(parts, text), abbr
	}
	if _, named := types.Unalias(ptr.Elem()).(*types.Named); named {
		if iface, ok := ptr.Elem().Underlying().(*types.Interface); ok {
			methods, m := s.interfaceMethods(iface)
			elements, e := s.interfaceTypeSet(iface)
			parts = append(parts, "*interface{"+strings.Join(append(methods, elements...), "; ")+"}")
			shortened = shortened || m+e > 0
		}
	}
	if shortened {
		return strings.Join(parts, " "), 1
	}
	return strings.Join(parts, " "), 0
}

// fillPointedShape는 포인터 타입 t가 가리키는 이름 있는 타입의 밑 종류와 공개 필드, 역참조해 부르는 메서드를 채운다. 바로
// 적은 포인터(`= *elem`)의 메서드는 MethodSet에 있다. 축약한 항목 수를 돌려준다.
func (s *typeSpeller) fillPointedShape(v *graph.Vertex, t types.Type, named *types.Named) int {
	methods := 0
	if _, defined := t.(*types.Named); defined && !types.IsInterface(named) {
		v.PointeeMethods, methods = s.methodEntries(named)
	}
	return methods + s.fillPointedKind(v, t, named)
}

// fillPointedKind는 포인터 타입 t가 가리키는 이름 있는 타입의 밑 종류와 공개 필드를 채운다.
func (s *typeSpeller) fillPointedKind(v *graph.Vertex, t types.Type, named *types.Named) int {
	switch u := named.Underlying().(type) {
	case *types.Interface:
		v.Underlying = "*interface"
	case *types.Struct:
		v.Underlying = "*struct"
		names := embeddedFieldNames(u)
		for i := range u.NumFields() {
			if f := u.Field(i); f.Exported() {
				names = append(names, f.Name())
			}
		}
		var abbreviated int
		v.Promoted, abbreviated = s.selectedFields(t, uniqueSorted(names), 1)
		return abbreviated
	default:
		text, abbr := s.canonicalType(u)
		v.Underlying = "*" + text
		if abbr {
			return 1
		}
	}
	return 0
}

// exportedMethod는 메서드 집합의 공개 메서드 하나다. pointer는 *T에만 있다는 표시다.
type exportedMethod struct {
	fn                *types.Func
	promoted, pointer bool
}

// exportedMethods는 T와 *T의 메서드 집합에 있는 공개 메서드들이다. 가려졌거나 모호한 이름은 go/types의 규칙대로 빠진다.
// 포인터 타입(`type T = *inner`)은 자기 집합이 전부다 — 포인터를 한 단계 더 씌운 집합은 비어 있다.
func exportedMethods(t types.Type) []exportedMethod {
	var out []exportedMethod
	value := types.NewMethodSet(t)
	all := value
	if _, isPointer := t.Underlying().(*types.Pointer); !isPointer {
		all = types.NewMethodSet(types.NewPointer(t))
	}
	for sel := range all.Methods() {
		if fn, ok := sel.Obj().(*types.Func); ok && fn.Exported() {
			out = append(out, exportedMethod{fn: fn, promoted: len(sel.Index()) > 1, pointer: value.Lookup(fn.Pkg(), fn.Name()) == nil})
		}
	}
	return out
}

// setEntry는 메서드 집합의 항목 표기다. *T에만 있는 메서드에는 표지를 붙인다.
func (s *typeSpeller) setEntry(m exportedMethod) (string, bool) {
	text, abbr := s.methodEntry(m.fn)
	if m.pointer {
		text = graph.PointerMethodMark + text
	}
	return text, abbr
}

// methodSet은 타입의 공개 메서드 집합이다(graph.Vertex.MethodSet). 별칭은 가리키는 타입의 집합이고, 인터페이스는
// Methods가 따로 담는다. 축약한 항목 수도 돌려준다.
func (s *typeSpeller) methodSet(tn *types.TypeName) ([]string, int) {
	if types.IsInterface(tn.Type()) {
		return nil, 0
	}
	out, abbreviated := s.methodEntries(types.Unalias(tn.Type()))
	if len(out) == 0 {
		return nil, 0
	}
	return out, abbreviated
}

// methodEntries는 구체 타입 t의 공개 메서드 집합의 표기(없으면 빈 목록)와 축약한 항목 수다.
func (s *typeSpeller) methodEntries(t types.Type) ([]string, int) {
	out := []string{}
	abbreviated := 0
	for _, m := range exportedMethods(t) {
		text, abbr := s.setEntry(m)
		out = append(out, text)
		if abbr {
			abbreviated++
		}
	}
	sort.Strings(out)
	return out, abbreviated
}

// embeddedFieldNames는 임베드한 struct들(여러 단계 포함)이 선언한 공개 필드의 이름이다.
func embeddedFieldNames(root *types.Struct) []string {
	names := map[string]bool{}
	seen := map[*types.Struct]bool{}
	for queue := []*types.Struct{root}; len(queue) > 0; queue = queue[1:] {
		st := queue[0]
		if seen[st] {
			continue
		}
		seen[st] = true
		for i := range st.NumFields() {
			field := st.Field(i)
			if st != root && field.Exported() {
				names[field.Name()] = true
			}
			if inner, ok := derefStruct(field.Type()); ok && field.Embedded() {
				queue = append(queue, inner)
			}
		}
	}
	return sortedKeys(names)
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
// 공유하는 필드(type T2 T1)와 제네릭 인스턴스로 정의한 타입의 필드(type H G[X])도 자기 타입 그대로다. 배열 길이는
// go/types가 숫자로 계산해 버리므로 `[len(Row{})]byte`가 이름 부른 심볼은 선언 식에서 따로 읽는다.
func (h *harvester) fillFieldTypeRefs(pkgs []*packages.Package) {
	declared := fieldDeclarationUses(pkgs)
	refs := map[string][]string{}
	for obj, ids := range h.fieldIDs {
		var used []types.Object
		for _, tn := range namedInType(obj.Type()) {
			used = append(used, tn)
		}
		if field, ok := obj.(*types.Var); ok {
			used = append(used, declared[field.Origin()]...)
		}
		var named []string
		for _, o := range used {
			if o.Pkg() == nil || !isPackageLevel(o) {
				continue
			}
			if id := h.id(o); h.vertices[id] {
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

// fieldDeclarationUses는 struct 필드마다 선언의 타입 식이 이름 부른 객체들이다(필드 이름을 여럿 둔 선언은 이름마다).
func fieldDeclarationUses(pkgs []*packages.Package) map[*types.Var][]types.Object {
	out := map[*types.Var][]types.Object{}
	for _, p := range pkgs {
		if p.TypesInfo == nil {
			continue
		}
		for _, file := range p.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				if st, ok := n.(*ast.StructType); ok {
					for _, field := range st.Fields.List {
						used := usedObjects(p.TypesInfo, field.Type)
						for _, v := range declaredFields(p.TypesInfo, field) {
							out[v] = used
						}
					}
				}
				return true
			})
		}
	}
	return out
}

// usedObjects는 식이 이름 부른 객체들이다.
func usedObjects(info *types.Info, expr ast.Expr) []types.Object {
	var out []types.Object
	ast.Inspect(expr, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && info.Uses[id] != nil {
			out = append(out, info.Uses[id])
		}
		return true
	})
	return out
}

// declaredFields는 필드 선언 하나가 만드는 필드 객체들이다. 임베드 필드의 객체는 타입 이름 자리에 정의된다.
func declaredFields(info *types.Info, field *ast.Field) []*types.Var {
	names := field.Names
	if len(names) == 0 {
		expr := field.Type
		if star, ok := unparen(expr).(*ast.StarExpr); ok {
			expr = star.X
		}
		switch e := stripInstance(expr).(type) {
		case *ast.Ident:
			names = []*ast.Ident{e}
		case *ast.SelectorExpr:
			names = []*ast.Ident{e.Sel}
		}
	}
	var out []*types.Var
	for _, name := range names {
		if v, ok := info.Defs[name].(*types.Var); ok {
			out = append(out, v)
		}
	}
	return out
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
