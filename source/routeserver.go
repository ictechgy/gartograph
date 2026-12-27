// http.Server가 실제로 쓰는 핸들러 — Handler 필드는 서버를 시작할 때 담긴 값만 요청을 받는다.
//
// 서버 값(리터럴·new·영값 변수)마다 노드를 두고 라우터와 같은 흐름으로 따라가, 같은 서버의 Handler에 넣는 자리들을
// 모은다. 시작하거나 밖으로 나가기 전에 조건 없이 덮어쓴 값은 서빙되지 않는다. 덮어썼는지 확정하지 못하면 그 라우터의
// 접두사를 모르는 것으로 둔다.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"
)

// serverType은 흐름을 따라가는 서버 타입이다.
const serverType = "net/http.Server"

// handlerSite는 서버의 Handler를 쓰거나 읽는 자리다. 서버는 식(base), 임베드한 필드(obj), 리터럴이 만든 노드(node) 가운데
// 하나로 안다.
type handlerSite struct {
	fn   any
	path []ast.Node
	pkg  *packages.Package
	base ast.Expr
	obj  types.Object
	node *routerNode
	cell *flowCell
	// server와 inner는 서버를 고른 식과 그 안에서 거친 임베드 필드들이고, ref는 거슬러 찾은 서버다.
	server ast.Expr
	inner  []serverStep
	ref    serverRef
	// isNil은 nil을 넣는 자리다(Handler를 적지 않은 리터럴 포함) — 서버는 http.DefaultServeMux를 쓴다.
	isNil bool
}

// at은 자리의 노드다(패키지 선언이면 nil).
func (s handlerSite) at() ast.Node {
	if len(s.path) == 0 {
		return nil
	}
	return s.path[len(s.path)-1]
}

// handlerState는 Handler에 넣은 값이 서빙에 닿는지다.
type handlerState int

const (
	handlerServed   handlerState = iota // 서버가 이 값으로 시작한다
	handlerUnsure                       // 다른 값이 덮어썼을 수 있다
	handlerReplaced                     // 시작하기 전에 반드시 덮어쓴다
)

// isServerHandler는 변수가 http.Server의 Handler 필드인지 본다.
func isServerHandler(v types.Object) bool {
	field, ok := v.(*types.Var)
	return ok && field.IsField() && field.Pkg() != nil && field.Pkg().Path() == "net/http" && field.Name() == "Handler"
}

// serverNode는 서버를 만드는 자리의 노드다.
func (f *routeFlow) serverNode(pos token.Pos, p *packages.Package) *routerNode {
	n := f.node(pos, "", nodeServer, 0, p, nil)
	f.serverAt[n] = pos
	return n
}

// handlerSite는 지금 자리에서 selector(`s.Handler`)로 고른 서버의 자리다.
func (w *flowWalker) handlerSite(sel *ast.SelectorExpr) handlerSite {
	site := handlerSite{fn: w.enclosing(), path: slices.Clone(w.path), pkg: w.p, base: sel.X, obj: w.targetObject(sel.X), cell: newFlowCell(), server: sel.X}
	if s := w.info().Selections[sel]; s != nil {
		if fields := selectedFields(s); len(fields) > 1 {
			site.inner = fieldSteps(fields[:len(fields)-1])
		}
		if embedded := embeddedOwner(s); embedded != nil {
			site.base, site.obj = nil, embedded
		}
	}
	return site
}

// writeHandler는 `s.Handler = value`를 적는다.
func (w *flowWalker) writeHandler(lhs, value ast.Expr) {
	sel, ok := unparen(lhs).(*ast.SelectorExpr)
	if !ok {
		return
	}
	site := w.handlerSite(sel)
	site.isNil = isNilExpr(w.info(), value)
	if !site.isNil {
		w.exprInto(site.cell, value)
	}
	w.f.handlerWrites = append(w.f.handlerWrites, site)
}

// newServer는 서버를 만드는 자리를 적는다. handler가 nil이면 Handler를 적지 않은 것이다.
func (w *flowWalker) newServer(pos token.Pos, handler ast.Expr) *routerNode {
	site := handlerSite{fn: w.enclosing(), path: slices.Clone(w.path), pkg: w.p, node: w.f.serverNode(pos, w.p), cell: newFlowCell()}
	site.isNil = handler == nil || isNilExpr(w.info(), handler)
	if !site.isNil {
		w.exprInto(site.cell, handler)
	}
	w.f.handlerWrites = append(w.f.handlerWrites, site)
	return site.node
}

// serverKeys는 자리의 서버가 될 수 있는 값들이다: 만든 자리의 노드, 만든 자리를 모르면 그 변수·필드 자신.
func (f *routeFlow) serverKeys(s handlerSite) []any {
	var set nodeSet
	switch {
	case s.node != nil:
		return []any{s.node}
	case s.base != nil:
		set = f.eval(s.pkg.TypesInfo, s.pkg, s.base)
	default:
		set = f.cell(s.obj).nodes
	}
	var out []any
	for _, n := range set.known() {
		out = append(out, n)
	}
	if (len(out) == 0 || set[f.unknownValue] || set[f.unknownCaller]) && s.obj != nil {
		out = append(out, s.obj)
	}
	return out
}

// resolveSites는 Handler를 쓰고 읽는 자리마다 어느 서버인지 찾는다.
func (f *routeFlow) resolveSites() {
	resolve := func(site handlerSite) serverRef {
		if site.node != nil {
			return serverRef{root: site.node, exact: true, fresh: true}
		}
		return f.serverRefOf(site.pkg.TypesInfo, site.server, site.inner, site.path)
	}
	for i := range f.handlerWrites {
		f.handlerWrites[i].ref = resolve(f.handlerWrites[i])
	}
	for _, sel := range f.handlerReadOrder {
		read := f.handlerReads[sel]
		read.ref = resolve(read)
		f.handlerReads[sel] = read
	}
}

// bindHandlerReads는 `s.Handler`를 읽는 식에 그 자리까지 살아 있는 값들을 잇고, 다시 계산할 규칙 번호를 돌려준다.
func (f *routeFlow) bindHandlerReads() []int {
	f.resolveSites()
	first := len(f.rules)
	for _, sel := range f.handlerReadOrder {
		read := f.handlerReads[sel]
		for i, write := range f.handlerWrites {
			if !write.isNil && f.reachesRead(i, read) {
				f.rules = append(f.rules, flowRule{dst: read.cell, src: write.cell})
			}
		}
	}
	f.uses = map[int][]serverEvent{} // 전파가 이어지면 어느 이름이 어느 서버인지도 넓어진다
	out := make([]int, 0, len(f.rules)-first)
	for i := first; i < len(f.rules); i++ {
		out = append(out, i)
	}
	return out
}

// reachesRead는 쓰기 i의 값이 읽는 자리까지 남을 수 있는지 본다.
func (f *routeFlow) reachesRead(i int, read handlerSite) bool {
	write := f.handlerWrites[i]
	if f.alias(write, read) == aliasNever {
		return false
	}
	if write.fn != read.fn || len(write.path) == 0 {
		return true
	}
	if !mayFollow(write.path, read.path, f.bornAt(write)) {
		return false
	}
	for j, other := range f.handlerWrites {
		if j != i && other.fn == write.fn && len(other.path) > 0 && other.at().End() <= read.at().Pos() && f.surelyFollows(i, other) {
			return false
		}
	}
	return true
}

// surelyFollows는 쓰기 i를 지나 더 아래로 간 실행이 같은 서버의 쓰기 b를 반드시 지나는지 본다. 함수가 b 앞에서 끝나는 것은
// 아래의 읽기와 상관없다.
func (f *routeFlow) surelyFollows(i int, b handlerSite) bool {
	a := f.handlerWrites[i]
	born := f.bornAt(a)
	return b.node == nil && f.alias(a, b) == aliasMust && straight(a.path, b.path) && mayFollow(a.path, b.path, born) &&
		!slices.ContainsFunc(f.eventsOf(i), func(e serverEvent) bool { return e.use == serverJumps && e.before(b.path, born) })
}

// bornAt은 자리의 서버를 만든 위치다(모르면 NoPos).
func (f *routeFlow) bornAt(site handlerSite) token.Pos {
	switch root := site.ref.root.(type) {
	case *routerNode:
		return f.serverAt[root]
	case types.Object:
		return root.Pos()
	case ast.Node:
		return root.Pos()
	}
	return token.NoPos
}

// overwrites는 쓰기 b가 쓰기 i의 값을 덮는지 본다. handlerServed는 b가 그 값의 서빙에 영향이 없다는 뜻이다. 두 쓰기의
// 서버가 반드시 같을 때만 덮는다.
func (f *routeFlow) overwrites(i int, b handlerSite) handlerState {
	a := f.handlerWrites[i]
	if b.node != nil {
		return handlerServed // 서버를 만들며 넣은 값은 언제나 처음이다
	}
	alias := f.alias(a, b)
	if alias == aliasNever {
		return handlerServed
	}
	if a.fn != b.fn {
		return f.overwritesAcross(a, b)
	}
	if len(a.path) == 0 || len(b.path) == 0 {
		return handlerUnsure
	}
	if !mayFollow(a.path, b.path, f.bornAt(a)) {
		return handlerServed
	}
	state := f.usedBetween(i, b)
	if state == handlerReplaced && (alias != aliasMust || !straight(a.path, b.path)) {
		return handlerUnsure
	}
	return state
}

// overwritesAcross는 서로 다른 함수의 두 쓰기를 부르는 자리의 순서로 견준다. 늘 a보다 먼저 끝나는 쓰기만 영향이 없다.
func (f *routeFlow) overwritesAcross(a, b handlerSite) handlerState {
	if len(a.path) == 0 {
		return handlerUnsure
	}
	if calls, ok := f.callsWithin(b.fn, a.fn); ok && !sharedLoop(a.path, token.NoPos) &&
		!slices.ContainsFunc(calls, func(pos token.Pos) bool { return pos >= a.at().Pos() }) {
		return handlerServed
	}
	if calls, ok := f.callsWithin(a.fn, b.fn); ok && len(b.path) > 0 && !sharedLoop(b.path, token.NoPos) &&
		!slices.ContainsFunc(calls, func(pos token.Pos) bool { return pos <= b.at().End() }) {
		return handlerServed
	}
	return handlerUnsure
}

// callsWithin은 함수 fn을 부르는 자리가 모두 caller 안에 있을 때 그 위치들이다.
func (f *routeFlow) callsWithin(fn, caller any) ([]token.Pos, bool) {
	sites := f.sites[fn]
	if len(sites) == 0 || f.usedAsValue[fn] {
		return nil, false
	}
	out := make([]token.Pos, len(sites))
	for i, site := range sites {
		if site.at.fn != caller {
			return nil, false
		}
		out[i] = site.at.pos
	}
	return out, true
}

// usedBetween은 쓰기 i와 자리 b 사이에서 서버가 쓰이는지 본다: 시작하거나 복사하거나 돌려주면 그 값이 서빙되고
// (handlerServed), 다른 함수로 나가면 알 수 없고(handlerUnsure), 필드만 읽고 쓰면 b가 그 값을 덮는다(handlerReplaced). b에
// 닿지 않고 함수가 끝날 수 있으면 그때까지 담아 둔 서버가 앞의 값으로 시작한다.
func (f *routeFlow) usedBetween(i int, b handlerSite) handlerState {
	a, events := f.handlerWrites[i], f.eventsOf(i)
	born, outside := f.bornAt(a), f.reachedOutside(a)
	held := outside || slices.ContainsFunc(events, func(e serverEvent) bool {
		return (e.use == serverHeld || e.use == serverStored) && e.before(b.path, born)
	})
	state := handlerReplaced
	for _, e := range events {
		if !e.before(b.path, born) {
			continue
		}
		if e.use == serverStarts {
			return handlerServed // 이미 도는 서버는 요청마다 Handler를 다시 읽으므로 앞에서 시작했어도 이 값이 서빙된다
		}
		if !mayFollow(a.path, e.path, born) {
			continue
		}
		switch e.use {
		case serverCopied, serverReturned:
			return handlerServed
		case serverLeaves, serverJumps:
			state = handlerUnsure
		case serverCalls:
			if held && e.at < b.at().Pos() {
				state = handlerUnsure
			}
		case serverExits:
			if left := leftAt(e, events, outside, born); left == handlerServed {
				return handlerServed
			} else if left == handlerUnsure {
				state = handlerUnsure
			}
		}
	}
	return state
}

// leftAt은 함수가 exit에서 끝날 때 그때의 Handler가 서빙되는지 본다: 앞에서 defer에 담았으면 시작하고, 밖에서 닿으면 모른다.
func leftAt(exit serverEvent, events []serverEvent, outside bool, born token.Pos) handlerState {
	state := handlerReplaced
	if outside {
		state = handlerUnsure
	}
	for _, e := range events {
		if !e.before(exit.path, born) {
			continue
		}
		switch e.use {
		case serverDeferred, serverDeferredLater:
			return handlerServed
		case serverStored, serverLeaves, serverPassedLater:
			state = handlerUnsure
		}
	}
	return state
}

// reachedOutside는 쓰기를 담은 함수가 끝나도 다른 함수가 그 서버에 닿는지 본다: 함수 밖에서 만들었거나 밖에도 담겨 있다.
func (f *routeFlow) reachedOutside(a handlerSite) bool {
	if !a.ref.fresh || f.sharedServer(a) {
		return true
	}
	lit, ok := a.fn.(*ast.FuncLit)
	born := f.bornAt(a)
	return ok && (born < lit.Pos() || born >= lit.End())
}

// sameServer는 식이 자리 a의 서버를 가리킬 수 있는지 본다. held면 어느 서버인지 모르는 식도 그 서버일 수 있다.
func (f *routeFlow) sameServer(a handlerSite, expr ast.Expr, path []ast.Node, held bool) bool {
	n := handlerSite{pkg: a.pkg, base: expr, ref: f.serverRefOf(a.pkg.TypesInfo, expr, nil, path)}
	switch e := unparen(expr).(type) {
	case *ast.Ident:
		n.obj = a.pkg.TypesInfo.ObjectOf(e)
	case *ast.SelectorExpr:
		n.obj = a.pkg.TypesInfo.Uses[e.Sel]
	}
	if f.alias(a, n) != aliasNever {
		return true
	}
	if !held || n.ref.fresh {
		return false
	}
	return !slices.ContainsFunc(f.serverKeys(n), func(key any) bool { _, isNode := key.(*routerNode); return isNode })
}

// sharedServer는 서버가 필드·원소나 패키지 변수에도 담겨 있어 다른 함수가 시작할 수 있는지 본다.
func (f *routeFlow) sharedServer(a handlerSite) bool {
	outside := func(obj types.Object) bool {
		v, ok := obj.(*types.Var)
		return ok && (v.IsField() || (v.Pkg() != nil && v.Parent() == v.Pkg().Scope()))
	}
	if root, ok := a.ref.root.(types.Object); len(a.ref.steps) > 0 || (ok && outside(root)) {
		return true
	}
	for _, key := range f.serverKeys(a) {
		n, ok := key.(*routerNode)
		if !ok {
			if outside(key.(types.Object)) {
				return true
			}
			continue
		}
		for obj, cell := range f.cells {
			if cell.nodes[n] && outside(obj) {
				return true
			}
		}
	}
	return false
}

// abandoned는 쓰기 i의 서버를 담은 하나뿐인 지역 변수가 시작 전에 다른 서버로 바뀌는지 본다.
func (f *routeFlow) abandoned(i int) bool {
	a := f.handlerWrites[i]
	n, ok := a.ref.root.(*routerNode)
	if !ok || !a.ref.exact || len(a.path) == 0 || f.sharedServer(a) {
		return false
	}
	var holder types.Object
	for obj, cell := range f.cells {
		if cell.nodes[n] {
			if holder != nil {
				return false
			}
			holder = obj
		}
	}
	for _, set := range f.serverSets {
		if holder == nil || set.obj != holder || set.fn != a.fn || !mayFollow(a.path, set.path, f.bornAt(a)) || !straight(a.path, set.path) {
			continue
		}
		held := slices.ContainsFunc(f.eventsOf(i), func(e serverEvent) bool {
			switch e.use {
			case serverHeld, serverStored, serverDeferred, serverPassedLater:
				return e.before(set.path, f.bornAt(a))
			}
			return false
		})
		if !held && f.usedBetween(i, set) == handlerReplaced {
			return true
		}
	}
	return false
}

// resolveServers는 서버가 실제로 쓰는 핸들러의 라우터를 서빙된 것으로, 덮어썼는지 모르는 것은 빠져나간 것으로 적는다.
// 다른 값으로 어차피 서빙되는 라우터는 모름으로 낮추지 않는다. 어느 서버인지 모르는 쓰기는 덮어쓰였다고 보지 않는다.
func (f *routeFlow) resolveServers() {
	f.resolveSites()
	states := make([]handlerState, len(f.handlerWrites))
	for i := range f.handlerWrites {
		if f.abandoned(i) {
			states[i] = handlerReplaced
			continue
		}
		for j, other := range f.handlerWrites {
			if j != i {
				states[i] = max(states[i], f.overwrites(i, other))
			}
		}
	}
	for i, write := range f.handlerWrites {
		if states[i] != handlerServed {
			continue
		}
		if write.isNil {
			f.defaultServeMux().served = true
		}
		for _, n := range write.cell.nodes.known() {
			n.served = true
		}
	}
	for i, write := range f.handlerWrites {
		if states[i] != handlerUnsure {
			continue
		}
		if mux := f.defaultServeMux(); write.isNil && !mux.served {
			mux.maybeServed = true
		}
		for _, n := range write.cell.nodes.known() {
			if !n.served && (n.kind == nodeStrip || n.kind == nodeRoot) {
				n.escaped = true
			}
		}
	}
}

// zeroServers는 값 없이 선언한 서버 변수(`var s http.Server`)의 노드를 둔다. 포인터 변수는 nil이라 서버가 아니다.
func (w *flowWalker) zeroServers(s *ast.ValueSpec) {
	for _, name := range s.Names {
		obj := w.info().Defs[name]
		if obj == nil || typeKey(obj.Type()) != serverType {
			continue
		}
		if _, isStruct := obj.Type().Underlying().(*types.Struct); isStruct {
			w.f.rules = append(w.f.rules, flowRule{dst: w.f.cell(obj), node: w.newServer(name.Pos(), nil)})
		}
	}
}

// literalField는 struct 리터럴이 필드 name에 넣은 식이다(적지 않았으면 nil).
func literalField(lit *ast.CompositeLit, st *types.Struct, name string) ast.Expr {
	for i, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok && key.Name == name {
				return kv.Value
			}
		} else if i < st.NumFields() && st.Field(i).Name() == name {
			return elt
		}
	}
	return nil
}
