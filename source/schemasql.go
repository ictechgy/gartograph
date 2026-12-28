// schema 수확이 SQL 텍스트를 찾는 자리 — DB 호출의 인자, 변수를 이어 붙인 문자열, 함수 값으로 넘긴 DB 메서드.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// sqlPiece는 상수가 아닌 문자열 연결에서 이어진 상수 조각들을 합친 텍스트다. rest는 첫 조각에 합쳐져 따로 읽지 않는
// 조각이고, open은 바로 뒤에 상수가 아닌 값이 붙는다는 표시다.
type sqlPiece struct {
	text       string
	open, rest bool
}

// noteConcat은 상수가 아닌 문자열 연결의 상수 조각을 한 번에 읽게 적어 둔다. 조각마다 읽으면 `"… FROM events_" + y`의
// 앞부분이 테이블 events_로 확정된다. 안쪽 연결은 바깥 연결이 이미 폈으므로 건너뛴다.
func (s *schemaScan) noteConcat(info *types.Info, expr *ast.BinaryExpr) {
	if expr.Op != token.ADD || s.joined[expr] || !isStringType(info.TypeOf(expr)) {
		return
	}
	var operands []ast.Expr
	for stack := []ast.Expr{expr}; len(stack) > 0; {
		e := unparen(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		_, constant := constantString(info, e)
		if inner, ok := e.(*ast.BinaryExpr); ok && !constant && inner.Op == token.ADD {
			s.joined[inner] = true
			stack = append(stack, inner.Y, inner.X)
			continue
		}
		operands = append(operands, e)
	}
	for start := 0; start < len(operands); {
		end, literal := start, false
		var text strings.Builder
		for ; end < len(operands); end++ {
			value, ok := constantString(info, operands[end])
			if !ok {
				break
			}
			text.WriteString(value)
			literal = literal || !isName(operands[end])
		}
		// 이름으로 넘긴 상수만 있으면 선언에서 읽는다.
		if literal {
			s.pieces[operands[start]] = sqlPiece{text: text.String(), open: end < len(operands)}
			for _, e := range operands[start+1 : end] {
				s.pieces[e] = sqlPiece{rest: true}
			}
		}
		start = max(end, start+1)
	}
}

// isName은 식이 이름이나 한정 이름인지 본다.
func isName(expr ast.Expr) bool {
	switch expr.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		return true
	}
	return false
}

// markSQLText는 DB 호출의 SQL 인자를 이루는 식들을 적는다: 이어 붙인 조각과, fmt·strings로 만들 때의 인자다. 여기 든
// 문자열은 SQL임이 증명돼 문장 모양을 묻지 않는다.
func (s *schemaScan) markSQLText(info *types.Info, arg ast.Expr) {
	for queue := []ast.Expr{arg}; len(queue) > 0; queue = queue[1:] {
		value := directValue(info, queue[0])
		s.sqlText[value] = true
		switch e := value.(type) {
		case *ast.BinaryExpr:
			queue = append(queue, e.X, e.Y)
		case *ast.CallExpr:
			fn := calleeFunc(info, e)
			if fn != nil && fn.Pkg() != nil && (fn.Pkg().Path() == "fmt" || fn.Pkg().Path() == "strings") {
				queue = append(queue, e.Args...)
			}
		}
	}
}

// dbCall은 호출이 알려진 DB 메서드면 그 규칙과, 규칙의 자리로 읽을 인자들이다. 함수 값에 담아 부른 메서드
// (`f := db.Query; f(q)`)도 담은 값을 따라가 찾는다.
func (s *schemaScan) dbCall(info *types.Info, call *ast.CallExpr) (sqlMethodRule, []ast.Expr, bool) {
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && info.Selections[sel] != nil {
		rule, ok := sqlArgRule(info, sel)
		return rule, call.Args, ok
	}
	if s.values == nil {
		return sqlMethodRule{}, nil, false
	}
	target := s.values.resolveCall(info, call)
	if target.fn == nil {
		return sqlMethodRule{}, nil, false
	}
	rule, ok := declaredRule(target.fn)
	return rule, target.args, ok
}

// indexAliases는 파일의 패키지 변수 선언에서 한 번만 담은 함수 값을 적는다. 선언은 값마다 따로 훑어(declParts) 조상 경로에
// 선언이 없다.
func (s *schemaScan) indexAliases(p *packages.Package, f *ast.File) {
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != len(vs.Values) {
				continue
			}
			for i, value := range vs.Values {
				if s.values.singleFuncVar(p.TypesInfo, vs.Names[i]) {
					s.aliased[unparen(value)] = true
				}
			}
		}
	}
}

// noteMethodValue는 부르지 않고 값으로 넘긴 DB 메서드(`run(db.Query)`)를 dynamic 사실로 남긴다. 누가 어떤 SQL로 부르는지
// 모르는데 아무것도 남기지 않으면 isthmus가 그 테이블을 미사용으로 읽는다. path는 뿌리부터 expr의 부모까지다.
func (s *schemaScan) noteMethodValue(p *packages.Package, path []ast.Node, expr ast.Expr) {
	if s.values == nil || s.aliased[expr] {
		return
	}
	if len(path) > 0 {
		if sel, ok := path[len(path)-1].(*ast.SelectorExpr); ok && sel.Sel == expr {
			return
		}
	}
	if _, isFunc := p.TypesInfo.TypeOf(expr).(*types.Signature); !isFunc {
		return
	}
	target := s.values.funcValue(p.TypesInfo, expr)
	if target.fn == nil {
		return
	}
	if _, ok := declaredRule(target.fn); !ok {
		return
	}
	if s.values.funcUseOf(p.TypesInfo, append(path[:len(path):len(path)], expr)) == useValue && s.pushExpr(p, expr) {
		s.methodValues++
	}
}
