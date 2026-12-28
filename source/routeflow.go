// 라우터 값 흐름 — 어느 등록 호출이 어느 라우터(와 그 접두사 사슬)에 닿는지.
//
// 흐름에 둔감한(flow-insensitive) 부분집합 분석이다. 라우터 값은 생성 호출(chi.NewRouter,
// gin.Default 등)이나 하위 라우터 호출(Group·Route·With·Host)마다 노드 하나이고, 변수·필드·
// 함수 파라미터·결과를 칸(cell)으로 삼아 대입·호출 인자·return을 따라 고정점까지 전파한다.
// 필드는 객체(types.Var) 단위로 합친다 — 같은 필드에 담긴 라우터는 어느 인스턴스든 같은 칸이다.
// 이 근사는 "등록이 닿을 수 있는 라우터"를 넓게 잡는 쪽이다.
//
// 못 본 값은 빈 칸으로 두지 않는다 — 빈 칸은 "아직 전파되지 않음"과 구분되지 않아, 다른 대입으로 들어온
// 옛 라우터만 남아 틀린 경로를 확정하기 때문이다. 그래서 두 가지 모름을 노드로 흘린다:
//   - nodeUnknownValue: 풀지 못한 식(슬라이스 원소, 모르는 호출)이 덮어썼다. 그 변수의 등록은 경로 꼬리만
//     아는 것으로 보고 pathAnchor "base"로만 낸다.
//   - nodeUnknownCaller: 파라미터에 보이지 않는 호출자가 있다. 아는 호출의 경로는 그대로 두고 base를 더한다.
//
// 생성한 라우터가 모델링하지 않은 자리(모르는 함수의 인자, 슬라이스·맵, 추적하지 않는 필드)로 빠져나가면
// 누가 어느 접두사에 마운트하는지 모르므로 root를 주장하지 않는다(escaped).
package source

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
)

// nodeKind는 라우터 노드의 출처다.
type nodeKind int

const (
	nodeRoot          nodeKind = iota // 생성 호출(NewRouter·New·Default·NewServeMux·&ServeMux{})
	nodeDefault                       // http.DefaultServeMux
	nodeDerived                       // Group·Route·With·Host가 만든 하위 라우터, resty 요청
	nodeStrip                         // http.StripPrefix(S, h) — 안쪽 라우터를 S 아래로 옮기는 핸들러
	nodeServer                        // http.Server 값 — 어느 서버의 Handler인지 가른다(routeserver.go)
	nodeUnknownValue                  // 풀지 못한 식의 값
	nodeUnknownCaller                 // 보이지 않는 호출자가 넘긴 값
)

// routerNode는 추상 라우터 값 하나다.
type routerNode struct {
	id      int
	fw      routeFramework
	kind    nodeKind
	derive  deriveKind
	pkg     *packages.Package
	call    *ast.CallExpr // 생성·하위 라우터 호출(기본 mux는 nil)
	parents []parentEdge
	// escaped는 모델링하지 않은 자리로 빠져나간 라우터, served는 서버의 최상위 핸들러로 넘긴 라우터다.
	escaped, served bool
	// maybeServed는 Handler가 빈 서버가 쓸 수도 있는 기본 mux다. 다른 곳에 마운트했을 때만 뜻이 있다.
	maybeServed bool
}

// unknown은 못 본 값을 나타내는 노드인지 본다.
func (n *routerNode) unknown() bool {
	return n.kind == nodeUnknownValue || n.kind == nodeUnknownCaller
}

// edgeKind는 하위 노드가 부모 경로를 물려받는 방식이다.
type edgeKind int

const (
	edgeDerive   edgeKind = iota // 같은 프레임워크의 하위 라우터(node.derive 규칙)
	edgeChiMount                 // chi Mount로 붙인 chi 라우터
	edgeStrip                    // 라우터 → 그것을 감싼 StripPrefix 노드(접두사가 되살아난다)
	edgePass                     // 요청 경로를 바꾸지 않고 넘겨받는 핸들러 → 등록한 라우터
)

// unknownHost는 상수가 아닌 echo Host 인자의 자리표시다(narrowed 판정에만 쓴다).
const unknownHost = "?"

// noParent는 수신 라우터를 추적하지 못한 하위 라우터 간선의 부모 자리다.
const noParent = -1

// parentEdge는 부모 노드(흐름 상태의 노드 번호)와 접두사다. dynamic이면 접두사가 상수가 아니다.
// 포인터 대신 번호를 쓰는 이유: 노드와 간선이 서로를 담으면 타입 순환이 된다.
type parentEdge struct {
	parent  int
	kind    edgeKind
	derive  deriveKind
	prefix  string
	dynamic bool
	// outer는 하위 핸들러를 받은 등록의 번호+1이다(edgePass만, 모르면 0). 그 등록의 패턴이 넘겨주는 경로를 거른다.
	outer int
}

// nodeSet은 노드 집합이다.
type nodeSet map[*routerNode]bool

// sorted는 노드를 id 순으로 돌려준다 — 맵 순회 순서가 출력에 새지 않게 한다.
func (s nodeSet) sorted() []*routerNode {
	out := make([]*routerNode, 0, len(s))
	for n := range s {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// nodeIDs는 노드 번호 목록이다.
func nodeIDs(nodes []*routerNode) []int {
	out := make([]int, len(nodes))
	for i, n := range nodes {
		out[i] = n.id
	}
	return out
}

// addAll은 src를 합치고 바뀌었는지 돌려준다.
func (s nodeSet) addAll(src nodeSet) bool {
	changed := false
	for n := range src {
		if !s[n] {
			s[n] = true
			changed = true
		}
	}
	return changed
}

// flowCell은 변수·필드·파라미터·함수 결과 하나가 담을 수 있는 노드다. readers는 이 칸을 읽은 규칙 번호로,
// 칸이 바뀌면 그 규칙만 다시 계산한다.
type flowCell struct {
	nodes   nodeSet
	readers map[int]bool
}

// flowRule은 전파 규칙 하나다: dst ← 상수 노드(node), 다른 칸(src), 식(expr) 중 하나.
type flowRule struct {
	dst  *flowCell
	src  *flowCell
	node *routerNode
	expr ast.Expr
	info *types.Info
	pkg  *packages.Package
}

// flowSite는 고정점 뒤에 평가할 값의 자리다(식이나 칸).
type flowSite struct {
	cell *flowCell
	expr ast.Expr
	pkg  *packages.Package
}

// registration은 수집한 라우터 호출 하나다(경로 등록·마운트·정적 파일).
type registration struct {
	spec regSpec
	call *ast.CallExpr
	// args는 리시버를 뺀 논리 인자다 — 메서드 식·함수 값 호출도 묶인 호출과 같은 번호를 쓴다.
	args  []ast.Expr
	pkg   *packages.Package
	owner string // 호출을 감싸는 선언의 정점 ID 후보
	recv  ast.Expr
}

// routeFlow는 흐름 분석 상태다.
type routeFlow struct {
	idx        *valueIndex
	cells      map[types.Object]*flowCell
	results    map[any][]*flowCell // *types.Func나 *ast.FuncLit → 결과 칸
	decls      map[*types.Func]*ast.FuncDecl
	passes     map[any]int // 핸들러를 그대로 넘기는 함수 → 파라미터 번호
	methods    map[string][]*types.Func
	handlers   map[*types.Func][]*types.Var // 모듈 타입의 ServeHTTP → 요청을 넘기는 라우터 필드
	module     map[*types.Package]bool
	pkgs       []*packages.Package
	nodes      []*routerNode
	nodeAt     map[token.Pos]*routerNode
	defaultMux *routerNode
	// unknownValue·unknownCaller는 못 본 값의 노드다(흐름마다 하나씩).
	unknownValue, unknownCaller *routerNode
	rules                       []flowRule
	reading                     int // 지금 계산하는 규칙 번호(-1이면 의존을 기록하지 않는다)
	// params는 라우터 파라미터의 칸이다 — 끝까지 비면 보이지 않는 호출자가 있는 것이다.
	params []*flowCell
	// escapes는 라우터가 모델링하지 않은 자리로 나가는 곳, serves는 서버 최상위 핸들러 자리다.
	escapes, serves []flowSite
	// handlerWrites는 http.Server의 Handler에 넣는 자리, handlerReads는 읽는 식(훑은 순서는 handlerReadOrder), serverSets는
	// 서버 변수에 값을 넣는 자리, serverAt은 서버를 만든 위치다.
	handlerWrites    []handlerSite
	handlerReads     map[*ast.SelectorExpr]handlerSite
	handlerReadOrder []*ast.SelectorExpr
	serverSets       []handlerSite
	serverAt         map[*routerNode]token.Pos
	// localDefs는 함수 선언마다 모은 대입, uses는 Handler를 쓰는 자리마다 그 서버의 쓰임이다(serverref.go·serveruse.go).
	localDefs map[ast.Node]*localDefs
	// writers는 필드마다 그것을 바꾸는 함수 선언들이다(serverref.go fieldWriters가 처음 부를 때 채운다).
	writers map[*types.Var]map[ast.Node]bool
	uses    map[int][]serverEvent
	// fieldBoxes는 인터페이스 타입 필드에 넣은 값들이다.
	fieldBoxes map[*types.Var][]boxSite
	// valueUses는 등록 함수를 부르지 않고 값으로 쓴 자리다(route-coverage).
	valueUses map[token.Pos]bool
	// tupleUses는 인자 전부를 다중 결과 호출 하나로 받아 읽지 못한 등록이다(route-coverage).
	tupleUses map[token.Pos]bool
	// capped는 전파가 상한에서 멈췄는지다.
	capped bool
	// reaching은 자기 자신을 감싼 라우터 변수를 읽는 자리에 담긴 것이 증명된 값이다(routerewrap.go).
	reaching map[*ast.Ident]ast.Expr
	// linked는 부모 간선을 이미 푼 노드 수다.
	linked int
	regs   []registration
	// ginRedirect는 gin 루트 노드별 RedirectTrailingSlash 대입이다(없으면 기본값 true).
	ginRedirect map[*routerNode][]ginAssign
	ginAssigns  []ginAssign
	// slashMiddleware는 끝 슬래시를 바꾸는 미들웨어를 쓰는 프레임워크다.
	slashMiddleware map[routeFramework]bool
	// restyCalls는 resty 클라이언트 설정(base URL·path param) 호출과 필드 대입이다(route-call 전용).
	restyCalls []restyCall
	// bodies는 모듈 함수와 함수 리터럴의 본문, sites는 그 함수를 부르는 자리다.
	bodies map[any]funcBody
	// litAt은 함수 리터럴을 만든 자리다.
	litAt map[*ast.FuncLit]flowPos
	sites map[any][]callSite
	// usedAsValue는 부르지 않고 값으로 쓴 함수다 — 보이지 않는 호출이 더 있을 수 있다.
	usedAsValue map[any]bool
	// valueAt은 그 함수를 값으로 넘기거나 담은 자리들이다 — 받은 쪽이 그 자리에서 바로 부를 수 있다.
	valueAt map[any][]flowPos
	// restyAt은 resty 생성·요청 호출(여는 괄호)을 담은 함수다.
	restyAt map[token.Pos]any
	// fresh는 부를 때마다 새 요청을 만드는지 확인한 함수다.
	fresh map[any]bool
	// returned는 라우터를 담은 struct를 돌려주는 자리다. 부르는 자리가 모듈에 없으면 누가 마운트하는지 모른다.
	returned []returnedRouters
	// boxes는 안의 라우터가 추적 밖으로 나가는 값의 자리다. 인터페이스에 담긴 값은 흐름을 모두 모은 뒤에야 풀 수 있다.
	boxes []boxSite
	// paramAt은 모듈 함수의 파라미터가 어느 함수의 몇 번째인지다.
	paramAt map[*types.Var]paramSlot
	// forwarders는 함수 타입의 ServeHTTP가 받은 요청을 그대로 함수에 넘기는지 확인한 결과다.
	forwarders map[*types.Func]bool
	ids        symbolIDs
}

// returnedRouters는 함수 key가 돌려주는, 안에 라우터를 담을 수 있는 값이다.
type returnedRouters struct {
	key any
	box boxSite
}

// restyCall은 resty 설정 하나다. 고정점 뒤에 recv를 평가해 어느 클라이언트의 설정인지 푼다.
type restyCall struct {
	kind restySetterKind
	recv ast.Expr
	args []ast.Expr
	pkg  *packages.Package
	// at은 설정하는 자리, conditional은 분기 안에서만 하는 설정이라 하지 않는 실행도 있다는 표시다.
	at          flowPos
	conditional bool
	// trimmed는 base URL 끝 `/`를 떼는 설정인지다(SetBaseURL 참, BaseURL 필드 직접 대입 거짓).
	trimmed bool
}

// ginAssign은 gin Engine 설정 필드 대입이다(고정점 뒤에 대상 엔진을 푼다).
type ginAssign struct {
	target ast.Expr
	value  ast.Expr
	pkg    *packages.Package
}

// newRouteFlow는 빈 흐름 상태를 만든다.
func newRouteFlow(ids symbolIDs, idx *valueIndex) *routeFlow {
	f := &routeFlow{
		idx: idx, cells: map[types.Object]*flowCell{}, results: map[any][]*flowCell{},
		decls: map[*types.Func]*ast.FuncDecl{}, passes: map[any]int{}, handlers: map[*types.Func][]*types.Var{}, methods: map[string][]*types.Func{},
		module: map[*types.Package]bool{}, nodeAt: map[token.Pos]*routerNode{},
		ginRedirect: map[*routerNode][]ginAssign{}, slashMiddleware: map[routeFramework]bool{},
		valueUses: map[token.Pos]bool{}, tupleUses: map[token.Pos]bool{}, litAt: map[*ast.FuncLit]flowPos{}, reading: -1, ids: ids,
		bodies: map[any]funcBody{}, sites: map[any][]callSite{}, usedAsValue: map[any]bool{}, valueAt: map[any][]flowPos{},
		restyAt: map[token.Pos]any{}, fresh: map[any]bool{}, paramAt: map[*types.Var]paramSlot{}, forwarders: map[*types.Func]bool{},
		handlerReads: map[*ast.SelectorExpr]handlerSite{}, serverAt: map[*routerNode]token.Pos{}, fieldBoxes: map[*types.Var][]boxSite{},
		localDefs: map[ast.Node]*localDefs{}, uses: map[int][]serverEvent{}, reaching: map[*ast.Ident]ast.Expr{},
	}
	f.unknownValue = f.addNode(&routerNode{kind: nodeUnknownValue})
	f.unknownCaller = f.addNode(&routerNode{kind: nodeUnknownCaller})
	return f
}

// addNode는 노드에 번호를 주고 목록에 담는다.
func (f *routeFlow) addNode(n *routerNode) *routerNode {
	n.id = len(f.nodes)
	f.nodes = append(f.nodes, n)
	return n
}

// analyze는 패키지의 제약을 모으고 고정점까지 전파한 뒤 부모 간선을 푼다.
func (f *routeFlow) analyze(pkgs []*packages.Package) {
	for _, p := range pkgs {
		f.indexForwarders(p)
	}
	for _, p := range pkgs {
		f.indexDecls(p)
		f.indexRewraps(p)
	}
	for _, p := range pkgs {
		for _, file := range p.Syntax {
			f.collectFile(p, file)
		}
	}
	f.settle()
	f.resolveParents()
	f.resolveGinSettings()
}

// maxFlowSteps는 규칙 계산 횟수 상한이다. 칸은 커지기만 하므로 언젠가 끝나지만, 생성된 거대한 코드에서 시간을
// 끝없이 쓰지 않게 막는다. 변수인 이유는 상한에 닿았을 때의 출력을 테스트하기 위해서다.
var maxFlowSteps = 5_000_000

// settle은 고정점을 구하고 못 본 값을 채운다: 끝까지 빈 파라미터는 보이지 않는 호출자, 끝까지 빈 대입은
// 풀지 못한 값이다. 채운 뒤 다시 전파해 별칭과 함수 결과에도 모름이 닿게 한다.
func (f *routeFlow) settle() {
	all := make([]int, len(f.rules))
	for i := range f.rules {
		all[i] = i
	}
	f.propagate(all)
	// 서버가 어느 것인지 안 뒤에야 Handler를 읽는 식의 값을 이을 수 있다. 모름을 채우기 전에 잇는다.
	f.propagate(f.bindHandlerReads())
	var woken []int
	for _, cell := range f.params {
		if len(cell.nodes) == 0 {
			woken = append(woken, cell.add(nodeSet{f.unknownCaller: true})...)
		}
	}
	f.propagate(woken)
	woken = nil
	for _, rule := range f.rules {
		if len(f.ruleValue(rule)) == 0 && !isNilExpr(rule.info, rule.expr) {
			woken = append(woken, rule.dst.add(nodeSet{f.unknownValue: true})...)
		}
	}
	f.propagate(woken)
}

// add는 노드를 더하고, 바뀌었으면 다시 계산할 규칙 번호를 돌려준다.
func (c *flowCell) add(src nodeSet) []int {
	if !c.nodes.addAll(src) {
		return nil
	}
	out := make([]int, 0, len(c.readers))
	for r := range c.readers {
		out = append(out, r)
	}
	sort.Ints(out)
	return out
}

// propagate는 작업 목록이 빌 때까지 규칙을 적용한다. 바뀐 칸을 읽는 규칙만 다시 넣으므로 함수 선언 순서와
// 위임 사슬의 길이에 결과가 달라지지 않는다. 상한에 닿으면 남은 규칙이 닿는 칸을 모두 모름으로 표시한다.
func (f *routeFlow) propagate(queue []int) {
	queued := make(map[int]bool, len(queue))
	for _, i := range queue {
		queued[i] = true
	}
	for steps := 0; len(queue) > 0; steps++ {
		if steps >= maxFlowSteps {
			f.capped = true
			f.taint(queue)
			return
		}
		i := queue[0]
		queue = queue[1:]
		delete(queued, i)
		f.reading = i
		value := f.ruleValue(f.rules[i])
		f.reading = -1
		for _, next := range f.rules[i].dst.add(value) {
			if !queued[next] {
				queued[next] = true
				queue = append(queue, next)
			}
		}
	}
}

// taint는 끝까지 계산하지 못한 규칙과 그 칸을 읽는 규칙들의 칸에 모름을 더한다. 칸마다 한 번만 퍼지므로 상한 뒤에도
// 규칙 수에 비례해 끝난다.
func (f *routeFlow) taint(queue []int) {
	for len(queue) > 0 {
		dst := f.rules[queue[0]].dst
		queue = append(queue[1:], dst.add(nodeSet{f.unknownValue: true})...)
	}
	// 아직 한 번도 계산하지 않은 규칙은 읽는 칸이 기록되지 않았다 — 모든 규칙의 칸을 모름으로 둔다.
	for _, rule := range f.rules {
		rule.dst.nodes.addAll(nodeSet{f.unknownValue: true})
	}
}

// ruleValue는 규칙 오른쪽의 지금 값이다.
func (f *routeFlow) ruleValue(rule flowRule) nodeSet {
	switch {
	case rule.node != nil:
		return nodeSet{rule.node: true}
	case rule.src != nil:
		return f.read(rule.src)
	}
	return f.eval(rule.info, rule.pkg, rule.expr)
}

// read는 칸의 값이다. 규칙을 계산하는 중이면 그 규칙을 이 칸의 독자로 적는다.
func (f *routeFlow) read(c *flowCell) nodeSet {
	if f.reading >= 0 {
		c.readers[f.reading] = true
	}
	return c.nodes
}

// isNilExpr는 식이 nil 상수인지 본다 — 라우터를 담지 않은 것이 확실한 대입이다.
func isNilExpr(info *types.Info, expr ast.Expr) bool {
	if info == nil || expr == nil {
		return false
	}
	return info.Types[expr].IsNil()
}

// indexDecls는 본문이 있는 모듈 함수를 기록한다 — 파라미터·결과 칸은 이 함수들에만 둔다.
func (f *routeFlow) indexDecls(p *packages.Package) {
	if p.TypesInfo == nil {
		return
	}
	f.module[p.Types] = true
	f.pkgs = append(f.pkgs, p)
	for _, file := range p.Syntax {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			fn, ok := p.TypesInfo.Defs[fd.Name].(*types.Func)
			if !ok {
				continue
			}
			f.decls[fn] = fd
			f.bodies[fn] = funcBody{body: fd.Body, pkg: p}
			if fd.Recv != nil {
				f.methods[fn.Name()] = append(f.methods[fn.Name()], fn)
			}
			if fd.Recv != nil && fn.Name() == "ServeHTTP" {
				f.handlers[fn] = servedFields(p.TypesInfo, fn.Signature(), fd.Body)
			}
			if at := f.passedHandler(p.TypesInfo, fn.Signature(), fd.Body); at >= 0 {
				f.passes[fn] = at
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok {
				f.bodies[lit] = funcBody{body: lit.Body, pkg: p}
				sig, _ := p.TypesInfo.TypeOf(lit).(*types.Signature)
				if at := f.passedHandler(p.TypesInfo, sig, lit.Body); at >= 0 {
					f.passes[lit] = at
				}
			}
			return true
		})
	}
}

// servedFields는 ServeHTTP 본문이 받은 요청을 경로를 바꾸지 않고 넘기는 라우터 필드다(`s.mux.ServeHTTP(w, r)`). 경로
// 보존이 증명되지 않은 필드는 뺀다 — 그 라우터는 serveCall이 빠져나간 것으로 적는다.
func servedFields(info *types.Info, sig *types.Signature, body *ast.BlockStmt) []*types.Var {
	var out []*types.Var
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "ServeHTTP" || !servesUnchanged(info, sig, body, call) {
			return true
		}
		if inner, ok := unparen(sel.X).(*ast.SelectorExpr); ok && isRouterType(info.TypeOf(inner)) {
			if s := info.Selections[inner]; s != nil && s.Kind() == types.FieldVal {
				out = append(out, s.Obj().(*types.Var))
			}
		}
		return true
	})
	return out
}

// newFlowCell은 빈 칸이다.
func newFlowCell() *flowCell {
	return &flowCell{nodes: nodeSet{}, readers: map[int]bool{}}
}

// cell은 객체의 칸이다(없으면 만든다). 제네릭 타입의 필드는 인스턴스마다 객체가 달라 원형으로 모은다.
func (f *routeFlow) cell(obj types.Object) *flowCell {
	if v, ok := obj.(*types.Var); ok {
		obj = v.Origin()
	}
	c, ok := f.cells[obj]
	if !ok {
		c = newFlowCell()
		f.cells[obj] = c
	}
	return c
}

// result는 함수(나 함수 리터럴) 결과 i의 칸이다.
func (f *routeFlow) result(key any, sig *types.Signature, i int) *flowCell {
	rs := f.results[key]
	if rs == nil {
		rs = make([]*flowCell, sig.Results().Len())
		for at := range rs {
			rs[at] = newFlowCell()
		}
		f.results[key] = rs
	}
	return rs[i]
}

// node는 위치에 묶인 노드를 돌려준다(처음이면 만든다) — 반복마다 같은 호출이 같은 노드다.
// 위치는 호출의 여는 괄호(리터럴은 여는 중괄호)다 — `chi.NewRouter().With(m)`처럼 사슬 호출은
// 시작 위치(Pos)가 같아 두 노드가 합쳐지기 때문이다.
func (f *routeFlow) node(pos token.Pos, fw routeFramework, kind nodeKind, dk deriveKind,
	p *packages.Package, call *ast.CallExpr) *routerNode {
	if n, ok := f.nodeAt[pos]; ok {
		return n
	}
	n := f.addNode(&routerNode{fw: fw, kind: kind, derive: dk, pkg: p, call: call})
	f.nodeAt[pos] = n
	return n
}

// defaultServeMux는 http.DefaultServeMux 노드다.
func (f *routeFlow) defaultServeMux() *routerNode {
	if f.defaultMux == nil {
		f.defaultMux = f.addNode(&routerNode{fw: fwServeMux, kind: nodeDefault})
	}
	return f.defaultMux
}

// flowFunc는 지금 훑는 함수다 — return을 귀속할 결과 칸의 키와 시그니처.
type flowFunc struct {
	key  any
	sig  *types.Signature
	body *ast.BlockStmt
}

// flowWalker는 파일 하나를 훑으며 감싸는 함수(return 귀속)와 선언 귀속(usr 후보)을 추적한다.
type flowWalker struct {
	f     *routeFlow
	p     *packages.Package
	fn    []flowFunc // 감싸는 함수 스택(함수 리터럴 포함)
	path  []ast.Node // 지금 노드까지의 조상 — ast.Inspect의 나감(nil) 호출에서 함수 리터럴을 닫는다
	owner string
}

// collectFile은 파일의 선언마다 귀속을 정하고 제약·등록을 모은다.
func (f *routeFlow) collectFile(p *packages.Package, file *ast.File) {
	if p.TypesInfo == nil {
		return
	}
	for _, decl := range file.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok {
			// 아래 조각은 값 식만 담는다. 이름으로 이어지는 흐름과 공개 변수로 나가는 라우터는 선언 전체에서 읽는다.
			for _, spec := range gen.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					(&flowWalker{f: f, p: p}).valueSpec(vs)
				}
			}
		}
		for _, part := range declParts(f.ids, p, decl) {
			w := &flowWalker{f: f, p: p, owner: part.owner}
			if fd, ok := part.node.(*ast.FuncDecl); ok {
				fn, _ := p.TypesInfo.Defs[fd.Name].(*types.Func)
				if fd.Body == nil || fn == nil {
					continue
				}
				w.enter(fn, fn.Signature(), fd.Body)
				ast.Inspect(fd.Body, w.visit)
				continue
			}
			ast.Inspect(part.node, w.visit)
		}
	}
}

// enter는 함수 하나로 들어가며 라우터 파라미터의 칸을 등록한다.
func (w *flowWalker) enter(key any, sig *types.Signature, body *ast.BlockStmt) {
	w.fn = append(w.fn, flowFunc{key: key, sig: sig, body: body})
	if sig == nil {
		return
	}
	if recv := sig.Recv(); recv != nil && isRouterType(recv.Type()) {
		w.f.params = append(w.f.params, w.f.cell(recv))
	}
	for i := 0; i < sig.Params().Len(); i++ {
		w.f.paramAt[sig.Params().At(i)] = paramSlot{key: key, at: i, variadic: sig.Variadic() && i == sig.Params().Len()-1}
		if param := sig.Params().At(i); isRouterType(param.Type()) {
			w.f.params = append(w.f.params, w.f.cell(param))
			if sig.Results().Len() == 1 && isRouterType(sig.Results().At(0).Type()) && len(usesOf(w.info(), body, param)) == 0 {
				// 받은 핸들러를 쓰지 않는 래퍼다. 그 라우터는 감싼 값의 자리에 놓이지 않는다.
				w.f.escapes = append(w.f.escapes, flowSite{cell: w.f.cell(param)})
			}
		}
	}
}

// visit는 노드 하나를 관찰한다. 함수 리터럴에 들어가면 함수 스택에 쌓아 그 안의 return을 리터럴의 결과로 귀속하고,
// 나갈 때(ast.Inspect의 nil 호출) 걷어 낸다 — 재귀 대신 조상 스택을 쓴다.
func (w *flowWalker) visit(n ast.Node) bool {
	if n == nil {
		last := w.path[len(w.path)-1]
		w.path = w.path[:len(w.path)-1]
		if _, ok := last.(*ast.FuncLit); ok {
			w.fn = w.fn[:len(w.fn)-1]
		}
		return true
	}
	w.path = append(w.path, n)
	switch node := n.(type) {
	case *ast.FuncLit:
		w.funcUse(node)
		sig, _ := w.info().TypeOf(node).(*types.Signature)
		w.f.litAt[node] = flowPos{fn: w.enclosing(), pos: node.Pos()}
		w.enter(node, sig, node.Body)
	case *ast.AssignStmt:
		w.assign(node)
	case *ast.ValueSpec:
		w.valueSpec(node)
	case *ast.RangeStmt:
		w.unknownInto(node.Key)
		w.unknownInto(node.Value)
	case *ast.SendStmt:
		w.escape(node.Value)
		w.escapeContents(node.Value)
	case *ast.ReturnStmt:
		w.ret(node)
	case *ast.CompositeLit:
		w.composite(node)
	case *ast.CallExpr:
		w.call(node)
	case *ast.SelectorExpr:
		w.funcUse(node)
		if isServerHandler(w.info().Uses[node.Sel]) {
			w.f.handlerReads[node] = w.handlerSite(node)
			w.f.handlerReadOrder = append(w.f.handlerReadOrder, node)
		}
	case *ast.Ident:
		w.observeMiddleware(node)
		if sel, ok := w.path[max(0, len(w.path)-2)].(*ast.SelectorExpr); !ok || sel.Sel != node {
			w.funcUse(node)
		}
	case *ast.UnaryExpr:
		// `&e.RedirectTrailingSlash`는 포인터로 쓸 수 있는 자리다 — 값을 추적하지 않으므로 모름으로 둔다.
		if node.Op == token.AND {
			w.observeGinSetting(node.X, nil)
			w.addressTaken(node.X)
		}
	}
	return true
}

// addressTaken은 라우터 변수의 주소를 꺼낸 자리다. 포인터·인터페이스 변수는 그 주소로 다른 라우터를 넣을 수 있어
// 모르는 쓰기로 본다. ServeMux 값의 주소(`&s.mux`)는 라우터 자신을 가리킬 뿐이라 그대로 둔다.
func (w *flowWalker) addressTaken(expr ast.Expr) {
	t := w.info().TypeOf(expr)
	if t == nil || !isRouterType(t) {
		return
	}
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Interface:
		w.unknownInto(expr)
	}
}

// unknownInto는 대상 변수·필드에 풀지 못한 값을 흘린다(라우터 타입이 아니면 무시).
func (w *flowWalker) unknownInto(lhs ast.Expr) {
	if lhs == nil {
		return
	}
	if obj := w.targetObject(lhs); obj != nil && isRouterType(obj.Type()) {
		w.f.rules = append(w.f.rules, flowRule{dst: w.f.cell(obj), node: w.f.unknownValue})
	}
}

// escape는 라우터 타입 식이나 라우터에 요청을 넘기는 모듈 핸들러가 모델링하지 않은 자리로 나가는 곳을 적는다.
func (w *flowWalker) escape(expr ast.Expr) {
	if expr == nil {
		return
	}
	t := w.info().TypeOf(expr)
	if w.f.carriesRouter(t) || w.f.forwards(w.info(), expr) {
		w.f.escapes = append(w.f.escapes, flowSite{expr: expr, pkg: w.p})
	}
}

// carriesRouter는 타입이 라우터이거나 라우터에 요청을 넘기는 모듈 핸들러인지 본다.
func (f *routeFlow) carriesRouter(t types.Type) bool {
	return isRouterType(t) || len(f.handlers[originOf(serveHTTPFunc(t))]) > 0
}

// forwards는 함수 값 식이 라우터의 ServeHTTP(`m.ServeHTTP`, `http.HandlerFunc(m.ServeHTTP)`)나 그것을 한 번만 담은
// 변수인지 본다. 그 함수를 핸들러로 쓰는 것은 라우터를 쓰는 것과 같다.
func (f *routeFlow) forwards(info *types.Info, expr ast.Expr) bool {
	if t := info.TypeOf(expr); t == nil {
		return false
	} else if _, isFunc := t.Underlying().(*types.Signature); !isFunc {
		return false
	}
	for range 4 * maxFuncAliases {
		if f.carriesRouter(info.TypeOf(expr)) {
			return true
		}
		if inner := f.passThrough(info, expr); inner != nil {
			expr = inner
			continue
		}
		next, ok := f.idx.funcVarValue(info, expr)
		if !ok || f.rewraps(info.TypeOf(expr)) {
			return false
		}
		expr, info = next.expr, next.pkg.TypesInfo
	}
	return false
}

// escapeContents는 풀지 못한 함수나 채널이 받은 값 안의 라우터 필드를 빠져나간 것으로 적는다 — 받는 쪽이 어느 접두사에
// 마운트할지 모른다.
func (w *flowWalker) escapeContents(expr ast.Expr) {
	w.f.boxes = append(w.f.boxes, w.boxOf(expr))
}

// boxOf는 단일 값 식의 자리다.
func (w *flowWalker) boxOf(expr ast.Expr) boxSite {
	return boxSite{expr: expr, index: -1, pkg: w.p}
}

// routerFields는 타입 안에서 공개 필드를 따라 닿는 라우터 필드의 칸들이다. 비공개 필드는 모듈 안에서만 읽고, 그 읽기는
// 필드 칸으로 이미 이어진다. 임베드한 struct는 이름이 비공개여도 그 공개 필드를 승격해 내보내므로 따라간다.
func (f *routeFlow) routerFields(root types.Type) []*flowCell {
	var out []*flowCell
	seen := map[types.Type]bool{}
	queue := []types.Type{root}
	for len(queue) > 0 {
		t := queue[0]
		queue = queue[1:]
		if t == nil || seen[t] || isRouterType(t) {
			continue
		}
		seen[t] = true
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			queue = append(queue, u.Elem())
		case *types.Slice:
			queue = append(queue, u.Elem())
		case *types.Array:
			queue = append(queue, u.Elem())
		case *types.Chan:
			queue = append(queue, u.Elem())
		case *types.Map:
			queue = append(queue, u.Key(), u.Elem())
		case *types.Struct:
			for i := range u.NumFields() {
				field := u.Field(i)
				if !f.module[field.Pkg()] {
					continue
				}
				if !field.Exported() {
					if _, promotes := derefStruct(field.Type()); !field.Embedded() || (!promotes && !isRouterType(field.Type())) {
						continue
					}
				}
				if isRouterType(field.Type()) {
					out = append(out, f.cell(field))
				} else {
					queue = append(queue, field.Type())
				}
			}
		}
	}
	return out
}

// serve는 라우터가 서버의 최상위 핸들러가 되는 곳을 적는다 — 접두사가 더 붙지 않는다.
func (w *flowWalker) serve(expr ast.Expr) {
	if isNilExpr(w.info(), expr) { // nil이면 http.DefaultServeMux를 쓴다
		cell := newFlowCell()
		cell.nodes[w.f.defaultServeMux()] = true
		w.f.serves = append(w.f.serves, flowSite{cell: cell})
		return
	}
	w.f.serves = append(w.f.serves, flowSite{expr: expr, pkg: w.p})
}

// funcUse는 함수(나 그것을 담은 변수)를 부르지 않고 값으로 쓴 자리를 적는다. 등록 함수면 공백으로 세고, 모듈 함수면
// 누가 부르는지 모르므로 라우터 파라미터에 보이지 않는 호출자를 더하고 결과 라우터를 빠져나간 것으로 본다.
func (w *flowWalker) funcUse(expr ast.Expr) {
	target := w.f.idx.funcValue(w.info(), expr)
	if !target.resolved() || target.sig == nil || w.f.idx.funcUseOf(w.info(), w.path) != useValue || w.isCallbackArg(expr) {
		return
	}
	if target.fn != nil {
		if _, ok := routeAPI[funcKey(target.fn)]; ok {
			w.f.valueUses[expr.Pos()] = true
			return
		}
		if w.f.decls[target.fn] == nil {
			return
		}
	}
	w.f.usedAsValue[target.key()] = true
	w.f.valueAt[target.key()] = append(w.f.valueAt[target.key()], flowPos{fn: w.enclosing(), pos: expr.Pos()})
	params, results := target.sig.Params(), target.sig.Results()
	for i := 0; i < params.Len(); i++ {
		if isRouterType(params.At(i).Type()) {
			w.f.rules = append(w.f.rules, flowRule{dst: w.f.cell(params.At(i)), node: w.f.unknownCaller})
		}
	}
	for i := 0; i < results.Len(); i++ {
		if isRouterType(results.At(i).Type()) {
			w.f.escapes = append(w.f.escapes, flowSite{cell: w.f.result(target.key(), target.sig, i)})
		}
	}
}

// isCallbackArg는 식이 chi Route·Group의 콜백 인자인지 본다 — 그 파라미터에는 하위 라우터를 직접 흘린다.
func (w *flowWalker) isCallbackArg(expr ast.Expr) bool {
	for i := len(w.path) - 2; i >= 0; i-- {
		switch parent := w.path[i].(type) {
		case *ast.ParenExpr, *ast.IndexExpr, *ast.IndexListExpr:
			continue
		case *ast.CallExpr:
			target := w.f.idx.resolveCall(w.info(), parent)
			spec, ok := routeAPI[funcKey(target.fn)]
			return ok && spec.kind == regDerive && spec.fnArg >= 0 && spec.fnArg < len(target.args) &&
				stripInstance(target.args[spec.fnArg]) == stripInstance(expr)
		}
		return false
	}
	return false
}

// info는 지금 패키지의 타입 정보다.
func (w *flowWalker) info() *types.Info { return w.p.TypesInfo }

// assign은 대입문의 제약을 더한다. 오른쪽이 다중 결과 호출 하나면 결과 칸을 짝짓는다.
func (w *flowWalker) assign(s *ast.AssignStmt) {
	if len(s.Lhs) == len(s.Rhs) {
		for i := range s.Lhs {
			w.flowInto(s.Lhs[i], s.Rhs[i])
			w.publish(s.Lhs[i], w.boxOf(s.Rhs[i]))
			w.observeGinSetting(s.Lhs[i], s.Rhs[i])
			w.observeRestyBase(s.Lhs[i], s.Rhs[i])
		}
		return
	}
	if len(s.Rhs) == 1 {
		w.tupleInto(s.Lhs, s.Rhs[0])
		if tuple, ok := w.info().TypeOf(s.Rhs[0]).(*types.Tuple); ok {
			for i := range min(tuple.Len(), len(s.Lhs)) {
				w.publish(s.Lhs[i], boxSite{expr: s.Rhs[0], index: i, pkg: w.p})
			}
		}
	}
}

// publish는 다른 모듈이 읽을 수 있는 공개 패키지 변수(나 그 필드·원소)에 값을 넣는 대입에서, 그 안의 라우터를
// 빠져나간 것으로 적는다. 바깥에서 어느 접두사에 마운트할지 모른다.
func (w *flowWalker) publish(lhs ast.Expr, value boxSite) {
	if !w.exportedRoot(lhs) {
		return
	}
	if obj := w.targetObject(lhs); obj != nil && isRouterType(obj.Type()) {
		w.f.escapes = append(w.f.escapes, flowSite{cell: w.f.cell(obj)})
		return
	}
	value.published = true
	w.f.boxes = append(w.f.boxes, value)
}

// exportedRoot는 대입 대상이 공개 패키지 변수이거나 바깥에서 닿는 그 안의 자리(`Exported.M`, `Registry["a"]`,
// `*Exported`)인지 본다. 임베드하지 않은 비공개 필드를 지나면 바깥에서 고를 수 없다.
func (w *flowWalker) exportedRoot(expr ast.Expr) bool {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
		case *ast.StarExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.SelectorExpr:
			if w.info().Selections[e] == nil {
				expr = e.Sel // 패키지 한정 변수
				continue
			}
			if field, ok := w.info().Uses[e.Sel].(*types.Var); ok && !field.Exported() && !field.Embedded() {
				return false
			}
			expr = e.X
		case *ast.Ident:
			v, ok := w.info().ObjectOf(e).(*types.Var)
			return ok && exportedPackageVar(v)
		default:
			return false
		}
	}
}

// valueSpec은 var 선언의 제약을 더한다.
func (w *flowWalker) valueSpec(s *ast.ValueSpec) {
	if len(s.Values) == 0 {
		w.zeroServers(s)
		return
	}
	if len(s.Names) == len(s.Values) {
		for i := range s.Names {
			w.flowInto(s.Names[i], s.Values[i])
			// 공개 라우터 변수의 선언 자체는 모듈 안의 등록·서빙으로 읽는다. 라우터를 담은 struct만 본다.
			if t := w.info().TypeOf(s.Values[i]); !isRouterType(t) {
				w.publish(s.Names[i], w.boxOf(s.Values[i]))
			}
		}
		return
	}
	if len(s.Values) == 1 {
		lhs := make([]ast.Expr, len(s.Names))
		for i, name := range s.Names {
			lhs[i] = name
		}
		w.tupleInto(lhs, s.Values[0])
		if tuple, ok := w.info().TypeOf(s.Values[0]).(*types.Tuple); ok {
			for i := range min(tuple.Len(), len(lhs)) {
				if !isRouterType(tuple.At(i).Type()) {
					w.publish(lhs[i], boxSite{expr: s.Values[0], index: i, pkg: w.p})
				}
			}
		}
	}
}

// ret은 감싸는 함수의 결과 칸 제약을 더한다. 값 없는 return은 이름 있는 결과 변수를, 다중 결과 호출 하나를 그대로
// 넘기는 return은 그 함수의 결과 칸을 잇는다.
func (w *flowWalker) ret(s *ast.ReturnStmt) {
	if len(w.fn) == 0 || w.fn[len(w.fn)-1].sig == nil {
		return
	}
	fn := w.fn[len(w.fn)-1]
	results := fn.sig.Results()
	switch {
	case len(s.Results) == results.Len():
		for i, expr := range s.Results {
			if isRouterType(results.At(i).Type()) {
				w.exprInto(w.f.result(fn.key, fn.sig, i), expr)
				continue
			}
			w.escape(expr)
			w.returnsContents(w.boxOf(expr))
		}
	case len(s.Results) == 0:
		for i := 0; i < results.Len(); i++ {
			if isRouterType(results.At(i).Type()) {
				w.f.rules = append(w.f.rules, flowRule{dst: w.f.result(fn.key, fn.sig, i), src: w.f.cell(results.At(i))})
				continue
			}
			w.escapeHeld(results.At(i).Type())
			w.returnsContents(boxSite{obj: results.At(i), index: -1, pkg: w.p})
		}
	case len(s.Results) == 1:
		cells := make([]*flowCell, results.Len())
		for i := range cells {
			if isRouterType(results.At(i).Type()) {
				cells[i] = w.f.result(fn.key, fn.sig, i)
				continue
			}
			w.escapeHeld(results.At(i).Type())
			w.returnsContents(boxSite{expr: s.Results[0], index: i, pkg: w.p})
		}
		w.tupleCells(cells, s.Results[0])
	}
}

// returnsContents는 지금 함수가 돌려주는, 안에 라우터를 담을 수 있는 값을 적는다.
func (w *flowWalker) returnsContents(value boxSite) {
	w.f.returned = append(w.f.returned, returnedRouters{key: w.enclosing(), box: value})
}

// escapeHeld는 라우터에 요청을 넘기는 모듈 핸들러 타입의 값이 식 없이(이름 있는 결과, 튜플) 나갈 때, 그 핸들러가 담은
// 라우터를 빠져나간 것으로 적는다. 식이 있으면 escape가 같은 일을 한다.
func (w *flowWalker) escapeHeld(t types.Type) {
	for _, field := range w.f.handlers[originOf(serveHTTPFunc(t))] {
		w.f.escapes = append(w.f.escapes, flowSite{cell: w.f.cell(field)})
	}
}

// escapeTuple은 한 번에 넘긴 다중 결과 가운데 skip이 고르지 않은 것을 빠져나간 것으로 적는다. 어느 결과가 어느 라우터를
// 담는지는 그 함수의 결과 칸이 안다.
func (w *flowWalker) escapeTuple(expr ast.Expr, skip func(int) bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return
	}
	targets, _ := w.f.callees(w.info(), call)
	for _, t := range targets {
		results := t.sig.Results()
		for i := range results.Len() {
			if skip(i) {
				continue
			}
			if isRouterType(results.At(i).Type()) {
				w.f.escapes = append(w.f.escapes, flowSite{cell: w.f.result(t.key(), t.sig, i)})
				continue
			}
			w.escapeHeld(results.At(i).Type())
			for _, cell := range w.f.routerFields(results.At(i).Type()) {
				w.f.escapes = append(w.f.escapes, flowSite{cell: cell})
			}
		}
	}
}

// composite는 리터럴의 라우터 원소를 흘린다: 모듈 구조체의 라우터 필드는 그 칸으로, http.Server의 Handler는 서버의
// 최상위 핸들러로, 슬라이스·맵 원소와 추적하지 않는 필드는 빠져나간 것으로 본다.
func (w *flowWalker) composite(lit *ast.CompositeLit) {
	st, isStruct := derefStruct(w.info().TypeOf(lit))
	if typeKey(w.info().TypeOf(lit)) == serverType && isStruct {
		w.newServer(lit.Lbrace, literalField(lit, st, "Handler"))
		return
	}
	for i, elt := range lit.Elts {
		value := elt
		kv, keyed := elt.(*ast.KeyValueExpr)
		if keyed {
			value = kv.Value
		}
		var field *types.Var
		switch {
		case !isStruct:
		case keyed:
			if key, ok := kv.Key.(*ast.Ident); ok {
				field = fieldByName(st, key.Name)
			}
		case i < st.NumFields():
			field = st.Field(i)
		}
		if field == nil {
			w.intoUntracked(w.info().TypeOf(lit), value)
			continue
		}
		w.intoVar(field, value)
	}
}

// intoVar는 변수·필드에 값을 넣는 자리 하나를 다룬다.
func (w *flowWalker) intoVar(v *types.Var, value ast.Expr) {
	switch {
	case isRouterType(v.Type()) && (v.Pkg() == nil || w.f.module[v.Pkg()]):
		w.addFlow(v, value)
	case w.f.idx.tracksFuncVar(v) && w.f.forwards(w.info(), value) && !w.f.rewraps(v.Type()):
		// 라우터의 ServeHTTP를 한 번만 담은 변수는 eval이 따라간다 — 그 변수의 쓰임이 대신 세어진다.
	case v.IsField():
		if types.IsInterface(v.Type()) {
			w.f.fieldBoxes[v.Origin()] = append(w.f.fieldBoxes[v.Origin()], w.boxOf(value))
		}
		w.intoUntracked(v.Type(), value)
	default:
		w.escape(value)
	}
}

// intoUntracked는 추적하지 않는 필드나 원소에 넣은 값을 적는다. 인터페이스 자리(`[]any{box}`, `Holder{V: box}`)에 넣은
// struct는 꺼내 쓰는 자리를 타입으로 잇지 못하므로 안의 라우터도 빠져나간 것으로 본다.
func (w *flowWalker) intoUntracked(dst types.Type, value ast.Expr) {
	w.escape(value)
	if elem, ok := dst.Underlying().(interface{ Elem() types.Type }); ok {
		dst = elem.Elem()
	}
	if types.IsInterface(dst) {
		w.escapeContents(value)
	}
}

// derefStruct는 (포인터를 벗긴) 구조체 타입을 돌려준다.
func derefStruct(t types.Type) (*types.Struct, bool) {
	if t == nil {
		return nil, false
	}
	if ptr, ok := t.Underlying().(*types.Pointer); ok {
		t = ptr.Elem()
	}
	st, ok := t.Underlying().(*types.Struct)
	return st, ok
}

// fieldByName은 구조체의 이름 있는 필드다.
func fieldByName(st *types.Struct, name string) *types.Var {
	for i := 0; i < st.NumFields(); i++ {
		if st.Field(i).Name() == name {
			return st.Field(i)
		}
	}
	return nil
}

// flowInto는 lhs ← rhs 제약을 더한다. 칸이 없는 자리(슬라이스 원소, 포인터 너머, 라우터 타입이 아닌 변수)에 넣은
// 라우터는 빠져나간 것으로 본다.
func (w *flowWalker) flowInto(lhs, rhs ast.Expr) {
	if id, ok := unparen(lhs).(*ast.Ident); ok && id.Name == "_" {
		return
	}
	v, ok := w.targetObject(lhs).(*types.Var)
	if !ok {
		if t := w.info().TypeOf(lhs); t != nil {
			w.intoUntracked(t, rhs)
		}
		return
	}
	if isServerHandler(v) {
		w.writeHandler(lhs, rhs)
		return
	}
	if typeKey(v.Type()) == serverType && !v.IsField() {
		w.f.serverSets = append(w.f.serverSets, handlerSite{fn: w.enclosing(), path: slices.Clone(w.path), pkg: w.p, obj: v})
	}
	w.intoVar(v, rhs)
}

// addFlow는 obj ← expr 제약을 더한다.
func (w *flowWalker) addFlow(obj types.Object, expr ast.Expr) {
	w.exprInto(w.f.cell(obj), expr)
}

// exprInto는 칸 ← expr 제약을 더한다.
func (w *flowWalker) exprInto(dst *flowCell, expr ast.Expr) {
	w.f.rules = append(w.f.rules, flowRule{dst: dst, expr: expr, info: w.info(), pkg: w.p})
}

// tupleInto는 값 하나로 여러 변수를 채우는 대입(다중 결과 호출, `v, ok := x.(T)`)을 짝짓는다.
func (w *flowWalker) tupleInto(lhs []ast.Expr, rhs ast.Expr) {
	cells := make([]*flowCell, len(lhs))
	for i, target := range lhs {
		obj := w.targetObject(target)
		if sel, ok := unparen(target).(*ast.SelectorExpr); ok && isServerHandler(obj) {
			site := w.handlerSite(sel)
			w.f.handlerWrites = append(w.f.handlerWrites, site)
			cells[i] = site.cell
		} else if obj != nil && isRouterType(obj.Type()) {
			cells[i] = w.f.cell(obj)
		}
	}
	w.tupleCells(cells, rhs)
	tuple, ok := w.info().TypeOf(rhs).(*types.Tuple)
	if !ok {
		return
	}
	w.escapeTuple(rhs, func(i int) bool {
		if i >= len(lhs) || cells[i] != nil {
			return true
		}
		if id, ok := unparen(lhs[i]).(*ast.Ident); ok && (id.Name == "_" || !isRouterType(tuple.At(i).Type())) {
			return true // 변수에 담긴 컨테이너는 그 변수의 쓰임에서 본다
		}
		t := w.info().TypeOf(lhs[i])
		return !isRouterType(tuple.At(i).Type()) && (t == nil || !types.IsInterface(t))
	})
}

// tupleCells는 결과 번호마다 칸을 잇는다(nil은 라우터가 아닌 자리). 풀지 못한 호출은 모르는 값이다.
func (w *flowWalker) tupleCells(cells []*flowCell, rhs ast.Expr) {
	call, isCall := unparen(rhs).(*ast.CallExpr)
	if !isCall {
		if len(cells) > 0 && cells[0] != nil {
			w.exprInto(cells[0], rhs)
		}
		return
	}
	targets, known := w.f.callees(w.info(), call)
	for i, dst := range cells {
		if dst == nil {
			continue
		}
		if !known {
			w.f.rules = append(w.f.rules, flowRule{dst: dst, node: w.f.unknownValue})
		}
		for _, t := range targets {
			if t.sig.Results().Len() == len(cells) {
				w.f.rules = append(w.f.rules, flowRule{dst: dst, src: w.f.result(t.key(), t.sig, i)})
			}
		}
	}
}

// targetObject는 대입 대상 식의 칸 객체다(변수 이름이나 필드 선택).
func (w *flowWalker) targetObject(expr ast.Expr) types.Object {
	info := w.info()
	switch e := unparen(expr).(type) {
	case *ast.Ident:
		if obj := info.Defs[e]; obj != nil {
			return obj
		}
		return info.Uses[e]
	case *ast.SelectorExpr:
		if sel := info.Selections[e]; sel != nil && sel.Kind() == types.FieldVal {
			return sel.Obj()
		}
		return info.Uses[e.Sel]
	}
	return nil
}

// call은 호출 하나를 관찰한다: 모듈 함수 인자 → 파라미터 칸, 라우터 호출 → 등록·콜백 칸, 그 밖의 함수에 넘긴
// 라우터 → 빠져나감.
func (w *flowWalker) call(call *ast.CallExpr) {
	info := w.info()
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
		if len(call.Args) == 1 && !w.f.keepsHandler(tv.Type, info.TypeOf(call.Args[0])) {
			// 새 타입의 ServeHTTP가 요청 경로를 고칠 수 있다. 그 값이 놓이는 자리는 안의 라우터로 이어지지 않는다.
			w.escape(call.Args[0])
		}
		return
	}
	if isNewOf(info, call, serverType) {
		w.newServer(call.Lparen, nil)
	}
	if builtinName(info, call) == "new" {
		return // `new(T{…})`는 리터럴을 옮긴 포인터라 안의 값은 리터럴 자리에서 본다
	}
	target := w.f.idx.resolveCall(info, call)
	w.noteCall(call, target)
	key := funcKey(target.fn)
	if spec, ok := routeAPI[key]; ok {
		w.registration(call, target, spec)
		return
	}
	if target.recv != nil && target.fn.Name() == "ServeHTTP" {
		// 변수에 담은 메서드 값(`f := m.ServeHTTP; f(w, r)`)과 메서드 식도 같은 라우터에 넘긴다.
		w.serveCall(call, target.recv)
		return
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == "ServeHTTP" {
		w.serveCall(call, sel.X)
		return
	}
	if len(call.Args) == 2 && w.f.forwards(info, call.Fun) {
		// 라우터의 ServeHTTP를 담은 함수 값을 바로 부르는 것(`f := http.HandlerFunc(m.ServeHTTP); f(w, r)`)도 같다.
		w.serveCall(call, call.Fun)
		return
	}
	if kind, ok := restySetters[key]; ok && len(target.args) > 0 {
		set := restyCall{kind: kind, recv: target.recv, args: target.args,
			pkg: w.p, trimmed: kind == setBaseURL, at: flowPos{fn: w.enclosing(), pos: call.Lparen}}
		if kind == setBaseURL {
			set.conditional, set.at.branch = w.baseBranch(target.recv)
		}
		w.f.restyCalls = append(w.f.restyCalls, set)
	}
	if at, ok := handlerServers[key]; ok && at < len(target.args) {
		w.serve(target.args[at])
		return
	}
	if w.f.passedArg(target) != nil || routerReaders[key] || isStripPrefix(target) {
		return
	}
	callees, known := w.f.callees(info, call)
	for _, t := range callees {
		if target.tuple {
			w.bindTuple(call, t, target.receiverFirst())
		} else {
			w.bindArguments(call, t)
		}
	}
	if !known && target.tuple {
		w.escapeTuple(call.Args[0], func(int) bool { return false })
		return
	}
	if !known {
		opens := w.unresolvedCallee(call, target)
		for _, arg := range call.Args {
			w.escape(arg)
			if opens {
				w.escapeContents(arg)
			}
		}
	}
}

// unresolvedCallee는 모듈의 타입을 아는 함수가 불릴 수 있는데 어느 것인지 모르는 호출인지 본다: 함수 값과 모듈
// 인터페이스의 메서드다. 모듈 밖 함수는 모듈 struct의 필드를 이름으로 읽지 못하고, 내장 함수는 값을 모듈 안에 둔다.
func (w *flowWalker) unresolvedCallee(call *ast.CallExpr, target callTarget) bool {
	if target.fn == nil {
		return !w.info().Types[call.Fun].IsBuiltin()
	}
	return w.f.module[target.fn.Pkg()]
}

// serveCall은 라우터에 요청을 직접 넘기는 자리(`next.ServeHTTP(w, r)`)를 본다. 받은 요청을 그대로 넘긴다고 증명되지 않은
// 핸들러 안이면 라우터가 보는 경로가 요청 경로와 다를 수 있다. 증명하지 못한 미들웨어의 파라미터는 감싼 핸들러가 어디에
// 놓이는지 잇지 못한다.
func (w *flowWalker) serveCall(call *ast.CallExpr, router ast.Expr) {
	id, isIdent := unparen(router).(*ast.Ident)
	for _, fn := range w.fn {
		if _, passes := w.f.passes[fn.key]; passes || fn.sig == nil {
			continue
		}
		if servesRequests(fn.sig) && !w.servesField(fn, router) {
			w.escape(router)
			return
		}
		for i := 0; isIdent && i < fn.sig.Params().Len(); i++ {
			if w.info().Uses[id] == fn.sig.Params().At(i) {
				w.escape(router)
				return
			}
		}
	}
}

// servesField는 라우터가 모듈 핸들러의 ServeHTTP가 요청을 그대로 넘기는 필드(servedFields)인지 본다. 그 핸들러가 놓인
// 자리는 eval이 필드의 라우터로 잇는다. 그 밖의 핸들러 함수가 부르는 라우터는 어디에 마운트되는지 잇지 못한다.
func (w *flowWalker) servesField(fn flowFunc, router ast.Expr) bool {
	method, ok := fn.key.(*types.Func)
	if !ok {
		return false
	}
	field, ok := w.targetObject(router).(*types.Var)
	return ok && slices.Contains(w.f.handlers[method], field)
}

// passedArg는 핸들러를 경로 변경 없이 그대로 넘기는 호출(증명한 모듈 미들웨어, 알려진 라이브러리 래퍼)의 안쪽
// 핸들러 인자다(아니면 nil). 호출마다 인자를 직접 따라가므로 같은 미들웨어로 감싼 두 라우터가 섞이지 않는다.
func (f *routeFlow) passedArg(target callTarget) ast.Expr {
	at, ok := f.passes[target.key()]
	if !ok && target.fn != nil {
		at, ok = handlerWrappers[funcKey(target.fn)]
	}
	if !ok || at >= len(target.args) {
		return nil
	}
	return target.args[at]
}

// isStripPrefix는 대상이 http.StripPrefix인지 본다.
func isStripPrefix(target callTarget) bool {
	return target.fn != nil && len(target.args) == 2 && funcKey(target.fn) == "net/http..StripPrefix"
}

// callees는 호출이 부를 수 있는 모듈 함수다. 모듈 인터페이스의 메서드는 구현 메서드 전부다(CHA). known이 거짓이면
// 여기서 보지 못하는 함수도 불릴 수 있다.
func (f *routeFlow) callees(info *types.Info, call *ast.CallExpr) ([]callTarget, bool) {
	target := f.idx.resolveCall(info, call)
	if target.lit != nil {
		return []callTarget{target}, target.sig != nil
	}
	if target.fn == nil {
		return nil, false
	}
	if f.decls[target.fn] != nil {
		return []callTarget{target}, true
	}
	recv := target.fn.Signature().Recv()
	if recv == nil {
		return nil, false
	}
	iface, ok := recv.Type().Underlying().(*types.Interface)
	if !ok {
		return nil, false
	}
	var out []callTarget
	for _, m := range f.methods[target.fn.Name()] {
		if types.Implements(m.Signature().Recv().Type(), iface) {
			out = append(out, callTarget{fn: m, sig: m.Signature(), args: target.args})
		}
	}
	return out, len(out) > 0 && f.module[target.fn.Pkg()]
}

// inBranch는 지금 자리가 감싸는 함수 안의 분기(if·switch·select·반복)에 있어 실행되지 않을 수 있는지 본다. if의 모든
// 가지가 covers를 만족하면 어느 가지로 가든 실행되므로 분기로 보지 않는다(covers가 nil이면 그런 가지는 없다).
func (w *flowWalker) inBranch(covers func(*ast.BlockStmt) bool) bool {
	for i := len(w.path) - 2; i >= 0; i-- {
		switch node := w.path[i].(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt, *ast.GoStmt:
			return true
		case *ast.BinaryExpr:
			if (node.Op == token.LAND || node.Op == token.LOR) && w.path[i+1] == ast.Node(node.Y) {
				return true
			}
		case *ast.IfStmt:
			if child := w.path[i+1]; child == ast.Node(node.Cond) || child == ast.Node(node.Init) {
				continue
			}
			// else if는 바깥 if가 전체 사슬을 판정한다.
			if outer, ok := w.path[max(0, i-1)].(*ast.IfStmt); ok && outer.Else == ast.Stmt(node) {
				continue
			}
			if covers == nil || !everyBranch(node, covers) {
				return true
			}
		case *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause, *ast.CommClause:
			return true
		}
	}
	return false
}

// everyBranch는 if 사슬이 else로 닫혀 있고 모든 가지가 covers를 만족하는지 본다.
func everyBranch(stmt *ast.IfStmt, covers func(*ast.BlockStmt) bool) bool {
	for {
		if !covers(stmt.Body) {
			return false
		}
		switch next := stmt.Else.(type) {
		case *ast.IfStmt:
			stmt = next
		case *ast.BlockStmt:
			return covers(next)
		default:
			return false
		}
	}
}

// registration은 라우터 호출을 기록하고, chi Route·Group 콜백의 첫 파라미터에 하위 노드를 흘린다.
func (w *flowWalker) registration(call *ast.CallExpr, target callTarget, spec regSpec) {
	if target.tuple {
		// 어느 결과가 경로이고 어느 결과가 핸들러인지 식으로 나눌 수 없다. 함께 넘긴 하위 라우터의 접두사도 모른다.
		w.f.tupleUses[call.Lparen] = true
		w.escapeTuple(call.Args[0], func(i int) bool { return i == 0 && target.receiverFirst() })
		return
	}
	if spec.kind != regDerive {
		reg := registration{spec: spec, call: call, args: target.args, pkg: w.p, owner: w.owner}
		if !spec.defaultMux {
			reg.recv = target.recv
		}
		w.f.regs = append(w.f.regs, reg)
		return
	}
	if spec.fnArg < 0 || spec.fnArg >= len(target.args) {
		return
	}
	callback := w.f.idx.funcValue(w.info(), target.args[spec.fnArg])
	if callback.sig == nil || callback.sig.Params().Len() == 0 {
		return
	}
	w.addFlow(callback.sig.Params().At(0), call)
}

// bindTuple은 `f(pair())`로 넘긴 결과를 파라미터(receiverFirst면 첫 결과는 리시버) 칸에 잇는다. 같은 타입의 파라미터로
// 받은 컨테이너는 모듈 안에 머문다 — 그 안의 라우터는 필드 칸으로 이미 이어지므로 빠져나간 것으로 보지 않는다.
func (w *flowWalker) bindTuple(call *ast.CallExpr, target callTarget, receiverFirst bool) {
	tuple, ok := w.info().TypeOf(call.Args[0]).(*types.Tuple)
	if !ok {
		return
	}
	shift := 0
	if receiverFirst {
		shift = 1
	}
	cells := make([]*flowCell, tuple.Len())
	kept := make([]bool, tuple.Len())
	for i := range cells {
		param := fixedParam(target.sig, i-shift)
		if i < shift {
			param = target.sig.Recv()
		}
		switch {
		case param == nil:
		case isRouterType(param.Type()):
			cells[i], kept[i] = w.f.cell(param), true
		case i < shift || types.Identical(param.Type(), tuple.At(i).Type()):
			w.escapeHeld(tuple.At(i).Type())
			kept[i] = true
		}
	}
	w.tupleCells(cells, call.Args[0])
	w.escapeTuple(call.Args[0], func(i int) bool { return i < len(kept) && kept[i] })
}

// bindArguments는 모듈 함수 호출의 인자(와 리시버)를 파라미터 칸에 흘린다. 라우터를 라우터 타입이 아닌 파라미터(any,
// 다른 인터페이스)나 가변 슬라이스로 넘기면 빠져나간 것으로 본다.
func (w *flowWalker) bindArguments(call *ast.CallExpr, target callTarget) {
	sig := target.sig
	if recv := sig.Recv(); recv != nil && target.recv != nil && isRouterType(recv.Type()) {
		w.addFlow(recv, target.recv)
	}
	params := sig.Params()
	for i, arg := range target.args {
		at := i
		if sig.Variadic() && at >= params.Len()-1 {
			at = params.Len() - 1
		}
		if at >= params.Len() {
			break
		}
		param := params.At(at)
		t := param.Type()
		variadic := sig.Variadic() && at == params.Len()-1
		if variadic && !call.Ellipsis.IsValid() {
			if slice, ok := t.(*types.Slice); ok {
				t = slice.Elem()
			}
		}
		if isRouterType(t) && !variadic {
			w.addFlow(param, arg)
		} else {
			// 가변 파라미터는 함수 안에서 슬라이스라 원소를 추적하지 않는다.
			w.escape(arg)
		}
	}
}

// observeGinSetting은 gin Engine의 RedirectTrailingSlash 대입을 모은다. rhs가 nil이면 값을 모르는
// 쓰기(주소를 꺼낸 경우)다.
func (w *flowWalker) observeGinSetting(lhs, rhs ast.Expr) {
	sel, ok := unparen(lhs).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "RedirectTrailingSlash" {
		return
	}
	s := w.info().Selections[sel]
	if s == nil || s.Kind() != types.FieldVal || typeKey(s.Recv()) != ginPath+".Engine" {
		return
	}
	w.f.ginAssigns = append(w.f.ginAssigns, ginAssign{target: sel.X, value: rhs, pkg: w.p})
}

// observeRestyBase는 resty Client의 BaseURL·HostURL 필드 직접 대입을 base 설정으로 모은다. SetBaseURL과
// 달리 끝 `/`를 떼지 않는다. parseRequestURL은 BaseURL이 비면 HostURL을 쓰므로 둘 다 후보다.
func (w *flowWalker) observeRestyBase(lhs, rhs ast.Expr) {
	if !w.isRestyBaseField(lhs) {
		return
	}
	recv := unparen(lhs).(*ast.SelectorExpr).X
	set := restyCall{kind: setBaseURL, recv: recv, args: []ast.Expr{rhs}, pkg: w.p, at: flowPos{fn: w.enclosing(), pos: lhs.Pos()}}
	set.conditional, set.at.branch = w.baseBranch(recv)
	w.f.restyCalls = append(w.f.restyCalls, set)
}

// isRestyBaseField는 식이 resty Client의 base URL 필드인지 본다.
func (w *flowWalker) isRestyBaseField(expr ast.Expr) bool {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "BaseURL" && sel.Sel.Name != "HostURL") {
		return false
	}
	s := w.info().Selections[sel]
	return s != nil && s.Kind() == types.FieldVal && typeKey(s.Recv()) == restyPath+".Client"
}

// observeMiddleware는 끝 슬래시를 바꾸는 미들웨어 참조를 기록한다.
func (w *flowWalker) observeMiddleware(id *ast.Ident) {
	fn, ok := w.info().Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return
	}
	if fw, ok := trailingSlashMiddleware[fn.Pkg().Path()+"."+fn.Name()]; ok {
		w.f.slashMiddleware[fw] = true
	}
}

// eval은 식이 가리킬 수 있는 라우터 노드 집합이다(지금 칸 값 기준). 괄호·역참조·타입 단언·변환처럼
// 값을 그대로 넘기는 포장은 반복으로 벗긴다(재귀는 심볼 순환 자기 분석에 걸린다). 읽는 법을 모르는 식은
// 빈 집합이고, 고정점 뒤에도 비면 settle이 모르는 값으로 채운다. 라우터의 ServeHTTP를 담은 함수 변수는 담은 식을 따라간다.
func (f *routeFlow) eval(info *types.Info, p *packages.Package, expr ast.Expr) nodeSet {
	for {
		if id, ok := expr.(*ast.Ident); ok && f.reaching[id] != nil {
			expr = f.reaching[id] // 같은 함수의 앞선 대입이라 늘 앞으로만 간다
			continue
		}
		inner := f.passThrough(info, expr)
		if inner == nil {
			next, ok := f.idx.funcVarValue(info, expr)
			if !ok || f.rewraps(info.TypeOf(expr)) || !f.forwards(info, expr) {
				break
			}
			inner, info, p = next.expr, next.pkg.TypesInfo, next.pkg
		}
		expr = inner
	}
	if t := info.TypeOf(expr); t != nil && !isRouterType(t) {
		// 라우터를 필드에 담고 ServeHTTP로 넘기는 모듈 핸들러는 그 라우터를 넘기는 것과 같다.
		if fields := f.handlers[originOf(serveHTTPFunc(t))]; len(fields) > 0 {
			out := nodeSet{}
			for _, field := range fields {
				out.addAll(f.read(f.cell(field)))
			}
			return out
		}
	}
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if lit, ok := e.X.(*ast.CompositeLit); ok && e.Op == token.AND {
			return f.evalComposite(info, p, lit)
		}
	case *ast.CompositeLit:
		return f.evalComposite(info, p, e)
	case *ast.Ident:
		return f.evalObject(info.Uses[e])
	case *ast.SelectorExpr:
		if read, ok := f.handlerReads[e]; ok {
			return f.read(read.cell)
		}
		if sel := info.Selections[e]; sel != nil {
			if sel.Kind() == types.FieldVal {
				return f.evalObject(sel.Obj())
			}
			return nil
		}
		return f.evalObject(info.Uses[e.Sel])
	case *ast.CallExpr:
		return f.evalCall(info, p, e)
	}
	return nil
}

// passThrough는 값을 그대로 넘기는 포장 식의 안쪽 식이다(아니면 nil).
func (f *routeFlow) passThrough(info *types.Info, expr ast.Expr) ast.Expr {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return e.X
	case *ast.StarExpr:
		return e.X
	case *ast.TypeAssertExpr:
		return e.X
	case *ast.UnaryExpr:
		if _, lit := e.X.(*ast.CompositeLit); !lit && e.Op == token.AND {
			return e.X
		}
	case *ast.SelectorExpr:
		// `http.HandlerFunc(mux.ServeHTTP)`는 mux 자신을 핸들러로 넘기는 것과 같다.
		s := info.Selections[e]
		if s != nil && s.Kind() == types.MethodVal && e.Sel.Name == "ServeHTTP" {
			return e.X
		}
		// gin.Engine은 최상위 그룹을 임베드한다 — `&engine.RouterGroup`은 엔진과 같은 라우터다.
		if s != nil && s.Kind() == types.FieldVal && e.Sel.Name == "RouterGroup" && typeKey(s.Recv()) == ginPath+".Engine" {
			return e.X
		}
	case *ast.CallExpr:
		if builtinName(info, e) == "new" && !info.Types[e.Args[0]].IsType() {
			return e.Args[0] // `new(T{…})`는 `&T{…}`와 같다
		}
		if tv, ok := info.Types[e.Fun]; ok && tv.IsType() && len(e.Args) == 1 {
			if !f.keepsHandler(tv.Type, info.TypeOf(e.Args[0])) {
				return nil
			}
			return e.Args[0]
		}
		target := f.idx.resolveCall(info, e)
		if isRestyChain(target.fn) {
			return target.recv
		}
		return f.passedArg(target)
	}
	return nil
}

// isRestyChain은 수신 resty 값(Client·Request)을 그대로 이어 주는 메서드인지 본다 — SetHeader 같은 체인 설정은
// 결과가 같은 클라이언트·요청이다. R()·NewRequest()는 새 요청이라 여기 들지 않는다(newRestyRequest).
func isRestyChain(fn *types.Func) bool {
	recv, result := restyFlowTypes(fn)
	return recv != "" && recv == result
}

// newRestyRequest는 클라이언트에서 새 요청을 만드는 메서드(R·NewRequest)인지 본다. 요청마다 path param이 따로라
// 호출 자리마다 노드를 둔다.
func newRestyRequest(fn *types.Func) bool {
	recv, result := restyFlowTypes(fn)
	return recv == restyPath+".Client" && result == restyPath+".Request"
}

// restyFlowTypes는 resty 메서드의 리시버·첫 결과 타입 키다(추적하는 타입이 아니면 빈 문자열).
func restyFlowTypes(fn *types.Func) (string, string) {
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != restyPath {
		return "", ""
	}
	sig := fn.Signature()
	if sig.Recv() == nil || sig.Results().Len() == 0 {
		return "", ""
	}
	recv, result := typeKey(sig.Recv().Type()), typeKey(sig.Results().At(0).Type())
	if !restyValueTypes[recv] || !restyValueTypes[result] {
		return "", ""
	}
	return recv, result
}

// evalObject는 변수·필드 객체의 칸이다. http.DefaultServeMux는 기본 mux 노드다.
func (f *routeFlow) evalObject(obj types.Object) nodeSet {
	v, ok := obj.(*types.Var)
	if !ok || !isRouterType(v.Type()) {
		return nil
	}
	if v.Pkg() != nil && v.Pkg().Path() == "net/http" && v.Name() == "DefaultServeMux" {
		return nodeSet{f.defaultServeMux(): true}
	}
	return f.read(f.cell(v))
}

// evalComposite는 `http.ServeMux{}` 리터럴을 새 ServeMux 노드로 본다.
func (f *routeFlow) evalComposite(info *types.Info, p *packages.Package, lit *ast.CompositeLit) nodeSet {
	switch typeKey(info.TypeOf(lit)) {
	case serverType:
		return nodeSet{f.serverNode(lit.Lbrace, p): true}
	case "net/http.ServeMux":
	default:
		return nil
	}
	return nodeSet{f.node(lit.Lbrace, fwServeMux, nodeRoot, 0, p, nil): true}
}

// evalCall은 호출 식의 노드다: 생성·하위 라우터 호출은 그 노드, 모듈 함수는 결과 칸.
func (f *routeFlow) evalCall(info *types.Info, p *packages.Package, call *ast.CallExpr) nodeSet {
	if isNewServeMux(info, call) {
		return nodeSet{f.node(call.Lparen, fwServeMux, nodeRoot, 0, p, call): true}
	}
	if isNewOf(info, call, serverType) {
		return nodeSet{f.serverNode(call.Lparen, p): true}
	}
	target := f.idx.resolveCall(info, call)
	key := funcKey(target.fn)
	if fw, ok := routerConstructors[key]; ok {
		return nodeSet{f.node(call.Lparen, fw, nodeRoot, 0, p, call): true}
	}
	if restyConstructors[key] {
		return nodeSet{f.node(call.Lparen, fwResty, nodeRoot, 0, p, call): true}
	}
	if newRestyRequest(target.fn) {
		return nodeSet{f.node(call.Lparen, fwResty, nodeDerived, deriveRestyRequest, p, call): true}
	}
	if isStripPrefix(target) {
		return nodeSet{f.node(call.Lparen, "", nodeStrip, 0, p, call): true}
	}
	if spec, ok := routeAPI[key]; ok && spec.kind == regDerive {
		return nodeSet{f.node(call.Lparen, spec.fw, nodeDerived, spec.derive, p, call): true}
	}
	callees, known := f.callees(info, call)
	if len(callees) == 0 {
		return nil
	}
	if typeKey(info.TypeOf(call)) == restyPath+".Request" {
		if !f.makesRequests(callees, known) {
			return f.resultUnion(callees, known) // 담아 둔 요청을 돌려줄 수 있다 — 부른 자리마다의 설정이 한 요청에 쌓인다
		}
		// 부를 때마다 요청을 만들어 주는 도우미다 — 호출 자리마다 노드를 두고 도우미의 설정을 물려받는다.
		return nodeSet{f.node(call.Lparen, fwResty, nodeDerived, deriveRestyHelper, p, call): true}
	}
	return f.resultUnion(callees, known)
}

// resultUnion은 불릴 수 있는 함수들의 첫 결과를 합친다. 다 보지 못했으면 모르는 값을 더한다.
func (f *routeFlow) resultUnion(callees []callTarget, known bool) nodeSet {
	out := nodeSet{}
	for _, t := range callees {
		if t.sig.Results().Len() >= 1 && isRouterType(t.sig.Results().At(0).Type()) {
			out.addAll(f.read(f.result(t.key(), t.sig, 0)))
		}
	}
	if !known {
		out[f.unknownValue] = true
	}
	return out
}

// isNewServeMux는 `new(http.ServeMux)`인지 본다.
func isNewServeMux(info *types.Info, call *ast.CallExpr) bool {
	return isNewOf(info, call, "net/http.ServeMux")
}

// isNewOf는 호출이 key 타입의 영값을 만드는 `new(T)`인지 본다. 값을 받는 `new(T{…})`는 passThrough가 벗긴다.
func isNewOf(info *types.Info, call *ast.CallExpr, key string) bool {
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || len(call.Args) != 1 {
		return false
	}
	if _, builtin := info.Uses[id].(*types.Builtin); !builtin || id.Name != "new" || !info.Types[call.Args[0]].IsType() {
		return false
	}
	return typeKey(info.TypeOf(call.Args[0])) == key
}

// resolveParents는 고정점 뒤에 하위 라우터·마운트의 부모 간선을 푼다. 등록 수신 식을 먼저
// 평가해 칸에 담기지 않은 사슬 호출(`r.With(m).Get(…)`)의 노드도 만든다. 빠져나간 라우터에는 부모를 모르는
// 간선을 달아, 아는 마운트는 그대로 두고 base 사실이 함께 나오게 한다.
func (f *routeFlow) resolveParents() {
	for _, r := range f.regs {
		f.receivers(r)
		if handler := childHandlerArg(r); handler != nil {
			f.eval(r.pkg.TypesInfo, r.pkg, handler)
		}
	}
	for _, r := range f.returned {
		if len(f.sites[r.key]) == 0 {
			f.boxes = append(f.boxes, r.box)
		}
	}
	f.publishAccessors()
	f.openBoxes()
	for _, n := range f.siteNodes(f.serves) {
		n.served = true
	}
	for _, n := range f.siteNodes(f.escapes) {
		if n.kind == nodeStrip || (n.kind == nodeRoot && n.fw != fwResty) {
			n.escaped = true
		}
	}
	f.resolveServers()
	f.linkNodes()
	for i, r := range f.regs {
		f.resolveMount(r, i+1)
	}
	for _, n := range f.nodes {
		if n.escaped || (n.maybeServed && len(n.parents) > 0) {
			n.parents = append(n.parents, parentEdge{parent: noParent, kind: edgePass, dynamic: true})
		}
	}
}

// siteNodes는 자리들의 노드다(못 본 값 제외).
func (f *routeFlow) siteNodes(sites []flowSite) []*routerNode {
	var out []*routerNode
	for _, s := range sites {
		var set nodeSet
		if s.cell != nil {
			set = s.cell.nodes
		} else {
			set = f.eval(s.pkg.TypesInfo, s.pkg, s.expr)
		}
		out = append(out, set.known()...)
	}
	return out
}

// known은 못 본 값을 뺀 노드다(번호 순).
func (s nodeSet) known() []*routerNode {
	var out []*routerNode
	for _, n := range s.sorted() {
		if !n.unknown() {
			out = append(out, n)
		}
	}
	return out
}

// parentIDs는 집합을 부모 번호로 바꾼다. 풀지 못한 값이 덮어썼을 수 있으면 아는 부모도 믿지 않는다. 부모가 없거나
// 보이지 않는 호출자가 있으면 noParent를 더해 사슬이 접두사를 합성한 뒤 base 앵커로 끝나게 한다.
func (f *routeFlow) parentIDs(set nodeSet) []int {
	if set[f.unknownValue] {
		return []int{noParent}
	}
	ids := nodeIDs(set.known())
	if len(ids) == 0 || set[f.unknownCaller] {
		ids = append(ids, noParent)
	}
	return ids
}

// linkNodes는 아직 풀지 않은 노드의 부모 간선을 단다. 부모를 평가하다 새 노드가 생길 수 있어(사슬의 사슬) 늘어나는
// 목록을 끝까지 훑는다. 뒤에 새 식을 평가한 쪽(resty 요청)은 다시 불러 이어서 푼다.
func (f *routeFlow) linkNodes() {
	for ; f.linked < len(f.nodes); f.linked++ {
		n := f.nodes[f.linked]
		switch n.kind {
		case nodeDerived:
			f.linkDerived(n)
		case nodeStrip:
			f.linkStrip(n)
		}
	}
}

// linkDerived는 하위 라우터·resty 요청 노드의 부모 간선을 단다.
func (f *routeFlow) linkDerived(n *routerNode) {
	info := n.pkg.TypesInfo
	target := f.idx.resolveCall(info, n.call)
	edge := parentEdge{kind: edgeDerive, derive: n.derive}
	var parents nodeSet
	if n.derive == deriveRestyHelper {
		parents = f.resultUnion(f.callees(info, n.call))
	} else if target.recv != nil {
		parents = f.eval(info, n.pkg, target.recv)
	}
	if spec, ok := routeAPI[funcKey(target.fn)]; ok && spec.pathArg >= 0 && spec.pathArg < len(target.args) {
		prefix, isConst := constantString(info, target.args[spec.pathArg])
		edge.prefix, edge.dynamic = prefix, !isConst
	}
	edge.dynamic = edge.dynamic || target.tuple
	if n.derive == deriveEchoHost && edge.dynamic {
		// host는 경로가 아니라 요청을 좁히는 조건이다 — 값을 몰라도 접두사는 그대로다.
		edge.prefix, edge.dynamic = unknownHost, false
	}
	for _, parent := range f.parentIDs(parents) {
		edge.parent = parent
		n.parents = append(n.parents, edge)
	}
}

// linkStrip은 StripPrefix가 감싼 라우터의 부모를 이 노드로 단다. 접두사는 이 간선에서 되살아나고, 그 뒤 사슬은
// StripPrefix 핸들러가 놓인 자리를 따른다.
func (f *routeFlow) linkStrip(n *routerNode) {
	info := n.pkg.TypesInfo
	target := f.idx.resolveCall(info, n.call)
	prefix, isConst := constantString(info, target.args[0])
	// 끝이 `/`인 접두사는 안쪽 경로의 첫 `/`까지 떼어 라우터가 받는 경로가 등록 패턴과 어긋난다.
	usable := isConst && strings.HasPrefix(prefix, "/") && !strings.HasSuffix(prefix, "/")
	for _, child := range f.eval(info, n.pkg, target.args[1]).known() {
		child.parents = append(child.parents, parentEdge{parent: n.id, kind: edgeStrip, prefix: prefix, dynamic: !usable})
	}
}

// resolveMount는 핸들러 자리에 넘긴 라우터에 등록 라우터를 부모로 단다. chi Mount는 chi 라우터에 접두사를
// 물려주고, 그 밖의 등록은 요청 경로를 바꾸지 않는다(StripPrefix 노드는 뗀 접두사가 패턴과 맞아야 한다). number는 등록의
// 번호+1이다.
func (f *routeFlow) resolveMount(r registration, number int) {
	handler := childHandlerArg(r)
	if handler == nil {
		return
	}
	info := r.pkg.TypesInfo
	parents := f.parentIDs(f.receivers(r))
	for _, child := range f.eval(info, r.pkg, handler).known() {
		edge := parentEdge{kind: edgePass, outer: number}
		switch {
		case child.kind == nodeStrip:
			strip, _ := constantString(child.pkg.TypesInfo, f.idx.resolveCall(child.pkg.TypesInfo, child.call).args[0])
			edge.dynamic = !stripMatchesPattern(r, strip)
		case child.fw == fwChi && r.spec.kind == regMount:
			prefix, isConst := constantString(info, r.args[r.spec.pathArg])
			edge = parentEdge{kind: edgeChiMount, prefix: prefix, dynamic: !isConst}
		case child.kind != nodeRoot && child.kind != nodeDefault:
			continue
		}
		for _, parent := range parents {
			edge.parent = parent
			child.parents = append(child.parents, edge)
		}
	}
}

// containsRouter는 집합에 실제 라우터가 있는지 본다. StripPrefix는 안쪽까지 들어간다(파일 서버를 감싼 StripPrefix는
// 라우터가 아니다). 못 본 값이 섞이면 이 등록이 불투명 핸들러일 수 있어 거짓이다.
func (f *routeFlow) containsRouter(set nodeSet) bool {
	seen := nodeSet{}
	queue := set.sorted()
	found := false
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if seen[n] {
			continue
		}
		seen[n] = true
		switch {
		case n.unknown():
			return false
		case n.kind == nodeStrip:
			info := n.pkg.TypesInfo
			queue = append(queue, f.eval(info, n.pkg, f.idx.resolveCall(info, n.call).args[1]).sorted()...)
		default:
			found = true
		}
	}
	return found
}

// mountHandlerArg는 등록 전체가 라우터 마운트가 될 수 있는 호출의 핸들러 인자다(chi Mount·ServeMux Handle만).
func mountHandlerArg(r registration) ast.Expr {
	if r.spec.kind != regMount && !(r.spec.fw == fwServeMux && r.spec.kind == regRoute) {
		return nil
	}
	return childHandlerArg(r)
}

// childHandlerArg는 등록의 핸들러 인자다 — 그 자리에 라우터가 오면 등록 라우터의 하위가 된다.
func childHandlerArg(r registration) ast.Expr {
	at := r.spec.handlerArg
	if at == handlerLast {
		at = len(r.args) - 1
		if r.call.Ellipsis.IsValid() || at <= r.spec.pathArg {
			return nil
		}
	}
	if at < 0 || at >= len(r.args) {
		return nil
	}
	return r.args[at]
}

// stripMatchesPattern은 등록 패턴이 StripPrefix 접두사의 하위 트리 전체인지 본다: ServeMux는 `S/`(method·host
// 없음), chi Mount는 `S`, chi Handle은 `S/*`. chi Mount는 접두사를 RoutePath에만 반영하므로 StripPrefix(S)의 S가
// 마운트 접두사와 같아야 한다.
func stripMatchesPattern(r registration, strip string) bool {
	if strip == "" || strip[len(strip)-1] == '/' || r.spec.pathArg < 0 || r.spec.pathArg >= len(r.args) {
		return false
	}
	pattern, ok := constantString(r.pkg.TypesInfo, r.args[r.spec.pathArg])
	switch {
	case !ok:
		return false
	case r.spec.kind == regMount:
		return pattern == strip
	case r.spec.fw == fwServeMux:
		return pattern == strip+"/"
	}
	return r.spec.fw == fwChi && r.spec.method == "PATTERN" && pattern == strip+"/*"
}

// receivers는 등록 호출의 수신 라우터 집합이다(http.Handle 같은 패키지 함수는 기본 mux).
func (f *routeFlow) receivers(r registration) nodeSet {
	if r.spec.defaultMux {
		return nodeSet{f.defaultServeMux(): true}
	}
	if r.recv == nil {
		return nil
	}
	return f.eval(r.pkg.TypesInfo, r.pkg, r.recv)
}

// resolveGinSettings는 RedirectTrailingSlash 대입을 대상 엔진 노드에 붙인다.
func (f *routeFlow) resolveGinSettings() {
	for _, a := range f.ginAssigns {
		for _, n := range f.eval(a.pkg.TypesInfo, a.pkg, a.target).known() {
			f.ginRedirect[n] = append(f.ginRedirect[n], a)
		}
	}
}

// ginTrailingSlash는 gin 루트 엔진의 끝 슬래시 정책이다: 대입이 없으면 기본(RedirectTrailingSlash
// true — 301/307 리다이렉트로 다른 쪽 경로도 핸들러에 닿는다)이라 optional, 상수 false면 strict,
// 그 밖(상수가 아닌 값, 서로 다른 값)은 모름.
func (f *routeFlow) ginTrailingSlash(root *routerNode) string {
	values := f.ginRedirect[root]
	if len(values) == 0 {
		return "optional"
	}
	policy := ""
	for _, a := range values {
		if a.value == nil {
			return ""
		}
		tv, ok := a.pkg.TypesInfo.Types[a.value]
		if !ok || tv.Value == nil || tv.Value.Kind() != constant.Bool {
			return ""
		}
		next := "optional"
		if !constant.BoolVal(tv.Value) {
			next = "strict"
		}
		if policy != "" && policy != next {
			return ""
		}
		policy = next
	}
	return policy
}

// calleeFunc는 호출의 피호출 함수(제네릭 인스턴스는 원형)다.
func calleeFunc(info *types.Info, call *ast.CallExpr) *types.Func {
	fn, ok := typeutil.Callee(info, call).(*types.Func)
	if !ok {
		return nil
	}
	return fn.Origin()
}

// referencedFunc는 함수·메서드를 가리키는 식(이름, 패키지 한정 이름, 메서드 값·식, 제네릭 인스턴스)의 함수다.
func referencedFunc(info *types.Info, expr ast.Expr) *types.Func {
	for {
		switch e := unparen(expr).(type) {
		case *ast.IndexExpr:
			expr = e.X
			continue
		case *ast.IndexListExpr:
			expr = e.X
			continue
		case *ast.Ident:
			fn, _ := info.Uses[e].(*types.Func)
			return originOf(fn)
		case *ast.SelectorExpr:
			return selectedFunc(info, e)
		}
		return nil
	}
}

// selectedFunc는 셀렉터 식이 가리키는 함수·메서드다(필드 선택은 nil).
func selectedFunc(info *types.Info, e *ast.SelectorExpr) *types.Func {
	if sel := info.Selections[e]; sel != nil {
		if sel.Kind() == types.MethodVal || sel.Kind() == types.MethodExpr {
			fn, _ := sel.Obj().(*types.Func)
			return originOf(fn)
		}
		return nil
	}
	fn, _ := info.Uses[e.Sel].(*types.Func)
	return originOf(fn)
}

// originOf는 제네릭 인스턴스의 원형 함수다(nil은 그대로).
func originOf(fn *types.Func) *types.Func {
	if fn == nil {
		return nil
	}
	return fn.Origin()
}

// unparen은 괄호를 벗긴다.
func unparen(expr ast.Expr) ast.Expr {
	for {
		p, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = p.X
	}
}

// constantString은 문자열 상수 식의 값이다(상수 이름·상수 연결 포함).
func constantString(info *types.Info, expr ast.Expr) (string, bool) {
	tv, ok := info.Types[expr]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(tv.Value), true
}
