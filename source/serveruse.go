// 서버를 시작하거나 다른 함수로 내보내는 자리 — Handler를 덮어쓰기 전에 앞의 값이 요청을 받을 수 있는지 본다.
//
// Handler는 서버가 요청을 받을 때 읽는다. `run := s.Serve`나 `func() { s.Serve(l) }`는 서버를 붙잡아 둘 뿐이고, 그 값을 부르는
// 자리에서 시작한다.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// serverUse는 서버(나 그것을 시작하는 함수 값)의 쓰임이다. 필드를 읽고 쓰거나 지역 변수에 담는 것은 쓰임으로 세지 않는다.
type serverUse int

const (
	serverStarts        serverUse = iota // 요청을 받기 시작한다
	serverCopied                         // 지금의 Handler가 다른 서버로 복사된다
	serverReturned                       // 서버나 그것을 시작하는 함수 값을 돌려주며 함수가 끝난다
	serverLeaves                         // 다른 함수가 시작할 수 있는 곳으로 나간다
	serverHeld                           // 지역 변수에 담아 두어, 뒤에 부르는 함수가 시작할 수 있다
	serverStored                         // 필드·원소처럼 함수 밖에서도 닿을 수 있는 곳에 담는다
	serverDeferred                       // 함수가 끝날 때 시작하도록 지금의 서버를 defer에 담는다
	serverDeferredLater                  // 함수가 끝날 때 도는 리터럴이 그때 변수에 담긴 서버를 시작한다
	serverPassedLater                    // 함수가 끝날 때 다른 함수에 넘긴다
	serverCalls                          // 담아 둔 서버를 시작할 수 있는 함수를 부른다
	serverExits                          // 서버를 돌려주지 않고 함수가 끝난다
	serverJumps                          // 문장 순서를 건너뛴다
)

// serverEvent는 서버의 쓰임 하나와 그 위치다.
type serverEvent struct {
	use  serverUse
	at   token.Pos
	path []ast.Node
}

// before는 쓰임이 자리 b보다 먼저 일어났을 수 있는지 본다 — 앞에 적혔거나, 서버를 만든 뒤 함께 도는 반복문 안에 있다.
func (e serverEvent) before(b []ast.Node, born token.Pos) bool {
	common := commonAncestor(e.path, b)
	return e.at <= b[len(b)-1].End() || (common >= 0 && sharedLoop(b[:common+1], born))
}

// valueRole은 식의 값이 놓이는 자리다.
type valueRole int

const (
	roleOther    valueRole = iota // 필드를 고르거나 견주거나 버린다
	roleCalled                    // 그 자리에서 부른다(go 포함)
	roleDeferred                  // 함수가 끝날 때 부른다
	roleAssigned                  // 지역 변수에 담는다
	roleStored                    // 필드·원소·패키지 변수에 담는다
	rolePassed                    // 다른 함수에 넘긴다
	roleReturned                  // 돌려준다
)

// roleOf는 경로 끝의 식이 놓이는 자리다. addressed는 주소를 꺼내거나 역참조 없이 포인터로 넘기는지, holder는 담은 지역
// 변수다.
func roleOf(info *types.Info, path []ast.Node) (role valueRole, holder *types.Var, addressed bool) {
	child := path[len(path)-1]
	for i := len(path) - 2; i >= 0; i-- {
		switch parent := path[i].(type) {
		case *ast.UnaryExpr:
			addressed = addressed || parent.Op == token.AND
		case *ast.ParenExpr, *ast.TypeAssertExpr:
		case *ast.StarExpr:
			return roleOther, nil, addressed // 역참조한 식 자신을 따로 본다
		case *ast.CallExpr:
			switch {
			case ast.Node(parent.Fun) == child:
				if _, deferred := path[max(0, i-1)].(*ast.DeferStmt); deferred {
					return roleDeferred, nil, addressed
				}
				return roleCalled, nil, addressed
			case info.Types[parent.Fun].IsType():
			case builtinName(info, parent) == "new":
				// `new(s)`는 `&s`가 아니라 그때의 s를 복사한 새 서버다
			case builtinName(info, parent) == "append":
				return roleStored, nil, addressed
			case builtinName(info, parent) != "":
				return roleOther, nil, addressed
			default:
				return rolePassed, nil, addressed
			}
		case *ast.AssignStmt:
			for at, rhs := range parent.Rhs {
				if ast.Node(rhs) == child && len(parent.Lhs) == len(parent.Rhs) {
					role, holder = assignedRole(info, parent.Lhs[at])
				}
			}
			return role, holder, addressed
		case *ast.ValueSpec:
			for at, value := range parent.Values {
				if ast.Node(value) == child && len(parent.Names) == len(parent.Values) {
					role, holder = assignedRole(info, parent.Names[at])
				}
			}
			return role, holder, addressed
		case *ast.ReturnStmt:
			return roleReturned, nil, addressed
		case *ast.KeyValueExpr, *ast.CompositeLit:
			return roleStored, nil, addressed
		case *ast.SendStmt:
			return rolePassed, nil, addressed
		default:
			return roleOther, nil, addressed
		}
		child = path[i]
	}
	return roleOther, nil, addressed
}

// assignedRole은 대입 대상에 담긴 값의 자리다.
func assignedRole(info *types.Info, lhs ast.Expr) (valueRole, *types.Var) {
	id, ok := unparen(lhs).(*ast.Ident)
	if !ok {
		return roleStored, nil
	}
	if id.Name == "_" {
		return roleOther, nil
	}
	v, ok := info.ObjectOf(id).(*types.Var)
	if !ok || (v.Pkg() != nil && v.Parent() == v.Pkg().Scope()) {
		return roleStored, nil
	}
	return roleAssigned, v
}

// serverScan은 쓰기 하나의 서버를 두고 함수 본문을 훑는 상태다.
type serverScan struct {
	f      *routeFlow
	site   handlerSite
	shared bool
	// starters는 서버를 시작하거나 내보내는 함수 리터럴, runners는 그런 함수 값을 담은 지역 변수다.
	starters map[*ast.FuncLit]bool
	runners  map[*types.Var]bool
	events   []serverEvent
}

// eventsOf는 쓰기 i의 서버가 그 함수 안에서 쓰이는 자리들이다(위치 순은 아니다).
func (f *routeFlow) eventsOf(i int) []serverEvent {
	if known, ok := f.uses[i]; ok {
		return known
	}
	site := f.handlerWrites[i]
	var out []serverEvent
	if len(site.path) > 0 {
		scan := &serverScan{f: f, site: site, shared: f.sharedServer(site), starters: map[*ast.FuncLit]bool{}, runners: map[*types.Var]bool{}}
		for before := -1; before != len(scan.starters)+len(scan.runners); {
			// 리터럴과 변수가 서버를 붙잡는지는 담긴 순서와 상관없이 정한다.
			before, scan.events = len(scan.starters)+len(scan.runners), nil
			scan.walk()
		}
		out = scan.events
	}
	f.uses[i] = out
	return out
}

// walk는 쓰기를 담은 선언 전체를 한 번 훑는다.
func (s *serverScan) walk() {
	info := s.site.pkg.TypesInfo
	var path []ast.Node
	ast.Inspect(s.site.path[0], func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		path = append(path, n)
		switch n := n.(type) {
		case *ast.BranchStmt:
			s.note(path, serverJumps, n.End())
		case *ast.ReturnStmt:
			s.exit(info, n, path)
		case *ast.RangeStmt:
			if n.Value != nil && serverInside(info.TypeOf(n.Value)) {
				s.copies(path, n.X, n.X.End()) // 도는 변수마다 원소를 복사한다
			}
		case *ast.FuncLit:
			if s.starters[n] {
				s.startValue(info, path)
			}
		case *ast.CallExpr:
			fn := s.f.idx.resolveCall(info, n).fn
			if panics(info, n, fn) {
				s.note(path, serverExits, n.Rparen)
			}
			if !info.Types[n.Fun].IsType() && !info.Types[n.Fun].IsBuiltin() && (fn == nil || s.f.module[fn.Pkg()]) {
				s.note(path, serverCalls, n.Rparen) // 인자를 모두 계산한 뒤에 부른다
			}
		}
		if expr, ok := n.(ast.Expr); ok {
			s.expr(info, expr, path)
		}
		return true
	})
}

// expr은 서버나 서버를 시작하는 함수 값인 식 하나를 본다.
func (s *serverScan) expr(info *types.Info, expr ast.Expr, path []ast.Node) {
	if id, ok := expr.(*ast.Ident); ok {
		if v, isVar := info.Uses[id].(*types.Var); isVar && s.runners[v] {
			s.startValue(info, path)
			return
		}
	}
	t := info.TypeOf(expr)
	if typeKey(t) != serverType && !info.Types[expr].IsType() && serverInside(t) {
		s.copiedHolder(info, expr, path)
		return
	}
	if typeKey(t) != serverType || info.Types[expr].IsType() || !s.f.sameServer(s.site, expr, path, s.shared) {
		return
	}
	if len(path) >= 2 {
		if pair, ok := path[len(path)-2].(*ast.KeyValueExpr); ok && pair.Key == expr {
			return // 리터럴의 필드 이름이다
		}
		if sel, ok := path[len(path)-2].(*ast.SelectorExpr); ok {
			if sel.Sel == expr {
				return // 바깥 선택식에서 본다
			}
			chosen := info.Selections[sel]
			if chosen != nil && chosen.Kind() == types.MethodVal && startsServer(chosen.Obj().Name()) {
				s.startValue(info, path[:len(path)-1])
			}
			return
		}
	}
	role, holder, addressed := roleOf(info, path)
	_, isStruct := t.Underlying().(*types.Struct)
	_, isLiteral := expr.(*ast.CompositeLit)
	copied := isStruct && !addressed && !isLiteral
	switch {
	case role == roleReturned:
		s.note(path, serverReturned, expr.End())
	case copied && role != roleOther:
		s.note(path, serverCopied, expr.End())
	case role == rolePassed:
		s.note(path, serverLeaves, expr.End())
	case role == roleStored || (role == roleAssigned && typeKey(holder.Type()) != serverType):
		s.note(path, serverStored, expr.End()) // 인터페이스 변수의 쓰임은 서버로 알아보지 못한다
	}
}

// copiedHolder는 서버를 값으로 담은 struct·배열을 복사하는 자리를 적는다. 값 리시버의 메서드를 고르는 것도 복사다.
func (s *serverScan) copiedHolder(info *types.Info, expr ast.Expr, path []ast.Node) {
	if _, isLiteral := expr.(*ast.CompositeLit); isLiteral {
		return
	}
	if len(path) >= 2 {
		if sel, ok := path[len(path)-2].(*ast.SelectorExpr); ok {
			chosen := info.Selections[sel]
			if sel.X != expr || chosen == nil || chosen.Kind() != types.MethodVal {
				return
			}
			recv := chosen.Obj().(*types.Func).Signature().Recv()
			if recv != nil && serverInside(recv.Type()) {
				s.copies(path, expr, sel.End())
			}
			return
		}
	}
	if role, _, addressed := roleOf(info, path); role != roleOther && role != roleCalled && !addressed {
		s.copies(path, expr, expr.End())
	}
}

// copies는 서버를 담은 식 holder의 복사를 적는다. 쓰기의 서버가 그 안에 있으면 복사된 것이고, 어느 값에 든 서버인지 모르면
// 나갔을 수 있다.
func (s *serverScan) copies(path []ast.Node, holder ast.Expr, at token.Pos) {
	ref := s.f.serverRefOf(s.site.pkg.TypesInfo, holder, nil, path)
	born := s.f.bornAt(s.site)
	node, isNode := ref.root.(ast.Node)
	switch {
	case ref.root == s.site.ref.root, isNode && node.Pos() <= born && born < node.End():
		s.note(path, serverCopied, at)
	case s.shared && !(ref.fresh && s.site.ref.fresh && len(s.site.ref.steps) > 0):
		s.note(path, serverLeaves, at)
	}
}

// serverInside는 타입의 값이 서버를 포인터 없이 담는지 본다(서버 자신 포함).
func serverInside(t types.Type) bool {
	seen := map[types.Type]bool{}
	for queue := []types.Type{t}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		if at == nil || seen[at] {
			continue
		}
		seen[at] = true
		switch u := at.Underlying().(type) {
		case *types.Struct:
			if typeKey(at) == serverType {
				return true
			}
			for i := range u.NumFields() {
				queue = append(queue, u.Field(i).Type())
			}
		case *types.Array:
			queue = append(queue, u.Elem())
		}
	}
	return false
}

// panics는 호출이 되돌아오지 않고 defer를 돌리며 끝나는지 본다.
func panics(info *types.Info, call *ast.CallExpr, fn *types.Func) bool {
	if builtinName(info, call) == "panic" {
		return true
	}
	return fn != nil && fn.Pkg() != nil && (funcKey(fn) == "runtime.Goexit" || (fn.Pkg().Path() == "log" && strings.HasPrefix(fn.Name(), "Panic")))
}

// exit는 return을 적는다. 이름 있는 결과의 빈 return은 그 변수를 돌려준다.
func (s *serverScan) exit(info *types.Info, ret *ast.ReturnStmt, path []ast.Node) {
	s.note(path, serverExits, ret.End())
	if len(ret.Results) > 0 {
		return
	}
	for v := range s.enclosingResults(info, path).Variables() {
		if s.runners[v] || s.holdsServer(info, v, path) {
			s.note(path, serverReturned, ret.End())
		}
	}
}

// holdsServer는 자리 path에서 변수가 쓰기의 서버를 담고 있을 수 있는지 본다. 넣은 적이 없으면 nil이다.
func (s *serverScan) holdsServer(info *types.Info, v *types.Var, path []ast.Node) bool {
	if typeKey(v.Type()) != serverType {
		return false
	}
	for _, def := range s.f.defsIn(info, path[0]).defs {
		if def.root == v && len(def.steps) == 0 && !def.deref {
			return s.f.sameServer(s.site, unparen(def.target), path, s.shared)
		}
	}
	return false
}

// enclosingResults는 경로 끝을 감싸는 가장 안쪽 함수의 결과들이다.
func (s *serverScan) enclosingResults(info *types.Info, path []ast.Node) *types.Tuple {
	if lit, ok := closureOf(path).(*ast.FuncLit); ok {
		if sig, ok := info.TypeOf(lit).(*types.Signature); ok {
			return sig.Results()
		}
	}
	for i := range s.f.handlerWrites {
		if fn, ok := s.f.handlerWrites[i].fn.(*types.Func); ok && len(s.f.handlerWrites[i].path) > 0 && s.f.handlerWrites[i].path[0] == path[0] {
			return fn.Signature().Results()
		}
	}
	return nil
}

// startsServer는 http.Server의 메서드가 요청을 받기 시작하는지 본다. Close·Shutdown은 아니다.
func startsServer(method string) bool {
	return strings.HasPrefix(method, "ListenAndServe") || strings.HasPrefix(method, "Serve")
}

// startValue는 서버를 시작하는 함수 값(`s.Serve`, 그것을 담은 변수, 안에서 시작하는 리터럴)이 놓인 자리를 적는다.
func (s *serverScan) startValue(info *types.Info, path []ast.Node) {
	role, holder, _ := roleOf(info, path)
	end := path[len(path)-1].End()
	switch role {
	case roleCalled:
		s.note(path, serverStarts, end)
	case roleDeferred:
		s.note(path, serverDeferred, end)
	case roleAssigned:
		s.runners[holder] = true
		s.note(path, serverHeld, end)
	case roleStored:
		s.note(path, serverStored, end)
	case rolePassed:
		s.note(path, serverLeaves, end)
	case roleReturned:
		s.note(path, serverReturned, end) // 부르는 쪽이 시작할 때의 Handler를 읽는다
	}
}

// note는 쓰임을 적는다. 쓰기를 담은 함수 안의 리터럴에서 일어난 일은 그 리터럴을 바로 부를 때만 지금 일어난다. 아니면 그
// 리터럴이 서버를 붙잡은 값이 된다.
func (s *serverScan) note(path []ast.Node, use serverUse, at token.Pos) {
	base := 0
	if lit, ok := s.site.fn.(*ast.FuncLit); ok {
		for base < len(path) && path[base] != ast.Node(lit) {
			base++
		}
		if base == len(path) {
			return // 쓰기를 담은 리터럴 바깥이다. 순서는 부르는 자리로 견준다
		}
		base++
	}
	for i := base; i < len(path); i++ {
		if _, ok := path[i].(*ast.DeferStmt); ok && i+2 < len(path) {
			call := path[i+1].(*ast.CallExpr)
			_, inLit := path[i+2].(*ast.FuncLit)
			switch {
			case inLit && path[i+2] == ast.Node(call.Fun) && len(path) > i+3:
				if use == serverStarts || use == serverCopied || use == serverLeaves || use == serverStored || use == serverHeld {
					s.record(path, serverDeferredLater, at)
				}
				return // 함수가 끝날 때의 변수와 Handler를 읽는다
			case nestedCall(s.site.pkg.TypesInfo, path[i+2:]) || (inLit && path[i+2] != ast.Node(call.Fun)):
				// defer에 넘길 인자를 계산하는 일은 지금 한다
			case use == serverStarts:
				use = serverDeferred
			case use == serverLeaves:
				use = serverPassedLater
			case use == serverCalls:
				return // 부르는 것은 함수가 끝날 때다
			}
		}
		lit, ok := path[i].(*ast.FuncLit)
		if !ok || i == len(path)-1 {
			continue
		}
		if call, called := path[max(0, i-1)].(*ast.CallExpr); called && ast.Node(call.Fun) == ast.Node(lit) {
			if _, returns := path[len(path)-1].(*ast.ReturnStmt); returns && use == serverExits {
				return // 바로 부른 리터럴만 끝난다
			}
			if use == serverReturned {
				use = serverStored
			}
			continue
		}
		switch use {
		case serverCalls, serverExits, serverJumps:
		default:
			s.starters[lit] = true
		}
		return
	}
	s.record(path, use, at)
}

// nestedCall은 경로의 끝이 다른 호출의 인자나 함수 자리 안인지 본다(타입 변환은 뺀다).
func nestedCall(info *types.Info, path []ast.Node) bool {
	return slices.ContainsFunc(path[:len(path)-1], func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		return ok && !info.Types[call.Fun].IsType()
	})
}

// record는 쓰임 하나를 적는다.
func (s *serverScan) record(path []ast.Node, use serverUse, at token.Pos) {
	s.events = append(s.events, serverEvent{use: use, at: at, path: slices.Clone(path)})
}
