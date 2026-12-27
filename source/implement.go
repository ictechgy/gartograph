// 구체 타입이 인터페이스를 구현하는지의 판정과, 그 판정에 넣을 구체 타입 후보의 수집.
//
// 판정은 셋으로 나눈다. 컴파일러 규칙으로 구현이 증명되면 확정, 타입 파라미터 때문에 증명도 반증도 못 하면
// 후보, 어떤 타입 인자를 넣어도 서명이 맞지 않으면 불일치다. 후보를 확정으로 적으면 없는 순환이 cycles를
// 실패시키고, 버리면 실제로 불리는 메서드가 unreachable로 나온다.
package source

import (
	"go/types"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
)

// implMatch는 구현 판정의 결과다.
type implMatch int

const (
	implNone      implMatch = iota // 구현하지 않는다
	implCandidate                  // 타입 파라미터 때문에 확정할 수 없다
	implConfirmed                  // 구현이 증명됐다
)

// concreteType은 인터페이스가 아닌 구체 타입과 그 포인터 메서드 집합이다. 메서드 집합은 타입마다 한 번만
// 만든다 — 이름 사전 필터·판정·구현 메서드 조회가 같은 집합을 다시 쓴다. 포인터 메서드 집합은 값 메서드 집합을
// 품으므로 T·*T 어느 쪽 판정의 이름 사전 필터로도 쓸 수 있다.
type concreteType struct {
	typ  types.Type
	mset *types.MethodSet
	// vertex는 정점이 될 패키지 스코프 타입 이름이다(인스턴스면 원형). 이름 없는 struct와 함수 안 타입은
	// nil이다 — implements 간선은 긋지 않고 승격한 메서드만 구현으로 잇는다.
	vertex *types.TypeName
	// open은 타입에 타입 파라미터가 남아 있는지다(제네릭 원형, 제네릭 함수 안의 Box[X]).
	open bool
}

// newConcreteType은 타입의 판정 재료를 만든다.
func newConcreteType(t types.Type) concreteType {
	c := concreteType{typ: t, mset: types.NewMethodSet(types.NewPointer(t)), open: isGenericOrigin(t) || mentionsTypeParam(t)}
	if named, ok := t.(*types.Named); ok && !declaredInFunction(named) {
		c.vertex = named.Origin().Obj()
	}
	return c
}

// implTarget은 구현 판정 대상인 인터페이스와 사전 필터용 메서드 이름이다 — 이름과 open은 구체 타입마다 다시
// 만들지 않도록 한 번만 구한다.
type implTarget struct {
	typ   types.Type
	iface *types.Interface
	names []string
	open  bool
}

// newImplTarget은 인터페이스 타입의 판정 재료를 만든다. 메서드가 없는 인터페이스는 디스패치할 구현 메서드가
// 없어 false다.
func newImplTarget(t types.Type) (implTarget, bool) {
	iface, ok := t.Underlying().(*types.Interface)
	if !ok || iface.NumMethods() == 0 {
		return implTarget{}, false
	}
	return implTarget{typ: t, iface: iface, names: methodNames(iface),
		open: isGenericOrigin(t) || mentionsTypeParam(t)}, true
}

// match는 구체 타입이 인터페이스를 구현하는지 판정한다. 어느 한쪽이 제네릭 원형이면 그 타입 파라미터를 서명에서
// 풀어(typeUnifier) 만든 인스턴스로 확정한다 — 그런 인스턴스가 있을 수 있다는 것이 원형 정점의 구현 관계다.
func (t concreteType) match(target implTarget) implMatch {
	if !isGenericOrigin(t.typ) && !isGenericOrigin(target.typ) && implements(t.typ, target.iface) {
		return implConfirmed
	}
	if !t.open && !target.open {
		return implNone
	}
	u := newTypeUnifier(t.typ, target.typ)
	for i := 0; i < target.iface.NumMethods(); i++ {
		want := target.iface.Method(i)
		sel := t.mset.Lookup(want.Pkg(), want.Name())
		if sel == nil {
			return implNone
		}
		have, ok := sel.Obj().(*types.Func)
		if !ok {
			return implNone
		}
		u.bindReceiver(have, t.typ)
		if !u.unify(have.Signature(), want.Signature()) {
			return implNone
		}
	}
	concrete, typeResult := u.instance(t.typ)
	iface, ifaceResult := u.instance(target.typ)
	if typeResult == implNone || ifaceResult == implNone {
		return implNone
	}
	if typeResult == implConfirmed && ifaceResult == implConfirmed {
		if it, ok := iface.Underlying().(*types.Interface); ok && implements(concrete, it) {
			return implConfirmed
		}
	}
	return implCandidate
}

// implements는 값이나 포인터 메서드 집합으로 인터페이스를 만족하는지 본다.
func implements(t types.Type, iface *types.Interface) bool {
	return types.Implements(t, iface) || types.Implements(types.NewPointer(t), iface)
}

// isGenericOrigin은 타입 파라미터를 가진 명명 타입의 원형(Gen[X]의 선언)인지 본다 — 원형에는
// Implements를 물을 수 없다(메서드가 타입 파라미터를 쓴다).
func isGenericOrigin(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.TypeParams().Len() > 0 && n.TypeArgs().Len() == 0
}

// mentionsTypeParam은 타입 안에 타입 파라미터가 있는지 본다. 명명 타입은 타입 인자까지만 본다. 재귀 대신
// worklist이고 본 타입은 다시 보지 않는다(mentionsUnnameable과 같은 이유).
func mentionsTypeParam(root types.Type) bool {
	seen := map[types.Type]bool{}
	stack := []types.Type{root}
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[t] {
			continue
		}
		seen[t] = true
		if _, ok := t.(*types.TypeParam); ok {
			return true
		}
		stack = append(stack, typeComponents(t)...)
	}
	return false
}

// typePair는 단일화할 두 타입이다.
type typePair struct{ x, y types.Type }

// maxUnifySteps는 단일화 한 번이 견주는 타입 쌍의 상한이다. 넘으면 맞는다고 본다 — 후보로 남을 뿐이다.
const maxUnifySteps = 10_000

// typeUnifier는 두 제네릭 원형의 타입 파라미터를 메서드 서명에서 푼다. 모르는 타입 파라미터(제네릭 함수의 것)는
// 무엇이든 될 수 있다고 본다 — 거짓은 "어떤 타입 인자로도 맞지 않는다"가 증명됐을 때만이다.
type typeUnifier struct {
	bound map[*types.TypeParam]types.Type
	free  map[*types.TypeParam]bool // 풀 수 있는 파라미터(두 원형의 것)
	steps int
}

// newTypeUnifier는 원형인 쪽의 타입 파라미터를 풀 대상으로 둔 단일화기를 만든다.
func newTypeUnifier(origins ...types.Type) *typeUnifier {
	u := &typeUnifier{bound: map[*types.TypeParam]types.Type{}, free: map[*types.TypeParam]bool{}}
	for _, t := range origins {
		if !isGenericOrigin(t) {
			continue
		}
		params := t.(*types.Named).TypeParams()
		for i := 0; i < params.Len(); i++ {
			u.free[params.At(i)] = true
		}
	}
	return u
}

// bindReceiver는 메서드 리시버가 새로 이름 붙인 타입 파라미터(func (b Box[E]) M())를 원형 선언의 것과 잇는다.
func (u *typeUnifier) bindReceiver(m *types.Func, t types.Type) {
	params := m.Signature().RecvTypeParams()
	named, ok := t.(*types.Named)
	if !ok || params.Len() == 0 || params.Len() != named.TypeParams().Len() || methodOwner(m) != named.Origin().Obj() {
		return
	}
	for i := 0; i < params.Len(); i++ {
		if p := params.At(i); p != named.TypeParams().At(i) {
			u.free[p], u.bound[p] = true, named.TypeParams().At(i)
		}
	}
}

// resolve는 별칭과 이미 푼 타입 파라미터를 따라간 타입이다.
func (u *typeUnifier) resolve(t types.Type) types.Type {
	for {
		t = types.Unalias(t)
		p, ok := t.(*types.TypeParam)
		if !ok || u.bound[p] == nil {
			return t
		}
		t = u.bound[p]
	}
}

// unify는 두 타입이 같아질 수 있는지 본다. 재귀 대신 견줄 쌍의 목록을 줄여 간다.
func (u *typeUnifier) unify(x, y types.Type) bool {
	work := []typePair{{x, y}}
	for len(work) > 0 {
		pair := work[len(work)-1]
		work = work[:len(work)-1]
		if u.steps++; u.steps > maxUnifySteps {
			return true
		}
		x, y := u.resolve(pair.x), u.resolve(pair.y)
		if x == y || u.bind(x, y) || u.bind(y, x) {
			continue
		}
		parts, ok := pairComponents(x, y)
		if !ok {
			return false
		}
		work = append(work, parts...)
	}
	return true
}

// bind는 x가 타입 파라미터면 견주기를 끝낸다 — 풀 수 있는 것은 y로 풀고, 모르는 것은 맞는다고 본다.
func (u *typeUnifier) bind(x, y types.Type) bool {
	p, ok := x.(*types.TypeParam)
	if !ok {
		return false
	}
	q, isParam := y.(*types.TypeParam)
	switch {
	case isParam && u.free[q] && (!u.free[p] || (!satisfies(q, p) && satisfies(p, q))):
		// 둘 다 풀 수 있으면 제약이 좁은 쪽을 남긴다 — 넓은 쪽을 남기면 인스턴스가 제약을 어겨 확정하지 못한다.
		u.bound[q] = x
	case u.free[p]:
		u.bound[p] = y
	}
	return true
}

// satisfies는 타입 파라미터 arg를 파라미터 param의 타입 인자로 쓸 수 있는지 본다.
func satisfies(arg, param *types.TypeParam) bool {
	constraint, ok := param.Constraint().Underlying().(*types.Interface)
	return ok && types.Satisfies(arg, constraint)
}

// instance는 원형을 푼 타입 인자로 인스턴스화한다(원형이 아니면 그대로). 풀리지 않은 파라미터는 자기 자신으로
// 둔다 — 서명에 나오지 않아 구현 여부와 무관하다. 확정은 타입 인자가 제약을 만족하는 인스턴스다. 정해진 타입 인자가
// 제약을 어기면 그런 인스턴스는 있을 수 없어 불일치이고, 타입 파라미터가 남아 있거나 정할 수 없으면 후보다.
func (u *typeUnifier) instance(t types.Type) (types.Type, implMatch) {
	if !isGenericOrigin(t) {
		return t, implConfirmed
	}
	params := t.(*types.Named).TypeParams()
	args := make([]types.Type, params.Len())
	open := false
	for i := range args {
		args[i] = u.resolve(params.At(i))
		open = open || mentionsTypeParam(args[i])
		if _, bare := args[i].(*types.TypeParam); !bare && u.mentionsBound(args[i]) {
			return nil, implCandidate
		}
	}
	inst, err := types.Instantiate(nil, t, args, true)
	switch {
	case err == nil:
		return inst, implConfirmed
	case open:
		return nil, implCandidate
	}
	return nil, implNone
}

// mentionsBound는 타입 인자 안쪽에 이미 다른 타입으로 푼 파라미터가 남았는지 본다 — go/types는 타입 안쪽의
// 치환을 공개하지 않아 그런 인자는 만들 수 없다.
func (u *typeUnifier) mentionsBound(root types.Type) bool {
	for p := range u.bound {
		if u.mentions(root, p) {
			return true
		}
	}
	return false
}

// mentions는 타입 안에 파라미터 p가 있는지 본다.
func (u *typeUnifier) mentions(root types.Type, p *types.TypeParam) bool {
	seen := map[types.Type]bool{}
	stack := []types.Type{root}
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t == p {
			return true
		}
		if !seen[t] {
			seen[t] = true
			stack = append(stack, typeComponents(t)...)
		}
	}
	return false
}

// pairComponents는 같은 모양인 두 타입의 짝지은 하위 타입들이다. 모양이 다르면 false다. 타입 오류로 알 수 없는
// 타입은 맞는다고 본다.
func pairComponents(x, y types.Type) ([]typePair, bool) {
	if x == types.Typ[types.Invalid] || y == types.Typ[types.Invalid] {
		return nil, true
	}
	if !sameHead(x, y) {
		return nil, false
	}
	a, b := typeComponents(x), typeComponents(y)
	if len(a) != len(b) {
		return nil, false
	}
	out := make([]typePair, len(a))
	for i := range a {
		out[i] = typePair{a[i], b[i]}
	}
	return out, true
}

// sameHead는 하위 타입을 뺀 두 타입의 모양이 같은지 본다 — 명명 타입의 원형, 배열 길이, 채널 방향, 서명의
// 매개변수·결과 수와 가변 여부, 필드·메서드의 이름이다.
func sameHead(x, y types.Type) bool {
	switch a := x.(type) {
	case *types.Named:
		b, ok := y.(*types.Named)
		return ok && a.Origin().Obj() == b.Origin().Obj()
	case *types.Pointer:
		_, ok := y.(*types.Pointer)
		return ok
	case *types.Slice:
		_, ok := y.(*types.Slice)
		return ok
	case *types.Map:
		_, ok := y.(*types.Map)
		return ok
	case *types.Array:
		b, ok := y.(*types.Array)
		return ok && a.Len() == b.Len()
	case *types.Chan:
		b, ok := y.(*types.Chan)
		return ok && a.Dir() == b.Dir()
	case *types.Signature:
		b, ok := y.(*types.Signature)
		return ok && a.Params().Len() == b.Params().Len() && a.Results().Len() == b.Results().Len() &&
			a.Variadic() == b.Variadic()
	case *types.Struct:
		b, ok := y.(*types.Struct)
		return ok && sameFields(a, b)
	case *types.Interface:
		b, ok := y.(*types.Interface)
		return ok && sameMethods(a, b)
	}
	return types.Identical(x, y)
}

// sameFields는 두 struct의 필드 이름·임베드 여부·태그가 순서대로 같은지 본다.
func sameFields(a, b *types.Struct) bool {
	if a.NumFields() != b.NumFields() {
		return false
	}
	for i := 0; i < a.NumFields(); i++ {
		if a.Field(i).Id() != b.Field(i).Id() || a.Field(i).Embedded() != b.Field(i).Embedded() || a.Tag(i) != b.Tag(i) {
			return false
		}
	}
	return true
}

// sameMethods는 두 인터페이스의 메서드 이름 집합이 같은지 본다(완성된 메서드 집합은 Id 순이다).
func sameMethods(a, b *types.Interface) bool {
	if a.NumMethods() != b.NumMethods() {
		return false
	}
	for i := 0; i < a.NumMethods(); i++ {
		if a.Method(i).Id() != b.Method(i).Id() {
			return false
		}
	}
	return true
}

// observedConcrete는 모듈 코드의 식에 실제로 나타난 구체 타입 중 패키지 스코프 선언만으로는 보이지 않는 것이다:
// 임베드 필드로 메서드를 조합한 이름 없는 struct(struct{X; Y}), 함수 안에서 선언한 타입, 제네릭 타입의
// 인스턴스(R[byte]). 셋 다 인터페이스 값에 담길 수 있고, 원형이나 부분 타입 하나만 보면 그 인터페이스를
// 만족하지 않는다. 자기 메서드의 리시버 표기(R[T])는 원형과 같아 뺀다.
// 모듈 밖 제네릭의 인스턴스도 뺀다 — 메서드에 정점이 없다. 순서는 정해지지 않는다 — 결과는 간선·사실의 집합이고 문서 Sort가 정렬한다.
func observedConcrete(internal []*packages.Package) []concreteType {
	module := packagePathSet(internal)
	var out []concreteType
	var unique typeutil.Map
	seen := map[types.Type]bool{}
	visit := func(root types.Type) {
		stack := []types.Type{root}
		for len(stack) > 0 {
			t := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if t == nil || seen[t] {
				continue
			}
			seen[t] = true
			if hiddenConcrete(t, module) && unique.At(t) == nil {
				unique.Set(t, true)
				out = append(out, newConcreteType(t))
			}
			stack = append(stack, typeComponents(t)...)
		}
	}
	for _, p := range internal {
		if p.TypesInfo == nil {
			continue
		}
		for _, tv := range p.TypesInfo.Types {
			visit(tv.Type)
		}
		for _, inst := range p.TypesInfo.Instances {
			visit(inst.Type)
		}
	}
	return out
}

// hiddenConcrete는 타입이 observedConcrete가 모을 구체 타입인지 본다.
func hiddenConcrete(t types.Type, module map[string]bool) bool {
	switch t := t.(type) {
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if t.Field(i).Embedded() {
				return true
			}
		}
	case *types.Named:
		if types.IsInterface(t) || t.Obj().Pkg() == nil || !module[t.Obj().Pkg().Path()] {
			return false
		}
		return declaredInFunction(t) || (t.TypeArgs().Len() > 0 && !isReceiverInstance(t))
	}
	return false
}

// isReceiverInstance는 인스턴스가 자기 선언이나 메서드 리시버의 타입 파라미터를 그대로 넣은 것(R[T])인지 본다.
func isReceiverInstance(t *types.Named) bool {
	origin := t.Origin()
	if sameTypeParams(t.TypeArgs(), origin.TypeParams()) {
		return true
	}
	for i := 0; i < origin.NumMethods(); i++ {
		if sameTypeParams(t.TypeArgs(), origin.Method(i).Signature().RecvTypeParams()) {
			return true
		}
	}
	return false
}

// sameTypeParams는 타입 인자들이 파라미터 목록과 순서대로 같은 객체인지 본다.
func sameTypeParams(args *types.TypeList, params *types.TypeParamList) bool {
	if args.Len() != params.Len() {
		return false
	}
	for i := 0; i < args.Len(); i++ {
		if args.At(i) != params.At(i) {
			return false
		}
	}
	return true
}
