// 라우터를 담은 값이 추적 밖으로 나가는 자리를 푼다 — 인터페이스 변수를 거친 컨테이너, 공개 변수의 접근 메서드, ServeHTTP를
// 새로 정의한 타입으로의 변환. 어느 접두사에 마운트되는지 모르는 라우터를 root로 확정하지 않기 위해서다.
package source

import (
	"go/ast"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"
)

// paramSlot은 파라미터의 자리다. key는 *types.Func나 *ast.FuncLit이다.
type paramSlot struct {
	key any
	at  int
	// variadic은 나머지 인자를 모두 받는 마지막 파라미터인지다.
	variadic bool
}

// boxSite는 라우터를 담았을 수 있는 값의 자리다. 식(expr)이나 변수(obj) 가운데 하나를 쓴다.
type boxSite struct {
	expr ast.Expr
	obj  types.Object
	// index는 다중 결과 호출의 결과 번호다(단일 값이면 -1).
	index int
	pkg   *packages.Package
	// published는 공개 패키지 변수로 나가 그 메서드도 바깥에서 부를 수 있는지다.
	published bool
}

// valueType은 자리의 정적 타입이다(모르면 nil).
func (s boxSite) valueType() types.Type {
	if s.obj != nil {
		return s.obj.Type()
	}
	t := s.pkg.TypesInfo.TypeOf(s.expr)
	tuple, ok := t.(*types.Tuple)
	if !ok {
		return t
	}
	if at := max(s.index, 0); at < tuple.Len() {
		return tuple.At(at).Type()
	}
	return nil
}

// openBoxes는 추적 밖으로 나간 값에 담긴 라우터를 빠져나간 것으로 적는다.
func (f *routeFlow) openBoxes() {
	var published []boxSite
	for _, box := range f.boxes {
		if box.published {
			published = append(published, box)
		}
	}
	for _, t := range f.heldTypes(f.boxes) {
		for _, cell := range f.routerFields(t) {
			f.escapes = append(f.escapes, flowSite{cell: cell})
		}
	}
	for _, t := range f.heldTypes(published) {
		f.publishMethods(t)
	}
}

// publishAccessors는 공개 패키지 변수의 공개 메서드가 돌려주는 라우터를 빠져나간 것으로 적는다. 변수 자신은 비공개 필드에
// 라우터를 두어도 메서드로 내줄 수 있다.
func (f *routeFlow) publishAccessors() {
	for _, p := range f.pkgs {
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			if v, ok := scope.Lookup(name).(*types.Var); ok && exportedPackageVar(v) {
				f.publishMethods(v.Type())
			}
		}
	}
}

// publishMethods는 바깥에서 타입 t의 값으로 부를 수 있는 메서드가 내주는 라우터를 적는다: ServeHTTP가 넘기는 필드와, 공개
// 메서드가 돌려주는 라우터나 그것을 담은 값이다. 공개 필드와 원소, 메서드의 결과로 닿는 값도 같은 규칙으로 따라간다.
func (f *routeFlow) publishMethods(root types.Type) {
	seen := map[types.Type]bool{}
	for queue := []types.Type{root}; len(queue) > 0; queue = queue[1:] {
		t := queue[0]
		if t == nil || seen[t] || isRouterType(t) {
			continue
		}
		seen[t] = true
		for _, field := range f.handlers[originOf(serveHTTPFunc(t))] {
			f.escapes = append(f.escapes, flowSite{cell: f.cell(field)})
		}
		queue = append(queue, f.reachableParts(t)...)
		if _, isPointer := t.Underlying().(*types.Pointer); !isPointer && !types.IsInterface(t) {
			t = types.NewPointer(t) // 변수는 주소를 꺼낼 수 있어 포인터 메서드도 부른다
		}
		methods := types.NewMethodSet(t)
		for i := range methods.Len() {
			fn, ok := methods.At(i).Obj().(*types.Func)
			if !ok || !fn.Exported() || f.decls[originOf(fn)] == nil {
				continue
			}
			fn = originOf(fn)
			results := fn.Signature().Results()
			for at := range results.Len() {
				result := results.At(at).Type()
				if isRouterType(result) {
					f.escapes = append(f.escapes, flowSite{cell: f.result(fn, fn.Signature(), at)})
					continue
				}
				for _, cell := range f.routerFields(result) {
					f.escapes = append(f.escapes, flowSite{cell: cell})
				}
				queue = append(queue, result)
			}
		}
	}
}

// reachableParts는 바깥에서 값의 공개 필드·임베드·원소로 바로 닿는 타입들이다. 인터페이스 필드는 넣은 값의 타입으로 푼다.
func (f *routeFlow) reachableParts(t types.Type) []types.Type {
	var out []types.Type
	if m, ok := t.Underlying().(*types.Map); ok {
		out = append(out, m.Key())
	}
	if elem, ok := t.Underlying().(interface{ Elem() types.Type }); ok {
		return append(out, elem.Elem())
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	for i := range st.NumFields() {
		field := st.Field(i)
		if !f.module[field.Pkg()] || (!field.Exported() && !field.Embedded()) {
			continue
		}
		out = append(out, field.Type())
		out = append(out, f.heldTypes(f.fieldBoxes[field.Origin()])...)
	}
	return out
}

// heldTypes는 자리들의 값이 가질 수 있는 타입이다(중복 없이). 인터페이스(와 그 슬라이스·맵)는 정적 타입이 담긴 값을 말해 주지 않으므로
// 변수의 대입, 함수의 결과, 파라미터를 부르는 자리의 인자를 거꾸로 따라간다. 필드와 원소에 넣은 값은 넣는 자리에서 이미
// 빠져나간 것으로 적혀 있다(intoUntracked). 자리마다 따로 걷지 않고 한 번에 걸어 큰 모듈에서도 대입 수에 비례한다.
func (f *routeFlow) heldTypes(queue []boxSite) []types.Type {
	var out []types.Type
	seen, seenObj, seenExpr := map[types.Type]bool{}, map[types.Object]bool{}, map[exprResult]bool{}
	for queue = slices.Clone(queue); len(queue) > 0; queue = queue[1:] {
		s := queue[0]
		t := s.valueType()
		if t == nil {
			continue
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
		if !holdsInterface(t) {
			continue
		}
		if s.obj == nil {
			key := exprResult{expr: s.expr, index: s.index}
			if seenExpr[key] {
				continue
			}
			seenExpr[key] = true
			next, obj := f.boxSources(s)
			queue = append(queue, next...)
			if obj == nil {
				continue
			}
			s.obj = obj
		}
		if seenObj[s.obj] {
			continue
		}
		seenObj[s.obj] = true
		queue = append(queue, f.objectSources(s.obj)...)
	}
	return out
}

// exprResult는 다중 결과 식의 결과 하나다.
type exprResult struct {
	expr  ast.Expr
	index int
}

// holdsInterface는 값의 정적 타입이 인터페이스이거나 인터페이스를 원소로 담는지 본다. error는 라우터를 담는 자리가 아니다.
func holdsInterface(t types.Type) bool {
	if elem, ok := t.Underlying().(interface{ Elem() types.Type }); ok {
		t = elem.Elem()
	}
	return types.IsInterface(t) && !types.Identical(t, types.Universe.Lookup("error").Type())
}

// boxSources는 인터페이스 식이 담은 값의 자리들이나, 식이 변수면 그 변수다.
func (f *routeFlow) boxSources(s boxSite) ([]boxSite, types.Object) {
	info := s.pkg.TypesInfo
	inner := func(expr ast.Expr) ([]boxSite, types.Object) {
		return []boxSite{{expr: expr, index: -1, pkg: s.pkg}}, nil
	}
	switch e := unparen(s.expr).(type) {
	case *ast.Ident:
		return nil, info.ObjectOf(e)
	case *ast.SelectorExpr:
		if info.Selections[e] == nil {
			return nil, info.Uses[e.Sel]
		}
	case *ast.TypeAssertExpr:
		return inner(e.X)
	case *ast.IndexExpr:
		return inner(e.X)
	case *ast.StarExpr:
		return inner(e.X)
	case *ast.UnaryExpr:
		return inner(e.X)
	case *ast.SliceExpr:
		return inner(e.X)
	case *ast.CompositeLit:
		var out []boxSite // `[]any{x}`의 원소
		for _, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				elt = kv.Value
			}
			out = append(out, boxSite{expr: elt, index: -1, pkg: s.pkg})
		}
		return out, nil
	case *ast.CallExpr:
		if tv, ok := info.Types[e.Fun]; ok && tv.IsType() && len(e.Args) == 1 {
			return inner(e.Args[0])
		}
		return f.resultSources(info, e, max(s.index, 0)), nil
	}
	return nil, nil
}

// resultSources는 모듈 함수 호출의 결과 at이 될 수 있는 return 값의 자리들이다.
func (f *routeFlow) resultSources(info *types.Info, call *ast.CallExpr, at int) []boxSite {
	var out []boxSite
	targets, _ := f.callees(info, call)
	for _, target := range targets {
		body, ok := f.bodies[target.key()]
		if !ok || at >= target.sig.Results().Len() {
			continue
		}
		for _, ret := range functionReturns(body.body) {
			switch len(ret.Results) {
			case target.sig.Results().Len():
				out = append(out, boxSite{expr: ret.Results[at], index: -1, pkg: body.pkg})
			case 0:
				out = append(out, boxSite{obj: target.sig.Results().At(at), index: -1, pkg: body.pkg})
			case 1:
				out = append(out, boxSite{expr: ret.Results[0], index: at, pkg: body.pkg})
			}
		}
	}
	return out
}

// objectSources는 변수에 대입한 값과, 파라미터면 부르는 자리의 인자다.
func (f *routeFlow) objectSources(obj types.Object) []boxSite {
	var out []boxSite
	for _, assigned := range f.idx.assigns[obj] {
		if assigned.expr != nil {
			out = append(out, boxSite{expr: assigned.expr, index: assigned.index, pkg: assigned.pkg})
		}
	}
	v, ok := obj.(*types.Var)
	if !ok {
		return out
	}
	slot, ok := f.paramAt[v]
	if !ok {
		return out
	}
	for _, site := range f.sites[slot.key] {
		args := site.target.args
		if site.target.tuple && len(args) == 1 {
			out = append(out, boxSite{expr: args[0], index: slot.at, pkg: site.pkg})
			continue
		}
		for i := slot.at; i < len(args); i++ {
			out = append(out, boxSite{expr: args[i], index: -1, pkg: site.pkg})
			if !slot.variadic {
				break
			}
		}
	}
	return out
}

// indexForwarders는 받은 요청을 그대로 함수에 넘기는 모듈 함수 타입을 모은다. 미들웨어 증명이 다른 패키지의 타입도 보므로
// 나머지 색인보다 먼저 끝낸다.
func (f *routeFlow) indexForwarders(p *packages.Package) {
	if p.TypesInfo == nil {
		return
	}
	for _, file := range p.Syntax {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil || fd.Recv == nil || fd.Name.Name != "ServeHTTP" {
				continue
			}
			if fn, ok := p.TypesInfo.Defs[fd.Name].(*types.Func); ok {
				f.forwarders[fn] = callsReceiver(p.TypesInfo, fn.Signature(), fd.Body)
			}
		}
	}
}

// keepsHandler는 operand 타입의 값을 타입 to로 바꿔도 요청이 같은 경로로 넘어가는지 본다. to가 ServeHTTP를 새로 정의하면
// 그 메서드가 불리므로, 받은 요청을 그대로 함수에 넘긴다고 증명된 함수 타입만 투명하다.
func (f *routeFlow) keepsHandler(to, operand types.Type) bool {
	return !f.rewraps(to) || (operand != nil && serveHTTPFunc(to) == serveHTTPFunc(operand))
}

// rewraps는 타입이 http.HandlerFunc나 증명된 전달자가 아닌 자신의 ServeHTTP를 가지는지 본다.
func (f *routeFlow) rewraps(t types.Type) bool {
	fn := serveHTTPFunc(t)
	return fn != nil && funcKey(fn) != "net/http.HandlerFunc.ServeHTTP" && !f.forwarders[originOf(fn)]
}
