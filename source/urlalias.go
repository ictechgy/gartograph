// 참조 값의 별칭과 제자리 쓰기 — 변수 하나를 한 번만 대입했어도 내용은 바뀔 수 있다.
//
// *url.URL과 []byte·[]rune은 다른 이름(별칭 변수, 필드, 도우미 함수의 파라미터, 결과)으로 같은 값을 고칠 수 있다.
// `v := u; v.Path = "/new"`에서 u는 한 번만 대입됐지만 u.String()은 새 경로다. 여기서는 값이 어느 이름에서 어느
// 이름으로 갔는지를 잇고, 어느 이름으로든 고친 값이 닿는 이름을 모두 모르는 쓰기로 표시한다.
//
// 방향이 중요하다. 이름 x로 고치면 x에 값을 준 쪽(원본)과 원본에서 갈라진 쪽이 함께 바뀌지만, 읽기만 하는 도우미의
// 파라미터를 거쳐 무관한 다른 원본까지 번지지는 않는다. 값 복사(`c := *u`)는 잇지 않는다.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// resultRef는 모듈 함수의 결과 자리다.
type resultRef struct {
	fn    *types.Func
	index int
}

// refGraph는 참조 값의 이름 사이 흐름이다. 이름은 변수·필드 객체, 함수 결과(resultRef), 요청의 URL을 읽은
// 자리(`req.URL` 선택식) 중 하나다.
type refGraph struct {
	sources, targets map[any][]any
	mutated          map[any]bool
	order            []any
	// held는 인터페이스로 넘긴 값의 타입 가운데 이미 필드까지 본 것이다 — 같은 타입을 출력하는 호출마다 다시 걷지 않는다.
	held map[heldType]bool
	// fields는 모듈 struct의 바이트 슬라이스 필드다. 인터페이스에 무엇이 들었는지 모를 때 그 안에 있을 수 있는 필드다.
	fields []*types.Var
}

// newRefGraph는 빈 그래프다.
func newRefGraph() *refGraph {
	return &refGraph{sources: map[any][]any{}, targets: map[any][]any{}, mutated: map[any]bool{}, held: map[heldType]bool{}}
}

// flow는 src의 값이 dst 이름으로도 불린다는 것을 적는다.
func (g *refGraph) flow(dst, src any) {
	if dst == nil || src == nil {
		return
	}
	g.sources[dst] = append(g.sources[dst], src)
	g.targets[src] = append(g.targets[src], dst)
}

// mutate는 이름을 통한 제자리 쓰기(나 추적하지 못하는 곳으로 넘어감)를 적는다.
func (g *refGraph) mutate(ref any) {
	if ref != nil && !g.mutated[ref] {
		g.mutated[ref] = true
		g.order = append(g.order, ref)
	}
}

// solve는 고친 값이 닿는 이름을 찾는다. through는 그 이름으로 고친 것과 같은 이름(원본 쪽), 나머지는 고친 값을
// 보게 되는 이름이다.
func (g *refGraph) solve() (through, seen map[any]bool) {
	through, seen = map[any]bool{}, map[any]bool{}
	queue := append([]any(nil), g.order...)
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if !through[ref] {
			through[ref] = true
			queue = append(queue, g.sources[ref]...)
		}
	}
	for ref := range through {
		queue = append(queue, ref)
	}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if !seen[ref] {
			seen[ref] = true
			queue = append(queue, g.targets[ref]...)
		}
	}
	return through, seen
}

// indexReferences는 참조 값의 흐름과 제자리 쓰기를 모아 닿는 변수를 모르는 쓰기로 표시한다. 함수 값 변수를 풀어야
// 하므로 대입 색인이 끝난 뒤에 부른다.
func (idx *valueIndex) indexReferences(pkgs []*packages.Package) {
	g := newRefGraph()
	for _, p := range pkgs {
		if p.TypesInfo != nil {
			g.fields = append(g.fields, sliceFields(p.TypesInfo)...)
		}
	}
	for _, p := range pkgs {
		if p.TypesInfo == nil {
			continue
		}
		for _, f := range p.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				idx.observeReference(g, p.TypesInfo, n)
				return true
			})
		}
	}
	through, seen := g.solve()
	for ref := range seen {
		if obj, ok := ref.(types.Object); ok {
			idx.unknown[obj] = true
		}
	}
	for ref := range through {
		if sel, ok := ref.(*ast.SelectorExpr); ok {
			idx.requestRewrites[sel.Pos()] = true
		}
	}
}

// observeReference는 노드 하나의 흐름과 쓰기를 적는다.
func (idx *valueIndex) observeReference(g *refGraph, info *types.Info, n ast.Node) {
	switch node := n.(type) {
	case *ast.AssignStmt:
		for _, lhs := range node.Lhs {
			idx.observeInPlaceWrite(g, info, lhs)
		}
		idx.assignReferences(g, info, node.Lhs, node.Rhs)
	case *ast.ValueSpec:
		lhs := make([]ast.Expr, len(node.Names))
		for i, name := range node.Names {
			lhs[i] = name
		}
		idx.assignReferences(g, info, lhs, node.Values)
	case *ast.IncDecStmt:
		idx.observeInPlaceWrite(g, info, node.X)
	case *ast.UnaryExpr:
		if node.Op == token.AND {
			// `&u.Path`는 그 주소로 경로를, `&u`는 u가 가리키는 값을 고칠 수 있다.
			idx.observeInPlaceWrite(g, info, node.X)
			g.mutate(idx.refOf(info, node.X))
		}
	case *ast.SendStmt:
		g.mutate(idx.refOf(info, node.Value))
	case *ast.TypeAssertExpr:
		if node.Type == nil {
			// 타입 스위치의 변수는 갈래마다 다른 객체라 잇지 않는다.
			g.mutate(idx.refOf(info, node.X))
		}
	case *ast.CompositeLit:
		idx.literalReferences(g, info, node)
	case *ast.CallExpr:
		idx.callReferences(g, info, node)
	case *ast.SelectorExpr:
		idx.boundReceiver(g, info, node)
	case *ast.FuncDecl:
		if fn, ok := info.Defs[node.Name].(*types.Func); ok && node.Body != nil {
			idx.returnReferences(g, info, fn, node.Body)
		}
	case *ast.FuncLit:
		// 함수 리터럴의 결과는 누가 받는지 잇지 않는다.
		for _, ret := range functionReturns(node.Body) {
			for _, expr := range ret.Results {
				g.mutate(idx.refOf(info, expr))
			}
		}
	}
}

// urlRoutingFields는 요청이 닿는 라우트를 바꾸는 url.URL 필드다. query·fragment·userinfo는 채널(동사, 경로,
// authority)에 들지 않는다.
var urlRoutingFields = map[string]bool{"Scheme": true, "Host": true, "Path": true, "RawPath": true, "Opaque": true}

// observeInPlaceWrite는 대상 식이 참조 값의 내용을 고치는 자리(`u.Path = …`, `*u = …`, `b[i] = …`)인지 본다.
// 요청의 URL을 바로 고치는 `req.URL.Path = …`는 rewritesRequest가 센다.
func (idx *valueIndex) observeInPlaceWrite(g *refGraph, info *types.Info, lhs ast.Expr) {
	switch e := unparen(lhs).(type) {
	case *ast.SelectorExpr:
		if !isURLRoutingField(info, e) || isRequestURL(info, e.X) {
			return
		}
		if embedded := embeddedOwner(info.Selections[e]); embedded != nil {
			// `h.Path`가 임베드한 *url.URL의 필드면 h.URL.Path를 쓴 것이다.
			if isReferenceType(embedded.Type()) {
				g.mutate(embedded.Origin())
			}
			idx.markUnknown(info, e.X)
			return
		}
		g.mutate(idx.pointerRef(info, e.X))
	case *ast.StarExpr:
		g.mutate(idx.refOf(info, e.X))
	case *ast.IndexExpr:
		if ref := idx.pointerRef(info, e.X); ref != nil {
			g.mutate(ref)
		} else if t := info.TypeOf(e.X); t != nil {
			if _, isArray := t.Underlying().(*types.Array); isArray {
				idx.markUnknown(info, e.X)
			}
		}
	}
}

// isURLRoutingField는 선택식이 url.URL의 라우팅 필드인지 본다. 임베드로 승격한 필드와 url.URL을 밑 타입으로 한 타입의
// 필드도 같은 필드 객체다.
func isURLRoutingField(info *types.Info, sel *ast.SelectorExpr) bool {
	s := info.Selections[sel]
	return s != nil && s.Kind() == types.FieldVal && urlRoutingFields[sel.Sel.Name] &&
		s.Obj().Pkg() != nil && s.Obj().Pkg().Path() == "net/url"
}

// embeddedOwner는 승격한 필드 선택(`h.Path`)이 거친 마지막 임베드 필드다. 승격이 아니면 nil이다.
func embeddedOwner(s *types.Selection) *types.Var { return ownerAt(s.Recv(), s.Index()) }

// ownerAt은 타입 t에서 path로 찾은 필드·메서드가 거친 마지막 임베드 필드다(거치지 않으면 nil).
func ownerAt(t types.Type, path []int) *types.Var {
	var owner *types.Var
	for _, i := range path[:len(path)-1] {
		st, ok := derefStruct(t)
		if !ok {
			return nil
		}
		owner = st.Field(i)
		t = owner.Type()
	}
	return owner
}

// pointerRef는 필드 쓰기의 바탕 식(`v`, `(*v)`, `(*T)(v)`)이 가리키는 참조 값의 이름이다. 역참조를 벗기는 것은 쓰기
// 자리에서만 옳다 — 값으로 읽은 `*v`는 사본이다. 문자열·배열에서 새로 만드는 변환(`[]byte(string(b))`)은 벗기지 않는다.
func (idx *valueIndex) pointerRef(info *types.Info, expr ast.Expr) any {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
			continue
		case *ast.StarExpr:
			expr = e.X
			continue
		case *ast.CallExpr:
			if len(e.Args) == 1 && info.Types[e.Fun].IsType() && sharesOperand(info.TypeOf(e.Args[0])) {
				expr = e.Args[0]
				continue
			}
		}
		return idx.refOf(info, expr)
	}
}

// assignReferences는 대입의 흐름을 적는다. 참조 이름이 없는 자리(슬라이스 원소, any 변수)에 넣은 값은 추적하지 못한다.
func (idx *valueIndex) assignReferences(g *refGraph, info *types.Info, lhs, rhs []ast.Expr) {
	if len(rhs) == 1 && len(lhs) > 1 {
		if assert, ok := unparen(rhs[0]).(*ast.TypeAssertExpr); ok && !isBlank(lhs[0]) {
			idx.passReference(g, idx.refOf(info, lhs[0]), idx.refOf(info, assert))
		}
		call, ok := unparen(rhs[0]).(*ast.CallExpr)
		if !ok {
			return
		}
		if target := idx.resolveCall(info, call); target.fn != nil && idx.declares(target.fn) {
			for i, name := range lhs {
				if !isBlank(name) {
					idx.passReference(g, idx.refOf(info, name), resultRef{fn: target.fn, index: i})
				}
			}
		}
		return
	}
	if len(lhs) != len(rhs) {
		return
	}
	for i := range lhs {
		if isBlank(lhs[i]) {
			continue
		}
		idx.passReference(g, idx.refOf(info, lhs[i]), idx.refOf(info, rhs[i]))
	}
}

// isBlank는 버리는 이름(`_`)인지 본다.
func isBlank(expr ast.Expr) bool {
	id, ok := unparen(expr).(*ast.Ident)
	return ok && id.Name == "_"
}

// passReference는 값을 이름에 넘긴다. 받을 이름이 없으면 어디서든 고칠 수 있다고 본다.
func (idx *valueIndex) passReference(g *refGraph, dst, src any) {
	if dst == nil {
		g.mutate(src)
		return
	}
	g.flow(dst, src)
}

// literalReferences는 리터럴 원소로 들어간 참조 값을 적는다. 구조체 필드는 그 필드 이름으로 잇고, 슬라이스·맵 원소는
// 추적하지 못한다.
func (idx *valueIndex) literalReferences(g *refGraph, info *types.Info, lit *ast.CompositeLit) {
	st, isStruct := derefStruct(info.TypeOf(lit))
	for i, elt := range lit.Elts {
		value := elt
		var field *types.Var
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			value = kv.Value
			if key, ok := kv.Key.(*ast.Ident); ok && isStruct {
				field = fieldByName(st, key.Name)
			}
		} else if isStruct && i < st.NumFields() {
			field = st.Field(i)
		}
		src := idx.refOf(info, value)
		if src == nil {
			continue
		}
		if field == nil || !isReferenceType(field.Type()) {
			g.mutate(src)
			continue
		}
		g.flow(field.Origin(), src)
	}
}

// callReferences는 호출 인자로 넘어간 참조 값을 적는다. 묶인 리시버는 boundReceiver가 본다.
func (idx *valueIndex) callReferences(g *refGraph, info *types.Info, call *ast.CallExpr) {
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
		return
	}
	if id, ok := unparen(call.Fun).(*ast.Ident); ok && len(call.Args) > 0 {
		if _, builtin := info.Uses[id].(*types.Builtin); builtin {
			switch {
			case id.Name == "new" && !isReferenceType(info.TypeOf(call)):
				// `new(v)`의 이름이 없는 포인터(`**label`, `*any`)로 들어간 참조 값은 추적하지 못한다.
				g.mutate(idx.refOf(info, call.Args[0]))
			case id.Name == "copy" || id.Name == "clear":
				g.mutate(idx.argumentRef(info, call))
			case id.Name == "append":
				if passesTuple(info, call) {
					// 결과의 첫 값이 잘라 낸 슬라이스인지 식으로 알 수 없다.
					idx.tupleReferences(g, info, call, callTarget{}, false)
				} else if idx.mayBeShortened(info, call.Args[0]) {
					// 잘라 낸 슬라이스에 붙이면 결과를 버려도 원래 배열의 뒤 원소를 덮어쓴다.
					g.mutate(idx.refOf(info, call.Args[0]))
				}
				// 슬라이스 원소로 들어간 참조 값은 추적하지 못한다. `append(a, b...)`는 원소를 복사한다.
				for _, arg := range call.Args[1:] {
					if !call.Ellipsis.IsValid() {
						g.mutate(idx.refOf(info, arg))
					}
				}
			}
			return
		}
	}
	target := idx.resolveCall(info, call)
	if target.receiverFirst() && isURLUnmarshal(target.fn) {
		idx.unmarshalsURL(g, info, target.selection, target.recv)
	}
	tracked := target.lit != nil || (target.fn != nil && idx.declares(target.fn))
	if tracked && target.receiverFirst() {
		idx.receiverReference(g, info, target.fn, target.selection, target.recv)
	}
	if target.tuple {
		idx.tupleReferences(g, info, call, target, tracked)
		return
	}
	for i, arg := range target.args {
		src := idx.refOf(info, arg)
		if !tracked {
			idx.foreignArgument(g, target.fn, i, src, idx.dynamicTypes(info, arg, 0))
			continue
		}
		if src == nil {
			continue
		}
		var dst any
		if param := fixedParam(target.sig, i); param != nil && isReferenceType(param.Type()) {
			dst = param
		}
		idx.passReference(g, dst, src)
	}
	if !target.resolved() {
		for _, arg := range call.Args {
			g.mutate(idx.refOf(info, arg))
		}
	}
}

// argumentRef는 호출의 첫 인자가 가리키는 참조 값이다.
func (idx *valueIndex) argumentRef(info *types.Info, call *ast.CallExpr) any {
	if passesTuple(info, call) {
		return idx.firstResult(info, call)
	}
	return idx.refOf(info, call.Args[0])
}

// firstResult는 다중 결과 호출 하나로 인자를 모두 채운 호출(`f(pair())`)의 첫 인자, 곧 그 함수의 첫 결과다. 모듈 함수가
// 아니면 nil이다.
func (idx *valueIndex) firstResult(info *types.Info, call *ast.CallExpr) any {
	inner, ok := unparen(call.Args[0]).(*ast.CallExpr)
	if !ok {
		return nil
	}
	if source := idx.resolveCall(info, inner); source.fn != nil && idx.declares(source.fn) {
		return resultRef{fn: source.fn}
	}
	return nil
}

// receiverReference는 슬라이스를 밑 타입으로 한 모듈 타입의 메서드에 리시버로 넘어간 참조 값을 잇는다. s는 메서드를 고른
// 선택이다. 임베드로 승격한 메서드(`w.set()`)의 리시버는 w가 아니라 거친 임베드 필드이고, 포인터 리시버(`l.set()`)는
// 변수의 주소지만 그 슬라이스의 배열을 함께 쓴다.
func (idx *valueIndex) receiverReference(g *refGraph, info *types.Info, fn *types.Func, s *types.Selection, expr ast.Expr) {
	recv := fn.Signature().Recv()
	if recv == nil || s == nil || !isReferenceType(recv.Type()) {
		return
	}
	if embedded := embeddedOwner(s); embedded != nil {
		if isReferenceType(embedded.Type()) {
			g.flow(recv, embedded.Origin())
		}
		return
	}
	if expr != nil {
		g.flow(recv, idx.refOf(info, expr))
	}
}

// foreignReceiver는 모듈 밖 타입의 포인터 메서드(`raw.UnmarshalJSON(data)`)가 리시버의 배열에 써넣을 수 있음을 적는다. 본문을
// 읽지 않으므로 고친다고 본다.
func (idx *valueIndex) foreignReceiver(g *refGraph, info *types.Info, fn *types.Func, s *types.Selection, expr ast.Expr) {
	recv := fn.Signature().Recv()
	if recv == nil || !isSlicePointer(recv.Type()) {
		return
	}
	if embedded := embeddedOwner(s); embedded != nil {
		if isReferenceType(embedded.Type()) {
			g.mutate(embedded.Origin())
		}
		return
	}
	g.mutate(idx.refOf(info, expr))
}

// isURLUnmarshal은 받은 URL을 통째로 바꾸는 UnmarshalBinary인지 본다.
func isURLUnmarshal(fn *types.Func) bool {
	return fn != nil && funcKey(fn) == "net/url.URL.UnmarshalBinary"
}

// boundReceiver는 메서드 값이 묶은 리시버의 쓰기를 적는다. 바로 부르든(`h.UnmarshalBinary(data)`) 변수나 콜백으로
// 넘겼다가 부르든 같은 리시버를 고치므로 부르는 자리가 아니라 묶는 자리에서 본다.
func (idx *valueIndex) boundReceiver(g *refGraph, info *types.Info, sel *ast.SelectorExpr) {
	s := info.Selections[sel]
	if s == nil || s.Kind() != types.MethodVal {
		return
	}
	fn, ok := s.Obj().(*types.Func)
	if !ok {
		return
	}
	if types.IsInterface(s.Recv()) {
		idx.dispatched(g, idx.refOf(info, sel.X), fn, idx.dynamicTypes(info, sel.X, 0))
		return
	}
	if isURLUnmarshal(fn) {
		idx.unmarshalsURL(g, info, s, sel.X)
	}
	if fn = fn.Origin(); idx.declares(fn) {
		idx.receiverReference(g, info, fn, s, sel.X)
	} else {
		idx.foreignReceiver(g, info, fn, s, sel.X)
	}
	idx.markImplicitAddress(info, sel, s, fn)
}

// unmarshalsURL은 UnmarshalBinary의 수신자를 적는다. s는 메서드를 고른 선택이다. 필드 쓰기와 같이 `(*v)`와 임베드한
// *url.URL을 거친 수신자도 같은 URL이고, url.URL 값 변수면 그 변수가 바뀐다. 리시버를 식으로 나눌 수 없으면(다중 결과)
// recv가 nil이고, 그때도 거친 임베드 필드는 안다.
func (idx *valueIndex) unmarshalsURL(g *refGraph, info *types.Info, s *types.Selection, recv ast.Expr) {
	if embedded := embeddedOwner(s); embedded != nil {
		if isReferenceType(embedded.Type()) {
			g.mutate(embedded.Origin())
		}
		idx.markUnknown(info, recv)
		return
	}
	if recv == nil {
		return
	}
	if ref := idx.pointerRef(info, recv); ref != nil {
		g.mutate(ref)
		return
	}
	idx.markUnknown(info, recv)
}

// mayBeShortened는 슬라이스 식이 더 긴 슬라이스를 잘라 낸 것일 수 있는지 본다: 슬라이스 식, 그것을 담은 변수, 누가 넘겼는지
// 모르는 파라미터와 필드. 새로 만든 온전한 슬라이스에 붙인 값은 원래 원소를 바꾸지 않는다.
func (idx *valueIndex) mayBeShortened(info *types.Info, expr ast.Expr) bool {
	seen := map[types.Object]bool{}
	type site struct {
		info *types.Info
		expr ast.Expr
	}
	queue := []site{{info, expr}}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		switch e := unparen(at.expr).(type) {
		case *ast.SliceExpr:
			return true
		case *ast.CallExpr:
			// 변환과 append는 첫 인자를 물려받는다. 그 밖의 호출 결과는 모른다.
			if len(e.Args) == 0 || !(at.info.Types[e.Fun].IsType() || isAppend(at.info, e)) {
				return true
			}
			queue = append(queue, site{at.info, e.Args[0]})
		case *ast.SelectorExpr, *ast.StarExpr, *ast.TypeAssertExpr, *ast.IndexExpr:
			return true // 필드, 포인터, 인터페이스, 원소에 담긴 슬라이스는 어디서 왔는지 모른다
		case *ast.Ident:
			v, ok := at.info.Uses[e].(*types.Var)
			if !ok || seen[v] {
				continue
			}
			seen[v] = true
			if idx.params[v] || idx.unknown[v] || v.Parent() == v.Pkg().Scope() {
				return true
			}
			for _, assigned := range idx.assigns[v] {
				if assigned.expr != nil {
					queue = append(queue, site{assigned.pkg.TypesInfo, assigned.expr})
				}
			}
		}
	}
	return false
}

// tupleReferences는 `f(pair())`로 넘어간 결과를 파라미터에 잇는다. 잇지 못하는 결과는 추적하지 못하는 곳으로 간 것이다.
func (idx *valueIndex) tupleReferences(g *refGraph, info *types.Info, call *ast.CallExpr, target callTarget, tracked bool) {
	inner, ok := unparen(call.Args[0]).(*ast.CallExpr)
	if !ok {
		return
	}
	source := idx.resolveCall(info, inner)
	if source.fn == nil || !idx.declares(source.fn) {
		return
	}
	shift := 0
	if target.receiverFirst() {
		shift = 1
	}
	for i := range source.sig.Results().Len() {
		if !tracked {
			idx.foreignArgument(g, target.fn, i-shift, resultRef{fn: source.fn, index: i}, idx.dynamicTypes(info, inner, i))
			continue
		}
		var dst any
		if param := fixedParam(target.sig, i-shift); param != nil && isReferenceType(param.Type()) {
			dst = param
		}
		idx.passReference(g, dst, resultRef{fn: source.fn, index: i})
	}
}

// fixedParam은 가변 파라미터가 아닌 i번째 파라미터다(없으면 nil).
func fixedParam(sig *types.Signature, i int) *types.Var {
	if sig == nil || i < 0 || i >= sig.Params().Len() || (sig.Variadic() && i == sig.Params().Len()-1) {
		return nil
	}
	return sig.Params().At(i)
}

// markImplicitAddress는 주소를 꺼낼 수 있는 값에 포인터 리시버 메서드를 묶은 자리(`p.Set(…)`, `f := p.Set`)를 모르는
// 쓰기로 본다. url.URL의 메서드는 값을 고치지 않는다(UnmarshalBinary는 unmarshalsURL이 본다).
func (idx *valueIndex) markImplicitAddress(info *types.Info, sel *ast.SelectorExpr, s *types.Selection, fn *types.Func) {
	if typeKey(s.Recv()) == "net/url.URL" || fn.Signature().Recv() == nil {
		return
	}
	_, wantsPointer := types.Unalias(fn.Signature().Recv().Type()).(*types.Pointer)
	_, hasPointer := s.Recv().Underlying().(*types.Pointer)
	if wantsPointer && !hasPointer {
		idx.markUnknown(info, sel.X)
	}
}

// returnReferences는 모듈 함수가 돌려준 참조 값을 결과 자리에 잇는다. 이름 있는 결과의 빈 return은 그 변수를 잇는다.
func (idx *valueIndex) returnReferences(g *refGraph, info *types.Info, fn *types.Func, body *ast.BlockStmt) {
	results := fn.Signature().Results()
	for _, ret := range functionReturns(body) {
		for i := 0; i < results.Len(); i++ {
			dst := resultRef{fn: fn, index: i}
			switch {
			case len(ret.Results) == results.Len():
				g.flow(dst, idx.refOf(info, ret.Results[i]))
			case len(ret.Results) == 0 && isReferenceType(results.At(i).Type()):
				g.flow(dst, results.At(i))
			case len(ret.Results) == 1:
				if call, ok := unparen(ret.Results[0]).(*ast.CallExpr); ok {
					if target := idx.resolveCall(info, call); target.fn != nil && idx.declares(target.fn) {
						g.flow(dst, resultRef{fn: target.fn, index: i})
					}
				}
			}
		}
	}
}

// refOf는 참조 타입 식의 이름이다(참조 타입이 아니거나 새 값이면 nil).
func (idx *valueIndex) refOf(info *types.Info, expr ast.Expr) any {
	for expr != nil {
		switch e := unparen(expr).(type) {
		case *ast.SliceExpr:
			expr = e.X
			if star, ok := unparen(expr).(*ast.StarExpr); ok {
				if _, isArray := info.TypeOf(star).Underlying().(*types.Array); isArray {
					expr = star.X // `(*a)[:]`는 배열을 복사하지 않는다
				}
			}
			continue
		case *ast.StarExpr:
			// 역참조한 배열·URL은 사본이지만 역참조한 슬라이스는 같은 배열을 가리킨다.
			if !isSlicePointer(info.TypeOf(e.X)) {
				return nil
			}
			expr = e.X
			continue
		case *ast.Ident:
			obj := info.Defs[e]
			if obj == nil {
				obj = info.Uses[e]
			}
			if v, ok := obj.(*types.Var); ok && isReferenceType(v.Type()) {
				return v.Origin()
			}
		case *ast.SelectorExpr:
			if isRequestURL(info, e) {
				return e
			}
			v, ok := info.Uses[e.Sel].(*types.Var)
			if ok && isReferenceType(v.Type()) {
				return v.Origin()
			}
		case *ast.TypeAssertExpr:
			expr = e.X // `cast(b).(label)`은 인터페이스에 든 같은 슬라이스다
			continue
		case *ast.CallExpr:
			if inner := interfaceOperand(info, e); inner != nil {
				expr = inner // `any(label(b))`는 같은 슬라이스를 담는다
				continue
			}
			if t := info.TypeOf(e); t == nil || !(isReferenceType(t) || types.IsInterface(t)) {
				return nil // 인터페이스를 돌려주는 모듈 함수의 결과는 그 안에 든 슬라이스의 이름이다
			}
			if info.Types[e.Fun].IsType() && len(e.Args) == 1 && !sharesOperand(info.TypeOf(e.Args[0])) && !passesTuple(info, e) {
				return nil // 문자열에서 만든 슬라이스는 새 배열이다
			}
			if builtinName(info, e) == "new" {
				// `new(v)`는 v의 사본을 가리키고, 사본인 슬라이스는 v와 같은 배열을 쓴다. URL과 배열은 통째로 복사한다.
				if !isSlicePointer(info.TypeOf(e)) || info.Types[e.Args[0]].IsType() {
					return nil
				}
				expr = e.Args[0]
				continue
			}
			if len(e.Args) > 0 && (info.Types[e.Fun].IsType() || isAppend(info, e)) {
				// 참조 타입 사이의 변환(슬라이스 → 배열 포인터 포함)은 같은 값이고, append의 결과는 첫 인자의 배열을 함께
				// 쓸 수 있다.
				if passesTuple(info, e) {
					return idx.firstResult(info, e)
				}
				expr = e.Args[0]
				continue
			}
			target := idx.resolveCall(info, e)
			if trimsBytes(target.fn) && target.tuple {
				return idx.firstResult(info, e)
			}
			if trimsBytes(target.fn) && len(target.args) > 0 {
				expr = target.args[0]
				continue
			}
			if target.fn != nil && idx.declares(target.fn) {
				return resultRef{fn: target.fn}
			}
		}
		return nil
	}
	return nil
}

// isAppend는 호출이 내장 append인지 본다.
func isAppend(info *types.Info, call *ast.CallExpr) bool {
	id, ok := unparen(call.Fun).(*ast.Ident)
	return ok && id.Name == "append" && info.Types[call.Fun].IsBuiltin()
}

// isRequestURL은 식이 net/http 요청의 URL 필드인지 본다. 필드 객체 하나가 모든 요청의 URL이라 읽은 자리로 구분한다.
// `(*req.URL)`과 요청을 임베드한 struct의 승격 필드도 같은 필드다.
func isRequestURL(info *types.Info, expr ast.Expr) bool {
	expr = unparen(expr)
	for {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			break
		}
		expr = unparen(star.X)
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "URL" {
		return false
	}
	s := info.Selections[sel]
	return s != nil && s.Kind() == types.FieldVal && typeKey(selectionFieldOwner(s)) == "net/http.Request"
}

// sharesOperand는 변환이 피연산자와 내용을 함께 쓰는지 본다. 포인터와 슬라이스 사이의 변환만 그렇고, 문자열과 배열은
// 복사한다. 타입 파라미터는 무엇으로 채울지 몰라 함께 쓴다고 본다.
func sharesOperand(t types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Underlying().(type) {
	case *types.Basic, *types.Array:
		return false
	}
	return true
}

// interfaceOperand는 인터페이스로 바꾸는 변환(`any(x)`, `fmt.Stringer(x)`)의 피연산자다(아니면 nil).
func interfaceOperand(info *types.Info, expr ast.Expr) ast.Expr {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil
	}
	tv := info.Types[call.Fun]
	if !tv.IsType() || !types.IsInterface(tv.Type) {
		return nil
	}
	return call.Args[0]
}

// isSlicePointer는 바이트·룬 슬라이스를 가리키는 포인터(`*label`)인지 본다.
func isSlicePointer(t types.Type) bool {
	if t == nil {
		return false
	}
	ptr, ok := t.Underlying().(*types.Pointer)
	if !ok {
		return false
	}
	slice, ok := ptr.Elem().Underlying().(*types.Slice)
	return ok && isTextUnit(slice.Elem())
}

// isReferenceType은 다른 이름으로 내용을 고칠 수 있는 URL 재료 타입(*url.URL, []byte, []rune과 그 포인터)인지 본다.
func isReferenceType(t types.Type) bool {
	if t == nil {
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		if array, ok := u.Elem().Underlying().(*types.Array); ok {
			return isTextUnit(array.Elem()) // `(*[4]byte)(b)`는 b의 배열을 가리킨다
		}
		if isSlicePointer(t) {
			return true
		}
		return typeKey(u.Elem()) == "net/url.URL"
	case *types.Slice:
		return isTextUnit(u.Elem())
	}
	return false
}

// isURLPointer는 타입이 *url.URL인지 본다.
func isURLPointer(t types.Type) bool {
	ptr, ok := t.Underlying().(*types.Pointer)
	return ok && typeKey(ptr.Elem()) == "net/url.URL"
}

// isTextUnit은 문자열로 바꿀 수 있는 슬라이스의 원소(byte·rune)인지 본다.
func isTextUnit(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && (b.Kind() == types.Uint8 || b.Kind() == types.Int32)
}

// readOnlyPackages는 받은 URL·바이트를 고치지 않는 표준 라이브러리 패키지다. 그 밖의 모듈 밖 함수는 고칠 수 있다고 본다.
var readOnlyPackages = map[string]bool{
	"fmt": true, "log": true, "log/slog": true, "errors": true, "strings": true, "net/url": true,
	"net/http": true, "net/http/httputil": true, "net/http/cookiejar": true, "encoding/json": true, "encoding/xml": true,
	"bytes": true, "strconv": true,
}

// sharesBytes는 받은 바이트와 배열을 함께 쓰는 값을 돌려주면서 그 결과를 이름으로 잇지 못하는 bytes 함수다. 결과의 원소로
// 원래 바이트를 고칠 수 있어 읽기 전용으로 보지 않는다. 한 조각을 돌려주는 Trim 계열은 trimsBytes가 잇는다.
var sharesBytes = map[string]bool{
	"NewBuffer": true, "Cut": true, "CutPrefix": true, "CutSuffix": true, "Split": true, "SplitN": true,
	"SplitAfter": true, "SplitAfterN": true, "Fields": true, "FieldsFunc": true, "Lines": true, "SplitSeq": true,
	"SplitAfterSeq": true, "FieldsSeq": true, "FieldsFuncSeq": true,
}

// trimsBytes는 첫 인자를 잘라 낸 슬라이스를 그대로 돌려주는 bytes.Trim 계열인지 본다.
func trimsBytes(fn *types.Func) bool {
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "bytes" && fn.Signature().Recv() == nil &&
		strings.HasPrefix(fn.Name(), "Trim")
}

// readsOnly는 모듈 밖 함수가 인자를 읽기만 하는지 본다. json.Unmarshal류는 `&u`로 받으므로 따로 모르는 쓰기가 된다.
func readsOnly(fn *types.Func) bool {
	if fn == nil || fn.Pkg() == nil || !readOnlyPackages[fn.Pkg().Path()] {
		return false
	}
	if fn.Pkg().Path() == "bytes" && fn.Signature().Recv() == nil && sharesBytes[fn.Name()] {
		return false
	}
	return !strings.HasPrefix(fn.Name(), "Unmarshal") && !strings.HasPrefix(fn.Name(), "Decode")
}

// writesText는 읽기만 하는 패키지의 함수 가운데 i번째 인자로 받은 바이트 슬라이스에 써넣는 것인지 본다: Reader의 Read
// 계열과, 첫 인자 뒤에 붙이는 Append 계열(`fmt.Appendf(b[:0], …)`)이다. Append의 나머지 인자는 읽기만 한다.
func writesText(fn *types.Func, i int) bool {
	return strings.HasPrefix(fn.Name(), "Read") || (i == 0 && strings.HasPrefix(fn.Name(), "Append"))
}
