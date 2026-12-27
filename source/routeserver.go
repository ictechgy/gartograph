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
	"strings"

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
	site := handlerSite{fn: w.enclosing(), path: slices.Clone(w.path), pkg: w.p, base: sel.X, obj: w.targetObject(sel.X), cell: newFlowCell()}
	if s := w.info().Selections[sel]; s != nil {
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

// writesByServer는 서버마다 Handler를 쓰는 자리의 번호들이다.
func (f *routeFlow) writesByServer() map[any][]int {
	out := map[any][]int{}
	for i, write := range f.handlerWrites {
		for _, key := range f.serverKeys(write) {
			out[key] = append(out[key], i)
		}
	}
	return out
}

// bindHandlerReads는 `s.Handler`를 읽는 식에 그 자리까지 살아 있는 값들을 잇고, 다시 계산할 규칙 번호를 돌려준다.
func (f *routeFlow) bindHandlerReads() []int {
	first := len(f.rules)
	writes := f.writesByServer()
	for _, sel := range f.handlerReadOrder {
		read := f.handlerReads[sel]
		seen := map[int]bool{}
		for _, key := range f.serverKeys(read) {
			for _, i := range writes[key] {
				if !seen[i] && !f.handlerWrites[i].isNil && f.reachesRead(i, writes[key], read, key) {
					seen[i] = true
					f.rules = append(f.rules, flowRule{dst: read.cell, src: f.handlerWrites[i].cell})
				}
			}
		}
	}
	out := make([]int, 0, len(f.rules)-first)
	for i := first; i < len(f.rules); i++ {
		out = append(out, i)
	}
	return out
}

// reachesRead는 쓰기 i의 값이 읽는 자리까지 남을 수 있는지 본다.
func (f *routeFlow) reachesRead(i int, siblings []int, read handlerSite, key any) bool {
	write := f.handlerWrites[i]
	if write.fn != read.fn || len(write.path) == 0 {
		return true
	}
	if !mayFollow(write.path, read.path, f.bornAt(key)) {
		return false
	}
	for _, j := range siblings {
		other := f.handlerWrites[j]
		if j != i && other.fn == write.fn && f.overwrites(write, other, key) == handlerReplaced && other.at().End() <= read.at().Pos() {
			return false
		}
	}
	return true
}

// bornAt은 서버를 만든 위치다(모르면 NoPos).
func (f *routeFlow) bornAt(key any) token.Pos {
	n, _ := key.(*routerNode)
	return f.serverAt[n]
}

// overwrites는 쓰기 b가 같은 서버에 넣은 a의 값을 덮는지 본다. handlerServed는 b가 a의 서빙에 영향이 없다는 뜻이다.
func (f *routeFlow) overwrites(a, b handlerSite, key any) handlerState {
	if b.node != nil {
		return handlerServed // 서버를 만들며 넣은 값은 언제나 처음이다
	}
	if a.fn != b.fn {
		return f.overwritesAcross(a, b)
	}
	if len(a.path) == 0 || len(b.path) == 0 {
		return handlerUnsure
	}
	if !mayFollow(a.path, b.path, f.bornAt(key)) {
		return handlerServed
	}
	stmts, straight := between(a.path, b.path)
	if !straight {
		stmts = f.sharedStatements(a.path, b.path)
	}
	state := f.usedBetween(stmts, a, b, key)
	if state == handlerReplaced && !straight {
		return handlerUnsure
	}
	return state
}

// sharedStatements는 두 자리를 함께 담은 문장 목록에서 a의 문장부터 b의 문장 앞까지다.
func (f *routeFlow) sharedStatements(a, b []ast.Node) []ast.Stmt {
	at := commonAncestor(a, b)
	if at < 0 || at == len(a)-1 || at == len(b)-1 {
		return nil
	}
	var out []ast.Stmt
	for _, stmt := range statementList(a[at]) {
		if stmt.Pos() >= a[at+1].Pos() && stmt.Pos() < b[at+1].Pos() {
			out = append(out, stmt)
		}
	}
	return out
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

// usedBetween은 a와 b 사이에서 서버가 쓰이는지 본다: 시작하면 a가 서빙되고(handlerServed), 다른 함수로 나가면 알 수 없고
// (handlerUnsure), 필드만 읽고 쓰면 b가 a를 덮는다(handlerReplaced).
func (f *routeFlow) usedBetween(stmts []ast.Stmt, a, b handlerSite, key any) handlerState {
	state := handlerReplaced
	if a.node != nil && passedOn(a.path) {
		state = handlerUnsure // `start(&http.Server{…})`는 만든 문장 안에서 이미 나갔다
	}
	shared := f.sharedServer(key)
	info := a.pkg.TypesInfo
	started := false
	for _, stmt := range stmts {
		var path []ast.Node
		ast.Inspect(stmt, func(n ast.Node) bool {
			if n == nil {
				path = path[:len(path)-1]
				return true
			}
			path = append(path, n)
			if n.Pos() < a.at().End() || n.Pos() >= b.at().Pos() {
				return true
			}
			switch n := n.(type) {
			case *ast.BranchStmt:
				state = handlerUnsure
			case *ast.CallExpr:
				if fn := f.idx.resolveCall(info, n).fn; shared && !info.Types[n.Fun].IsType() && !info.Types[n.Fun].IsBuiltin() && (fn == nil || f.module[fn.Pkg()]) {
					state = handlerUnsure // 필드나 패키지 변수에 담긴 서버는 모듈 함수가 시작할 수 있다
				}
			case ast.Expr:
				if typeKey(info.TypeOf(n)) != serverType || info.Types[n].IsType() || !f.sameServer(a.pkg, n, key) {
					return true
				}
				switch use := serverUseOf(info, path); {
				case use == serverStarts:
					started = true
				case use == serverLeaves:
					state = handlerUnsure
				}
			}
			return true
		})
	}
	if started {
		return handlerServed
	}
	return state
}

// sameServer는 식이 key의 서버를 가리킬 수 있는지 본다.
func (f *routeFlow) sameServer(p *packages.Package, expr ast.Expr, key any) bool {
	var obj types.Object
	switch e := unparen(expr).(type) {
	case *ast.Ident:
		obj = p.TypesInfo.ObjectOf(e)
	case *ast.SelectorExpr:
		obj = p.TypesInfo.Uses[e.Sel]
	}
	return slices.Contains(f.serverKeys(handlerSite{pkg: p, base: expr, obj: obj}), key)
}

// sharedServer는 서버가 필드나 패키지 변수에도 담겨 있어 다른 함수가 시작할 수 있는지 본다.
func (f *routeFlow) sharedServer(key any) bool {
	outside := func(obj types.Object) bool {
		v, ok := obj.(*types.Var)
		return ok && (v.IsField() || (v.Pkg() != nil && v.Parent() == v.Pkg().Scope()))
	}
	n, ok := key.(*routerNode)
	if !ok {
		return outside(key.(types.Object))
	}
	for obj, cell := range f.cells {
		if cell.nodes[n] && outside(obj) {
			return true
		}
	}
	return false
}

// passedOn은 리터럴이 놓인 문장 안에서 다른 함수로 넘어가거나 반환되는지 본다.
func passedOn(path []ast.Node) bool {
	for i := len(path) - 2; i >= 0; i-- {
		switch path[i].(type) {
		case *ast.CallExpr, *ast.ReturnStmt, *ast.SendStmt:
			return true
		case *ast.BlockStmt, *ast.FuncLit:
			return false
		}
	}
	return false
}

// serverUse는 서버 식의 쓰임이다.
type serverUse int

const (
	serverStays  serverUse = iota // 필드를 읽고 쓰거나 다른 이름에 담는다
	serverStarts                  // 요청을 받기 시작한다
	serverLeaves                  // 다른 함수가 시작할 수 있는 곳으로 나간다
)

// serverUseOf는 경로 끝의 서버 식이 어떻게 쓰이는지 본다.
func serverUseOf(info *types.Info, path []ast.Node) serverUse {
	expr := path[len(path)-1]
	inClosure, launched := false, false
	for i, n := range path[:len(path)-1] {
		switch n.(type) {
		case *ast.FuncLit:
			inClosure = true
			launched = false
			if i >= 2 {
				_, launched = path[i-2].(*ast.GoStmt)
			}
		}
	}
	for i := len(path) - 2; i >= 0; i-- {
		switch parent := path[i].(type) {
		case *ast.ParenExpr, *ast.StarExpr, *ast.UnaryExpr:
			expr = parent
			continue
		case *ast.SelectorExpr:
			if parent.Sel == expr {
				return serverStays // 바깥 선택식에서 본다
			}
			s := info.Selections[parent]
			if s == nil || s.Kind() != types.MethodVal {
				return serverStays
			}
			switch name := s.Obj().Name(); {
			case strings.HasPrefix(name, "ListenAndServe") || strings.HasPrefix(name, "Serve"):
				if inClosure && !launched {
					return serverLeaves
				}
				return serverStarts
			}
			return serverStays // Close·Shutdown 같은 나머지 메서드는 시작하지 않는다
		case *ast.AssignStmt, *ast.ValueSpec, *ast.KeyValueExpr, *ast.CompositeLit, *ast.BinaryExpr, *ast.ExprStmt:
			if inClosure {
				return serverLeaves
			}
			return serverStays
		}
		return serverLeaves
	}
	return serverStays
}

// abandoned는 a의 서버를 담은 하나뿐인 지역 변수가 시작 전에 다른 서버로 바뀌는지 본다.
func (f *routeFlow) abandoned(a handlerSite, key any) bool {
	n, ok := key.(*routerNode)
	if !ok || len(a.path) == 0 || f.sharedServer(key) {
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
		if holder == nil || set.obj != holder || set.fn != a.fn || !mayFollow(a.path, set.path, f.bornAt(key)) {
			continue
		}
		if stmts, straight := between(a.path, set.path); straight && f.usedBetween(stmts, a, set, key) == handlerReplaced {
			return true
		}
	}
	return false
}

// resolveServers는 서버가 실제로 쓰는 핸들러의 라우터를 서빙된 것으로, 덮어썼는지 모르는 것은 빠져나간 것으로 적는다.
// 다른 값으로 어차피 서빙되는 라우터는 모름으로 낮추지 않는다.
func (f *routeFlow) resolveServers() {
	states := make([]handlerState, len(f.handlerWrites))
	for i := range states {
		states[i] = handlerReplaced
	}
	writes := f.writesByServer()
	for i, write := range f.handlerWrites {
		for _, key := range f.serverKeys(write) {
			state := handlerServed
			if f.abandoned(write, key) {
				state = handlerReplaced
			}
			for _, j := range writes[key] {
				if j != i {
					state = max(state, f.overwrites(write, f.handlerWrites[j], key))
				}
			}
			states[i] = min(states[i], state) // 한 식이 여러 서버를 가리키면 하나에서만 살아도 서빙된다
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
