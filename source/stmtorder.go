// 한 함수 안에서 두 자리의 실행 순서 — 뒤의 문장이 앞의 값을 덮어쓰는지, 앞의 호출이 뒤의 호출보다 먼저 도는지 본다.
// 자리는 함수 본문부터 그 노드까지의 조상 경로로 나타낸다.
package source

import (
	"go/ast"
	"go/token"
)

// commonAncestor는 두 경로가 함께 지나는 마지막 노드의 번호다(없으면 -1).
func commonAncestor(a, b []ast.Node) int {
	at := -1
	for i := 0; i < len(a) && i < len(b) && a[i] == b[i]; i++ {
		at = i
	}
	return at
}

// statementList는 차례로 실행되는 문장 목록을 담은 노드의 문장들이다.
func statementList(n ast.Node) []ast.Stmt {
	switch n := n.(type) {
	case *ast.BlockStmt:
		return n.List
	case *ast.CaseClause:
		return n.Body
	case *ast.CommClause:
		return n.Body
	}
	return nil
}

// sharedLoop는 두 경로가 함께 도는 반복문이 있는지 본다. born이 반복문 안의 위치면 값이 돌 때마다 새로 만들어지므로 그
// 반복은 앞 차례의 값을 다시 만나지 않는다.
func sharedLoop(common []ast.Node, born token.Pos) bool {
	for _, n := range common {
		switch n.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			if !born.IsValid() || born < n.Pos() || born >= n.End() {
				return true
			}
		}
	}
	return false
}

// mayFollow는 b가 a 다음에 실행될 수 있는지 본다. 서로 다른 갈래에 있거나, a 뒤에 return이 있거나, 앞에 적힌 문장이면
// 아니다. 함수 리터럴과 defer는 언제 도는지 몰라 뒤따를 수 있다고 본다.
func mayFollow(a, b []ast.Node, born token.Pos) bool {
	at := commonAncestor(a, b)
	if at < 0 || sharedLoop(a[:at+1], born) {
		return true
	}
	if at == len(a)-1 || at == len(b)-1 {
		return at == len(b)-1 && at != len(a)-1 // 문장은 자기 안의 식을 모두 계산한 뒤에 끝난다
	}
	for _, path := range [][]ast.Node{a[at+1:], b[at+1:]} {
		for _, n := range path {
			switch n.(type) {
			case *ast.FuncLit, *ast.DeferStmt:
				return true
			}
		}
	}
	if b[at+1].Pos() < a[at+1].Pos() || exclusive(a[at], a[at+1], b[at+1]) {
		return false
	}
	for i := at; i < len(a)-1; i++ {
		for _, stmt := range statementList(a[i]) {
			if _, returns := stmt.(*ast.ReturnStmt); returns && stmt.Pos() > a[i+1].Pos() && (i > at || stmt.Pos() < b[at+1].Pos()) {
				return false
			}
		}
	}
	return true
}

// exclusive는 parent의 두 자식이 한 번의 실행에서 함께 돌지 않는 갈래인지 본다.
func exclusive(parent, a, b ast.Node) bool {
	if stmt, ok := parent.(*ast.IfStmt); ok {
		return a == ast.Node(stmt.Body) && b == stmt.Else
	}
	switch clause := a.(type) {
	case *ast.CommClause:
		return true
	case *ast.CaseClause:
		if _, ok := b.(*ast.CaseClause); !ok || len(clause.Body) == 0 {
			return ok
		}
		last, ok := clause.Body[len(clause.Body)-1].(*ast.BranchStmt)
		return !ok || last.Tok != token.FALLTHROUGH
	}
	return false
}

// between은 a 다음에 문장 b가 조건 없이 이어 실행될 때 그 사이의 문장들이다. a를 담은 문장도 포함하므로 쓰는 쪽이 a 뒤의
// 노드만 봐야 한다. b가 갈래 안에 있거나 다른 목록에 있으면 거짓이다.
func between(a, b []ast.Node) ([]ast.Stmt, bool) {
	at := commonAncestor(a, b)
	if at < 0 || at+2 != len(b) || at == len(a)-1 {
		return nil, false
	}
	var out []ast.Stmt
	for _, stmt := range statementList(a[at]) {
		if stmt.End() > a[at+1].Pos() && stmt.Pos() < b[at+1].Pos() {
			out = append(out, stmt)
		}
	}
	return out, len(out) > 0
}
