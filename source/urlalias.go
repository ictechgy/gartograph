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
	// printed는 인터페이스로 넘긴 값의 타입 가운데 이미 필드까지 본 것이다 — 같은 타입을 출력하는 호출마다 다시 걷지 않는다.
	printed map[heldType]bool
}

// newRefGraph는 빈 그래프다.
func newRefGraph() *refGraph {
	return &refGraph{sources: map[any][]any{}, targets: map[any][]any{}, mutated: map[any]bool{}, printed: map[heldType]bool{}}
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
func embeddedOwner(s *types.Selection) *types.Var {
	path := s.Index()
	var owner *types.Var
	t := s.Recv()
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
		call, ok := unparen(rhs[0]).(*ast.CallExpr)
		if !ok {
			return
		}
		if target := idx.resolveCall(info, call); target.fn != nil && idx.bodies[target.fn] {
			for i, target0 := range lhs {
				g.flow(idx.refOf(info, target0), resultRef{fn: target.fn, index: i})
			}
		}
		return
	}
	if len(lhs) != len(rhs) {
		return
	}
	for i := range lhs {
		if id, ok := unparen(lhs[i]).(*ast.Ident); ok && id.Name == "_" {
			continue
		}
		idx.passReference(g, idx.refOf(info, lhs[i]), idx.refOf(info, rhs[i]))
	}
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
	tracked := target.lit != nil || (target.fn != nil && idx.bodies[target.fn])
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
			operand := concreteOperand(info, arg)
			if src != nil && mutatesArgument(target.fn, i, operand) {
				g.mutate(src)
			}
			mutateHeldFields(g, target.fn, i, operand)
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
	if source := idx.resolveCall(info, inner); source.fn != nil && idx.bodies[source.fn] {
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
	if isURLUnmarshal(fn) {
		idx.unmarshalsURL(g, info, s, sel.X)
	}
	if fn = fn.Origin(); idx.bodies[fn] {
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
		case *ast.SelectorExpr:
			return true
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
	if source.fn == nil || !idx.bodies[source.fn] {
		return
	}
	shift := 0
	if target.receiverFirst() {
		shift = 1
	}
	for i := range source.sig.Results().Len() {
		if !tracked {
			mutateHeldFields(g, target.fn, i-shift, source.sig.Results().At(i).Type())
		}
		if !tracked && !mutatesArgument(target.fn, i-shift, source.sig.Results().At(i).Type()) {
			continue
		}
		var dst any
		if param := fixedParam(target.sig, i-shift); tracked && param != nil && isReferenceType(param.Type()) {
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
					if target := idx.resolveCall(info, call); target.fn != nil && idx.bodies[target.fn] {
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
		case *ast.CallExpr:
			if inner := interfaceOperand(info, e); inner != nil {
				expr = inner // `any(label(b))`는 같은 슬라이스를 담는다
				continue
			}
			if !isReferenceType(info.TypeOf(e)) {
				return nil
			}
			if info.Types[e.Fun].IsType() && len(e.Args) == 1 && !sharesOperand(info.TypeOf(e.Args[0])) && !passesTuple(info, e) {
				return nil // 문자열에서 만든 슬라이스는 새 배열이다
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
			if target.fn != nil && idx.bodies[target.fn] {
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

// concreteOperand는 인터페이스 변환을 벗긴 식의 타입이다 — 받는 쪽은 그 타입의 메서드를 부른다.
func concreteOperand(info *types.Info, expr ast.Expr) types.Type {
	for inner := interfaceOperand(info, expr); inner != nil; inner = interfaceOperand(info, expr) {
		expr = inner
	}
	return info.TypeOf(expr)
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
	"net/http": true, "net/http/httputil": true, "net/http/cookiejar": true, "encoding/json": true,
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
	return !strings.HasPrefix(fn.Name(), "Unmarshal")
}

// mutatesArgument는 모듈 밖 함수가 타입이 t인 i번째 논리 인자(리시버면 -1)의 내용을 고칠 수 있는지 본다.
// 인터페이스로 받는 인자(fmt의 `...any`, json.Marshal의 any)는 그 값의 String·Format·MarshalJSON을 부를 수 있어, 받는
// 함수가 부르는 메서드를 가진 타입이면 그 메서드가 고칠 수 있다고 본다.
func mutatesArgument(fn *types.Func, i int, t types.Type) bool {
	if !readsOnly(fn) {
		return true
	}
	if isURLPointer(t) {
		return false
	}
	return writesText(fn, i) || (takesInterface(fn.Signature(), i) && callsMethodOf(fn, i, t))
}

// mutateHeldFields는 읽기만 하는 함수가 인터페이스로 받은 struct를 출력하며 필드의 메서드를 부르는 자리를 적는다.
// `fmt.Print(S{L: label(b)})`는 L의 String을 부른다. 바깥 struct가 스스로 그 메서드를 가지면(임베드로 승격한 것 포함) 안의
// 슬라이스 모두에 닿을 수 있다.
func mutateHeldFields(g *refGraph, fn *types.Func, i int, operand types.Type) {
	if !readsOnly(fn) || !takesInterface(fn.Signature(), i) {
		return
	}
	start := heldType{t: operand, by: fn.Pkg().Path(), scan: scansInto(fn), any: takesAny(fn.Signature(), i)}
	for queue := []heldType{start}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		if at.t == nil || g.printed[at] {
			continue
		}
		g.printed[at] = true
		called := at.called || callsMethodOf(fn, i, at.t)
		if at.scan && !called {
			continue // Scan 계열은 인자 자신의 Scan만 부르고 필드로 내려가지 않는다
		}
		if st, ok := at.t.Underlying().(*types.Struct); ok {
			for j := range st.NumFields() {
				field := st.Field(j)
				if !isReferenceType(field.Type()) {
					queue = append(queue, heldType{t: field.Type(), by: at.by, scan: at.scan, any: at.any, called: called})
				} else if !isURLPointer(field.Type()) && (called || callsMethodOf(fn, i, field.Type())) {
					g.mutate(field.Origin())
				}
			}
			continue
		}
		if elem, ok := at.t.Underlying().(interface{ Elem() types.Type }); ok {
			queue = append(queue, heldType{t: elem.Elem(), by: at.by, scan: at.scan, any: at.any, called: called})
		}
	}
}

// heldType은 인터페이스로 넘긴 값 안의 타입 하나다. by·scan·any는 받는 함수의 패키지, fmt의 Scan 계열인지, 메서드 없는 인터페이스로 받는지이고, called는
// 바깥 struct의 메서드가 불려 안의 슬라이스에 닿을 수 있는지다.
type heldType struct {
	t      types.Type
	by     string
	scan   bool
	any    bool
	called bool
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

// formatMethods는 fmt가 값을 출력할 때, scanMethods는 읽어 들일 때(fmt.Scanner), marshalMethods는 encoding/json이 부르는
// 메서드다. encoding/json은 v2 구현 위에서 돌아 덧붙이는 직렬화 메서드와 `omitzero`의 IsZero도 부른다.
var (
	formatMethods = map[string]methodShape{
		"String": {results: []typeTest{isString}}, "GoString": {results: []typeTest{isString}}, "Error": {results: []typeTest{isString}},
		"Format": {params: []typeTest{declaredType("fmt", "State"), isRune}},
	}
	scanMethods = map[string]methodShape{
		"Scan": {params: []typeTest{declaredType("fmt", "ScanState"), isRune}, results: []typeTest{isError}},
	}
	marshalMethods = map[string]methodShape{
		"MarshalJSON":   {results: []typeTest{isBytes, isError}},
		"MarshalText":   {results: []typeTest{isBytes, isError}},
		"MarshalBinary": {results: []typeTest{isBytes, isError}},
		"AppendText":    {params: []typeTest{isBytes}, results: []typeTest{isBytes, isError}},
		"AppendBinary":  {params: []typeTest{isBytes}, results: []typeTest{isBytes, isError}},
		"MarshalJSONTo": {params: []typeTest{pointerTo(declaredType("encoding/json/jsontext", "Encoder"))}, results: []typeTest{isError}},
		"IsZero":        {results: []typeTest{isBool}},
	}
	logMethods = map[string]methodShape{"LogValue": {results: []typeTest{declaredType("log/slog", "Value")}}}
)

// scansInto는 fmt의 Scan 계열(Scan·Fscanf·Sscanln…)인지 본다. 이들은 인자를 출력하지 않고 fmt.Scanner의 Scan을 부른다.
func scansInto(fn *types.Func) bool {
	return fn.Pkg().Path() == "fmt" && strings.Contains(strings.ToLower(fn.Name()), "scan")
}

// callsMethodOf는 함수가 i번째 인터페이스 인자로 받은 타입 t의 메서드를 부를 수 있는지 본다. fmt·log는 출력 메서드(Scan 계열은 Scan)만,
// encoding/json은 직렬화 메서드만 부른다. 그 밖의 함수와 `io.Writer`처럼 이름 있는 인터페이스로 받는 자리는 메서드가
// 있기만 하면 부른다고 본다.
func callsMethodOf(fn *types.Func, i int, t types.Type) bool {
	if _, open := types.Unalias(t).(*types.TypeParam); open {
		return true // 어떤 타입으로 채울지 모른다
	}
	if !takesAny(fn.Signature(), i) {
		return hasMethods(t)
	}
	if scansInto(fn) {
		return hasMethodShape(t, scanMethods)
	}
	switch fn.Pkg().Path() {
	case "fmt", "log":
		return hasMethodShape(t, formatMethods)
	case "encoding/json":
		return hasMethodShape(t, marshalMethods)
	case "log/slog":
		return hasMethodShape(t, formatMethods) || hasMethodShape(t, marshalMethods) || hasMethodShape(t, logMethods)
	}
	return hasMethods(t)
}

// hasMethodShape는 T나 *T가 이름과 서명이 맞는 메서드를 하나라도 가지는지 본다. 이름만 같고 서명이 다르면 부르지 않는다.
func hasMethodShape(t types.Type, shapes map[string]methodShape) bool {
	for name, shape := range shapes {
		obj, _, _ := types.LookupFieldOrMethod(t, true, nil, name)
		fn, ok := obj.(*types.Func)
		if ok && !fn.Signature().Variadic() && matches(fn.Signature().Params(), shape.params) && matches(fn.Signature().Results(), shape.results) {
			return true
		}
	}
	return false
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

// takesInterface는 i번째 인자를 인터페이스로 받는지 본다(가변 파라미터는 원소로).
func takesInterface(sig *types.Signature, i int) bool {
	t := argumentType(sig, i)
	return t != nil && types.IsInterface(t)
}

// takesAny는 i번째 인자를 메서드 없는 인터페이스로 받는지 본다.
func takesAny(sig *types.Signature, i int) bool {
	t := argumentType(sig, i)
	if t == nil {
		return false
	}
	iface, ok := t.Underlying().(*types.Interface)
	return ok && iface.Empty()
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

// hasMethods는 T나 *T에 메서드가 있는 타입인지 본다.
func hasMethods(t types.Type) bool {
	return types.NewMethodSet(t).Len() > 0 || types.NewMethodSet(types.NewPointer(t)).Len() > 0
}

// writesText는 읽기만 하는 패키지의 함수 가운데 i번째 인자로 받은 바이트 슬라이스에 써넣는 것인지 본다: Reader의 Read
// 계열과, 첫 인자 뒤에 붙이는 Append 계열(`fmt.Appendf(b[:0], …)`)이다. Append의 나머지 인자는 읽기만 한다.
func writesText(fn *types.Func, i int) bool {
	return strings.HasPrefix(fn.Name(), "Read") || (i == 0 && strings.HasPrefix(fn.Name(), "Append"))
}
