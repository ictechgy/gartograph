// 라우터 변수를 자기 자신으로 감싸 다시 대입한 자리(`h = http.StripPrefix("/app", h)`)의 값.
//
// 흐름에 둔감한 칸은 감싸기 전의 라우터도 담고 있어, 그대로 읽으면 실제로는 404인 접두사 없는 경로를 서버의 꼭대기로
// 확정한다. 함수 안에서 바로 앞의 대입이 늘 먼저 실행되고 사이에 다른 쓰기가 없다고 증명되는 쓰임은 그 대입의 오른쪽을
// 읽는다. 조건 안에서만 감싼 변수는 두 값이 모두 가능하므로 칸을 그대로 읽는다.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"
)

// varWrite는 지역 변수에 값을 넣는 문장 하나다. value가 nil이면 넣은 값을 식으로 알 수 없다.
type varWrite struct {
	value ast.Expr
	path  []ast.Node // 함수 선언부터 문장까지
}

// varUse는 변수를 읽는 자리다.
type varUse struct {
	id   *ast.Ident
	path []ast.Node
}

// varHistory는 함수 안 라우터 변수 하나의 쓰기와 읽기다(적힌 순서). opaque면 순서를 믿을 수 없는 쓰기가 있다.
type varHistory struct {
	writes []varWrite
	uses   []varUse
	opaque bool
}

// indexRewraps는 패키지의 함수마다 자기 자신을 감싼 라우터 변수를 찾아, 읽는 자리마다 담긴 값을 적는다.
func (f *routeFlow) indexRewraps(p *packages.Package) {
	if p.TypesInfo == nil {
		return
	}
	for _, file := range p.Syntax {
		for _, decl := range file.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok && fd.Body != nil {
				for _, h := range routerHistories(p.TypesInfo, fd) {
					f.noteRewraps(p.TypesInfo, h)
				}
			}
		}
	}
}

// routerHistories는 함수 선언 안의 라우터 변수마다 쓰기와 읽기를 모은다. goto가 있으면 문장의 순서를 믿지 않는다.
func routerHistories(info *types.Info, fd *ast.FuncDecl) map[*types.Var]*varHistory {
	out := map[*types.Var]*varHistory{}
	history := func(id *ast.Ident) *varHistory {
		v, ok := info.ObjectOf(id).(*types.Var)
		if !ok || v.IsField() || v.Pos() < fd.Pos() || v.Pos() >= fd.End() || !isRouterType(v.Type()) || restyValueTypes[typeKey(v.Type())] {
			return nil
		}
		if out[v] == nil {
			out[v] = &varHistory{}
		}
		return out[v]
	}
	write := func(target, value ast.Expr, path []ast.Node) {
		id, ok := unparen(target).(*ast.Ident)
		if !ok {
			return
		}
		if h := history(id); h != nil {
			h.writes = append(h.writes, varWrite{value: value, path: slices.Clone(path)})
		}
	}
	jumps := false
	ast.PreorderStack(fd, nil, func(n ast.Node, stack []ast.Node) bool {
		switch n := n.(type) {
		case *ast.BranchStmt:
			jumps = jumps || n.Tok == token.GOTO
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				var value ast.Expr
				if len(n.Lhs) == len(n.Rhs) {
					value = n.Rhs[i]
				}
				write(lhs, value, append(stack[:len(stack):len(stack)], n))
			}
		case *ast.ValueSpec:
			if len(stack) < 2 {
				break
			}
			for i, name := range n.Names {
				var value ast.Expr
				if len(n.Names) == len(n.Values) {
					value = n.Values[i]
				}
				write(name, value, stack[:len(stack)-1]) // 선언문 전체가 문장 목록의 문장이다
			}
		case *ast.RangeStmt:
			for _, target := range []ast.Expr{n.Key, n.Value} {
				if id, ok := target.(*ast.Ident); ok {
					if h := history(id); h != nil {
						h.opaque = true
					}
				}
			}
		case *ast.UnaryExpr:
			if id, ok := unparen(n.X).(*ast.Ident); ok && n.Op == token.AND {
				if h := history(id); h != nil {
					h.opaque = true
				}
			}
		case *ast.Ident:
			if info.Uses[n] != nil && !isAssigned(stack, n) {
				if h := history(n); h != nil {
					h.uses = append(h.uses, varUse{id: n, path: append(stack[:len(stack):len(stack)], n)})
				}
			}
		}
		return true
	})
	if jumps {
		return nil
	}
	return out
}

// isAssigned는 이름이 대입문의 왼쪽에 바로 적힌 것인지 본다.
func isAssigned(stack []ast.Node, id *ast.Ident) bool {
	if len(stack) == 0 {
		return false
	}
	s, ok := stack[len(stack)-1].(*ast.AssignStmt)
	return ok && slices.Contains(s.Lhs, ast.Expr(id))
}

// noteRewraps는 자기 자신을 감싼 대입이 있는 변수의 읽기마다 담긴 값을 적는다. 다른 함수 리터럴이 쓰는 변수는 순서를 모른다.
func (f *routeFlow) noteRewraps(info *types.Info, h *varHistory) {
	if h.opaque || len(h.writes) == 0 || !slices.ContainsFunc(h.writes, func(w varWrite) bool { return wrapsItself(info, h, w) }) {
		return
	}
	home := closureOf(h.writes[0].path)
	for _, w := range h.writes {
		if closureOf(w.path) != home {
			return
		}
	}
	for _, use := range h.uses {
		if closureOf(use.path) != home {
			continue
		}
		if value := reachingValue(h.writes, use.path); value != nil {
			f.reaching[use.id] = value
		}
	}
}

// wrapsItself는 대입의 오른쪽 호출이 그 변수를 읽는지 본다.
func wrapsItself(info *types.Info, h *varHistory, w varWrite) bool {
	call, ok := w.value.(*ast.CallExpr)
	return ok && slices.ContainsFunc(h.uses, func(u varUse) bool { return u.id.Pos() >= call.Pos() && u.id.Pos() < call.End() })
}

// reachingValue는 자리 use에서 변수에 담긴 것이 증명되는 값이다(모르면 nil). 늘 먼저 실행되는 마지막 대입을 고르고, 그 뒤부터
// use를 담은 문장의 끝까지 다른 대입이 없어야 한다 — 그 문장이 반복문이면 뒤에 적힌 대입도 먼저 실행된다.
func reachingValue(writes []varWrite, use []ast.Node) ast.Expr {
	last := -1
	for i, w := range writes {
		if dominates(w.path, use) {
			last = i
		}
	}
	if last < 0 {
		return nil
	}
	from := writes[last].path
	at := commonAncestor(from, use)
	holder := use[at+1]
	for i, w := range writes {
		stmt := w.path[len(w.path)-1]
		if i != last && stmt != holder && stmt.Pos() > from[len(from)-1].Pos() && stmt.Pos() < holder.End() {
			return nil
		}
	}
	return writes[last].value
}
