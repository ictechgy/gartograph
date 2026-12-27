// 호출 식 풀기 — 라우터·클라이언트 수확이 "무엇을 어떤 인자로 부르는가"를 한 규칙으로 읽는다.
//
// 표의 인자 번호는 묶인 메서드 호출(`c.Get(path, h)`) 기준이다. 메서드 식(`(*chi.Mux).Get(c, path, h)`)은
// 첫 인자가 리시버라 한 칸 밀리고, 함수 값(`hf := mux.HandleFunc; hf(path, h)`)은 호출 식만 보면 피호출자가
// 변수다. 두 모양을 여기서 (함수, 리시버, 논리 인자)로 되돌려 호출부마다 다른 보정을 두지 않게 한다.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// callTarget은 호출이나 함수 값 하나가 가리키는 대상이다. fn과 lit 중 하나만 있거나(풀림) 둘 다 없다(모름).
type callTarget struct {
	fn  *types.Func
	lit *ast.FuncLit
	sig *types.Signature
	// recv는 묶인 리시버 식이다. 패키지 함수·함수 리터럴이면 nil이다.
	recv ast.Expr
	args []ast.Expr
	// selection은 함수를 고른 메서드 값·식의 선택이다(함수 이름이나 리터럴이면 nil). 함수 값 변수를 거쳐도 남아, 첫 인자가
	// 리시버인지와 어떤 임베드 필드를 거쳤는지를 부르는 식의 모양과 상관없이 안다.
	selection *types.Selection
	// tuple은 다중 결과 호출 하나를 인자 전부로 넘겨(`f(pair())`) 인자를 식으로 나눌 수 없다는 표시다. args에는 그 호출
	// 하나만 있다(메서드 식이면 비어 있다).
	tuple bool
}

// resolved는 대상을 찾았는지다.
func (t callTarget) resolved() bool { return t.fn != nil || t.lit != nil }

// receiverFirst는 메서드 식이라 첫 인자(다중 결과면 첫 결과)가 리시버인지다.
func (t callTarget) receiverFirst() bool {
	return t.selection != nil && t.selection.Kind() == types.MethodExpr
}

// key는 결과 칸을 찾는 키다(함수 객체나 함수 리터럴).
func (t callTarget) key() any {
	if t.lit != nil {
		return t.lit
	}
	if t.fn != nil {
		return t.fn
	}
	return nil
}

// maxFuncAliases는 함수 값 변수를 따라가는 단계 상한이다(`a := b; b := a` 같은 순환을 끊는다).
const maxFuncAliases = 8

// resolveCall은 호출의 대상과 논리 인자를 푼다.
func (idx *valueIndex) resolveCall(info *types.Info, call *ast.CallExpr) callTarget {
	if fn := calleeFunc(info, call); fn != nil {
		target := callTarget{fn: fn, sig: fn.Signature(), args: call.Args, tuple: passesTuple(info, call)}
		if sel, ok := calledExpr(call).(*ast.SelectorExpr); ok && fn.Signature().Recv() != nil {
			target.recv, target.selection = sel.X, info.Selections[sel]
			if target.receiverFirst() {
				return target.shifted()
			}
		}
		return target
	}
	if tv, ok := info.Types[call.Fun]; ok && (tv.IsType() || tv.IsBuiltin()) {
		return callTarget{}
	}
	target := idx.funcValue(info, call.Fun)
	if !target.resolved() {
		target.tuple = passesTuple(info, call)
		return target
	}
	target.args, target.tuple = call.Args, passesTuple(info, call)
	if target.receiverFirst() {
		return target.shifted()
	}
	return target
}

// passesTuple은 호출이 다중 결과 호출 하나를 인자 전부로 넘기는지 본다.
func passesTuple(info *types.Info, call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	_, ok := info.TypeOf(call.Args[0]).(*types.Tuple)
	return ok
}

// shifted는 메서드 식 호출의 첫 인자를 리시버로 옮긴다. 인자를 나눌 수 없으면 리시버도 나머지도 모른다.
func (t callTarget) shifted() callTarget {
	if t.tuple {
		t.recv, t.args = nil, nil
		return t
	}
	if len(t.args) == 0 {
		return callTarget{}
	}
	t.recv, t.args = t.args[0], t.args[1:]
	return t
}

// calledExpr는 괄호와 타입 인자를 벗긴 피호출 식이다.
func calledExpr(call *ast.CallExpr) ast.Expr {
	return stripInstance(call.Fun)
}

// stripInstance는 괄호와 제네릭 타입 인자(`f[int]`)를 벗긴다.
func stripInstance(expr ast.Expr) ast.Expr {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		default:
			return expr
		}
	}
}

// funcValue는 함수 값 식(함수 이름, 메서드 값·식, 함수 리터럴, 그것을 한 번만 담은 변수)의 대상이다.
// 다른 패키지 변수의 묶인 리시버는 그 패키지의 식이라 지금 타입 정보로 읽을 수 없어 비운다.
func (idx *valueIndex) funcValue(info *types.Info, expr ast.Expr) callTarget {
	home := info
	for range maxFuncAliases {
		switch e := unparen(expr).(type) {
		case *ast.FuncLit:
			sig, _ := info.TypeOf(e).(*types.Signature)
			return callTarget{lit: e, sig: sig}
		case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
			if fn := referencedFunc(info, e); fn != nil {
				target := callTarget{fn: fn, sig: fn.Signature()}
				if sel, ok := stripInstance(e).(*ast.SelectorExpr); ok {
					target.selection = info.Selections[sel]
					if info == home && target.selection != nil && target.selection.Kind() == types.MethodVal {
						target.recv = sel.X
					}
				}
				return target
			}
		}
		next, ok := idx.funcVarValue(info, expr)
		if !ok {
			next, ok = idx.returnedLiteral(info, expr)
		}
		if !ok {
			return callTarget{}
		}
		expr, info = next.expr, next.pkg.TypesInfo
	}
	return callTarget{}
}

// returnedLiteral은 함수 리터럴 하나만 돌려주는 모듈 함수 호출(`auth(cfg)(next)`의 `auth(cfg)`)의 그 리터럴이다.
func (idx *valueIndex) returnedLiteral(info *types.Info, expr ast.Expr) (assignedValue, bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return assignedValue{}, false
	}
	value, ok := idx.curried[calleeFunc(info, call)]
	return value, ok
}

// funcVarValue는 식이 "한 번만 대입된 함수 변수"이면 그 값이다. 필드·파라미터·모르는 쓰기가 있는 변수와
// 다른 모듈이 바꿀 수 있는 공개 패키지 변수는 값을 믿지 않는다(expandObject와 같은 규칙).
func (idx *valueIndex) funcVarValue(info *types.Info, expr ast.Expr) (assignedValue, bool) {
	var obj types.Object
	switch e := unparen(expr).(type) {
	case *ast.Ident:
		obj = info.Uses[e]
	case *ast.SelectorExpr:
		if info.Selections[e] != nil {
			return assignedValue{}, false
		}
		obj = info.Uses[e.Sel]
	}
	v, ok := obj.(*types.Var)
	if !ok || v.IsField() || idx.params[v] || idx.unknown[v] || exportedPackageVar(v) {
		return assignedValue{}, false
	}
	if _, isFunc := v.Type().Underlying().(*types.Signature); !isFunc {
		return assignedValue{}, false
	}
	values := idx.assigns[v]
	if len(values) != 1 || values[0].expr == nil || values[0].index >= 0 {
		return assignedValue{}, false
	}
	return values[0], true
}

// funcUse는 함수(나 그것을 담은 변수)를 가리키는 식이 어떤 자리에 있는지다.
type funcUse int

const (
	useCalled   funcUse = iota // 바로 부른다
	useAliased                 // 한 번만 대입된 변수에 담는다 — 그 변수의 쓰임이 대신 세어진다
	useCompared                // nil과 견준다 — 부르지도 넘기지도 않는다
	useValue                   // 그 밖의 값 자리(인자·필드·슬라이스·반환) — 누가 어떻게 부르는지 모른다
)

// funcUseOf는 조상 스택(끝이 식 자신)으로 함수 식의 자리를 가른다.
func (idx *valueIndex) funcUseOf(info *types.Info, path []ast.Node) funcUse {
	expr, _ := path[len(path)-1].(ast.Expr)
	for i := len(path) - 2; i >= 0; i-- {
		switch parent := path[i].(type) {
		case *ast.ParenExpr:
			expr = parent
		case *ast.IndexExpr:
			if parent.X != expr {
				return useValue
			}
			expr = parent
		case *ast.IndexListExpr:
			if parent.X != expr {
				return useValue
			}
			expr = parent
		case *ast.BinaryExpr:
			if parent.Op == token.EQL || parent.Op == token.NEQ {
				return useCompared // 함수 값은 nil하고만 견줄 수 있다
			}
			return useValue
		case *ast.CallExpr:
			if parent.Fun == expr {
				return useCalled
			}
			return useValue
		case *ast.AssignStmt:
			if len(parent.Lhs) == len(parent.Rhs) {
				for at, rhs := range parent.Rhs {
					if rhs == expr && idx.singleFuncVar(info, parent.Lhs[at]) {
						return useAliased
					}
				}
			}
			return useValue
		case *ast.ValueSpec:
			if len(parent.Names) == len(parent.Values) {
				for at, value := range parent.Values {
					if value == expr && idx.singleFuncVar(info, parent.Names[at]) {
						return useAliased
					}
				}
			}
			return useValue
		default:
			return useValue
		}
	}
	return useValue
}

// singleFuncVar는 대입 대상이 funcVarValue가 따라갈 수 있는 변수(나 버리는 `_`)인지 본다.
func (idx *valueIndex) singleFuncVar(info *types.Info, lhs ast.Expr) bool {
	id, ok := unparen(lhs).(*ast.Ident)
	if !ok {
		return false
	}
	if id.Name == "_" {
		return true
	}
	obj := info.Defs[id]
	if obj == nil {
		obj = info.Uses[id]
	}
	v, ok := obj.(*types.Var)
	return ok && idx.tracksFuncVar(v)
}

// tracksFuncVar는 funcVarValue가 따라갈 수 있는, 한 번만 대입된 변수인지 본다.
func (idx *valueIndex) tracksFuncVar(v *types.Var) bool {
	return !v.IsField() && !idx.params[v] && !idx.unknown[v] && !exportedPackageVar(v) && len(idx.assigns[v]) == 1
}

// passedHandler는 함수가 받은 핸들러를 경로를 바꾸지 않고 그대로 넘기는 미들웨어임이 증명되면 그 파라미터
// 번호다(아니면 -1). 모든 return이 같은 파라미터이거나, 본문이 그 파라미터의 ServeHTTP만 원래 요청으로 부르는
// `http.HandlerFunc(func(w, r) {…})`일 때다. 증명하지 못한 래퍼는 경로를 고쳐 쓸 수 있어 -1로 둔다. 결과나
// 변환의 타입이 ServeHTTP를 새로 정의하면 그 메서드가 불리므로 증명하지 못한 것이다.
func (f *routeFlow) passedHandler(info *types.Info, sig *types.Signature, body *ast.BlockStmt) int {
	if sig == nil || body == nil || sig.Results().Len() != 1 || f.rewraps(sig.Results().At(0).Type()) {
		return -1
	}
	returns := functionReturns(body)
	if len(returns) == 0 {
		return -1
	}
	for i := 0; i < sig.Params().Len(); i++ {
		param := sig.Params().At(i)
		if isRouterType(param.Type()) && f.passesParam(info, body, returns, param) {
			return i
		}
	}
	return -1
}

// functionReturns는 함수 본문의 return이다(안쪽 함수 리터럴의 것은 뺀다).
func functionReturns(body *ast.BlockStmt) []*ast.ReturnStmt {
	var out []*ast.ReturnStmt
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if ret, ok := n.(*ast.ReturnStmt); ok {
			out = append(out, ret)
		}
		return true
	})
	return out
}

// passesParam은 모든 return이 param을 그대로 넘기고, param이 그 밖의 자리에 쓰이지 않는지 본다.
func (f *routeFlow) passesParam(info *types.Info, body *ast.BlockStmt, returns []*ast.ReturnStmt, param *types.Var) bool {
	allowed := map[*ast.Ident]bool{}
	for _, ret := range returns {
		if len(ret.Results) != 1 {
			return false
		}
		expr := unparen(ret.Results[0])
		if call, ok := expr.(*ast.CallExpr); ok && len(call.Args) == 1 {
			if tv, isConv := info.Types[call.Fun]; isConv && tv.IsType() && f.keepsHandler(tv.Type, info.TypeOf(call.Args[0])) {
				expr = unparen(call.Args[0])
			}
		}
		switch e := expr.(type) {
		case *ast.Ident:
			if info.Uses[e] != param {
				return false
			}
			allowed[e] = true
		case *ast.FuncLit:
			if !servesOriginalRequest(info, e, param, allowed) {
				return false
			}
		default:
			return false
		}
	}
	for id := range usesOf(info, body, param) {
		if !allowed[id] {
			return false
		}
	}
	return true
}

// usesOf는 본문에서 객체를 가리키는 식별자다.
func usesOf(info *types.Info, body ast.Node, obj types.Object) map[*ast.Ident]bool {
	out := map[*ast.Ident]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && info.Uses[id] == obj {
			out[id] = true
		}
		return true
	})
	return out
}

// servesRequests는 요청을 받는 핸들러 서명인지 본다. 요청을 파라미터로 받지 않는 함수(직접 만든 요청을 넘기는 어댑터)는
// 경로를 옮기는 마운트가 아니다.
func servesRequests(sig *types.Signature) bool {
	return sig != nil && isHandlerSignature(sig) && sig.Params().Len() == 2
}

// runsNow는 경로 끝의 식이 본문을 실행하는 동안 실행될 수 있는지 본다. 부르지 않은(이나 부르는지 모르는) 함수 리터럴 안의
// 호출은 요청을 넘긴 증거가 아니다. 그 자리에서 바로 부르거나 defer한 리터럴만 본문의 일부다. go로 부른 것은 응답이 끝난 뒤에
// 돌 수 있다.
func runsNow(path []ast.Node) bool {
	for i, n := range path[:len(path)-1] {
		if _, launched := n.(*ast.GoStmt); launched {
			return false
		}
		lit, ok := n.(*ast.FuncLit)
		if !ok {
			continue
		}
		child := ast.Node(lit)
		at := i - 1
		for at >= 0 {
			paren, wrapped := path[at].(*ast.ParenExpr)
			if !wrapped {
				break
			}
			child, at = paren, at-1
		}
		if at < 0 {
			return false
		}
		if call, called := path[at].(*ast.CallExpr); !called || ast.Node(call.Fun) != child {
			return false
		}
	}
	return true
}

// runningCalls는 본문을 실행하는 동안 부를 수 있는 호출들이다.
func runningCalls(body *ast.BlockStmt) map[*ast.CallExpr]bool {
	out := map[*ast.CallExpr]bool{}
	var path []ast.Node
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		path = append(path, n)
		if call, ok := n.(*ast.CallExpr); ok && runsNow(path) {
			out[call] = true
		}
		return true
	})
	return out
}

// servesUnchanged는 핸들러 본문의 `x.ServeHTTP(w, r)` 호출이 받은 요청을 URL·동사를 바꾸지 않고 넘기는지 본다.
func servesUnchanged(info *types.Info, sig *types.Signature, body *ast.BlockStmt, call *ast.CallExpr) bool {
	if !servesRequests(sig) || body == nil || len(call.Args) != 2 || !runningCalls(body)[call] {
		return false
	}
	requests := requestAliases(info, body, sig.Params().At(1))
	return isRequestExpr(info, call.Args[1], requests) &&
		!rewritesRequests(info, body, requests, func(other *ast.CallExpr) bool { return other == call })
}

// callsReceiver는 함수 타입의 ServeHTTP가 리시버를 받은 요청 그대로 부르기만 하는지 본다(`f(w, r)`, http.HandlerFunc와
// 같은 모양). 한 번도 부르지 않으면 요청이 닿지 않고, 리시버를 다른 자리에 쓰면 고친 요청으로 불릴 수 있다.
func callsReceiver(info *types.Info, sig *types.Signature, body *ast.BlockStmt) bool {
	recv := sig.Recv()
	if recv == nil || !servesRequests(sig) {
		return false
	}
	if _, isFunc := recv.Type().Underlying().(*types.Signature); !isFunc {
		return false
	}
	requests := requestAliases(info, body, sig.Params().At(1))
	called, running, runs := map[*ast.Ident]bool{}, runningCalls(body), false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) == 2 && isRequestExpr(info, call.Args[1], requests) {
			if id := calledFunc(info, call); id != nil && info.Uses[id] == recv {
				called[id] = true
				runs = runs || running[call]
			}
		}
		return true
	})
	isNext := func(call *ast.CallExpr) bool { id := calledFunc(info, call); return id != nil && info.Uses[id] == recv }
	return runs && len(called) == len(usesOf(info, body, recv)) && !rewritesRequests(info, body, requests, isNext)
}

// calledFunc는 함수 값을 그대로 부르는 호출의 그 식별자다: `f(w, r)`, `http.HandlerFunc(f)(w, r)`,
// `http.HandlerFunc(f).ServeHTTP(w, r)`(아니면 nil).
func calledFunc(info *types.Info, call *ast.CallExpr) *ast.Ident {
	fun := unparen(call.Fun)
	sel, method := fun.(*ast.SelectorExpr)
	if method {
		if sel.Sel.Name != "ServeHTTP" {
			return nil
		}
		fun = unparen(sel.X)
	}
	if conv, ok := fun.(*ast.CallExpr); ok && len(conv.Args) == 1 {
		if tv := info.Types[conv.Fun]; !tv.IsType() || typeKey(tv.Type) != "net/http.HandlerFunc" {
			return nil
		}
		fun, method = unparen(conv.Args[0]), false
	}
	id, ok := fun.(*ast.Ident)
	if !ok || method { // `f.ServeHTTP`는 f의 타입이 정의한 메서드라 함수 자신이 아니다
		return nil
	}
	return id
}

// requestAliases는 받은 요청과 같은 URL을 가리키는 변수들이다: 요청 파라미터와, 그것이나 그 사본(WithContext·Clone)을
// 담은 변수. WithContext는 얕은 복사라 사본의 `URL.Path`를 고치면 원래 요청도 바뀐다.
func requestAliases(info *types.Info, body *ast.BlockStmt, request *types.Var) map[types.Object]bool {
	out := map[types.Object]bool{request: true}
	add := func(lhs, rhs ast.Expr) bool {
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok || !isRequestExpr(info, rhs, out) {
			return false
		}
		obj := info.Defs[id]
		if obj == nil {
			obj = info.Uses[id]
		}
		if obj == nil || out[obj] {
			return false
		}
		out[obj] = true
		return true
	}
	for changed := true; changed; {
		changed = false
		ast.Inspect(body, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.AssignStmt:
				for i := 0; len(s.Lhs) == len(s.Rhs) && i < len(s.Lhs); i++ {
					changed = add(s.Lhs[i], s.Rhs[i]) || changed
				}
			case *ast.ValueSpec:
				for i := 0; len(s.Names) == len(s.Values) && i < len(s.Names); i++ {
					changed = add(s.Names[i], s.Values[i]) || changed
				}
			}
			return true
		})
	}
	return out
}

// rewritesRequests는 본문이 요청들의 URL·동사를 바꿀 수 있는지 본다. chi가 요청 문맥에 두는 RoutePath를 고치는 것도
// 라우터가 볼 경로를 바꾸는 일이다. isNext는 증명하려는 핸들러를 부르는 호출이다. 다른 핸들러에 같은 요청을 먼저 넘기면
// (`mutator.ServeHTTP(w, r); next.ServeHTTP(w, r)`) 그쪽이 URL을 고칠 수 있다.
func rewritesRequests(info *types.Info, body *ast.BlockStmt, requests map[types.Object]bool, isNext func(*ast.CallExpr) bool) bool {
	harmless := true
	var nexts, others [][]ast.Node
	var path []ast.Node
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		path = append(path, n)
		switch node := n.(type) {
		case *ast.Ident:
			if requests[info.Uses[node]] && !harmlessRequestUse(info, path, requests, isNext) {
				harmless = false
			}
		case *ast.CallExpr:
			sel, ok := unparen(node.Fun).(*ast.SelectorExpr)
			if isNext(node) {
				nexts = append(nexts, slices.Clone(path))
			} else if ok && sel.Sel.Name == "ServeHTTP" && len(node.Args) == 2 && isRequestExpr(info, node.Args[1], requests) {
				others = append(others, slices.Clone(path))
			}
		case *ast.AssignStmt:
			for _, lhs := range node.Lhs {
				if sel, ok := unparen(lhs).(*ast.SelectorExpr); ok && sel.Sel.Name == "RoutePath" {
					harmless = false
				}
			}
		}
		return true
	})
	for _, other := range others {
		for _, next := range nexts {
			harmless = harmless && !mayFollow(other, next, token.NoPos)
		}
	}
	return !harmless
}

// servesOriginalRequest는 핸들러 리터럴이 next.ServeHTTP를 받은 요청으로만 부르고 그 요청의 URL·동사를 바꿀 수 있는
// 일을 하지 않는지 본다. next를 부른 자리를 allowed에 더한다.
func servesOriginalRequest(info *types.Info, lit *ast.FuncLit, next *types.Var, allowed map[*ast.Ident]bool) bool {
	sig, _ := info.TypeOf(lit).(*types.Signature)
	if !servesRequests(sig) {
		return false
	}
	requests := requestAliases(info, lit.Body, sig.Params().At(1))
	running, runs := runningCalls(lit.Body), false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if call, isCall := n.(*ast.CallExpr); isCall {
			if sel, isSel := unparen(call.Fun).(*ast.SelectorExpr); isSel && sel.Sel.Name == "ServeHTTP" && len(call.Args) == 2 {
				if id, isIdent := unparen(sel.X).(*ast.Ident); isIdent && info.Uses[id] == next && isRequestExpr(info, call.Args[1], requests) {
					allowed[id] = true
					runs = runs || running[call]
				}
			}
		}
		return true
	})
	return runs && !rewritesRequests(info, lit.Body, requests, func(call *ast.CallExpr) bool {
		sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "ServeHTTP" {
			return false
		}
		id, ok := unparen(sel.X).(*ast.Ident)
		return ok && info.Uses[id] == next
	})
}

// isRequestCopy는 셀렉터가 URL을 그대로 둔 요청 사본을 만드는 메서드(WithContext·Clone)인지 본다.
func isRequestCopy(sel *ast.SelectorExpr) bool {
	return sel.Sel.Name == "WithContext" || sel.Sel.Name == "Clone"
}

// isRequestExpr는 식이 요청 변수 자신이거나 URL을 그대로 둔 사본(WithContext·Clone)인지 본다.
func isRequestExpr(info *types.Info, expr ast.Expr, requests map[types.Object]bool) bool {
	for {
		switch e := unparen(expr).(type) {
		case *ast.Ident:
			return requests[info.Uses[e]]
		case *ast.CallExpr:
			if sel, ok := unparen(e.Fun).(*ast.SelectorExpr); ok && isRequestCopy(sel) {
				expr = sel.X
				continue
			}
		}
		return false
	}
}

// harmlessRequestUse는 요청 식별자(조상 스택의 끝)의 쓰임이 URL·동사를 바꿀 수 없는지 본다: 필드·메서드 읽기,
// ServeHTTP나 isNext 호출에 넘기기, 요청 변수끼리의 대입. 요청·사본이나 `r.URL`을 다른 곳에 넘기면 바꿀 수 있다고 본다.
func harmlessRequestUse(info *types.Info, path []ast.Node, requests map[types.Object]bool, isNext func(*ast.CallExpr) bool) bool {
	at := len(path) - 1
	for at >= 2 {
		sel, ok := path[at-1].(*ast.SelectorExpr)
		if !ok {
			break
		}
		if !isRequestCopy(sel) {
			return harmlessRequestField(sel, path[:at-1])
		}
		if call, isCall := path[at-2].(*ast.CallExpr); !isCall || call.Fun != ast.Expr(sel) {
			return false
		}
		at -= 2 // 사본이 놓인 자리를 본다
	}
	if at < 1 {
		return false
	}
	switch parent := path[at-1].(type) {
	case *ast.CallExpr:
		if isNext(parent) {
			return len(parent.Args) == 2 && parent.Args[1] == path[at]
		}
		sel, ok := unparen(parent.Fun).(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "ServeHTTP" && len(parent.Args) == 2 && parent.Args[1] == path[at]
	case *ast.AssignStmt:
		for i := 0; len(parent.Lhs) == len(parent.Rhs) && i < len(parent.Lhs); i++ {
			if parent.Lhs[i] == path[at] {
				return isRequestExpr(info, parent.Rhs[i], requests)
			}
			if parent.Rhs[i] == path[at] {
				return holdsRequest(info, parent.Lhs[i], requests)
			}
		}
	case *ast.ValueSpec:
		for i, value := range parent.Values {
			if value == path[at] && len(parent.Names) == len(parent.Values) {
				return holdsRequest(info, parent.Names[i], requests)
			}
		}
	}
	return false
}

// holdsRequest는 대입 대상이 추적하는 요청 변수(나 버리는 `_`)인지 본다.
func holdsRequest(info *types.Info, lhs ast.Expr, requests map[types.Object]bool) bool {
	id, ok := unparen(lhs).(*ast.Ident)
	return ok && (id.Name == "_" || requests[info.Defs[id]] || requests[info.Uses[id]])
}

// urlReads는 url.URL을 고치지 않는다고 확인한 필드 읽기와 메서드다. Parse·ResolveReference·JoinPath는 새 URL을 돌려준다.
// 목록에 없는 것(UnmarshalBinary, 앞으로 생길 메서드)은 경로를 바꿀 수 있다고 본다.
var urlReads = map[string]bool{
	"Scheme": true, "Opaque": true, "User": true, "Host": true, "Path": true, "RawPath": true, "OmitHost": true,
	"ForceQuery": true, "RawQuery": true, "Fragment": true, "RawFragment": true,
	"String": true, "EscapedPath": true, "EscapedFragment": true, "Hostname": true, "Port": true, "Query": true,
	"Redacted": true, "RequestURI": true, "IsAbs": true, "MarshalBinary": true, "AppendBinary": true, "Parse": true,
	"ResolveReference": true, "JoinPath": true,
}

// harmlessRequestField는 `r.X` 선택이 요청의 라우팅을 바꾸지 않는 읽기인지 본다. ancestors는 선택식의 조상이다.
func harmlessRequestField(sel *ast.SelectorExpr, ancestors []ast.Node) bool {
	if len(ancestors) == 0 {
		return false
	}
	parent := ancestors[len(ancestors)-1]
	field := ast.Expr(sel)
	if sel.Sel.Name == "URL" {
		// r.URL은 포인터라 그 필드나 메서드를 바로 읽을 때만 안전하다.
		inner, ok := parent.(*ast.SelectorExpr)
		if !ok || len(ancestors) < 2 || !urlReads[inner.Sel.Name] {
			return false
		}
		field, parent = inner, ancestors[len(ancestors)-2]
	} else if sel.Sel.Name != "Method" {
		return true
	}
	switch p := parent.(type) {
	case *ast.AssignStmt:
		for _, lhs := range p.Lhs {
			if lhs == field {
				return false
			}
		}
	case *ast.UnaryExpr:
		return p.Op != token.AND
	case *ast.IncDecStmt:
		return false
	}
	return true
}
