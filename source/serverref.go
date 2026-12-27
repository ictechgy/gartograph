// 한 자리의 식이 어느 http.Server를 가리키는지 — 두 쓰기의 대상이 반드시 같은 서버일 때만 뒤의 쓰기가 앞의 값을 지운다.
//
// 라우터 흐름의 칸은 필드 객체 단위라 `x.s`와 `y.s`가 한 칸이고, 다시 대입한 변수도 옛 값을 함께 담는다. 그 칸은 "같을 수
// 있다"까지만 말한다. 여기서는 함수 안에서 그 자리에 닿는 대입 하나를 찾아 서버를 만든 자리까지 거슬러 올라간다. 닿는
// 대입을 하나로 정하지 못하면 확정하지 않는다.
package source

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
)

// anyIndex는 상수가 아닌 첨자다.
const anyIndex = "?"

// serverStep은 담는 값(struct·배열·슬라이스·맵) 안으로 한 단계 들어가는 필드나 첨자다.
type serverStep struct {
	field *types.Var
	index string
}

// serverRef는 식이 가리키는 서버다. root는 거슬러 올라간 끝(만든 노드, 변수, 값을 준 식)이고 steps는 그 안의 자리다.
type serverRef struct {
	root  any
	steps []serverStep
	// exact는 그 자리에서 서버 하나로 정해진다는 표시, fresh는 root가 새로 만든 값이라 다른 fresh와 겹치지 않는다는 표시다.
	exact, fresh bool
}

// aliasing은 두 자리가 같은 서버를 가리키는지다.
type aliasing int

const (
	aliasNever aliasing = iota
	aliasMay
	aliasMust
)

// localDef는 변수나 그 안의 자리에 값을 넣는 문장 하나다. value가 nil이면 모르는 값이고, zero면 값 없는 선언이다.
type localDef struct {
	root   types.Object
	steps  []serverStep
	target ast.Expr
	value  ast.Expr
	path   []ast.Node
	fn     any
	zero   bool
	// deref는 `*p = v`다. 변수 p가 아니라 가리키는 값을 바꾼다.
	deref bool
	// calls는 다른 함수가 값을 바꿀 수 있는 호출이다. 어느 자리를 바꾸는지는 localDefs.rewrites가 본다.
	calls bool
	// elements는 슬라이스·맵의 원소를 바꾸는 내장 함수다. 어느 원소인지, 다른 이름이 같은 배열을 보는지 모른다.
	elements bool
}

// localDefs는 함수 선언 하나(안쪽 리터럴 포함)의 대입들과, 주소를 꺼낸 변수들이다.
type localDefs struct {
	defs      []localDef
	addressed map[types.Object]bool
	// passed는 다른 이름이나 함수로 넘어가, 담은 원소와 필드를 다른 곳에서 바꿀 수 있는 변수다.
	passed map[types.Object]bool
	// writers는 필드 → 그 필드를 바꾸는 함수 선언들이다(routeFlow.fieldWriters).
	writers map[*types.Var]map[ast.Node]bool
	root    ast.Node
}

// selectedFields는 필드 선택이 차례로 거치는 필드들이다(임베드 포함).
func selectedFields(s *types.Selection) []*types.Var {
	var out []*types.Var
	t := s.Recv()
	for _, i := range s.Index() {
		st, ok := derefStruct(t)
		if !ok {
			return nil
		}
		out = append(out, st.Field(i).Origin())
		t = st.Field(i).Type()
	}
	return out
}

// fieldSteps는 필드들을 거치는 단계다.
func fieldSteps(fields []*types.Var) []serverStep {
	out := make([]serverStep, len(fields))
	for i, field := range fields {
		out[i] = serverStep{field: field}
	}
	return out
}

// peelServer는 식에서 필드 선택·첨자·역참조·주소를 벗겨 바탕 식과 그 안의 단계들을 돌려준다.
func peelServer(info *types.Info, expr ast.Expr) (ast.Expr, []serverStep) {
	var steps []serverStep
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
			continue
		case *ast.StarExpr:
			expr = e.X
			continue
		case *ast.UnaryExpr:
			if e.Op == token.AND {
				expr = e.X
				continue
			}
		case *ast.CallExpr:
			if info.Types[e.Fun].IsType() && len(e.Args) == 1 {
				expr = e.Args[0]
				continue
			}
		case *ast.IndexExpr:
			step := serverStep{index: anyIndex}
			if tv := info.Types[e.Index]; tv.Value != nil && tv.Value.Kind() != constant.Unknown {
				step.index = tv.Value.ExactString()
			}
			steps = append([]serverStep{step}, steps...)
			expr = e.X
			continue
		case *ast.SelectorExpr:
			s := info.Selections[e]
			if s == nil {
				expr = e.Sel // 패키지 한정 변수
				continue
			}
			if s.Kind() == types.FieldVal {
				steps = append(fieldSteps(selectedFields(s)), steps...)
				expr = e.X
				continue
			}
		}
		return expr, steps
	}
}

// defsIn은 함수 선언 root의 대입들을 모은다(한 번만 훑는다).
func (f *routeFlow) defsIn(info *types.Info, root ast.Node) *localDefs {
	if known := f.localDefs[root]; known != nil {
		return known
	}
	out := &localDefs{addressed: map[types.Object]bool{}, passed: map[types.Object]bool{}, writers: f.fieldWriters(), root: root}
	f.localDefs[root] = out
	var path []ast.Node
	add := func(target, value ast.Expr, at []ast.Node, zero bool) {
		if id, ok := target.(*ast.Ident); target == nil || (ok && id.Name == "_") {
			return
		}
		base, steps := peelServer(info, target)
		def := localDef{steps: steps, target: target, value: value, path: slices.Clone(at), fn: closureOf(at), zero: zero}
		_, def.deref = unparen(target).(*ast.StarExpr)
		if id, ok := base.(*ast.Ident); ok {
			def.root = info.ObjectOf(id)
		}
		out.defs = append(out.defs, def)
	}
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		path = append(path, n)
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				if len(n.Lhs) == len(n.Rhs) {
					add(lhs, n.Rhs[i], path, false)
				} else {
					add(lhs, nil, path, false)
				}
			}
		case *ast.ValueSpec:
			at := path
			if len(path) >= 3 { // 선언문 전체가 문장 목록의 문장이다
				if _, ok := path[len(path)-3].(*ast.DeclStmt); ok {
					at = path[:len(path)-2]
				}
			}
			for i, name := range n.Names {
				if len(n.Names) == len(n.Values) {
					add(name, n.Values[i], at, false)
				} else {
					add(name, nil, at, len(n.Values) == 0)
				}
			}
		case *ast.RangeStmt:
			for _, target := range []ast.Expr{n.Key, n.Value} {
				if target != nil {
					add(target, nil, append(slices.Clone(path), target), false) // 돌 때마다 본문보다 먼저 넣는다
				}
			}
		case *ast.UnaryExpr:
			if id, ok := unparen(n.X).(*ast.Ident); ok && n.Op == token.AND {
				out.addressed[info.ObjectOf(id)] = true
			}
		case *ast.CallExpr:
			if f.rewritesArguments(info, n) {
				out.defs = append(out.defs, localDef{path: slices.Clone(path), fn: closureOf(path), calls: true})
			}
			if rewritesElements(info, n) {
				out.defs = append(out.defs, localDef{path: slices.Clone(path), fn: closureOf(path), elements: true})
			}
		case *ast.Ident:
			if v, ok := info.Uses[n].(*types.Var); ok && passesContents(info, path) {
				out.passed[v] = true
			}
		}
		return true
	})
	return out
}

// rewritesElements는 내장 함수가 서버를 담을 수 있는 슬라이스나 맵의 원소를 바꾸는지 본다. append도 잘라 낸 슬라이스의 뒤
// 원소를 덮어쓴다.
func rewritesElements(info *types.Info, call *ast.CallExpr) bool {
	switch builtinName(info, call) {
	case "copy", "append", "clear", "delete":
	default:
		return false
	}
	t := info.TypeOf(call.Args[0])
	if tuple, ok := t.(*types.Tuple); ok && tuple.Len() > 0 {
		t = tuple.At(0).Type()
	}
	container, ok := t.Underlying().(interface{ Elem() types.Type })
	if !ok {
		return true // 타입 파라미터다
	}
	_, basic := container.Elem().Underlying().(*types.Basic)
	return !basic
}

// rewritesArguments는 호출이 넘겨받은 값의 원소나 필드를 바꿀 수 있는지 본다: 모듈 함수와 함수 값, 그리고 슬라이스·맵을 받는
// 모듈 밖 함수(slices.Reverse)다.
func (f *routeFlow) rewritesArguments(info *types.Info, call *ast.CallExpr) bool {
	if tv := info.Types[call.Fun]; tv.IsType() || tv.IsBuiltin() {
		return false
	}
	if fn := f.idx.resolveCall(info, call).fn; fn == nil || f.module[fn.Pkg()] {
		return true
	}
	return slices.ContainsFunc(call.Args, func(arg ast.Expr) bool {
		t := info.TypeOf(arg)
		if t == nil {
			return false
		}
		if ptr, ok := t.Underlying().(*types.Pointer); ok {
			t = ptr.Elem()
		}
		switch t.Underlying().(type) {
		case *types.Slice, *types.Map, *types.Array:
			return true
		}
		return false
	})
}

// passesContents는 경로 끝의 변수(나 그 안의 자리)가 다른 이름이나 함수로 넘어가 담은 것이 바뀔 수 있는지 본다. 필드를
// 고르거나 첨자로 읽거나 견주는 것은 아니고, 서버의 포인터를 넘기는 것은 어느 서버인지를 바꾸지 못한다.
func passesContents(info *types.Info, path []ast.Node) bool {
	expr := path[len(path)-1].(ast.Expr)
	for i := len(path) - 2; i >= 0; i-- {
		switch parent := path[i].(type) {
		case *ast.ParenExpr:
			expr = parent
			continue
		case *ast.SelectorExpr:
			s := info.Selections[parent]
			if s == nil || s.Kind() == types.FieldVal {
				expr = parent
				continue
			}
			return typeKey(info.TypeOf(expr)) != serverType
		case *ast.IndexExpr:
			if parent.X != expr {
				return false
			}
			expr = parent
			continue
		case *ast.BinaryExpr:
			return false
		case *ast.RangeStmt:
			return false
		case *ast.AssignStmt:
			if slices.Contains(parent.Lhs, expr) {
				return false
			}
		case *ast.CallExpr:
			if name := builtinName(info, parent); name == "len" || name == "cap" {
				return false
			}
		case *ast.UnaryExpr:
			_, isStruct := info.TypeOf(expr).Underlying().(*types.Struct)
			return parent.Op == token.AND && !(isStruct && typeKey(info.TypeOf(expr)) == serverType)
		case *ast.ExprStmt, *ast.IfStmt, *ast.SwitchStmt:
			return false
		}
		break
	}
	return typeKey(info.TypeOf(expr)) != serverType
}

// fieldWriters는 모듈의 필드마다 그것(이나 그것을 담은 struct 전체)을 바꾸거나 주소를 꺼내는 함수 선언들이다.
func (f *routeFlow) fieldWriters() map[*types.Var]map[ast.Node]bool {
	if f.writers != nil {
		return f.writers
	}
	f.writers = map[*types.Var]map[ast.Node]bool{}
	for _, p := range f.pkgs {
		if p.TypesInfo == nil {
			continue
		}
		for _, file := range p.Syntax {
			for _, decl := range file.Decls {
				f.noteFieldWrites(p.TypesInfo, decl)
			}
		}
	}
	return f.writers
}

// noteFieldWrites는 선언 하나가 바꾸는 필드를 적는다.
func (f *routeFlow) noteFieldWrites(info *types.Info, decl ast.Decl) {
	add := func(field *types.Var) {
		if f.writers[field.Origin()] == nil {
			f.writers[field.Origin()] = map[ast.Node]bool{}
		}
		f.writers[field.Origin()][decl] = true
	}
	target := func(expr ast.Expr) {
		switch e := unparen(expr).(type) {
		case *ast.SelectorExpr:
			if s := info.Selections[e]; s != nil && s.Kind() == types.FieldVal {
				add(s.Obj().(*types.Var))
			}
		case *ast.Ident, nil:
			return
		}
		if t := info.TypeOf(expr); t != nil {
			if st, ok := t.Underlying().(*types.Struct); ok && typeKey(t) != serverType {
				for i := range st.NumFields() {
					add(st.Field(i)) // `*h = holder{…}`는 필드를 모두 바꾼다
				}
			}
		}
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range n.Lhs {
				target(lhs)
			}
		case *ast.RangeStmt:
			target(n.Key)
			target(n.Value)
		case *ast.UnaryExpr:
			if _, isLiteral := n.X.(*ast.CompositeLit); n.Op == token.AND && !isLiteral {
				target(n.X)
			}
		}
		return true
	})
}

// rewrites는 다른 함수를 부르는 동안 변수 v 안의 자리 steps가 다른 값으로 바뀔 수 있는지 본다. 값으로 이어진 자리는 v를
// 넘기지 않으면 그대로이고, 필드는 다른 함수가 그것을 바꾸는 코드가 있을 때만 바뀐다.
func (l *localDefs) rewrites(v *types.Var, steps []serverStep) bool {
	_, passed := l.passed[v]
	if owned := v.Parent() != nil && v.Pkg() != nil && v.Parent() != v.Pkg().Scope(); owned && !passed && !l.isParam(v) {
		return false
	}
	for i, step := range steps {
		if valueRooted(v, steps[:i+1]) {
			continue // 담은 서버 자신이라 내용이 바뀌어도 같은 서버다
		}
		if step.field == nil {
			return true
		}
		for writer := range l.writers[step.field] {
			if writer != l.root {
				return true
			}
		}
	}
	return false
}

// sharedElement는 자리가 다른 이름도 볼 수 있는 슬라이스나 맵의 원소를 거치는지 본다. 배열에 값으로 담은 서버는 아니다.
func sharedElement(v *types.Var, steps []serverStep) bool {
	for i, step := range steps {
		if step.field == nil && !valueRooted(v, steps[:i+1]) {
			return true
		}
	}
	return false
}

// isParam은 변수가 이 선언 안에서 값을 넣은 적이 없는지 본다 — 파라미터·리시버의 안은 부른 쪽도 안다.
func (l *localDefs) isParam(v *types.Var) bool {
	return !slices.ContainsFunc(l.defs, func(d localDef) bool { return d.root == v && len(d.steps) == 0 && !d.deref })
}

// closureOf는 경로를 감싸는 가장 안쪽 함수 리터럴이다(없으면 nil).
func closureOf(path []ast.Node) any {
	for i := len(path) - 1; i >= 0; i-- {
		if lit, ok := path[i].(*ast.FuncLit); ok {
			return lit
		}
	}
	return nil
}

// overlaps는 두 단계가 같은 자리일 수 있는지, 반드시 같은 자리인지다.
func (s serverStep) overlaps(other serverStep) (may, must bool) {
	if s.field != nil || other.field != nil {
		return s.field == other.field, s.field == other.field
	}
	if s.index == anyIndex || other.index == anyIndex {
		return true, false
	}
	return s.index == other.index, s.index == other.index
}

// valueRooted는 변수가 포인터 없이 steps까지 이어지는 값인지 본다 — 그런 두 변수의 안은 겹치지 않는다.
func valueRooted(obj types.Object, steps []serverStep) bool {
	v, ok := obj.(*types.Var)
	return ok && !v.IsField() && heldByValue(v.Type(), steps)
}

// heldByValue는 타입 t의 값 안에서 steps로 닿는 자리가 포인터·슬라이스·맵을 거치지 않는지 본다.
func heldByValue(t types.Type, steps []serverStep) bool {
	for _, step := range steps {
		switch u := t.Underlying().(type) {
		case *types.Struct:
			if step.field == nil {
				return false
			}
			field := fieldByName(u, step.field.Name())
			if field == nil {
				return false
			}
			t = field.Type()
		case *types.Array:
			t = u.Elem()
		default:
			return false
		}
	}
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
		return true
	}
	return false
}

// effect는 대입이 변수 v 안의 자리 steps에 미치는 영향이다: 그 자리(나 그것을 담은 값)를 반드시 바꾸면 sets, 바꿀 수도 있으면
// blurs다.
func (d localDef) effect(v types.Object, steps []serverStep) (sets, blurs bool) {
	if d.deref {
		return false, true
	}
	if d.root == v {
		if len(d.steps) > len(steps) {
			return false, false
		}
		sets = true
		for i, step := range d.steps {
			may, must := step.overlaps(steps[i])
			if !may {
				return false, false
			}
			sets = sets && must
		}
		return sets, !sets
	}
	if len(d.steps) == 0 {
		return false, false
	}
	last := d.steps[len(d.steps)-1]
	for i, step := range steps {
		if may, _ := last.overlaps(step); may && !(valueRooted(d.root, d.steps[:len(d.steps)-1]) && valueRooted(v, steps[:i])) {
			return false, true // 다른 이름으로 같은 값의 필드를 바꿀 수 있다
		}
	}
	return false, false
}

// reaching은 자리 path에서 변수 v 안의 steps가 담은 값을 넣은 대입이다. 대입이 없으면(파라미터·바깥 변수) nil이고, 하나로
// 정하지 못하면 known이 거짓이다.
func (l *localDefs) reaching(v *types.Var, steps []serverStep, path []ast.Node) (def *localDef, known bool) {
	if _, isPointer := v.Type().Underlying().(*types.Pointer); isPointer && l.addressed[v] {
		return nil, false
	}
	var setters, others []*localDef
	for i := range l.defs {
		sets, blurs := l.defs[i].effect(v, steps)
		switch {
		case l.defs[i].calls:
			sets, blurs = false, l.rewrites(v, steps)
		case l.defs[i].elements:
			sets, blurs = false, sharedElement(v, steps)
		}
		if sets {
			setters = append(setters, &l.defs[i])
		}
		if sets || blurs {
			others = append(others, &l.defs[i])
		}
	}
	fn := closureOf(path)
	if len(others) == 1 && len(setters) == 1 && others[0].fn != fn && others[0].path != nil && closureOf(others[0].path) == nil {
		return setters[0], true // 한 번만 정한 바깥 변수는 리터럴 안에서도 그 값이다
	}
	for _, d := range setters {
		if d.fn == fn && dominates(d.path, path) && (def == nil || d.at() > def.at()) {
			def = d
		}
	}
	for _, d := range others {
		switch {
		case d == def:
		case d.fn != fn:
			return nil, false
		case def == nil && mayFollow(d.path, path, token.NoPos):
			return nil, false
		case def != nil && mayFollow(def.path, d.path, def.at()) && mayFollow(d.path, path, def.at()):
			return nil, false
		}
	}
	return def, true
}

// at은 대입의 위치다.
func (d *localDef) at() token.Pos { return d.path[len(d.path)-1].Pos() }

// serverRefOf는 자리 path의 식이 가리키는 서버를 거슬러 찾는다. extra는 식 안으로 더 들어가는 단계(임베드한 필드)다.
func (f *routeFlow) serverRefOf(info *types.Info, expr ast.Expr, extra []serverStep, path []ast.Node) serverRef {
	if len(path) == 0 {
		return serverRef{root: expr}
	}
	defs := f.defsIn(info, path[0])
	expr, steps := peelServer(info, expr)
	steps = append(steps, extra...)
	for range 4 * maxFuncAliases {
		switch e := expr.(type) {
		case *ast.CompositeLit:
			if len(steps) == 0 {
				return f.freshServer(e.Lbrace, e)
			}
			value := literalElement(info, e, steps[0])
			if value == nil {
				t := info.TypeOf(e)
				if ptr, ok := t.Underlying().(*types.Pointer); ok {
					t = ptr.Elem()
				}
				return serverRef{root: e, steps: steps, exact: definite(steps), fresh: allocates(t, steps)}
			}
			if copiesValue(info, value, steps[1:]) {
				return serverRef{root: value, steps: steps[1:], exact: definite(steps), fresh: true}
			}
			var inner []serverStep
			expr, inner = peelServer(info, value)
			steps = append(inner, steps[1:]...)
		case *ast.CallExpr:
			switch builtinName(info, e) {
			case "new":
				if info.Types[e.Args[0]].IsType() {
					if len(steps) == 0 {
						return f.freshServer(e.Lparen, e)
					}
					return serverRef{root: e, steps: steps, exact: definite(steps), fresh: allocates(info.TypeOf(e.Args[0]), steps)}
				}
				if lit, ok := unparen(e.Args[0]).(*ast.CompositeLit); ok {
					expr = lit
					continue
				}
				return serverRef{root: e, steps: steps, exact: definite(steps), fresh: allocates(info.TypeOf(e.Args[0]), steps)}
			case "make":
				return serverRef{root: e, steps: steps, exact: definite(steps), fresh: allocates(info.TypeOf(e), steps)}
			}
			return serverRef{root: e, steps: steps, exact: definite(steps)}
		case *ast.Ident:
			v, ok := info.ObjectOf(e).(*types.Var)
			if !ok {
				return serverRef{root: e, steps: steps}
			}
			def, known := defs.reaching(v, steps, path)
			if !known || def == nil {
				return serverRef{root: v, steps: steps, exact: known && definite(steps)}
			}
			rest := steps[len(def.steps):]
			switch {
			case def.zero && len(steps) == 0:
				return f.freshServer(def.target.Pos(), v)
			case def.zero:
				return serverRef{root: v, steps: steps, exact: definite(steps), fresh: allocates(v.Type(), steps)}
			case def.value == nil:
				return serverRef{root: def.target, steps: rest, exact: definite(rest)}
			case copiesValue(info, def.value, rest):
				return serverRef{root: def.target, steps: rest, exact: definite(rest), fresh: true}
			}
			var inner []serverStep
			expr, inner = peelServer(info, def.value)
			steps = append(inner, rest...)
			path = def.path
		default:
			return serverRef{root: expr, steps: steps, exact: definite(steps)}
		}
	}
	return serverRef{root: expr, steps: steps}
}

// freshServer는 pos에서 만든 서버다. 노드를 두지 않은 자리면 other가 그 이름이다.
func (f *routeFlow) freshServer(pos token.Pos, other any) serverRef {
	ref := serverRef{root: other, exact: true, fresh: true}
	if n := f.nodeAt[pos]; n != nil {
		ref.root = n
	}
	return ref
}

// definite는 단계에 모르는 첨자가 없는지 본다.
func definite(steps []serverStep) bool {
	return !slices.ContainsFunc(steps, func(s serverStep) bool { return s.index == anyIndex })
}

// allocates는 타입 t로 새로 만든 값이 steps의 서버까지 함께 만드는지 본다. 슬라이스는 바로 아래 원소까지 새 배열이다.
func allocates(t types.Type, steps []serverStep) bool {
	if slice, ok := t.Underlying().(*types.Slice); ok && len(steps) > 0 && steps[0].field == nil {
		return heldByValue(slice.Elem(), steps[1:])
	}
	return heldByValue(t, steps)
}

// copiesValue는 식을 대입하면 그 안 steps의 서버까지 복사되는지 본다. 리터럴은 만든 값이 그대로 옮겨 간다.
func copiesValue(info *types.Info, value ast.Expr, steps []serverStep) bool {
	if _, ok := unparen(value).(*ast.CompositeLit); ok {
		return false
	}
	t := info.TypeOf(value)
	return t != nil && heldByValue(t, steps)
}

// builtinName은 내장 함수 호출의 이름이다(아니면 빈 문자열).
func builtinName(info *types.Info, call *ast.CallExpr) string {
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || !info.Types[call.Fun].IsBuiltin() || len(call.Args) == 0 {
		return ""
	}
	return id.Name
}

// literalElement는 리터럴이 step의 자리에 넣은 식이다(적지 않았거나 모르는 첨자면 nil).
func literalElement(info *types.Info, lit *ast.CompositeLit, step serverStep) ast.Expr {
	if step.field != nil {
		if st, ok := derefStruct(info.TypeOf(lit)); ok {
			return literalField(lit, st, step.field.Name())
		}
		return nil
	}
	next := constant.MakeInt64(0)
	for _, elt := range lit.Elts {
		value := elt
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			value = kv.Value
			if next = info.Types[kv.Key].Value; next == nil {
				return nil
			}
		}
		if next.ExactString() == step.index {
			return value
		}
		if next.Kind() == constant.Int {
			next = constant.BinaryOp(next, token.ADD, constant.MakeInt64(1))
		}
	}
	return nil
}

// alias는 두 자리가 같은 서버를 가리키는지 본다. 만든 자리로 가르지 못하면 흐름의 칸이 겹치는지로 본다.
func (f *routeFlow) alias(a, b handlerSite) aliasing {
	x, y := a.ref, b.ref
	sameSteps := slices.Equal(x.steps, y.steps)
	switch {
	case x.exact && y.exact && x.root == y.root && sameSteps:
		return aliasMust
	case x.fresh && y.fresh && (x.root != y.root || (x.exact && y.exact)):
		return aliasNever
	case x.root == y.root:
		return aliasMay
	}
	keys := f.serverKeys(b)
	if slices.ContainsFunc(f.serverKeys(a), func(key any) bool { return slices.Contains(keys, key) }) {
		return aliasMay
	}
	return aliasNever
}
