// 모듈 밖 함수가 인터페이스로 받은 값에 부르는 메서드 — `fmt.Print(label(b))`는 label의 String을 부르고, 그 메서드가 b를
// 고칠 수 있다.
//
// 표준 라이브러리는 값이 실제로 가진 메서드만 부른다. 값으로 넘긴 `label(b)`에 `func (*label) String()`은 부르지 않는다.
// 그래서 받는 자리의 정적 타입이 아니라 인터페이스에 든 타입의 메서드 집합을 보고, 그 메서드가 모듈 함수면 리시버로
// 잇는다 — 읽기만 하는 String은 값을 바꾸지 않는다. 무엇이 들었는지 모르면 고칠 수 있다고 본다.
package source

import (
	"go/ast"
	"go/types"
	"maps"
	"reflect"
	"strings"
)

// dynamicTypes는 식의 값(다중 결과 호출이면 index번째)이 실행할 때 가질 수 있는 구체 타입이다. 하나라도 모르면 nil 타입이
// 들어 있다. 인터페이스로 바꾸는 변환, 지역 변수에 넣은 값, 모듈 함수가 돌려주는 식을 거슬러 간다.
func (idx *valueIndex) dynamicTypes(info *types.Info, expr ast.Expr, index int) []types.Type {
	type site struct {
		info  *types.Info
		expr  ast.Expr
		index int
	}
	var out []types.Type
	seen := map[any]bool{}
	for queue := []site{{info, expr, index}}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		t := resultType(at.info.TypeOf(at.expr), at.index)
		if t != nil && !types.IsInterface(t) {
			out = append(out, t)
			continue
		}
		known := false
		switch e := unparen(at.expr).(type) {
		case *ast.TypeAssertExpr:
			queue, known = append(queue, site{at.info, e.X, 0}), true
		case *ast.Ident:
			v, ok := at.info.Uses[e].(*types.Var)
			if !ok || idx.params[v] || idx.unknown[v] || len(idx.assigns[v]) == 0 || (v.Exported() && v.Parent() == v.Pkg().Scope()) {
				break
			}
			known = true
			if seen[v] {
				break
			}
			seen[v] = true
			for _, assigned := range idx.assigns[v] {
				if assigned.expr != nil { // 값 없는 선언은 nil 인터페이스다
					queue = append(queue, site{assigned.pkg.TypesInfo, assigned.expr, max(assigned.index, 0)})
				}
			}
		case *ast.CallExpr:
			if inner := interfaceOperand(at.info, e); inner != nil && !passesTuple(at.info, e) {
				queue, known = append(queue, site{at.info, inner, 0}), true
				break
			}
			home := idx.bodyOf(at.info, e)
			if home.body == nil {
				break
			}
			known = true
			key := resultRef{fn: idx.resolveCall(at.info, e).fn, index: at.index}
			if key.fn != nil && seen[key] {
				break
			}
			seen[key] = true
			for _, ret := range functionReturns(home.body) {
				switch {
				case at.index < len(ret.Results):
					queue = append(queue, site{home.pkg.TypesInfo, ret.Results[at.index], 0})
				case len(ret.Results) == 1:
					queue = append(queue, site{home.pkg.TypesInfo, ret.Results[0], at.index})
				default:
					known = false // 이름 있는 결과의 빈 return
				}
			}
		}
		if !known {
			out = append(out, nil)
		}
	}
	return out
}

// resultType은 다중 결과의 index번째 타입이다. 결과가 하나면 그 타입 그대로다.
func resultType(t types.Type, index int) types.Type {
	tuple, ok := t.(*types.Tuple)
	if !ok {
		return t
	}
	if index >= tuple.Len() {
		return nil
	}
	return tuple.At(index).Type()
}

// bodyOf는 호출이 부르는 모듈 함수의 본문이다(없으면 영값).
func (idx *valueIndex) bodyOf(info *types.Info, call *ast.CallExpr) funcBody {
	target := idx.resolveCall(info, call)
	if target.fn == nil {
		return funcBody{}
	}
	return idx.bodies[target.fn]
}

// declares는 본문이 있는 모듈 함수인지 본다.
func (idx *valueIndex) declares(fn *types.Func) bool { return idx.bodies[fn].body != nil }

// sliceFields는 패키지가 선언한 struct 필드 가운데 바이트·룬 슬라이스인 것이다.
func sliceFields(info *types.Info) []*types.Var {
	var out []*types.Var
	for _, obj := range info.Defs {
		if v, ok := obj.(*types.Var); ok && v.IsField() && isReferenceType(v.Type()) && !isURLPointer(v.Type()) {
			out = append(out, v)
		}
	}
	return out
}

// foreignArgument는 모듈 밖 함수가 i번째 논리 인자(리시버면 -1)로 받은 값을 고칠 수 있는지 적는다. src는 그 값의 이름(없으면
// nil), operands는 그 값의 실제 타입이다. 인터페이스로 받는 인자(fmt의 `...any`, json.Marshal의 any)는 그 값과 그 안의 필드의
// 메서드를 부른다.
func (idx *valueIndex) foreignArgument(g *refGraph, fn *types.Func, i int, src any, operands []types.Type) {
	if !readsOnly(fn) {
		g.mutate(src)
		return
	}
	use, dispatches := useOf(fn, i)
	for _, t := range operands {
		if t != nil && isURLPointer(t) {
			continue // url.URL의 메서드는 값을 고치지 않는다
		}
		if writesText(fn, i) || (dispatches && t == nil) {
			g.mutate(src)
		}
		if dispatches {
			idx.heldReferences(g, use, src, t)
		}
	}
}

// methodUse는 받는 함수가 인터페이스 값에 하는 일이다.
type methodUse struct {
	// family는 부르는 메서드 묶음의 이름, methods는 그 모양이다. methods가 nil이면 가진 메서드를 다 부른다고 본다.
	family  string
	methods map[string]methodShape
	// flat은 값 안의 필드로 내려가지 않는 것(fmt의 Scan 계열), shallow는 안쪽 포인터를 주소로만 다루는 것(fmt의 출력)이다.
	flat, shallow bool
	// addresses는 포인터를 거친 값의 주소로 포인터 리시버 메서드도 부르는지(encoding/json·xml), zero는 `omitzero` 필드의 IsZero를
	// 부르는지다.
	addresses, zero bool
}

// useOf는 함수가 i번째 인자로 받은 인터페이스 값에 하는 일이다. 인터페이스로 받지 않으면 거짓이다.
func useOf(fn *types.Func, i int) (methodUse, bool) {
	t := argumentType(fn.Signature(), i)
	if t == nil || !types.IsInterface(t) {
		return methodUse{}, false
	}
	path := fn.Pkg().Path()
	iface, ok := t.Underlying().(*types.Interface)
	if !ok || !iface.Empty() {
		return methodUse{family: "all"}, true // `io.Writer`처럼 이름 있는 인터페이스로 받는 자리
	}
	switch {
	case path == "fmt" && strings.Contains(strings.ToLower(fn.Name()), "scan"):
		return methodUse{family: "scan", methods: scanMethods, flat: true}, true
	case path == "fmt" || path == "log":
		return methodUse{family: "format", methods: formatMethods, shallow: true}, true
	case path == "encoding/json":
		return methodUse{family: "json", methods: jsonMethods, addresses: true, zero: true}, true
	case path == "encoding/xml":
		return methodUse{family: "xml", methods: xmlMethods, addresses: true}, true
	case path == "log/slog":
		return methodUse{family: "slog", methods: logMethods, addresses: true, zero: true}, true
	}
	return methodUse{family: "all"}, true
}

// heldType은 인터페이스로 넘긴 값 안의 타입 하나다.
type heldType struct {
	t      types.Type
	family string
	// addressable은 포인터나 슬라이스를 거쳐 주소를 꺼낼 수 있는 자리, nested는 가장 바깥이 아닌 자리, hidden은 내보내지
	// 않은 임베드 필드라 스스로의 메서드는 불리지 않는 자리다.
	addressable, nested, hidden bool
}

// heldReferences는 인터페이스로 받은 값 src와 그 안의 필드 가운데 메서드가 불리는 것을 그 메서드의 리시버에 잇는다.
// operand가 nil이면 무엇이 들었는지 모르므로 모듈의 모든 필드가 들었을 수 있다고 본다.
func (idx *valueIndex) heldReferences(g *refGraph, use methodUse, src any, operand types.Type) {
	if operand != nil && isReferenceType(operand) {
		idx.callMethods(g, use, src, operand, false)
		return
	}
	for queue := []heldType{{t: operand, family: use.family}}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		if g.held[at] {
			continue
		}
		g.held[at] = true
		if at.t == nil || types.IsInterface(at.t) {
			idx.unknownHeld(g, use)
			continue
		}
		if !at.hidden {
			idx.callMethods(g, use, nil, at.t, at.addressable)
		}
		if use.flat {
			continue // Scan 계열은 인자 자신의 Scan만 부르고 필드로 내려가지 않는다
		}
		next := heldType{family: at.family, nested: true}
		switch u := at.t.Underlying().(type) {
		case *types.Struct:
			for j := range u.NumFields() {
				field := u.Field(j)
				if !field.Exported() && !field.Embedded() {
					continue // reflect로는 내보내지 않은 필드의 메서드를 부를 수 없다
				}
				next.t, next.addressable, next.hidden = field.Type(), at.addressable, !field.Exported()
				idx.heldField(g, use, field, u.Tag(j), next)
				if !isReferenceType(field.Type()) {
					queue = append(queue, next)
				}
			}
		case *types.Pointer:
			if !at.nested || !use.shallow {
				next.t, next.addressable = u.Elem(), use.addresses
				queue = append(queue, next)
			}
		case *types.Slice:
			next.t, next.addressable = u.Elem(), use.addresses
			queue = append(queue, next)
		case *types.Array:
			next.t, next.addressable = u.Elem(), at.addressable
			queue = append(queue, next)
		case *types.Map:
			key := next
			next.t, key.t = u.Elem(), u.Key()
			queue = append(queue, next, key)
		}
	}
}

// heldField는 struct 필드 하나의 메서드가 불리는 자리를 적는다. at은 그 필드의 자리다.
func (idx *valueIndex) heldField(g *refGraph, use methodUse, field *types.Var, tag string, at heldType) {
	if isURLPointer(at.t) {
		return
	}
	if isReferenceType(at.t) && !at.hidden {
		idx.callMethods(g, use, field.Origin(), at.t, at.addressable)
	}
	if use.zero && hasOption(tag, "omitzero") {
		zero := methodUse{family: "zero", methods: zeroMethods}
		var src any
		if isReferenceType(at.t) {
			src = field.Origin()
		}
		// 주소를 꺼낼 수 없는 값도 encoding/json이 사본의 주소로 포인터 리시버 IsZero를 부른다. 사본은 같은 배열을 가리킨다.
		idx.callMethods(g, zero, src, at.t, true)
	}
}

// hasOption은 json 태그에 이름 뒤의 선택지가 있는지 본다.
func hasOption(tag, option string) bool {
	_, options, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
	for name := range strings.SplitSeq(options, ",") {
		if name == option {
			return true
		}
	}
	return false
}

// unknownHeld는 무엇이 들었는지 모르는 인터페이스 안에 있을 수 있는 필드의 메서드가 불리는 자리를 적는다.
func (idx *valueIndex) unknownHeld(g *refGraph, use methodUse) {
	if use.flat {
		return
	}
	for _, field := range g.fields {
		if field.Exported() {
			idx.callMethods(g, use, field.Origin(), field.Type(), use.addresses)
			if use.zero {
				// 어느 struct가 들었는지 몰라 태그를 볼 수 없으므로 `omitzero`가 붙었을 수 있다고 본다.
				idx.callMethods(g, methodUse{family: "zero", methods: zeroMethods}, field.Origin(), field.Type(), true)
			}
		}
	}
}

// callMethods는 받는 함수가 타입 t의 값에 부르는 메서드에 리시버를 넘긴다. src는 그 값의 이름이고, 임베드로 승격한 메서드의
// 리시버는 거친 임베드 필드다.
func (idx *valueIndex) callMethods(g *refGraph, use methodUse, src any, t types.Type, addressable bool) {
	for _, m := range calledMethods(use, t, addressable) {
		recv := src
		if owner := ownerAt(t, m.path); owner != nil {
			recv = nil
			if isReferenceType(owner.Type()) && !isURLPointer(owner.Type()) {
				recv = owner.Origin()
			}
		}
		idx.invoke(g, recv, m.fn)
	}
}

// invoke는 이름 recv를 리시버로 메서드를 부른 것을 적는다. 모듈 메서드면 본문이 그 리시버로 하는 일을 따르고, 밖의 메서드는
// 읽기만 한다고 알려진 것이 아니면 고친다고 본다.
func (idx *valueIndex) invoke(g *refGraph, recv any, fn *types.Func) {
	switch fn = fn.Origin(); {
	case idx.declares(fn):
		g.flow(fn.Signature().Recv(), recv)
	case !readsOnly(fn) && !marshalsRaw(fn):
		g.mutate(recv)
	}
}

// marshalsRaw는 자기 바이트를 그대로 돌려주는 json.RawMessage(jsontext.Value)의 MarshalJSON인지 본다. 같은 타입의 Compact·
// Indent는 제자리에서 고치므로 패키지 전체를 읽기 전용으로 보지 않는다.
func marshalsRaw(fn *types.Func) bool {
	return fn.Pkg() != nil && fn.Pkg().Path() == "encoding/json/jsontext" && fn.Name() == "MarshalJSON"
}

// dispatched는 인터페이스 값의 메서드를 부른(또는 값으로 묶은) 자리를 적는다. 든 타입을 모르면 고칠 수 있다고 본다.
func (idx *valueIndex) dispatched(g *refGraph, recv any, method *types.Func, operands []types.Type) {
	if recv == nil {
		return
	}
	for _, t := range operands {
		if t == nil {
			g.mutate(recv)
			continue
		}
		obj, path, _ := types.LookupFieldOrMethod(t, false, method.Pkg(), method.Name())
		if fn, ok := obj.(*types.Func); ok && ownerAt(t, path) == nil {
			idx.invoke(g, recv, fn)
		}
	}
}

// calledMethod는 불리는 메서드와 그것을 찾은 필드 경로다.
type calledMethod struct {
	fn   *types.Func
	path []int
}

// calledMethods는 받는 함수가 타입 t의 값에 부르는 메서드다. 주소를 꺼낼 수 없는 값의 포인터 리시버 메서드는 부르지 않는다.
// 이름만 같고 서명이 다른 메서드도 부르지 않는다.
func calledMethods(use methodUse, t types.Type, addressable bool) []calledMethod {
	var out []calledMethod
	if use.methods == nil {
		if addressable && !types.IsInterface(t) {
			t = types.NewPointer(t)
		}
		set := types.NewMethodSet(t)
		for i := range set.Len() {
			if fn, ok := set.At(i).Obj().(*types.Func); ok {
				out = append(out, calledMethod{fn: fn, path: set.At(i).Index()})
			}
		}
		return out
	}
	for name, shape := range use.methods {
		obj, path, _ := types.LookupFieldOrMethod(t, addressable, nil, name)
		fn, ok := obj.(*types.Func)
		if ok && !fn.Signature().Variadic() && matches(fn.Signature().Params(), shape.params) && matches(fn.Signature().Results(), shape.results) {
			out = append(out, calledMethod{fn: fn, path: path})
		}
	}
	return out
}

// typeTest는 타입 하나가 찾는 타입인지 본다.
type typeTest func(types.Type) bool

// methodShape는 받는 함수가 찾는 메서드의 파라미터와 결과다.
type methodShape struct{ params, results []typeTest }

// sameType은 t와 같은 타입인지 보는 검사다. 별칭(`type octet = byte`)은 go/types가 푼다.
func sameType(t types.Type) typeTest {
	return func(got types.Type) bool { return types.Identical(got, t) }
}

// declaredType은 표준 라이브러리의 이름 있는 타입인지 보는 검사다. 그 패키지를 싣지 않고도 견주려고 이름으로 본다.
func declaredType(path, name string) typeTest {
	return func(got types.Type) bool {
		named, ok := types.Unalias(got).(*types.Named)
		return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == path && named.Obj().Name() == name
	}
}

// pointerTo는 test에 맞는 타입의 포인터인지 보는 검사다.
func pointerTo(test typeTest) typeTest {
	return func(got types.Type) bool {
		ptr, ok := types.Unalias(got).(*types.Pointer)
		return ok && test(ptr.Elem())
	}
}

// 메서드 모양에 쓰는 타입들이다.
var (
	isError  = sameType(types.Universe.Lookup("error").Type())
	isString = sameType(types.Typ[types.String])
	isBool   = sameType(types.Typ[types.Bool])
	isRune   = sameType(types.Typ[types.Int32])
	isBytes  = sameType(types.NewSlice(types.Typ[types.Uint8]))
)

// formatMethods는 fmt가 값을 출력할 때, scanMethods는 읽어 들일 때(fmt.Scanner), jsonMethods·xmlMethods는 직렬화할 때,
// logMethods는 log/slog의 핸들러가 부르는 메서드다. encoding/json은 v2 구현 위에서 돌아 덧붙이는 직렬화 메서드도 부르고,
// IsZero는 `omitzero` 필드에만 부른다(zeroMethods). MarshalBinary는 이들 가운데 누구도 부르지 않는다.
var (
	formatMethods = map[string]methodShape{
		"String": {results: []typeTest{isString}}, "GoString": {results: []typeTest{isString}}, "Error": {results: []typeTest{isString}},
		"Format": {params: []typeTest{declaredType("fmt", "State"), isRune}},
	}
	scanMethods = map[string]methodShape{
		"Scan": {params: []typeTest{declaredType("fmt", "ScanState"), isRune}, results: []typeTest{isError}},
	}
	jsonMethods = map[string]methodShape{
		"MarshalText":   {results: []typeTest{isBytes, isError}},
		"AppendText":    {params: []typeTest{isBytes}, results: []typeTest{isBytes, isError}},
		"MarshalJSON":   {results: []typeTest{isBytes, isError}},
		"MarshalJSONTo": {params: []typeTest{pointerTo(declaredType("encoding/json/jsontext", "Encoder"))}, results: []typeTest{isError}},
	}
	xmlMethods = map[string]methodShape{
		"MarshalText": {results: []typeTest{isBytes, isError}},
		"MarshalXML": {params: []typeTest{pointerTo(declaredType("encoding/xml", "Encoder")), declaredType("encoding/xml", "StartElement")},
			results: []typeTest{isError}},
		"MarshalXMLAttr": {params: []typeTest{declaredType("encoding/xml", "Name")},
			results: []typeTest{declaredType("encoding/xml", "Attr"), isError}},
	}
	logMethods = union(union(formatMethods, jsonMethods), map[string]methodShape{
		"LogValue": {results: []typeTest{declaredType("log/slog", "Value")}},
	})
	zeroMethods = map[string]methodShape{"IsZero": {results: []typeTest{isBool}}}
)

// union은 두 메서드 묶음을 합친다.
func union(a, b map[string]methodShape) map[string]methodShape {
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

// matches는 튜플의 타입이 차례로 검사에 맞는지 본다.
func matches(tuple *types.Tuple, tests []typeTest) bool {
	if tuple.Len() != len(tests) {
		return false
	}
	for i, test := range tests {
		if !test(tuple.At(i).Type()) {
			return false
		}
	}
	return true
}

// argumentType은 i번째 인자를 받는 타입이다(가변 파라미터는 원소, 없으면 nil).
func argumentType(sig *types.Signature, i int) types.Type {
	last := sig.Params().Len() - 1
	if i < 0 || last < 0 {
		return nil
	}
	t := sig.Params().At(min(i, last)).Type()
	if slice, ok := t.(*types.Slice); ok && sig.Variadic() && i >= last {
		t = slice.Elem()
	}
	return t
}
