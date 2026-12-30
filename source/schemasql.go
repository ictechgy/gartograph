// schema 수확이 SQL 텍스트를 찾는 자리 — DB 호출의 인자, 변수를 이어 붙인 문자열, 함수 값으로 넘긴 DB 메서드.
package source

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// sqlRun은 한 텍스트에서 이어진 상수 조각 하나다. start는 텍스트 속 위치, pos는 소스 위치다. declared는 이름으로 넘긴
// 상수뿐이라 그 관계를 선언에서 읽는다는 표시다.
type sqlRun struct {
	text     string
	start    int
	pos      token.Pos
	declared bool
}

// sqlSource는 한 문장으로 읽을 텍스트와 그것을 이루는 조각이다. 사실의 위치는 이름이 적힌 조각의 위치다.
type sqlSource struct {
	text string
	runs []sqlRun
}

// runAt은 텍스트 속 위치가 든 조각의 번호다. 이어 붙인 값의 자리는 바로 앞 조각에 속한다.
func (s sqlSource) runAt(pos int) int {
	return max(sort.Search(len(s.runs), func(i int) bool { return s.runs[i].start > pos })-1, 0)
}

// scanConcat은 상수가 아닌 문자열 연결을 한 문장으로 읽는다. 상수가 아닌 값은 자리(sqlHole)로 남긴다. 조각마다 읽으면
// `"… FROM events_" + y`의 앞부분이 테이블 events_로 확정되고, `"INSERT INTO " + t + " (a) SELECT a FROM src"`의 뒷부분은
// 문장으로 보이지 않아 src를 잃는다. 안쪽 연결은 바깥 연결이 이미 폈으므로 건너뛴다.
func (s *schemaScan) scanConcat(p *packages.Package, expr *ast.BinaryExpr) {
	if expr.Op != token.ADD || s.joined[expr] || !isStringType(p.TypesInfo.TypeOf(expr)) {
		return
	}
	if src := s.concatText(p.TypesInfo, expr); len(src.runs) > 0 && !s.binds[expr] {
		s.scanText(p, src, s.sqlText[expr])
	}
}

// concatText는 연결의 피연산자를 차례로 이은 텍스트다. 여기서 읽는 상수 식은 pieces에 적어 따로 읽지 않게 한다. 이름으로
// 넘긴 상수뿐인 조각은 문장을 알아보는 데만 쓴다.
func (s *schemaScan) concatText(info *types.Info, expr *ast.BinaryExpr) sqlSource {
	var text strings.Builder
	var runs []sqlRun
	var run []ast.Expr
	flush := func() {
		if len(run) == 0 {
			return
		}
		last := &runs[len(runs)-1]
		last.text = text.String()[last.start:]
		if last.declared = !slices.ContainsFunc(run, func(e ast.Expr) bool { return !isName(e) }); !last.declared {
			for _, e := range run {
				s.pieces[e] = true
			}
		}
		run = run[:0]
	}
	for stack := []ast.Expr{expr}; len(stack) > 0; {
		e := unparen(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		value, constant := constantString(info, e)
		if inner, ok := e.(*ast.BinaryExpr); ok && !constant && inner.Op == token.ADD {
			s.joined[inner] = true
			stack = append(stack, inner.Y, inner.X)
			continue
		}
		if !constant {
			flush()
			text.WriteString(sqlHole)
			continue
		}
		if len(run) == 0 {
			runs = append(runs, sqlRun{start: text.Len(), pos: e.Pos()})
		}
		run = append(run, e)
		text.WriteString(strings.ReplaceAll(value, sqlHole, " "))
	}
	flush()
	return sqlSource{text: text.String(), runs: runs}
}

// constValue는 상수의 값을 적은 식과 그 식을 읽을 타입 정보다.
type constValue struct {
	expr ast.Expr
	info *types.Info
}

// proveConstants는 DB 호출에 이름으로 넘긴 상수의 선언을 SQL로 증명된 텍스트로 적는다. 선언만 보면 DB 호출로 이어지는지
// 몰라, 문장 모양이 아닌 상수(소문자 `truncate t`)의 관계와 미해석 피연산자가 함께 사라진다. 상수가 다른 상수의 이름이면
// 그 선언까지 따라간다.
func (s *schemaScan) proveConstants(pkgs []*packages.Package) {
	var proven []*types.Const
	for _, p := range pkgs {
		for _, f := range p.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.ValueSpec:
					for i, value := range node.Values {
						if i < len(node.Names) {
							if c, ok := p.TypesInfo.Defs[node.Names[i]].(*types.Const); ok {
								s.constants[c] = constValue{expr: value, info: p.TypesInfo}
							}
						}
					}
				case *ast.CallExpr:
					if rule, args, ok := s.dbCall(p.TypesInfo, node); ok && rule.kind == argSQL && len(args) > rule.arg {
						if c := leadingConstant(p.TypesInfo, args[rule.arg]); c != nil {
							proven = append(proven, c)
						}
					}
				}
				return true
			})
		}
	}
	for seen := map[*types.Const]bool{}; len(proven) > 0; {
		c := proven[len(proven)-1]
		proven = proven[:len(proven)-1]
		decl := s.constants[c]
		if seen[c] || decl.expr == nil {
			continue
		}
		seen[c] = true
		s.markSQLText(decl.info, decl.expr)
		if next := leadingConstant(decl.info, decl.expr); next != nil {
			proven = append(proven, next)
		}
	}
}

// leadingConstant는 SQL 텍스트 식의 맨 앞을 이루는 이름 있는 상수다(없으면 nil). 뒤쪽 상수는 SQL이 아니라 채워 넣는
// 값(`"… WHERE kind = '" + kindUpdate`)일 수 있어 증명으로 보지 않는다.
func leadingConstant(info *types.Info, expr ast.Expr) *types.Const {
	for {
		switch e := directValue(info, expr).(type) {
		case *ast.BinaryExpr:
			expr = e.X
		case *ast.CallExpr:
			if !buildsText(info, e) || len(e.Args) == 0 {
				return nil
			}
			expr = e.Args[0]
		default:
			return namedConstant(info, e)
		}
	}
}

// namedConstant는 이름이나 한정 이름이 가리키는 상수다(아니면 nil).
func namedConstant(info *types.Info, expr ast.Expr) *types.Const {
	switch e := expr.(type) {
	case *ast.Ident:
		c, _ := info.Uses[e].(*types.Const)
		return c
	case *ast.SelectorExpr:
		c, _ := info.Uses[e.Sel].(*types.Const)
		return c
	}
	return nil
}

// buildsText는 fmt·strings의 함수로 텍스트를 만드는 호출인지 본다.
func buildsText(info *types.Info, call *ast.CallExpr) bool {
	fn := calleeFunc(info, call)
	return fn != nil && fn.Pkg() != nil && (fn.Pkg().Path() == "fmt" || fn.Pkg().Path() == "strings")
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
			if buildsText(info, e) {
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
