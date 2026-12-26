// resty 클라이언트의 흐름 판정 둘.
//
//   - base URL 설정이 어느 클라이언트에서 "언제나" 실행되는가. 설정한 값만 후보로 내면, 분기 안에서만 설정하거나 다른
//     클라이언트에 설정한 실행에서 base가 비어 있다는 사실이 사라져 한쪽 주소를 유일한 대상으로 확정한다.
//   - 요청을 돌려주는 도우미가 부를 때마다 새 요청을 만드는가. 필드에 담아 둔 요청을 돌려주는 도우미라면 부른 자리마다의
//     설정이 한 요청에 쌓인다.
//
// 둘 다 증명될 때만 참이다. 증명하지 못하면 base를 모르는 후보를 함께 내거나 설정을 합친다.
package source

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

// funcBody는 모듈 함수(나 함수 리터럴)의 본문과 그 패키지다.
type funcBody struct {
	body *ast.BlockStmt
	pkg  *packages.Package
}

// flowPos는 함수 안의 한 지점이다. fn은 *types.Func나 *ast.FuncLit이고 패키지 수준이면 nil이다.
type flowPos struct {
	fn     any
	pos    token.Pos
	branch settledBranch
}

// settledBranch는 모든 가지가 같은 일을 하는 if 사슬에서 지점이 놓인 블록과, 사슬의 끝이다. 어느 가지로 갔는지는 사슬을
// 지난 뒤에만 상관없다 — 사슬 안의 다른 가지에서는 이 지점을 지나지 않았다. 그런 분기가 아니면 빈 값이다.
type settledBranch struct {
	block *ast.BlockStmt
	end   token.Pos
}

// reachedBefore는 같은 함수의 뒤 지점 now에 이르렀을 때 p를(나 p와 같은 일을 한 다른 가지를) 반드시 지났는지 본다.
func (p flowPos) reachedBefore(now token.Pos) bool {
	if now < p.pos {
		return false
	}
	b := p.branch
	return b.block == nil || now > b.end || now <= b.block.End()
}

// callSite는 모듈 함수를 부르는 자리 하나다.
type callSite struct {
	at     flowPos
	target callTarget
	pkg    *packages.Package
	// direct는 이 함수만 부르는 것이 확실한 호출인지다(인터페이스 디스패치는 거짓).
	direct bool
	// conditional은 감싸는 함수가 실행돼도 부르지 않을 수 있다는 표시다.
	conditional bool
}

// enclosing은 지금 훑는 함수의 키다(패키지 수준이면 nil).
func (w *flowWalker) enclosing() any {
	if len(w.fn) == 0 {
		return nil
	}
	return w.fn[len(w.fn)-1].key
}

// noteCall은 모듈 함수의 호출 자리와, 뒤에 함수를 되찾아야 하는 resty 호출의 자리를 적는다.
func (w *flowWalker) noteCall(call *ast.CallExpr, target callTarget) {
	key := funcKey(target.fn)
	if spec, ok := clientAPI[key]; restyConstructors[key] || (ok && spec.lib != libNetHTTP) {
		w.f.restyAt[call.Lparen] = w.enclosing()
	}
	callees, _ := w.f.callees(w.info(), call)
	if len(callees) == 0 {
		return
	}
	site := callSite{at: flowPos{fn: w.enclosing(), pos: call.Lparen}, target: target, pkg: w.p,
		direct: callees[0].key() == target.key(), conditional: w.inBranch(nil)}
	for _, callee := range callees {
		w.f.sites[callee.key()] = append(w.f.sites[callee.key()], site)
	}
}

// restyRoot는 식에서 resty 체인 설정과 포장을 벗긴 안쪽 식이다.
func (f *routeFlow) restyRoot(info *types.Info, expr ast.Expr) ast.Expr {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
			continue
		case *ast.StarExpr:
			expr = e.X
			continue
		case *ast.CallExpr:
			if target := f.idx.resolveCall(info, e); isRestyChain(target.fn) && target.recv != nil {
				expr = target.recv
				continue
			}
		}
		return expr
	}
}

// valuePath는 변수에서 필드를 따라간 식의 객체들이다(바깥 필드부터 변수까지). 다른 모양의 식이면 nil이다.
func (f *routeFlow) valuePath(info *types.Info, expr ast.Expr) []types.Object {
	var out []types.Object
	for {
		switch e := f.restyRoot(info, expr).(type) {
		case *ast.Ident:
			if obj := info.Uses[e]; obj != nil {
				return append(out, obj)
			}
			return nil
		case *ast.SelectorExpr:
			obj := info.Uses[e.Sel]
			if obj == nil {
				return nil
			}
			out = append(out, obj)
			if info.Selections[e] == nil {
				return out // 패키지 한정 변수
			}
			expr = e.X
			continue
		}
		return nil
	}
}

// samePath는 두 식의 객체 사슬이 같은지 본다. 읽지 못한 식(nil)은 무엇과도 같지 않다.
func samePath(a, b []types.Object) bool {
	if a == nil || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// setsBaseOf는 블록이 그 수신자의 base URL을 반드시 설정하는지 보는 함수다. 블록의 바로 아래 문장만 본다 — 안쪽 분기의
// 설정은 실행되지 않을 수 있다.
func (w *flowWalker) setsBaseOf(recv ast.Expr) func(*ast.BlockStmt) bool {
	path := w.f.valuePath(w.info(), recv)
	return func(block *ast.BlockStmt) bool {
		for _, stmt := range block.List {
			switch s := stmt.(type) {
			case *ast.ExprStmt:
				if samePath(path, w.baseReceiver(s.X)) {
					return true
				}
			case *ast.AssignStmt:
				for _, lhs := range s.Lhs {
					if w.isRestyBaseField(lhs) && samePath(path, w.f.valuePath(w.info(), unparen(lhs).(*ast.SelectorExpr).X)) {
						return true
					}
				}
				for _, rhs := range s.Rhs {
					if samePath(path, w.baseReceiver(rhs)) {
						return true
					}
				}
			}
		}
		return false
	}
}

// baseBranch는 지금 자리의 base 설정이 실행되지 않을 수 있는지와, 모든 가지가 설정해 그렇지 않다고 본 분기다.
func (w *flowWalker) baseBranch(recv ast.Expr) (bool, settledBranch) {
	if recv == nil || w.inBranch(w.setsBaseOf(recv)) {
		return true, settledBranch{}
	}
	var b settledBranch
	for i := len(w.path) - 2; i >= 0; i-- {
		switch node := w.path[i].(type) {
		case *ast.FuncLit:
			return false, b
		case *ast.IfStmt:
			if block, ok := w.path[i+1].(*ast.BlockStmt); ok && b.block == nil {
				b.block = block
			}
			if b.block != nil {
				b.end = node.End()
			}
		}
	}
	return false, b
}

// jumpsOver는 함수 본문에 문장을 건너뛰는 이동(goto, 블록·if에 붙인 라벨의 break)이 있는지 본다. 있으면 글의 순서가 실행을
// 증명하지 못한다.
func jumpsOver(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BranchStmt:
			found = found || s.Tok == token.GOTO
		case *ast.LabeledStmt:
			switch s.Stmt.(type) {
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			default:
				found = true
			}
		}
		return true
	})
	return found
}

// baseReceiver는 체인 호출 식 안에 base URL 설정이 있으면 그 수신자의 객체 사슬이다(없으면 nil).
func (w *flowWalker) baseReceiver(expr ast.Expr) []types.Object {
	for {
		call, ok := unparen(expr).(*ast.CallExpr)
		if !ok {
			return nil
		}
		target := w.f.idx.resolveCall(w.info(), call)
		if target.recv == nil {
			return nil
		}
		if restySetters[funcKey(target.fn)] == setBaseURL {
			return w.f.valuePath(w.info(), target.recv)
		}
		expr = target.recv
	}
}

// baseStep은 base 설정이 언제나 실행되는지 거슬러 올라가는 한 단계다. recv는 이 함수 안에서 클라이언트를 가리키는
// 식이고(nil이면 앞 단계가 이미 확인했다), anchor는 이른 return의 영향을 볼 변수를 담은 식이다.
type baseStep struct {
	at           flowPos
	pkg          *packages.Package
	recv, anchor ast.Expr
	// passed는 여기까지 거친 지점들이다.
	passed []flowPos
}

// alwaysSets는 base 설정이 클라이언트 노드 n에 언제나 실행됨이 증명되면 거친 지점들을 돌려준다(아니면 nil).
// 설정을 담은 함수에서 시작해, n을 만든 함수에 이를 때까지 조건 없이 부르는 자리를 거슬러 올라간다.
func (f *routeFlow) alwaysSets(c restyCall, n *routerNode) []flowPos {
	if c.conditional {
		return nil
	}
	homes := f.homesOf(n)
	queue := []baseStep{{at: c.at, pkg: c.pkg, recv: c.recv, anchor: c.recv}}
	seen := map[any]bool{}
	for len(queue) > 0 {
		step := queue[0]
		queue = queue[1:]
		if seen[step.at.fn] {
			continue
		}
		seen[step.at.fn] = true
		if body := f.bodies[step.at.fn].body; body != nil && jumpsOver(body) {
			continue
		}
		step.passed = append(step.passed[:len(step.passed):len(step.passed)], step.at)
		param := -2
		if step.recv != nil {
			if param = f.paramIndex(step); param == -2 && !f.onlyNode(step, n) {
				continue
			}
		}
		if param == -2 && (homes[step.at.fn] || (homes[nil] && startsProgram(step.at.fn))) {
			if !f.leavesBefore(step) {
				return step.passed
			}
			continue
		}
		if step.at.fn == nil || len(f.returnsBefore(step.at)) > 0 {
			continue
		}
		for _, site := range f.sites[step.at.fn] {
			if !site.direct || site.conditional {
				continue
			}
			next := baseStep{at: site.at, pkg: site.pkg, anchor: site.target.recv, passed: step.passed}
			switch {
			case param == -1:
				next.recv = site.target.recv
			case param >= 0 && !site.target.tuple && param < len(site.target.args):
				next.recv, next.anchor = site.target.args[param], site.target.args[param]
			}
			if param != -2 && next.recv == nil {
				continue
			}
			queue = append(queue, next)
		}
	}
	return nil
}

// paramIndex는 클라이언트 식이 지금 함수의 파라미터 자신이면 그 번호다(리시버는 -1, 파라미터가 아니면 -2).
func (f *routeFlow) paramIndex(step baseStep) int {
	id, ok := f.restyRoot(step.pkg.TypesInfo, step.recv).(*ast.Ident)
	if !ok {
		return -2
	}
	obj := step.pkg.TypesInfo.Uses[id]
	var sig *types.Signature
	switch fn := step.at.fn.(type) {
	case *types.Func:
		sig = fn.Signature()
	case *ast.FuncLit:
		sig, _ = step.pkg.TypesInfo.TypeOf(fn).(*types.Signature)
	}
	if sig == nil || obj == nil {
		return -2
	}
	if sig.Recv() == obj {
		return -1
	}
	for i := range sig.Params().Len() {
		if sig.Params().At(i) == obj && !(sig.Variadic() && i == sig.Params().Len()-1) {
			return i
		}
	}
	return -2
}

// onlyNode는 식이 가리킬 수 있는 클라이언트가 n 하나뿐인지 본다. 필드는 인스턴스를 합쳐 담으므로, 둘 이상이면 이 설정이
// 어느 것에 닿는지 모른다.
func (f *routeFlow) onlyNode(step baseStep, n *routerNode) bool {
	set := f.eval(step.pkg.TypesInfo, step.pkg, step.recv)
	return len(set) == 1 && set[n]
}

// homesOf는 클라이언트를 만든 함수와, 그 함수를 부르는 자리가 모듈에 하나뿐이면 부르는 함수들이다. 호출이 둘 이상이면 한
// 노드가 서로 다른 클라이언트를 뜻하므로 부른 쪽의 설정은 그중 하나에만 닿는다.
func (f *routeFlow) homesOf(n *routerNode) map[any]bool {
	homes := map[any]bool{}
	if n.call == nil {
		return homes
	}
	fn, ok := f.restyAt[n.call.Lparen]
	for ok && !homes[fn] {
		homes[fn] = true
		sites := f.sites[fn]
		if fn == nil || len(sites) != 1 || !sites[0].direct || f.usedAsValue[fn] {
			break
		}
		fn = sites[0].at.fn
	}
	return homes
}

// startsProgram은 다른 코드보다 먼저 언제나 실행되는 함수(init, main 패키지의 main)인지 본다.
func startsProgram(key any) bool {
	fn, ok := key.(*types.Func)
	if !ok || fn.Signature().Recv() != nil {
		return false
	}
	return fn.Name() == "init" || (fn.Name() == "main" && fn.Pkg().Name() == "main")
}

// returnsBefore는 지점보다 앞에 있는 return이다.
func (f *routeFlow) returnsBefore(at flowPos) []*ast.ReturnStmt {
	var out []*ast.ReturnStmt
	if body := f.bodies[at.fn].body; body != nil {
		for _, ret := range functionReturns(body) {
			if ret.Pos() < at.pos {
				out = append(out, ret)
			}
		}
	}
	return out
}

// leavesBefore는 클라이언트를 만든 함수가 설정하지 않은 클라이언트를 남긴 채 먼저 끝날 수 있는지 본다. main의 이른
// return은 프로그램을 끝낸다. 지역 변수에 만든 클라이언트는 nil·오류·기본 타입만 돌려주는 return으로 빠져나가지 못한다.
func (f *routeFlow) leavesBefore(step baseStep) bool {
	returns := f.returnsBefore(step.at)
	fn, isFunc := step.at.fn.(*types.Func)
	if len(returns) == 0 || (isFunc && startsProgram(fn) && fn.Name() == "main") {
		return false
	}
	info := step.pkg.TypesInfo
	path := f.valuePath(info, step.anchor)
	if len(path) == 0 {
		return true
	}
	root, ok := path[len(path)-1].(*types.Var)
	if !ok || root.IsField() || f.idx.params[root] || root.Parent() == root.Pkg().Scope() {
		return true
	}
	for _, ret := range returns {
		if isFunc && len(ret.Results) == 0 && fn.Signature().Results().Len() > 0 {
			return true
		}
		for _, result := range ret.Results {
			t := info.TypeOf(result)
			_, basic := t.Underlying().(*types.Basic)
			if !basic && !isNilExpr(info, result) && !types.Identical(t, types.Universe.Lookup("error").Type()) {
				return true
			}
		}
	}
	return false
}

// runsAfter는 요청 at을 보내기 전에 지점들이 모두 지나갔다고 볼 수 있는지다. 같은 함수에서 요청이(또는 요청을 보내는
// 함수의 호출이) 설정보다 앞에 있으면 거짓이다.
func (f *routeFlow) runsAfter(at flowPos, passed []flowPos) bool {
	queue := []flowPos{at}
	seen := map[any]bool{}
	for len(queue) > 0 {
		now := queue[0]
		queue = queue[1:]
		for _, p := range passed {
			if p.fn == now.fn && !p.reachedBefore(now.pos) {
				return false
			}
		}
		if now.fn == nil || seen[now.fn] {
			continue
		}
		seen[now.fn] = true
		for _, site := range f.sites[now.fn] {
			queue = append(queue, site.at)
		}
		if lit, ok := now.fn.(*ast.FuncLit); ok && len(f.sites[lit]) == 0 {
			queue = append(queue, f.litAt[lit]) // 콜백으로 넘긴 리터럴은 넘긴 자리에서 바로 불릴 수 있다
		}
		// 부르는 자리가 따로 있어도, 변수를 거쳐 콜백으로 넘긴 함수는 넘긴 자리에서도 불릴 수 있다.
		queue = append(queue, f.valueAt[now.fn]...)
	}
	return true
}

// makesRequests는 불릴 수 있는 함수가 모두 부를 때마다 새 resty 요청을 만드는지 본다.
func (f *routeFlow) makesRequests(callees []callTarget, known bool) bool {
	if !known || len(callees) == 0 {
		return false
	}
	for _, callee := range callees {
		fresh, done := f.fresh[callee.key()]
		if !done {
			fresh = f.provesFresh(callee.key())
			f.fresh[callee.key()] = fresh
		}
		if !fresh {
			return false
		}
	}
	return true
}

// requestValue는 새 요청인지 확인할 식이다. fn은 식을 담은 함수다.
type requestValue struct {
	expr ast.Expr
	// result는 값 없는 return이 돌려주는 이름 있는 결과다(expr 대신).
	result *types.Var
	fn     any
}

// provesFresh는 함수의 모든 return이 그 호출에서 만든(R·NewRequest) 요청인지 본다. 필드·파라미터·패키지 변수, 바깥 함수의
// 변수(클로저가 붙잡은 요청은 부를 때마다 같다), 다른 곳에도 담은 지역 변수를 돌려주면 거짓이다.
func (f *routeFlow) provesFresh(key any) bool {
	queue, ok := f.returnedRequests(key)
	if !ok {
		return false
	}
	seen := map[any]bool{key: true}
	for len(queue) > 0 {
		value := queue[0]
		queue = queue[1:]
		home := f.bodies[value.fn]
		info := home.pkg.TypesInfo
		if value.result != nil {
			more, ok := f.localRequests(home, value.fn, value.result, seen)
			if !ok {
				return false
			}
			queue = append(queue, more...)
			continue
		}
		if isNilExpr(info, value.expr) {
			continue
		}
		switch e := f.restyRoot(info, value.expr).(type) {
		case *ast.CallExpr:
			if newRestyRequest(f.idx.resolveCall(info, e).fn) {
				continue
			}
			callees, known := f.callees(info, e)
			if !known || len(callees) == 0 {
				return false
			}
			for _, callee := range callees {
				if seen[callee.key()] {
					continue
				}
				seen[callee.key()] = true
				more, ok := f.returnedRequests(callee.key())
				if !ok {
					return false
				}
				queue = append(queue, more...)
			}
		case *ast.Ident:
			v, isVar := info.Uses[e].(*types.Var)
			if !isVar {
				return false
			}
			more, ok := f.localRequests(home, value.fn, v, seen)
			if !ok {
				return false
			}
			queue = append(queue, more...)
		default:
			return false
		}
	}
	return true
}

// localRequests는 함수 fn 자신의 지역 변수(나 이름 있는 결과)에 담은 값들이다. 바깥에서 온 변수이거나 요청이 이 호출 밖에
// 남으면 거짓이다. 이름 있는 결과는 색인이 늘 모르는 쓰기로 두지만, 여기서는 쓰임을 모두 보므로 대입만 믿을 수 있다.
func (f *routeFlow) localRequests(home funcBody, fn any, v *types.Var, seen map[any]bool) ([]requestValue, bool) {
	if !f.ownsVar(home, fn, v) {
		return nil, false
	}
	if seen[v] {
		return nil, true
	}
	seen[v] = true
	if !f.keepsRequest(home, fn, v) {
		return nil, false
	}
	var out []requestValue
	for _, assigned := range f.idx.assigns[v] {
		if assigned.index >= 0 {
			return nil, false
		}
		if assigned.expr != nil {
			out = append(out, requestValue{expr: assigned.expr, fn: fn})
		}
	}
	return out, true
}

// ownsVar는 변수가 함수 fn 자신의 지역 변수나 이름 있는 결과인지 본다.
func (f *routeFlow) ownsVar(home funcBody, fn any, v *types.Var) bool {
	for i := range f.resultsOf(home, fn).Len() {
		if f.resultsOf(home, fn).At(i) == v {
			return true
		}
	}
	declaredInside := home.body.Pos() <= v.Pos() && v.Pos() <= home.body.End()
	return declaredInside && !v.IsField() && !f.idx.params[v] && !f.idx.unknown[v]
}

// resultsOf는 함수(나 리터럴)의 결과 목록이다.
func (f *routeFlow) resultsOf(home funcBody, fn any) *types.Tuple {
	switch fn := fn.(type) {
	case *types.Func:
		return fn.Signature().Results()
	case *ast.FuncLit:
		if sig, ok := home.pkg.TypesInfo.TypeOf(fn).(*types.Signature); ok {
			return sig.Results()
		}
	}
	return nil
}

// returnedRequests는 함수가 돌려주는 첫 결과의 값들이다. 값 없는 return은 이름 있는 첫 결과를 돌려준다. 다중 결과를 그대로
// 넘기는 return이 있으면 거짓이다.
func (f *routeFlow) returnedRequests(key any) ([]requestValue, bool) {
	home, ok := f.bodies[key]
	if !ok {
		return nil, false
	}
	var out []requestValue
	for _, ret := range functionReturns(home.body) {
		if len(ret.Results) == 0 {
			results := f.resultsOf(home, key)
			if results.Len() == 0 {
				return nil, false
			}
			out = append(out, requestValue{result: results.At(0), fn: key})
			continue
		}
		if _, tuple := home.pkg.TypesInfo.TypeOf(ret.Results[0]).(*types.Tuple); tuple {
			return nil, false
		}
		out = append(out, requestValue{expr: ret.Results[0], fn: key})
	}
	return out, len(out) > 0
}

// keepsRequest는 지역 요청 변수가 이 호출 밖에 남지 않는지 본다: 메서드 호출, 비교, return, 같은 함수의 다른 지역 변수로
// 옮기는 대입에만 쓰인다. 옮겨 담은 변수도 같은 요청이라 그 쓰임까지 본다.
func (f *routeFlow) keepsRequest(home funcBody, fn any, v *types.Var) bool {
	info := home.pkg.TypesInfo
	holds := map[types.Object]bool{v: true}
	kept := true
	for queue := []*types.Var{v}; kept && len(queue) > 0; queue = queue[1:] {
		var path []ast.Node
		ast.Inspect(home.body, func(n ast.Node) bool {
			if n == nil {
				path = path[:len(path)-1]
				return true
			}
			path = append(path, n)
			id, ok := n.(*ast.Ident)
			if !ok || info.Uses[id] != queue[0] {
				return true
			}
			stays, moved := f.requestStays(info, path)
			if moved != nil && !holds[moved] {
				stays = f.ownsVar(home, fn, moved)
				holds[moved] = true
				queue = append(queue, moved)
			}
			kept = kept && stays
			return true
		})
	}
	return kept
}

// requestStays는 요청 변수를 쓴 자리(조상 스택의 끝)가 요청을 다른 곳에 담지 않는지 본다. 다른 변수에 옮겨 담는 대입이면 그
// 변수도 돌려준다. 체인 설정의 결과는 같은 요청이라 그 결과가 놓인 자리를 본다.
func (f *routeFlow) requestStays(info *types.Info, path []ast.Node) (bool, *types.Var) {
	for _, n := range path {
		if _, ok := n.(*ast.FuncLit); ok {
			return false, nil
		}
	}
	at := len(path) - 1
	for at >= 1 {
		if _, ok := path[at-1].(*ast.ParenExpr); ok {
			at--
			continue
		}
		sel, isSel := path[at-1].(*ast.SelectorExpr)
		if !isSel || at < 2 {
			break
		}
		call, isCall := path[at-2].(*ast.CallExpr)
		if !isCall || call.Fun != ast.Expr(sel) {
			// 필드 읽기와 쓰기는 요청 자신을 옮기지 않는다. 메서드 값은 요청을 묶어 간다.
			s := info.Selections[sel]
			return s != nil && s.Kind() == types.FieldVal, nil
		}
		if !isRestyChain(calleeFunc(info, call)) {
			return true, nil
		}
		at -= 2
	}
	if at < 1 {
		return false, nil
	}
	switch parent := path[at-1].(type) {
	case *ast.ExprStmt, *ast.ReturnStmt, *ast.BinaryExpr:
		return true, nil
	case *ast.AssignStmt:
		for i, lhs := range parent.Lhs {
			if lhs == path[at] {
				return true, nil
			}
			if i < len(parent.Rhs) && parent.Rhs[i] == path[at] {
				return movedInto(info, lhs)
			}
		}
	case *ast.ValueSpec:
		for i, value := range parent.Values {
			if value == path[at] && i < len(parent.Names) {
				return movedInto(info, parent.Names[i])
			}
		}
	}
	return false, nil
}

// movedInto는 대입 대상이 변수나 버리는 `_`인지와, 변수면 그 변수다. 필드·원소·역참조에 담은 값은 어디에 남는지 모른다.
func movedInto(info *types.Info, lhs ast.Expr) (bool, *types.Var) {
	id, ok := unparen(lhs).(*ast.Ident)
	if !ok {
		return false, nil
	}
	if id.Name == "_" {
		return true, nil
	}
	obj := info.Defs[id]
	if obj == nil {
		obj = info.Uses[id]
	}
	v, ok := obj.(*types.Var)
	return ok, v
}
