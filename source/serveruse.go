// 서버를 시작하거나 다른 함수로 내보내는 자리 — Handler를 덮어쓰기 전에 앞의 값이 요청을 받을 수 있는지 본다.
//
// Handler는 서버가 요청을 받을 때 읽는다. `run := s.Serve`나 `func() { s.Serve(l) }`는 서버를 붙잡아 둘 뿐이고, 그 값을 부르는
// 자리에서 시작한다.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// serverUse는 서버(나 그것을 시작하는 함수 값)의 쓰임이다. 필드를 읽고 쓰거나 지역 변수에 담는 것은 쓰임으로 세지 않는다.
type serverUse int

const (
	serverStarts serverUse = iota // 요청을 받기 시작하거나, 지금의 Handler로 밖에 나간다
	serverLeaves                  // 다른 함수가 시작할 수 있는 곳으로 나간다
	serverHeld                    // 담아 두어, 뒤에 부르는 함수가 시작할 수 있다
	serverCalls                   // 담아 둔 서버를 시작할 수 있는 함수를 부른다
)

// serverEvent는 서버의 쓰임 하나와 그 위치다.
type serverEvent struct {
	use serverUse
	at  token.Pos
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
				addressed = true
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
			s.note(path, serverLeaves, n.End())
		case *ast.FuncLit:
			if s.starters[n] {
				s.startValue(info, path)
			}
		case *ast.CallExpr:
			fn := s.f.idx.resolveCall(info, n).fn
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
	if typeKey(t) != serverType || info.Types[expr].IsType() || !s.f.sameServer(s.site, expr, path, s.shared) {
		return
	}
	if len(path) >= 2 {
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
	role, _, addressed := roleOf(info, path)
	_, isStruct := t.Underlying().(*types.Struct)
	_, isLiteral := expr.(*ast.CompositeLit)
	copied := isStruct && !addressed && !isLiteral
	switch {
	case role == roleReturned || (copied && role != roleOther):
		s.note(path, serverStarts, expr.End()) // 지금의 Handler로 나가거나 복사된다
	case role == rolePassed:
		s.note(path, serverLeaves, expr.End())
	case role == roleStored:
		s.note(path, serverHeld, expr.End())
	}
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
	case roleAssigned:
		s.runners[holder] = true
		s.note(path, serverHeld, end)
	case roleStored:
		s.note(path, serverHeld, end)
	case rolePassed:
		s.note(path, serverLeaves, end)
	case roleReturned:
		s.note(path, serverHeld, end) // 부르는 쪽이 시작할 때의 Handler를 읽는다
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
			if _, inLit := path[i+2].(*ast.FuncLit); inLit || path[i+2] == ast.Node(call.Fun) {
				return // 함수가 끝날 때의 Handler를 읽는다
			}
		}
		lit, ok := path[i].(*ast.FuncLit)
		if !ok || i == len(path)-1 {
			continue
		}
		if call, called := path[max(0, i-1)].(*ast.CallExpr); called && ast.Node(call.Fun) == ast.Node(lit) {
			continue
		}
		if use == serverStarts || use == serverLeaves || use == serverHeld {
			if _, branch := path[len(path)-1].(*ast.BranchStmt); !branch {
				s.starters[lit] = true
			}
		}
		return
	}
	s.events = append(s.events, serverEvent{use: use, at: at})
}
