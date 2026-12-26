// isthmus http route-call 생산자 — Go 클라이언트가 보내는 요청을 (method, 정규 경로 템플릿) 사실로
// 낸다(`gartograph routes --role client`).
//
// 계약은 ../isthmus의 docs/GRAPH-EXCHANGE.md "HTTP 경계"와 docs/HTTP-WRAPPERS.md가 정본이다. 지원 범위:
//   - net/http: http.Get·Head·Post·PostForm, (*http.Client)의 같은 메서드, http.NewRequest(WithContext)
//     (요청을 만든 자리가 사실이다 — client.Do가 보내는 URL은 만든 요청의 URL이다)
//   - resty v2: Client.R()·NewRequest() 체인의 Get…Patch·Execute, SetBaseURL·SetHostURL·BaseURL 필드,
//     SetPathParam(s)·SetRawPathParam(s)의 `{name}` 치환
//   - http-wrappers v1로 선언한 Go 래퍼(httpwrappers.go)
//
// symbol.usr는 호출을 감싸는 선언의 정점 ID다 — schema relation-use와 같은 귀속(declParts)이고,
// `impact --format language-traversal --roots-from`이 그대로 root로 쓴다.
package source

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ictechgy/gartograph/graph"
	"golang.org/x/tools/go/packages"
)

// ClientRouteDocument는 isthmus bridge-facts v1의 http 문서(클라이언트 역할)다.
type ClientRouteDocument struct {
	Format           string            `json:"format"`
	Version          int               `json:"version"`
	Tool             BridgeFactsTool   `json:"tool"`
	GeneratedAt      string            `json:"generatedAt"`
	SourceModifiedAt string            `json:"sourceModifiedAt,omitempty"`
	Platform         string            `json:"platform"`
	Target           string            `json:"target"`
	Project          string            `json:"project"`
	Service          string            `json:"service,omitempty"`
	Roles            []string          `json:"roles"`
	SourceSets       map[string]string `json:"sourceSets"`
	Facts            []RouteCallFact   `json:"facts"`
	// 계약상 항상 배열이다.
	Limitations []string `json:"limitations"`
}

// RouteCallFact는 route-call 사실 하나다. dynamic이면 channel은 null이다 — 원문 식은 userinfo·query를
// 담을 수 있어 싣지 않고, 증명한 리터럴 접두사만 마스킹한 channelPrefix로 싣는다.
type RouteCallFact struct {
	Kind              string          `json:"kind"`
	Method            string          `json:"method,omitempty"`
	MethodDynamic     bool            `json:"methodDynamic,omitempty"`
	Channel           *string         `json:"channel"`
	Dynamic           bool            `json:"dynamic"`
	PathAnchor        string          `json:"pathAnchor"`
	Authority         string          `json:"authority,omitempty"`
	BaseRef           string          `json:"baseRef,omitempty"`
	Service           string          `json:"service,omitempty"`
	QueryTailStripped bool            `json:"queryTailStripped,omitempty"`
	ChannelPrefix     string          `json:"channelPrefix,omitempty"`
	MaskedSegments    int             `json:"maskedSegments,omitempty"`
	Location          *BridgeLocation `json:"location"`
	// Symbol은 호출을 감싸는 선언이다 — usr는 reach·impact와 같은 심볼 정점 ID다.
	Symbol *FactSymbol `json:"symbol,omitempty"`
}

// ClientRouteOptions는 routes --role client의 입력이다.
type ClientRouteOptions struct {
	Harvest     Options
	Service     string
	GeneratedAt time.Time
	// Wrappers는 http-wrappers v1 선언이다(없으면 nil).
	Wrappers *WrapperFile
}

// ClientRouteFacts는 opts.Harvest.Dir 아래 Go 클라이언트의 요청을 http route-call 문서로 낸다.
func ClientRouteFacts(opts ClientRouteOptions, toolVersion string) (*ClientRouteDocument, error) {
	root, err := realPath(opts.Harvest.Dir)
	if err != nil {
		return nil, err
	}
	// usr 확인 그래프는 impact 기본 수확과 같아야 한다(RouteFacts와 같은 이유).
	loadOpts := Options{Dir: root, Level: graph.LevelSymbol, Exclude: opts.Harvest.Exclude, Tags: opts.Harvest.Tags}
	pkgs, err := load(loadOpts)
	if err != nil {
		return nil, err
	}
	// usr 확인에는 정점 집합만 쓴다(usrDocument — 간선은 만들지 않는다).
	symbolDoc, err := usrDocument(pkgs, loadOpts)
	if err != nil {
		return nil, err
	}
	roots, err := patternRoots(pkgs, root, opts.Harvest)
	if err != nil {
		return nil, err
	}
	wrappers := goWrappers(opts.Wrappers)
	if err := checkWrapperServices(wrappers, opts.Service); err != nil {
		return nil, err
	}
	scan := newClientScan(root, newSymbolIDs(symbolDoc), wrappers)
	main := scan.mainPackages(roots)
	scan.unscanned = unscannedPatterns(main, scan.loadErrors, opts.Harvest.Patterns)
	resolveDeclarations(wrappers, pkgs, scan.ids)
	scan.harvest(main)
	doc := scan.document(opts, toolVersion)
	if err := selfCheckClient(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// checkWrapperServices는 선언의 service가 문서 service와 다르지 않은지 본다 — 계약상 사실의 유효
// service와 문서 service가 다르면 입력 오류다.
func checkWrapperServices(wrappers []*goWrapper, service string) error {
	for _, w := range wrappers {
		if service != "" && w.decl.Service != "" && w.decl.Service != service {
			return fmt.Errorf("wrappers[%d] declares service %q but --service is %q; drop one of them (a fact's service must match the document service)",
				w.index, w.decl.Service, service)
		}
	}
	return nil
}

// selfCheckClient는 문서가 isthmus 입력 검증을 통과할 모양인지 내기 전에 확인한다.
func selfCheckClient(doc *ClientRouteDocument) error {
	for i, f := range doc.Facts {
		if problem := routeCallProblem(f); problem != "" {
			return fmt.Errorf("internal error: route-call fact %d fails the isthmus contract self-check (%s); please report it with the call site", i, problem)
		}
	}
	return nil
}

// routeCallProblem은 route-call 사실 하나의 거부 사유다(isthmus parse.ts의 route-call 규칙).
func routeCallProblem(f RouteCallFact) string {
	switch {
	case f.MethodDynamic == (f.Method != ""):
		return "a route call needs exactly one of method or methodDynamic"
	case f.Method != "" && !routeMethods[f.Method]:
		return "invalid route method"
	case f.PathAnchor != "root" && f.PathAnchor != "base":
		return "invalid pathAnchor"
	case f.Location == nil:
		return "missing location"
	case f.Authority != "" && !authorityPattern.MatchString(f.Authority):
		return "invalid authority"
	}
	if f.Dynamic {
		if f.Channel != nil {
			return "dynamic route calls carry a null channel"
		}
		if f.ChannelPrefix != "" && (templateProblem(f.ChannelPrefix) != "" || strings.Contains(f.ChannelPrefix, "{**}")) {
			return "channelPrefix is not a canonical template"
		}
		return ""
	}
	if f.Channel == nil || templateProblem(*f.Channel) != "" || strings.Contains(*f.Channel, "{**}") {
		return "route channel is not a canonical call template"
	}
	if f.ChannelPrefix != "" {
		return "static route calls carry no channelPrefix"
	}
	if f.MaskedSegments > strings.Count(*f.Channel, "{}") {
		return "maskedSegments exceeds the template's {} segments"
	}
	return ""
}

// clientScan은 route-call 수확의 중간 상태다.
type clientScan struct {
	root     string
	ids      symbolIDs
	idx      *valueIndex
	flow     *routeFlow
	wrappers []*goWrapper
	// resty는 resty 클라이언트 노드별 base URL·path param 설정이다.
	resty map[*routerNode]*restyConfig
	facts []pendingCall
	seen  map[string]bool
	// 계수(한계 문구의 근거).
	latest      time.Time
	loadErrors  int
	unscanned   string
	unsupported map[string]int
	unmodelled  map[string]int
	rewrites    int
	// valueUses는 요청 함수를 값으로 쓴 자리 수다.
	valueUses    int
	undeclared   map[string]bool
	missingUsrs  int
	unresolved   int
	ambiguous    int
	finalFacts   []RouteCallFact
	wrapperOwner map[string]bool
}

// pendingCall은 억제·usr 확인 전의 사실이다.
type pendingCall struct {
	fact  RouteCallFact
	owner string
	res   composedURL
	// methodParam은 동사가 감싸는 함수의 파라미터에서 왔다는 표시다.
	methodParam bool
	// fromWrapper는 선언된 래퍼 호출에서 온 사실이다(래퍼 본문 억제 대상이 아니다).
	fromWrapper bool
}

// restyConfig는 resty 클라이언트나 요청 하나의 설정이다. 요청의 path param은 그 요청에만 있고, 클라이언트의 설정은 거기서
// 만든 모든 요청이 물려받는다.
type restyConfig struct {
	bases []restyBase
	// keys는 SetPathParam(s)로 설정한 키, rawKeys는 SetRawPathParam(s)의 키다.
	keys, rawKeys map[string]bool
	// unknownKeys·unknownRawKeys는 키를 상수로 읽지 못한 설정이 있다는 표시다.
	unknownKeys, unknownRawKeys bool
}

// restyBase는 base URL 후보 하나다.
type restyBase struct {
	parts   []urlPart
	trimmed bool
	// passed는 이 클라이언트에 언제나 설정함이 증명됐을 때 거친 지점들이다. 비면 설정하지 않는 실행도 있다.
	passed []flowPos
}

// newClientScan은 빈 수확 상태를 만든다.
func newClientScan(root string, ids symbolIDs, wrappers []*goWrapper) *clientScan {
	return &clientScan{root: root, ids: ids, wrappers: wrappers, resty: map[*routerNode]*restyConfig{},
		seen: map[string]bool{}, unsupported: map[string]int{}, unmodelled: map[string]int{},
		undeclared: map[string]bool{}, wrapperOwner: map[string]bool{}}
}

// mainPackages는 패턴 루트에서 import로 닿는 주 모듈 패키지를 고르고 로드 오류·mtime·지원하지 않는
// 클라이언트 import를 센다. 경로 순으로 정렬해 흐름 분석의 노드 번호를 고정한다.
func (s *clientScan) mainPackages(roots []*packages.Package) []*packages.Package {
	var out []*packages.Package
	s.loadErrors += patternLoadErrors(roots)
	for _, p := range walkImports(roots) {
		if !keep(p, false) {
			continue
		}
		s.loadErrors += len(p.Errors)
		s.observePackage(p)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// observePackage는 패키지의 mtime과 지원하지 않는 클라이언트 import를 관찰한다.
func (s *clientScan) observePackage(p *packages.Package) {
	for _, f := range p.Syntax {
		if p.Fset == nil {
			continue
		}
		if info, err := os.Stat(p.Fset.Position(f.Pos()).Filename); err == nil && info.ModTime().After(s.latest) {
			s.latest = info.ModTime()
		}
	}
	for _, path := range unsupportedClients {
		if _, ok := p.Imports[path]; ok {
			s.unsupported[path]++
		}
	}
}

// harvest는 흐름 분석(resty 클라이언트)과 대입 색인 뒤 호출마다 사실을 만든다.
func (s *clientScan) harvest(pkgs []*packages.Package) {
	s.idx = newValueIndex(pkgs, s.ids)
	s.flow = newRouteFlow(s.ids, s.idx)
	s.flow.analyze(pkgs)
	s.collectResty()
	for _, w := range s.wrappers {
		for id := range w.bodies {
			s.wrapperOwner[id] = true
		}
	}
	for _, p := range pkgs {
		if p.TypesInfo == nil {
			continue
		}
		for _, file := range p.Syntax {
			for _, decl := range file.Decls {
				for _, part := range declParts(s.ids, p, decl) {
					s.scanPart(p, part)
				}
			}
		}
	}
	s.finish()
}

// collectResty는 resty 설정 호출을 클라이언트 노드에 붙인다(고정점 뒤라 수신 식을 평가할 수 있다).
func (s *clientScan) collectResty() {
	for _, c := range s.flow.restyCalls {
		if c.recv == nil {
			continue
		}
		for _, n := range s.flow.eval(c.pkg.TypesInfo, c.pkg, c.recv).known() {
			s.restyConfigOf(n).apply(s.flow, c, n)
		}
	}
	s.flow.linkNodes()
}

// restyConfigOf는 노드의 설정이다(없으면 만든다).
func (s *clientScan) restyConfigOf(n *routerNode) *restyConfig {
	cfg, ok := s.resty[n]
	if !ok {
		cfg = &restyConfig{keys: map[string]bool{}, rawKeys: map[string]bool{}}
		s.resty[n] = cfg
	}
	return cfg
}

// apply는 노드 n에 닿는 설정 호출 하나를 더한다.
func (cfg *restyConfig) apply(f *routeFlow, c restyCall, n *routerNode) {
	info := c.pkg.TypesInfo
	switch c.kind {
	case setBaseURL:
		cfg.bases = append(cfg.bases, restyBase{parts: f.idx.evalURLParts(c.pkg, c.args[0]), trimmed: c.trimmed,
			passed: f.alwaysSets(c, n)})
	case setPathParam, setRawPathParam:
		key, ok := constantString(info, c.args[0])
		raw := c.kind == setRawPathParam
		switch {
		case !ok && raw:
			cfg.unknownRawKeys = true
		case !ok:
			cfg.unknownKeys = true
		case raw:
			cfg.rawKeys[key] = true
		default:
			cfg.keys[key] = true
		}
	case setPathParams, setRawPathParams:
		cfg.addMapKeys(info, c.args[0], c.kind == setRawPathParams)
	}
}

// addMapKeys는 map 리터럴의 상수 키를 더한다. 리터럴이 아니거나 키가 상수가 아니면 모르는 키다.
func (cfg *restyConfig) addMapKeys(info *types.Info, expr ast.Expr, raw bool) {
	lit, ok := unparen(expr).(*ast.CompositeLit)
	known := ok
	if ok {
		for _, elt := range lit.Elts {
			kv, isKV := elt.(*ast.KeyValueExpr)
			key, isConst := "", false
			if isKV {
				key, isConst = constantString(info, kv.Key)
			}
			if !isConst {
				known = false
				continue
			}
			if raw {
				cfg.rawKeys[key] = true
			} else {
				cfg.keys[key] = true
			}
		}
	}
	if !known && raw {
		cfg.unknownRawKeys = true
	} else if !known {
		cfg.unknownKeys = true
	}
}

// scanPart는 선언 귀속 단위 하나에서 요청 호출·래퍼 호출·요청 재작성을 찾는다.
func (s *clientScan) scanPart(p *packages.Package, part declPart) {
	var path []ast.Node
	ast.Inspect(part.node, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		path = append(path, n)
		switch node := n.(type) {
		case *ast.CallExpr:
			s.scanCall(p, part.owner, node)
		case *ast.CompositeLit:
			s.scanComposite(p, part.owner, node)
		case *ast.AssignStmt:
			for _, lhs := range node.Lhs {
				if rewritesRequest(p.TypesInfo, lhs) {
					s.rewrites++
				}
			}
		case *ast.SelectorExpr:
			if s.idx.requestRewrites[node.Pos()] && isRequestURL(p.TypesInfo, node) {
				s.rewrites++
			}
			s.noteValueUse(p.TypesInfo, path, node)
		case *ast.Ident:
			if sel, ok := path[max(0, len(path)-2)].(*ast.SelectorExpr); !ok || sel.Sel != node {
				s.noteValueUse(p.TypesInfo, path, node)
			}
		}
		return true
	})
}

// noteValueUse는 요청 함수를 부르지 않고 값으로 쓴 자리(`Client{get: http.Get}`)를 센다 — 그 값의 호출은 사실이 되지
// 않는다. 한 번만 대입된 변수에 담은 것은 그 변수의 호출을 따라간다.
func (s *clientScan) noteValueUse(info *types.Info, path []ast.Node, expr ast.Expr) {
	target := s.idx.funcValue(info, expr)
	if target.fn == nil {
		return
	}
	if _, ok := clientAPI[funcKey(target.fn)]; ok && s.idx.funcUseOf(info, path) == useValue {
		s.valueUses++
	}
}

// scanCall은 호출 하나를 라이브러리 요청·래퍼 호출·모델링하지 않은 요청으로 분류한다.
func (s *clientScan) scanCall(p *packages.Package, owner string, call *ast.CallExpr) {
	target := s.idx.resolveCall(p.TypesInfo, call)
	if target.fn == nil {
		return
	}
	key := funcKey(target.fn)
	if spec, ok := clientAPI[key]; ok {
		s.libraryCall(p, owner, call, spec, target)
		return
	}
	if what, ok := unmodelledRequests[key]; ok {
		s.unmodelled[what]++
		return
	}
	for _, w := range s.wrappers {
		if w.decl.Kind == "function" && w.keys[key] {
			s.wrapperCall(p, owner, call.Pos(), w, callArgs(p.TypesInfo, target.sig, target.args))
		}
	}
}

// isMethodExpression은 `T.M(recv, …)`처럼 리시버가 첫 인자인 호출인지 본다.
func isMethodExpression(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := calledExpr(call).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	s := info.Selections[sel]
	return s != nil && s.Kind() == types.MethodExpr
}

// scanComposite는 생성자 래퍼 리터럴과 net/http Request 리터럴(모델링하지 않은 요청)을 찾는다.
func (s *clientScan) scanComposite(p *packages.Package, owner string, lit *ast.CompositeLit) {
	info := p.TypesInfo
	key := typeKey(info.TypeOf(lit))
	if key == "net/http.Request" {
		s.unmodelled["net/http Request literals"]++
		return
	}
	st, ok := derefStruct(info.TypeOf(lit))
	if !ok {
		return
	}
	for _, w := range s.wrappers {
		if w.decl.Kind == "constructor" && w.constructs(info.TypeOf(lit)) {
			s.wrapperCall(p, owner, lit.Pos(), w, literalArgs(info, st, lit))
		}
	}
}

// rewritesRequest는 대입 대상이 만든 요청의 URL·동사를 바꾸는지 본다: net/http Request의 URL·Method,
// Request.URL의 경로·host 필드(query·fragment는 라우트를 바꾸지 않는다), resty Request의 URL·Method.
func rewritesRequest(info *types.Info, lhs ast.Expr) bool {
	sel, ok := unparen(lhs).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	s := info.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal {
		return false
	}
	switch typeKey(selectionFieldOwner(s)) {
	case "net/http.Request", restyPath + ".Request":
		return sel.Sel.Name == "URL" || sel.Sel.Name == "Method"
	case "net/url.URL":
		return urlRoutingFields[sel.Sel.Name] && isRequestURL(info, sel.X)
	}
	return false
}

// libraryCall은 net/http·resty 요청 하나의 사실을 만든다. 다중 결과를 그대로 넘긴 호출은 URL도 동사(인자로 받으면)도
// 모르는 요청으로 남긴다.
func (s *clientScan) libraryCall(p *packages.Package, owner string, call *ast.CallExpr, spec callSpec, target callTarget) {
	args, recv := target.args, target.recv
	if target.tuple {
		res := composeURL([]urlPart{valuePart()}, anchorRule{pathOnly: "base"})
		s.add(pendingCall{fact: callFact(spec.method, res, locateIn(s.root, p.Fset, call.Pos())), owner: owner, res: res})
		return
	}
	if spec.urlArg >= len(args) || spec.methodArg >= len(args) {
		return
	}
	method, methodParam := s.callMethod(p, args, spec)
	path := s.idx.evalURLParts(p, args[spec.urlArg])
	loc := locateIn(s.root, p.Fset, call.Pos())
	if spec.lib == libNetHTTP {
		res := composeURL(path, anchorRule{pathOnly: "base"})
		s.add(pendingCall{fact: callFact(method, res, loc), owner: owner, res: res, methodParam: methodParam})
		return
	}
	for _, res := range s.restyResults(p, call, recv, path) {
		s.add(pendingCall{fact: callFact(method, res, loc), owner: owner, res: res, methodParam: methodParam})
	}
}

// callMethod는 요청의 동사다. 인자로 받으면 값이 문자열 하나로 풀려야 하고(상수나 한 번 대입된 변수),
// 빈 문자열은 GET(http.NewRequest 규칙 — resty Execute도 같은 함수로 간다), 계약 동사와 정확히 같아야
// 동사다. 아니면 빈 문자열(methodDynamic)과 그 인자가 파라미터인지를 돌려준다.
func (s *clientScan) callMethod(p *packages.Package, args []ast.Expr, spec callSpec) (string, bool) {
	if spec.method != "" {
		return spec.method, false
	}
	arg := args[spec.methodArg]
	m, ok := s.idx.literalValue(p, arg)
	switch {
	case ok && m == "":
		return "GET", false
	case ok && routeMethods[m]:
		return m, false
	}
	id, isIdent := unparen(arg).(*ast.Ident)
	return "", isIdent && s.idx.params[p.TypesInfo.Uses[id]]
}

// restyResults는 resty 요청의 base 결합 결과다. 요청 노드에서 클라이언트까지의 사슬마다 그 사슬의 설정(base 후보·path
// param)으로 따로 결합한다 — 요청이나 클라이언트 사이에 path param을 섞으면 raw 키를 가진 요청이 escape 키를 가진 다른
// 요청의 규칙으로 풀린다. 클라이언트를 추적하지 못했거나 base 설정이 없을 수 있으면 base를 모르는 값이다. 추적하지 못한
// 클라이언트의 path param은 모르므로 `{name}`을 값으로 본다(원문으로 두면 치환된 요청이 거짓 route-call-without-decl
// error가 된다 — 값이면 최악이 거짓 match다).
func (s *clientScan) restyResults(p *packages.Package, call *ast.CallExpr, recv ast.Expr, path []urlPart) []composedURL {
	var set nodeSet
	if recv != nil {
		set = s.flow.eval(p.TypesInfo, p, recv)
	}
	s.flow.linkNodes()
	var out []composedURL
	for _, cfg := range s.restyConfigs(s.flow.parentIDs(set)) {
		resolved := restyPlaceholders(path, cfg)
		bases := cfg.bases
		if !s.hasBase(cfg, flowPos{fn: s.flow.restyAt[call.Lparen], pos: call.Lparen}) {
			bases = append(append([]restyBase(nil), bases...), restyBase{parts: []urlPart{valuePart()}})
		}
		for _, b := range bases {
			joined := slashJoinParts(b.parts, b.trimmed, resolved)
			out = append(out, composeURL(joined, anchorRule{pathOnly: "base", relativeBase: true}))
		}
	}
	return out
}

// hasBase는 요청을 보낼 때 base URL이 언제나 설정돼 있음이 증명되는지 본다.
func (s *clientScan) hasBase(cfg *restyConfig, at flowPos) bool {
	return slices.ContainsFunc(cfg.bases, func(b restyBase) bool { return len(b.passed) > 0 && s.flow.runsAfter(at, b.passed) })
}

// restyConfigs는 요청 노드마다 클라이언트까지의 사슬 설정을 합친 목록이다.
func (s *clientScan) restyConfigs(ids []int) []*restyConfig {
	var out []*restyConfig
	for _, id := range ids {
		if id == noParent {
			out = append(out, &restyConfig{unknownKeys: true})
			continue
		}
		start := s.flow.nodes[id]
		chains, truncated := chainsOf(start, s.flow.nodes)
		if truncated {
			out = append(out, &restyConfig{unknownKeys: true, unknownRawKeys: true})
		}
		for _, chain := range chains {
			merged := &restyConfig{keys: map[string]bool{}, rawKeys: map[string]bool{},
				unknownKeys: chain.top == nil || chain.top.kind != nodeRoot}
			merged.inherit(s.resty[start])
			for _, e := range chain.edges {
				if e.parent != noParent {
					merged.inherit(s.resty[s.flow.nodes[e.parent]])
				}
			}
			out = append(out, merged)
		}
	}
	return out
}

// inherit는 사슬 위쪽 설정을 더한다.
func (cfg *restyConfig) inherit(from *restyConfig) {
	if from == nil {
		return
	}
	cfg.bases = append(cfg.bases, from.bases...)
	cfg.unknownKeys = cfg.unknownKeys || from.unknownKeys
	cfg.unknownRawKeys = cfg.unknownRawKeys || from.unknownRawKeys
	for k := range from.keys {
		cfg.keys[k] = true
	}
	for k := range from.rawKeys {
		cfg.rawKeys[k] = true
	}
}

// restyPlaceholders는 resty path param 자리표시(`{name}`)를 값으로 바꾼다(parseRequestURL). 설정이
// 하나도 없으면 resty가 치환하지 않아 원문 그대로 나간다. raw 값은 `/`를 담을 수 있어 여러 세그먼트
// 값이다. 이름 없는 `{}`는 resty도 그대로 둔다.
func restyPlaceholders(path []urlPart, cfg *restyConfig) []urlPart {
	if len(cfg.keys) == 0 && len(cfg.rawKeys) == 0 && !cfg.unknownKeys && !cfg.unknownRawKeys {
		return path
	}
	var out []urlPart
	for _, p := range path {
		if p.kind != partLiteral {
			out = appendParts(out, p)
			continue
		}
		out = appendParts(out, splitPlaceholders(p.text, cfg)...)
	}
	return out
}

// splitPlaceholders는 원문 하나의 `{name}`을 값 조각으로 나눈다. 같은 이름이 raw로도 설정됐으면 여러 세그먼트일 수 있는
// 쪽을 따른다 — 흐름에 둔감해 어느 설정이 실제로 남는지 모른다. raw 키 이름을 모르는 설정만 있으면, resty가 escape 키를
// 먼저 채우므로 알려진 escape 키는 한 세그먼트다.
func splitPlaceholders(text string, cfg *restyConfig) []urlPart {
	var out []urlPart
	for {
		open := strings.IndexByte(text, '{')
		if open < 0 {
			return appendParts(out, literalPart(text))
		}
		closeAt := strings.IndexByte(text[open:], '}')
		if closeAt < 0 {
			return appendParts(out, literalPart(text))
		}
		closeAt += open
		key := text[open+1 : closeAt]
		out = appendParts(out, literalPart(text[:open]))
		switch {
		case key == "":
			out = appendParts(out, literalPart("{}"))
		case cfg.rawKeys[key]:
			out = appendParts(out, urlPart{kind: partValue, multi: true})
		case cfg.keys[key]:
			out = appendParts(out, valuePart())
		case cfg.unknownRawKeys:
			out = appendParts(out, urlPart{kind: partValue, multi: true})
		case cfg.unknownKeys:
			out = appendParts(out, valuePart())
		default:
			out = appendParts(out, literalPart(text[open:closeAt+1]))
		}
		text = text[closeAt+1:]
	}
}

// wrapperCall은 선언된 래퍼 호출 하나의 사실을 만든다.
func (s *clientScan) wrapperCall(p *packages.Package, owner string, pos token.Pos, w *goWrapper, args []wrapperArg) {
	w.calls++
	pathArg, ok := bindWrapperArg(w.decl.PathArg, args)
	if !ok {
		// 조용히 버리면 낡은 선언이 호출 0건을 낸다 — http-wrapper-unresolved로 센다.
		w.unbound++
		return
	}
	method := wrapperMethod(w.decl, args)
	methodParam := false
	if arg, bound := bindWrapperArg(w.decl.MethodArg, args); bound && method == "" {
		if m, isString := s.idx.literalValue(p, arg.expr); isString && routeMethods[m] {
			method = m
		}
		id, isIdent := unparen(arg.expr).(*ast.Ident)
		methodParam = method == "" && isIdent && s.idx.params[p.TypesInfo.Uses[id]]
	}
	rule := anchorRule{pathOnly: w.decl.PathAnchor, relativeBase: w.decl.PathAnchor == "base"}
	parts := appendParts(nil, s.idx.evalURLParts(p, pathArg.expr)...)
	res := composeURL(parts, rule)
	if len(parts) > 0 && parts[0].kind == partLiteral {
		// 선언이 base라고 밝힌 경로다 — 풀지 못한 base 식이 아니라 선언의 앵커라 unresolved-base-url로 세지 않는다.
		res.unresolvedBase = false
	}
	fact := callFact(method, res, locateIn(s.root, p.Fset, pos))
	fact.Service = w.decl.Service
	s.add(pendingCall{fact: fact, owner: owner, res: res, methodParam: methodParam, fromWrapper: true})
}

// callFact는 조립 결과로 사실의 공통 필드를 채운다.
func callFact(method string, res composedURL, loc *BridgeLocation) RouteCallFact {
	fact := RouteCallFact{Kind: "route-call", Method: method, MethodDynamic: method == "", Dynamic: res.dynamic,
		PathAnchor: res.anchor, Authority: res.authority, BaseRef: res.baseRef,
		QueryTailStripped: res.queryTailStripped, MaskedSegments: res.maskedSegments, Location: loc}
	if res.dynamic {
		fact.ChannelPrefix = res.channelPrefix
	} else {
		template := res.template
		fact.Channel = &template
	}
	return fact
}

// add는 사실 후보를 담는다(위치를 모르면 버린다 — 계약상 location은 필수다).
func (s *clientScan) add(pc pendingCall) {
	if pc.fact.Location == nil {
		return
	}
	s.facts = append(s.facts, pc)
}

// finish는 래퍼 본문의 dynamic 요청을 억제하고, usr를 확인하고, 계수를 센다.
func (s *clientScan) finish() {
	for _, pc := range s.facts {
		dynamicish := pc.fact.Dynamic || pc.fact.MethodDynamic
		if !pc.fromWrapper && dynamicish && s.wrapperOwner[pc.owner] {
			continue
		}
		fact := pc.fact
		if s.ids.symbols[pc.owner] {
			fact.Symbol = &FactSymbol{QualifiedName: graph.ShortName(pc.owner), Usr: pc.owner}
		}
		if !s.push(fact) {
			continue
		}
		if fact.Symbol == nil {
			s.missingUsrs++
		}
		if pc.res.unresolvedBase && !fact.Dynamic {
			s.unresolved++
		}
		if pc.res.ambiguousJoin {
			s.ambiguous++
		}
		if dynamicish && !pc.fromWrapper && (pc.res.param || pc.methodParam) {
			s.undeclared[pc.owner] = true
		}
	}
}

// push는 같은 사실을 한 번만 담는다. 새로 담았으면 참이다.
func (s *clientScan) push(fact RouteCallFact) bool {
	data, err := json.Marshal(fact)
	if err != nil {
		return false
	}
	key := string(data)
	if s.seen[key] {
		return false
	}
	s.seen[key] = true
	s.finalFacts = append(s.finalFacts, fact)
	return true
}

// document는 문서를 조립한다. 사실은 위치·동사·템플릿 순으로 정렬한다.
func (s *clientScan) document(opts ClientRouteOptions, toolVersion string) *ClientRouteDocument {
	sortRouteCalls(s.finalFacts)
	doc := &ClientRouteDocument{
		Format: "bridge-facts", Version: 1, Tool: BridgeFactsTool{Name: "gartograph", Version: toolVersion},
		GeneratedAt: factsTimestamp(opts.GeneratedAt), Platform: "go", Target: "http", Project: s.root,
		Service: opts.Service, Roles: []string{"client"}, SourceSets: map[string]string{"tests": "excluded"},
		Facts: s.finalFacts,
	}
	if doc.Facts == nil {
		doc.Facts = []RouteCallFact{}
	}
	if !s.latest.IsZero() {
		doc.SourceModifiedAt = bridgeTimestamp(s.latest)
	}
	doc.Limitations = s.limitations()
	return doc
}

// sortRouteCalls는 결정적 순서로 정렬한다.
func sortRouteCalls(facts []RouteCallFact) {
	sort.SliceStable(facts, func(i, j int) bool {
		a, b := facts[i], facts[j]
		if a.Location.Path != b.Location.Path {
			return a.Location.Path < b.Location.Path
		}
		if a.Location.Line != b.Location.Line {
			return a.Location.Line < b.Location.Line
		}
		if a.Location.Column != b.Location.Column {
			return a.Location.Column < b.Location.Column
		}
		ka, _ := json.Marshal(a)
		kb, _ := json.Marshal(b)
		return string(ka) < string(kb)
	})
}

// limitations는 실제로 센 호출 측 공백만 결정적 순서로 낸다. 스코프는 내지 않는다 — 호출 측 공백이
// 가릴 수 있는 요청의 상한을 증명할 수 없어서다(스코프 없는 한계는 문서 전체 효과).
func (s *clientScan) limitations() []string {
	out := []string{}
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if s.loadErrors > 0 {
		add("route-call-coverage: %d package load or parse error(s); HTTP calls there are not reported", s.loadErrors)
	}
	if s.unscanned != "" {
		add("route-call-coverage: no package of the module was scanned for the patterns (%s); HTTP calls were not harvested", s.unscanned)
	}
	if len(s.unsupported) > 0 {
		paths := sortedKeys(s.unsupported)
		n := 0
		for _, p := range paths {
			n += s.unsupported[p]
		}
		add("route-call-coverage: %d package import(s) of HTTP client libraries gartograph does not harvest (%s); their calls are not reported",
			n, strings.Join(paths, ", "))
	}
	if len(s.unmodelled) > 0 {
		kinds := sortedKeys(s.unmodelled)
		n := 0
		for _, k := range kinds {
			n += s.unmodelled[k]
		}
		add("route-call-coverage: %d request(s) built in ways gartograph does not model (%s); they are not reported",
			n, strings.Join(kinds, ", "))
	}
	if s.valueUses > 0 {
		add("route-call-coverage: %d use(s) of an HTTP request function as a value that could not be followed to its calls; those requests are not reported", s.valueUses)
	}
	if s.flow.capped {
		add("route-call-coverage: client value propagation stopped at its step limit; calls on the unfinished clients carry pathAnchor \"base\"")
	}
	if s.unresolved > 0 {
		add("unresolved-base-url: %d route-call fact(s) join a base URL that could not be resolved statically; they carry pathAnchor \"base\"", s.unresolved)
	}
	if s.ambiguous > 0 {
		add("ambiguous-base-join: %d call(s) append a path without a leading \"/\" to an unresolved base URL; they are dynamic", s.ambiguous)
	}
	if s.rewrites > 0 {
		add("url-rewrite-interceptors: %d assignment(s) rewrite a built request's method, host, or path (net/http Request.URL/Method, directly or through an alias or helper, or resty Request.URL/Method); those requests may reach other routes", s.rewrites)
	}
	for _, w := range s.wrappers {
		switch {
		case !w.found:
			add("http-wrapper-unresolved: wrappers[%d] (%s %s) matches no Go declaration; check owner and name", w.index, w.decl.Owner, w.decl.Name)
		case w.calls == 0:
			add("http-wrapper-unresolved: wrappers[%d] (%s %s) has no call site in the scanned packages", w.index, w.decl.Owner, w.decl.Name)
		case w.unbound > 0:
			add("http-wrapper-unresolved: wrappers[%d] (%s %s) has %d call site(s) where pathArg could not be bound; check its index or label (Go labels are parameter names)",
				w.index, w.decl.Owner, w.decl.Name, w.unbound)
		}
	}
	if len(s.undeclared) > 0 {
		add("http-wrapper-undeclared: %d function(s) pass a parameter through to a request URL or method; declare them in an http-wrappers file (language \"go\") to report their call sites", len(s.undeclared))
	}
	if s.missingUsrs > 0 {
		add("missing-route-usrs: %d route-call fact(s) have no enclosing symbol in the impact graph; they carry no symbol", s.missingUsrs)
	}
	return out
}
