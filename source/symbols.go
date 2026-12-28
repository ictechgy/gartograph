// 심볼·타입 레벨 수확.
//
// go/packages의 타입 정보와 AST를 순회해 심볼 정점과 call/implements/
// embeds/references/contains 간선을 만든다. 인터페이스 메서드 호출은
// CHA(Class Hierarchy Analysis)로 모든 구현체에 간선을 긋는다 —
// 과대 근사는 "살아 있다" 쪽으로만 기울어져 dead 오탐을 막는다.
package source

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ictechgy/gartograph/graph"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
)

// harvester는 한 번의 심볼 수확 동안 공유되는 상태다.
type harvester struct {
	doc      *graph.Document
	vertices map[string]bool     // 존재 확인 — 없는 정점으로의 간선은 금지
	edgeIdx  map[string]int      // (from,to,kind) → doc.Edges 인덱스 — 지점 병합용
	roots    map[string]bool     // 보존 루트 중복 억제
	impls    map[string][]string // 인터페이스 메서드 ID → 구현 메서드 ID들
	// fieldIDs는 struct 필드 객체 → 그 선언을 공유하는 필드 정점 ID들이다(참조 간선 해석용). 보통 하나지만
	// 다른 struct 타입으로 정의한 타입(type T2 T1)은 밑 struct의 필드 객체를 그대로 공유하고, 제네릭 인스턴스로
	// 정의한 타입(type H G[int])은 같은 패키지의 G[int] 사용과 인스턴스 필드 객체를 공유한다.
	fieldIDs map[types.Object][]string
	extRefs  int // 모듈 밖 심볼 참조 수
	noTypes  int // 타입 정보 없는 패키지 수
	linkname int // 모듈 심볼로 해석하지 못한 //go:linkname 지시문 수
	// linknameUnmodeled는 함수·변수 정점이 없는 레벨(type 등)이라 잇지 않은 //go:linkname 지시문 수다.
	linknameUnmodeled int
	// asmFiles는 이미 읽은 어셈블리 파일이고 asmUnread는 읽지 못한 수다(assemblyEdges).
	asmFiles  map[string]bool
	asmUnread int
	// asmUnresolved는 어셈블리에서 대상을 풀지 못한 호출·분기 수다.
	asmUnresolved int
	// moduleRefs는 정점이 없는 모듈 심볼 참조 수다 — type 레벨의 함수·메서드·변수·상수·필드, --pattern 밖이거나
	// exclude에 걸린 모듈 패키지의 심볼. 모듈 밖 참조와 섞어 세면 "outside the module"이 거짓 문장이 된다.
	moduleRefs int
	// mainPkgs는 적재한 패키지 중 주 모듈(go.work면 워크스페이스 모듈)의 PkgPath다 — 수확하지 않은(--pattern 밖·
	// exclude) 모듈 패키지도 담는다. 생략한 참조를 모듈 안·밖으로 가르는 기준이다(modulePkgs는 수확한 패키지만이다).
	mainPkgs map[string]bool
	// reflectPkgs는 reflect를 import하는 패키지의 PkgPath다 — 테스트 변형이 원 패키지와 같은
	// 패키지를 다시 싣으므로 수가 아니라 집합으로 센다.
	reflectPkgs map[string]bool
	// baseFiles는 테스트 변형이 아닌 패키지가 파싱한 파일이다. 테스트 변형("p [p.test]")은 원
	// 패키지 파일을 _test.go와 함께 다시 담아 같은 생략 참조·지시문을 한 번 더 만난다 — 간선은
	// key로 합쳐지지만 limitation 수치는 두 번 세게 된다. revisit은 지금 훑는 파일이 그런 재방문인지다.
	baseFiles map[string]bool
	revisit   bool
	// packageIDs는 수확 전부터 있던 패키지 정점 ID다 — 심볼 ID가 이와 겹치면
	// disambiguate가 접미사를 붙인다(h.id).
	packageIDs map[string]bool
	// concrete는 모듈의 구체 명명 타입과 그 포인터 메서드 집합이다 — 제네릭 인터페이스 인스턴스
	// 호출의 구현자를 호출 지점에서 찾는 재료. 이름 없는 struct·함수 안 타입·제네릭 인스턴스(observedConcrete)도
	// 담는다. instanceImpls는 그 결과 캐시(인터페이스 타입 → 메서드 Id → 구현 ID들)다. 열쇠는 철자가 아니라 타입
	// 동일성이다 — 두 패키지의 interface{ M(); seal() }은 철자가 같아도 seal이 다른 메서드라 구현자가 다르다.
	concrete      []concreteType
	instanceImpls typeutil.Map
	// initRoots는 초기화 루트 정점 ID → doc.Vertices 인덱스다(위치 갱신용).
	initRoots      map[string]int
	generatedFiles map[string]bool // 파일 → 생성 파일 여부 캐시
	// loadedFiles는 수확하는 패키지가 실제로 로드한 파일이다 — isGenerated는 이 파일만 연다.
	// 위치의 파일 이름은 //line 지시문이 아무 경로로나 바꿀 수 있어, 그대로 열면 분석 대상이
	// FIFO(무한 대기)·장치·루트 밖 파일을 읽게 만들 수 있다.
	loadedFiles map[string]bool
	// spell은 fields·methods·typeSet·satisfies의 정규 표기 변환기다(메모·상한·축약).
	// abbreviated는 축약 표기가 든 채 문서에 실린 사실 항목 수다 — 표기는 테스트 변형의 재방문이나
	// 아무도 만족하지 않는 이름 없는 인터페이스에서도 만들어지므로, 만들 때가 아니라 실을 때 센다.
	spell       *typeSpeller
	abbreviated int
	// vertexOnly는 정점 집합만 쓰는 수확(usrDocument)이다. 구조 간선·외부 디스패치·CHA 팬아웃을 건너뛰고 간선을
	// 기록하지 않는다. 정점을 만드는 판정(init·pkg._·필드)은 vertices·fieldIDs만 보고 간선과 무관해 정점 집합은 같다.
	vertexOnly bool
	// modulePkgs는 수확하는 모듈 패키지의 PkgPath다. 패키지 스코프에 이름이 없는 모듈 인터페이스
	// (단언·type switch의 리터럴, 함수 안 선언, 이름 없는 제약)의 메서드는 정점이 없지만 호출 지점이
	// 모듈 안에 보이므로, 모듈 밖 인터페이스(satisfies 규칙)와 갈라 CHA로 퍼뜨리는 기준이다.
	modulePkgs map[string]bool
	// moduleTypes는 모듈 패키지의 PkgPath → 타입 패키지다 — //go:linkname 대상 이름을 정점으로 푼다.
	moduleTypes map[string]*types.Package
}

// harvestSymbols는 in-module 패키지의 선언을 순회해 심볼/타입 정점과
// 간선을 doc에 추가한다. level이 type이면 타입과 타입 간 관계만,
// symbol이면 함수·변수·상수와 호출·참조까지 수확한다.
// vertexOnly면 정점만 만든다 — 몸체 순회는 init·pkg._ 정점을 만들어서 그대로 돌고, 간선 전용 단계는 건너뛴다.
func harvestSymbols(doc *graph.Document, internal []*packages.Package, level graph.Level, vertexOnly bool) {
	h := &harvester{
		doc:      doc,
		vertices: make(map[string]bool),
		edgeIdx:  make(map[string]int),
		roots:    make(map[string]bool),
		impls:    make(map[string][]string),
		fieldIDs: make(map[types.Object][]string),

		packageIDs: make(map[string]bool),

		initRoots:      make(map[string]int),
		generatedFiles: make(map[string]bool),
		loadedFiles:    loadedFileSet(internal),
		reflectPkgs:    make(map[string]bool),
		baseFiles:      baseSyntaxFiles(internal),
		spell:          newTypeSpeller(),
		vertexOnly:     vertexOnly,
		modulePkgs:     packagePathSet(internal),
		mainPkgs:       mainModulePackages(internal),
		moduleTypes:    moduleTypesByPath(internal),
		asmFiles:       make(map[string]bool),
	}
	for _, v := range doc.Vertices {
		h.vertices[v.ID] = true
		if v.Kind == graph.KindPackage {
			h.packageIDs[v.ID] = true
		}
	}
	wantSymbols := level == graph.LevelSymbol
	doc.InterfaceMethodSets = true     // fillTypeShape가 type 레벨부터 인터페이스 Methods를 채운다
	doc.InitializerRoots = wantSymbols // specEdges가 심볼 레벨에서 pkg._를 수확한다
	doc.InterfaceTypeSets = true       // fillTypeShape가 인터페이스 TypeSet도 채운다
	doc.DispatchEvidence = wantSymbols // CHA 팬아웃(candidateEdge)은 심볼 레벨에서만 생긴다
	// 정점 없는 모듈 인터페이스 메서드의 팬아웃(unnamedModuleMethod)도 심볼 레벨 몸체 순회에서 생긴다.
	doc.ModuleLocalDispatch = wantSymbols
	doc.AliasShapes = true          // fillUnderlyingShape가 채운다
	doc.PointeeShapes = true        // fillPointerShape가 채운다
	doc.Comparability = true        // fillTypeShape가 채운다
	doc.APIShapes = true            // fillTypeShape·addSymbolVertices·methodVertex가 채운다
	doc.FieldTypeRefs = wantSymbols // 필드 정점은 심볼 레벨에만 있다

	h.addSymbolVertices(internal, wantSymbols)
	if wantSymbols {
		h.fillFieldTypeRefs(internal)
	}
	// 구조 간선(embeds·implements, 구체 타입 × 인터페이스 판정)과 외부 디스패치 사실(satisfies)은 정점을 만들지 않는다.
	if !vertexOnly {
		h.addStructuralEdges(internal)
	}
	h.addBodyEdges(internal, wantSymbols)
	if wantSymbols && !vertexOnly {
		h.markExternalDispatch(internal)
	}

	// limitation은 실제로 세어서 만든다.
	if h.noTypes > 0 {
		doc.Limitation(fmt.Sprintf(
			"%d packages had no type information; their symbol edges are missing", h.noTypes))
	}
	if h.extRefs > 0 {
		doc.Limitation(fmt.Sprintf(
			"%d references to symbols outside the module were omitted", h.extRefs))
	}
	if h.moduleRefs > 0 {
		doc.Limitation(fmt.Sprintf(
			"%d references to module symbols that have no vertex in this document were omitted "+
				"(functions, methods, variables, constants, and fields are vertices only at symbol level, and "+
				"packages outside --pattern or matched by exclude have no symbol vertices)", h.moduleRefs))
	}
	if len(h.reflectPkgs) > 0 {
		doc.Limitation(fmt.Sprintf(
			"%d packages import reflect; reflection-based dispatch is not resolved", len(h.reflectPkgs)))
	}
	if h.linkname > 0 {
		doc.Limitation(fmt.Sprintf(
			"%d //go:linkname directives could not be tied to package-level module symbols "+
				"(method targets, unknown names); their targets may appear unreachable", h.linkname))
	}
	if h.asmUnread > 0 {
		doc.Limitation(fmt.Sprintf("%d Go assembly files could not be read; functions called only from them "+
			"may appear unreachable", h.asmUnread))
	}
	if h.asmUnresolved > 0 {
		doc.Limitation(fmt.Sprintf("%d Go assembly calls or jumps have targets that could not be resolved (registers, memory, macros, unreadable or endlessly nested headers); "+
			"functions reached only that way may appear unreachable", h.asmUnresolved))
	}
	if h.linknameUnmodeled > 0 {
		doc.Limitation(fmt.Sprintf(
			"%d //go:linkname directives bind functions or variables, which are not vertices at %s level; "+
				"harvest at symbol level to see those bindings", h.linknameUnmodeled, level))
	}
	if h.abbreviated > 0 {
		doc.Limitation(fmt.Sprintf("%d fields/methods/typeSet/promoted/methodSet/satisfies/signature/underlying/pointee entries abbreviate a type spelling "+
			"over %d bytes as its first %d bytes followed by %s and a structural hash",
			h.abbreviated, maxSpellingBytes, abbreviationPrefixBytes, graph.SpellingDigestMarker))
	}
	doc.Level = level
}

// addSymbolVertices는 패키지 스코프의 선언을 정점으로 만든다.
// init은 스코프에 들어가지 않아 별도로 decl 순회에서 만든다.
func (h *harvester) addSymbolVertices(internal []*packages.Package, wantSymbols bool) {
	for _, p := range internal {
		if p.Types == nil {
			h.noTypes++
			continue
		}
		if p.Imports["reflect"] != nil && !isTestMain(p) {
			h.reflectPkgs[p.PkgPath] = true
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			obj := scope.Lookup(name)
			kind, ok := kindOf(obj)
			if !ok {
				continue
			}
			if !wantSymbols && kind != graph.KindType {
				continue
			}
			id := h.id(obj)
			v := graph.Vertex{
				ID:       id,
				Kind:     kind,
				Name:     name,
				Package:  p.PkgPath,
				Position: position(p, obj.Pos()),
				Exported: obj.Exported(),
			}
			// 이미 실린 정점(테스트 변형의 재방문)은 h.vertex가 버리므로 형태를 다시 펴지 않는다 —
			// 축약 수도 문서에 실리는 항목만 센다.
			if !h.vertices[id] {
				if tn, isType := obj.(*types.TypeName); isType {
					h.abbreviated += h.spell.fillTypeShape(&v, tn)
				}
				h.sign(&v, obj)
			}
			if cn, isConst := obj.(*types.Const); isConst {
				v.Value = cn.Val().ExactString()
			}
			h.vertex(v)
			// contains는 소유 관계라 사용 지점이 없다 — 정점 자체의
			// position이 그 사실을 이미 담는다.
			h.edge(p.PkgPath, id, graph.EdgeContains, nil)
			if _, isFunc := obj.(*types.Func); isFunc && name == "main" && p.Name == "main" {
				h.root(id)
			}
			if tn, isType := obj.(*types.TypeName); isType && wantSymbols {
				h.methodVertices(tn, p)
				h.fieldVertices(tn, p)
			}
		}
	}
}

// fillTypeShape는 타입 정점에 형태 정보를 채운다 — 인터페이스 여부와
// struct 필드 목록은 diff의 breaking 분류 재료다.
// 모듈 안에 구현체가 없는 인터페이스도 표시해야 "메서드 추가 = 구현자
// 파괴"를 소비자가 알 수 있다. 축약 표기가 든 항목 수를 돌려준다.
func (s *typeSpeller) fillTypeShape(v *graph.Vertex, tn *types.TypeName) int {
	var methods int
	v.MethodSet, methods = s.methodSet(tn)
	v.NotComparable = !comparableValues(tn.Type())
	return methods + s.fillUnderlyingShape(v, tn)
}

// fillUnderlyingShape는 밑 타입이 인터페이스나 struct일 때의 형태와, 표기가 이름만 적는 밑 타입을 채운다. 별칭에도 채운다 —
// `type T = inner`의 필드와 메서드는 비공개 inner의 정점에서는 공개 계약으로 비교되지 않는다.
func (s *typeSpeller) fillUnderlyingShape(v *graph.Vertex, tn *types.TypeName) int {
	v.Alias = tn.IsAlias()
	t := types.Unalias(tn.Type())
	switch u := t.Underlying().(type) {
	case *types.Interface:
		var methods, elements int
		v.Interface = true
		v.Methods, methods = s.interfaceMethods(u)
		v.TypeSet, elements = s.interfaceTypeSet(u)
		return methods + elements
	case *types.Struct:
		var fields, promoted int
		v.Struct = true
		v.Fields, fields = s.structFields(u)
		for i := range u.NumFields() {
			if f := u.Field(i); f.Embedded() {
				v.Embedded = append(v.Embedded, f.Name())
			}
		}
		v.Promoted, promoted = s.promotedMembers(t, u)
		return fields + promoted
	case *types.Pointer:
		return s.fillPointerShape(v, t, u)
	default:
		if _, named := t.(*types.Named); !named || !v.Alias {
			return 0 // 표기가 밑 타입을 이미 적었다
		}
		var abbr bool
		if v.Underlying, abbr = s.canonicalType(u); abbr {
			return 1
		}
		return 0
	}
}

// interfaceMethods는 인터페이스의 전체 메서드 집합(임베드 포함)을 정렬된 항목으로
// 적는다. 항목 형식은 이름 없는 인터페이스의 이름과 같은 methodEntry다. 축약 항목 수도 돌려준다.
func (s *typeSpeller) interfaceMethods(iface *types.Interface) ([]string, int) {
	out := make([]string, iface.NumMethods())
	abbreviated := 0
	for i := range out {
		var abbr bool
		if out[i], abbr = s.methodEntry(iface.Method(i)); abbr {
			abbreviated++
		}
	}
	sort.Strings(out)
	return out, abbreviated
}

// interfaceTypeSet은 제약 인터페이스의 실효 타입 원소를 정렬된 항목으로 적는다 — 원소마다
// 한 항목이고 항목들은 교집합이다. 임베드한 인터페이스(이름 있는 제약·비공개 포함)는 그
// 원소를 펼쳐 합친다(flattenElements) — 공개 제약이 비공개 제약을 임베드하면 그쪽 변경도
// 공개 계약의 변경이고, interface{ cmp.Ordered }로 바꾸는 동치 리팩터가 거짓 변경이 되지
// 않는다. 유니언은 항을 정렬해 " | "로 잇고, 인터페이스 항은 펼친다(unionEntry). comparable은
// 특수 항목으로 남기고, 메서드만 있는 임베드(error 등)는 원소가 없다. 원소가 없으면 nil.
// 축약 표기가 든 항목 수도 돌려준다(중복을 없앤 뒤의 항목 기준).
func (s *typeSpeller) interfaceTypeSet(iface *types.Interface) ([]string, int) {
	var out []string
	abbreviated := map[string]bool{}
	for _, et := range flattenElements(iface) {
		entry, abbr := s.typeSetEntry(et)
		out = append(out, entry)
		if abbr {
			abbreviated[entry] = true
		}
	}
	sort.Strings(out)
	return slices.Compact(out), len(abbreviated)
}

// typeSetEntry는 타입 원소 하나의 typeSet 항목과 그것이 축약 표기를 담았는지다.
func (s *typeSpeller) typeSetEntry(et types.Type) (string, bool) {
	switch {
	case isComparable(et):
		return "comparable", false
	case isUnion(et):
		return s.unionEntry(et.(*types.Union))
	}
	return s.canonicalType(et)
}

// flattenElements는 인터페이스의 타입 원소를 임베드 사슬까지 펼친다 — 임베드한 인터페이스는
// 그 원소로 대체되고, 유니언·comparable·비인터페이스 타입만 남는다. 명시적 스택과 방문 집합을
// 쓴다 — 재귀는 cycles 자기 분석에 걸리고, 오류 패키지의 순환 임베드에서 멈춰야 한다.
func flattenElements(iface *types.Interface) []types.Type {
	var out []types.Type
	seen := map[*types.Interface]bool{iface: true}
	stack := embeddedElements(iface)
	for len(stack) > 0 {
		et := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		inner, ok := et.Underlying().(*types.Interface)
		if isComparable(et) || isUnion(et) || !ok {
			out = append(out, et)
			continue
		}
		if !seen[inner] {
			seen[inner] = true
			stack = append(stack, embeddedElements(inner)...)
		}
	}
	return out
}

// embeddedElements는 인터페이스의 명시적 임베드 원소들이다.
func embeddedElements(iface *types.Interface) []types.Type {
	out := make([]types.Type, iface.NumEmbeddeds())
	for i := range out {
		out[i] = types.Unalias(iface.EmbeddedType(i))
	}
	return out
}

// isComparable은 universe comparable인지 본다.
func isComparable(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() == nil && n.Obj().Name() == "comparable"
}

// isUnion은 유니언 원소인지 본다.
func isUnion(t types.Type) bool {
	_, ok := t.(*types.Union)
	return ok
}

// unionEntry는 유니언의 항을 정규 표기로 정렬해 잇는다. 인터페이스 항(signed | float,
// interface{ int } 같은 틸드 없는 단일 항, interface{ signed } 같은 사슬)은 펼친 원소가
// 하나(comparable 제외)면 그 원소의 항으로 바꾼다 — 이름 있는 제약의 변경이 그것을 항으로
// 쓰는 공개 제약의 변경으로 보이게. 여러 원소(교집합)인 인터페이스 항은 유니언 항으로 펼칠
// 수 없어 이름을 남긴다. 이미 펼친 인터페이스는 다시 펼치지 않는다(expandOnce) — 결과가 정렬·중복
// 제거된 항 집합이라 같고, `U1 interface{ U0 | U0 }` 같은 사슬이 깊이마다 항을 두 배로 늘리지
// 않는다(순환 임베드도 여기서 끝난다). 이은 항목에도 상한을 건다 — 항 하나하나가 상한 아래여도 항을
// 이으면(유니언은 100항까지, 인터페이스 항을 펼치면 더) 상한의 몇 배가 되므로, 서로 다른 항을 이은
// 길이가 maxSpellingBytes를 넘으면 항목 전체를 축약한다(abbreviateUnion). 두 번째 값은 축약 표기가
// 들었는지다.
func (s *typeSpeller) unionEntry(u *types.Union) (string, bool) {
	terms := s.distinctTerms(flattenUnion(u))
	if s.unionSize(terms) > maxSpellingBytes {
		return s.abbreviateUnion(terms), true
	}
	return s.joinUnion(terms)
}

// flattenUnion은 유니언의 항을 인터페이스 항까지 펼친 목록이다(expandOnce — 같은 인터페이스는 한 번).
func flattenUnion(u *types.Union) []*types.Term {
	var out []*types.Term
	expanded := map[*types.Interface]bool{}
	stack := unionTerms(u)
	for len(stack) > 0 {
		term := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if more, ok := expandOnce(term.Type(), expanded); ok {
			stack = append(stack, more...)
			continue
		}
		out = append(out, term)
	}
	return out
}

// joinUnion은 상한 아래 유니언의 항 표기를 정렬해 " | "로 잇는다. 두 번째 값은 상한을 넘어 축약한 항이
// 있는지다.
func (s *typeSpeller) joinUnion(terms []*types.Term) (string, bool) {
	texts := make([]string, len(terms))
	abbreviated := false
	for i, term := range terms {
		var abbr bool
		texts[i], abbr = s.termString(term)
		abbreviated = abbreviated || abbr
	}
	sort.Strings(texts)
	return strings.Join(slices.Compact(texts), " | "), abbreviated
}

// expandOnce는 인터페이스 항을 펼친다(expandInterfaceTerm). 이 유니언에서 이미 펼친 인터페이스면
// 더할 항 없이 참이다 — 같은 항을 다시 더할 뿐이다. 펼침은 밑 인터페이스에만 달려 있어 그것으로
// 가린다(같은 인터페이스를 가리키는 두 이름도 한 번).
func expandOnce(t types.Type, expanded map[*types.Interface]bool) ([]*types.Term, bool) {
	iface, _ := types.Unalias(t).Underlying().(*types.Interface)
	if iface != nil && expanded[iface] {
		return nil, true
	}
	terms, ok := expandInterfaceTerm(t)
	if ok {
		expanded[iface] = true
	}
	return terms, ok
}

// unionTerms는 유니언의 항 목록이다.
func unionTerms(u *types.Union) []*types.Term {
	out := make([]*types.Term, u.Len())
	for i := range out {
		out[i] = u.Term(i)
	}
	return out
}

// expandInterfaceTerm은 인터페이스 항을 펼친 원소가 하나(comparable 제외)면 그 항들을
// 돌려준다 — 유니언이면 그 항, 비인터페이스 타입이면 틸드 없는 항 하나.
func expandInterfaceTerm(t types.Type) ([]*types.Term, bool) {
	iface, ok := types.Unalias(t).Underlying().(*types.Interface)
	if !ok || iface.NumMethods() != 0 {
		return nil, false
	}
	els := flattenElements(iface)
	if len(els) != 1 || isComparable(els[0]) {
		return nil, false
	}
	if u, ok := els[0].(*types.Union); ok {
		return unionTerms(u), true
	}
	return []*types.Term{types.NewTerm(false, els[0])}, true
}

// termString은 유니언 항 하나의 정규 표기다(~ 포함). 두 번째 값은 축약했는지다.
func (s *typeSpeller) termString(term *types.Term) (string, bool) {
	text, abbreviated := s.canonicalType(term.Type())
	if term.Tilde() {
		return "~" + text, abbreviated
	}
	return text, abbreviated
}

// structFields는 struct의 필드를 "name:Type" 형태로 선언 순서대로 적는다.
// unkeyed composite literal은 필드 목록·순서·타입이 계약이라 이 셋이
// 곧 호환성 판정의 단위다. 타입은 정규 표기(canonicalType)다 — 경로로 한정해
// 같은 이름의 다른 타입을 섞지 않고, 별칭·byte 표기 차이로 거짓 변경을 내지 않는다.
// 축약은 타입 부분에만 걸려 "name:"은 남는다. 축약 항목 수도 돌려준다.
func (s *typeSpeller) structFields(st *types.Struct) ([]string, int) {
	out := make([]string, st.NumFields())
	abbreviated := 0
	for i := range out {
		f := st.Field(i)
		typ, abbr := s.canonicalType(f.Type())
		out[i] = f.Name() + ":" + typ
		if abbr {
			abbreviated++
		}
	}
	return out, abbreviated
}

// methodVertices는 명명 타입의 메서드를 정점으로 만든다.
// 인터페이스는 선언된 메서드만, 구체 타입은 포인터 메서드 집합(값+포인터
// 리시버 통합)을 쓴다 — 둘이 다른 메서드 집합을 보면 implements가 갈라진다.
func (h *harvester) methodVertices(tn *types.TypeName, p *packages.Package) {
	named, ok := tn.Type().(*types.Named)
	if !ok {
		return
	}
	if iface, ok := named.Underlying().(*types.Interface); ok {
		for i := 0; i < iface.NumExplicitMethods(); i++ {
			h.methodVertex(iface.ExplicitMethod(i), p.Fset)
		}
		return
	}
	ms := types.NewMethodSet(types.NewPointer(named))
	for i := 0; i < ms.Len(); i++ {
		if f, ok := ms.At(i).Obj().(*types.Func); ok {
			h.methodVertex(f, p.Fset)
		}
	}
}

// methodVertex는 메서드 정점 하나를 만든다.
// 승격 메서드는 선언한 타입 아래의 ID를 갖는다 — "pkg.(Embedded).M"이 진짜 선언이다.
// 모듈 밖 타입의 메서드는 정점으로 만들지 않는다 — 외부 심볼은 정점이 없다.
func (h *harvester) methodVertex(f *types.Func, fset *token.FileSet) {
	// 패키지 정점이 있는지가 아니라 수확한 모듈 패키지인지로 가른다 — --deps는 외부 패키지에도 정점을 만들어,
	// 임베드한 sync.Mutex의 TryLock이 정리할 수 없는 dead 후보가 된다.
	if f.Pkg() == nil || !h.modulePkgs[f.Pkg().Path()] {
		return
	}
	id := h.id(f)
	if !h.vertices[id] {
		v := graph.Vertex{
			ID:       id,
			Kind:     graph.KindMethod,
			Name:     f.Name(),
			Package:  f.Pkg().Path(),
			Position: positionAt(fset, f.Pos()),
			Exported: f.Exported(),
		}
		// 제네릭 인스턴스를 임베드하면 인스턴스 메서드가 온다 — 서명은 선언(원형)의 것이어야 임베드하는 쪽에
		// 따라 달라지지 않는다.
		h.sign(&v, f.Origin())
		if recv := f.Signature().Recv(); recv != nil {
			_, v.PointerReceiver = types.Unalias(recv.Type()).(*types.Pointer)
		}
		h.vertex(v)
	}
	h.edge(f.Pkg().Path(), id, graph.EdgeContains, nil)
}

// fieldVertices는 struct 타입의 필드를 정점으로 만들고 fieldIDs에 심어 둔다.
// 메서드와 같은 멤버 단위라 ID는 "pkg.(T).F" 형태를 공유한다 — 소비자가
// 필드의 소유 타입을 ID에서 바로 읽는다. 임베드 필드도 필드다 — 승격 선택은
// go/types가 선언 필드로 해석해 주므로 정점은 선언 타입 아래에 둔다.
// type T2 T1은 T1의 필드 선언을 공유해 정점은 둘((T1).F·(T2).F, 위치는 같은 줄)이고
// 필드 객체 하나가 두 ID를 갖는다 — 예전에는 나중에 쓴 ID 하나만 남았다.
// 필드는 코드가 아니라 값을 담는 선언이라 나가는 간선을 만들지 않는다 —
// 도달성은 들어오는 references만으로 결정된다.
func (h *harvester) fieldVertices(tn *types.TypeName, p *packages.Package) {
	named, ok := tn.Type().(*types.Named)
	if !ok {
		return
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		id := fieldID(tn, f)
		if !slices.Contains(h.fieldIDs[f], id) {
			h.fieldIDs[f] = append(h.fieldIDs[f], id)
		}
		h.vertex(graph.Vertex{
			ID:       id,
			Kind:     graph.KindField,
			Name:     f.Name(),
			Package:  p.PkgPath,
			Position: positionAt(p.Fset, f.Pos()),
			Exported: f.Exported(),
			TagKeys:  structTagKeys(st.Tag(i)),
		})
		h.edge(p.PkgPath, id, graph.EdgeContains, nil)
	}
}

// structTagKeys는 struct tag에서 reflect.StructTag.Lookup이 찾는 키를 정렬해 돌려준다(공백으로 구분한
// key:"value" 쌍). 같은 키가 거듭되면 Lookup처럼 첫 쌍이 정하고, 값을 인용 해제할 수 없는 쌍은 Lookup처럼
// 그 키만 못 찾고 다음 쌍으로 넘어간다. 값이 정확히 "-"인 키는 뺀다 — encoding/json·yaml·xml·toml·bson·
// mapstructure·db 등이 함께 쓰는 "이 인코더는 필드를 건너뛴다" 표기라 그 키로는 읽히지 않는다("-,"는 이름이
// "-"인 필드라 남는다). 쌍 형식을 벗어난 곳에서는 reflect처럼 읽기를 멈춘다 — 그 뒤 키는 reflect로도 찾을 수 없다.
func structTagKeys(tag string) []string {
	if tag == "" {
		return nil
	}
	var keys []string
	seen := map[string]bool{}
	for tag != "" {
		tag = strings.TrimLeft(tag, " ")
		i := 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(tag) || tag[i] != ':' || tag[i+1] != '"' {
			break
		}
		name := tag[:i]
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			break
		}
		value, err := strconv.Unquote(tag[:i+1])
		tag = tag[i+1:]
		if !seen[name] && err == nil && value != "-" {
			keys = append(keys, name)
		}
		seen[name] = true
	}
	sort.Strings(keys)
	return keys
}

// fieldID는 struct 필드의 정점 ID를 만든다 — 메서드와 같은 멤버 형식이다.
func fieldID(tn *types.TypeName, f *types.Var) string {
	return tn.Pkg().Path() + ".(" + tn.Name() + ")." + f.Name()
}

// addStructuralEdges는 타입 간 구조적 관계(embeds, implements)를 긋는다.
// implements는 in-module 명명 타입 × 인터페이스의 전체 조합을 검사한다 —
// 누락된 만족 관계가 인터페이스 디스패치의 도달성을 끊기 때문이다.
func (h *harvester) addStructuralEdges(internal []*packages.Package) {
	var concrete []concreteType
	var ifaces []*types.Named
	for _, p := range internal {
		if p.Types == nil {
			continue
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}
			if _, isIface := named.Underlying().(*types.Interface); isIface {
				ifaces = append(ifaces, named)
			} else {
				concrete = append(concrete, newConcreteType(named))
			}
			h.revisit = h.revisits(p, tn.Pos())
			h.embedEdges(tn, named, p.Fset)
		}
	}
	h.revisit = false
	h.concrete = append(concrete, observedConcrete(internal)...)
	h.implementsEdges(h.concrete, ifaces)
}

// embedEdges는 구조체 임베드 필드와 인터페이스 임베드에서 embeds 간선을 긋는다.
// 구조체 필드는 선언 위치가 있고, 인터페이스 임베드는 타입 표현식이
// 하나의 지점을 이루지 않아 위치를 비워 둔다.
func (h *harvester) embedEdges(tn *types.TypeName, named *types.Named,
	fset *token.FileSet) {
	from := h.id(tn)
	switch u := named.Underlying().(type) {
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			f := u.Field(i)
			if !f.Embedded() {
				continue
			}
			if target := namedOf(f.Type()); target != nil {
				h.edge(from, h.id(target), graph.EdgeEmbeds,
					positionAt(fset, f.Pos()))
			}
		}
	case *types.Interface:
		for i := 0; i < u.NumEmbeddeds(); i++ {
			if target := namedOf(u.EmbeddedType(i)); target != nil {
				h.edge(from, h.id(target), graph.EdgeEmbeds, nil)
			}
		}
	}
}

// implementsEdges는 구체 타입이 인터페이스를 만족하면 implements 간선을 긋고,
// 인터페이스 메서드별 구현 메서드 목록을 impls에 쌓고, 구현에 쓰이는 임베드 필드를
// 승격 간선으로 잇는다(interfacePromotions).
// 포인터 메서드 집합으로 검사해 리시버 종류와 무관한 만족을 잡는다.
// 인터페이스 메서드 이름을 포인터 메서드 집합이 다 갖는 것은 엄격(Implements)·느슨(이름·모양)
// 판정 모두의 필요조건이라, 이름이 모자란 쌍은 판정하지 않는다 — 모든 쌍을 go/types로 판정하면
// 비용이 타입 수 × 인터페이스 수로 커져 큰 모노레포에서는 이 단계만 분 단위가 된다. 예외는
// go/types가 이름과 무관하게 참을 주는 타입이다(implementsAnything).
func (h *harvester) implementsEdges(concrete []concreteType, ifaces []*types.Named) {
	targets := implTargets(ifaces)
	recorded := make(map[implPair]bool)
	for _, t := range concrete {
		have := methodNameSet(t.mset)
		anything := implementsAnything(t.typ)
		for _, i := range targets {
			if !anything && !hasAllNames(have, i.names) {
				continue
			}
			match := t.match(i)
			if match == implNone {
				continue
			}
			// implements는 선언 위치가 아니라 타입 집합 계산의 산물이다 —
			// 지어낸 위치를 싣지 않는다. 후보는 후보로 적는다 — 확정으로 적으면 cycles가 없는 순환을 본다.
			if t.vertex != nil {
				h.addEdge(h.id(t.vertex), h.id(i.typ.(*types.Named).Obj()), graph.EdgeImplements, nil, match == implCandidate, false)
			}
			h.recordImpls(t.mset, i.iface, recorded)
			h.interfacePromotions(t.mset, i.iface)
		}
	}
}

// implTargets는 메서드가 있는 모듈 인터페이스를 판정 대상으로 모은다. 메서드가 없는 인터페이스는
// 디스패치할 구현 메서드가 없어 implements를 긋지 않는다.
func implTargets(ifaces []*types.Named) []implTarget {
	out := make([]implTarget, 0, len(ifaces))
	for _, i := range ifaces {
		if target, ok := newImplTarget(i); ok {
			out = append(out, target)
		}
	}
	return out
}

// implementsAnything은 go/types가 메서드와 무관하게 모든 인터페이스를 만족한다고 답하는 타입인지
// 본다. 밑 타입이 invalid(타입 오류 — type Bad undefined)이거나 invalid를 가리키는 포인터면
// Implements는 후속 오류를 막으려고 참을 준다. 이름 사전 필터는 이런 타입을 거르지 않는다 — 거르면
// 지금까지 긋던 implements·impls가 바뀐다. 그 간선을 없앨지는 출력 계약의 별도 결정이다.
func implementsAnything(t types.Type) bool {
	u := t.Underlying()
	if p, ok := u.(*types.Pointer); ok {
		u = p.Elem().Underlying()
	}
	return u == types.Typ[types.Invalid]
}

// implPair는 (인터페이스 메서드 ID, 구현 메서드 ID) 한 쌍이다 — impls 중복 방지 키.
type implPair struct{ iface, impl string }

// recordImpls는 인터페이스 메서드마다 구체 타입의 구현 메서드를 impls에 한 번만 넣는다. 같은 구현이
// 여러 경로로 다시 잡힌다 — 같은 임베드 구조체를 품은 여러 타입(승격 메서드), 같은 메서드를 담은
// 여러 인터페이스(J를 임베드한 I). 중복을 넣으면 호출 지점마다 같은 팬아웃을 되풀이하고, 모듈 밖
// 구현이면 외부 참조 수(limitation)를 부풀린다. 목록은 첫 등장 순서이고, 그 순서는 출력에 드러나지
// 않는다 — 팬아웃 간선과 위치는 문서 Sort가 정규화한다.
func (h *harvester) recordImpls(tset *types.MethodSet, iface *types.Interface, recorded map[implPair]bool) {
	for j := 0; j < iface.NumMethods(); j++ {
		// universe error.Error(임베드된 error에서 온 메서드)는 패키지가 없어 정점 ID를
		// 만들 수 없다 — 구현 메서드는 satisfies error로 살아난다.
		m := iface.Method(j)
		if m.Pkg() == nil {
			continue
		}
		sel := tset.Lookup(m.Pkg(), m.Name())
		if sel == nil {
			continue
		}
		fn, ok := sel.Obj().(*types.Func)
		if !ok || fn.Pkg() == nil {
			continue
		}
		pair := implPair{iface: h.id(m), impl: h.id(fn)}
		if !recorded[pair] {
			recorded[pair] = true
			h.impls[pair.iface] = append(h.impls[pair.iface], pair.impl)
		}
	}
}

// addBodyEdges는 선언 몸체를 순회해 call·references 간선을 긋는다.
// 간선의 출발점은 감싸는 선언이다 — 몸체가 없는 선언(타입 등)은 시그니처만 본다.
// 테스트 변형이 다시 담은 원 패키지 파일도 간선은 그대로 긋고 수치만 세지 않는다(revisit).
func (h *harvester) addBodyEdges(internal []*packages.Package, wantSymbols bool) {
	for _, p := range internal {
		if p.TypesInfo == nil {
			continue
		}
		for _, file := range p.Syntax {
			h.revisit = h.revisits(p, file.Pos())
			physical := p.Fset.PositionFor(file.Pos(), false).Filename
			logical := p.Fset.Position(file.Pos()).Filename
			if !h.revisit && (!h.isGenerated(physical) || (h.loadedFiles[logical] && !h.isGenerated(logical))) {
				if wantSymbols {
					h.linkname += h.linknames(p, file)
				} else {
					h.linknameUnmodeled += countLinknames(file) // 이을 함수·변수 정점이 이 레벨에 없다
				}
			}
			for _, decl := range file.Decls {
				h.declEdges(p, decl, wantSymbols)
			}
		}
	}
	h.revisit = false
	if wantSymbols {
		for _, p := range internal {
			h.assemblyEdges(p)
		}
	}
}

// revisits는 테스트 변형("p [p.test]")이 원 패키지가 이미 훑은 파일을 다시 훑는 중인지 본다.
// 변형이 아닌 패키지와, 원 패키지가 없는 변형의 파일(_test.go, 외부 테스트 패키지)은 늘 센다.
func (h *harvester) revisits(p *packages.Package, pos token.Pos) bool {
	if p.ID == p.PkgPath || p.Fset == nil {
		return false
	}
	f := p.Fset.File(pos)
	return f != nil && h.baseFiles[f.Name()]
}

// baseSyntaxFiles는 테스트 변형이 아닌 패키지(ID가 PkgPath와 같은 것)가 파싱한 파일 이름 집합이다 —
// revisits가 변형이 다시 담은 원 패키지 파일을 가려내는 기준이다. //line 지시문이 바꾼 위치가
// 아니라 실제 파일 이름(token.File.Name)을 쓴다.
func baseSyntaxFiles(internal []*packages.Package) map[string]bool {
	out := make(map[string]bool)
	for _, p := range internal {
		if p.ID != p.PkgPath || p.Fset == nil {
			continue
		}
		for _, file := range p.Syntax {
			if f := p.Fset.File(file.Pos()); f != nil {
				out[f.Name()] = true
			}
		}
	}
	return out
}

// isTestMain은 go test가 합성한 test main 패키지("p.test")인지 본다 — 자기 ID가 붙은 테스트
// 변형("p [p.test]"·"p_test [p.test]")을 import하는 main 패키지다. go 도구가 쓴 코드라 그
// import(reflect 등)를 사용자 코드의 사실로 세지 않는다.
func isTestMain(p *packages.Package) bool {
	if p.Name != "main" || !strings.HasSuffix(p.ID, ".test") {
		return false
	}
	suffix := " [" + p.ID + "]"
	for _, imp := range p.Imports {
		if strings.HasSuffix(imp.ID, suffix) {
			return true
		}
	}
	return false
}

// omitRef는 정점이 없어 긋지 못한 참조 하나를 limitation 수치에 센다 — 대상 패키지(pkgPath)가 주 모듈이면
// 정점 없는 모듈 심볼로, 아니면 모듈 밖 심볼로 센다. 테스트 변형이 원 패키지가 이미 센 파일을 다시 훑는
// 중이면(revisit) 세지 않는다.
func (h *harvester) omitRef(pkgPath string) {
	switch {
	case h.revisit:
	case h.mainPkgs[pkgPath]:
		h.moduleRefs++
	default:
		h.extRefs++
	}
}

// mainModulePackages는 수확 패키지에서 import로 닿는 패키지 중 주 모듈 소속(Module.Main)의 PkgPath 집합이다.
// 모듈 소속은 경로 접두사로 추론하지 않고 적재 사실을 쓴다 — 중첩 모듈은 접두사가 같아도 다른 모듈이다.
func mainModulePackages(internal []*packages.Package) map[string]bool {
	out := make(map[string]bool)
	for _, p := range walkImports(internal) {
		if p.Module != nil && p.Module.Main {
			out[p.PkgPath] = true
		}
	}
	return out
}

// idPackagePath는 심볼 정점 ID의 패키지 경로다(objectID의 역). 메서드("경로.(리시버).이름")는 ".(" 앞,
// 나머지("경로.이름")는 마지막 "." 앞이다 — 식별자와 충돌 접미사(#symbol)에는 '.'이, import 경로에는 '('가 올 수 없다.
func idPackagePath(id string) string {
	if i := strings.Index(id, ".("); i >= 0 {
		return id[:i]
	}
	if i := strings.LastIndex(id, "."); i >= 0 {
		return id[:i]
	}
	return id
}

// declEdges는 선언 하나의 몸체를 해당 정점의 간선으로 번역한다.
// ValueSpec은 여러 이름이 한 식을 공유할 수 있어 이름마다 같은 간선을 두되
// 중복 제거가 흡수한다 — 과대 근사가 누락보다 안전하다.
func (h *harvester) declEdges(p *packages.Package, decl ast.Decl, wantSymbols bool) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if !wantSymbols {
			return
		}
		obj, ok := p.TypesInfo.Defs[d.Name].(*types.Func)
		// 빈 함수(func _())는 부를 수 없어 본문이 실행되지 않는다 — 간선을 만들면
		// 빈 변수 루트 정점(pkg._)에 얹혀 죽은 코드를 살린다.
		if !ok || d.Name.Name == "_" {
			return
		}
		from := h.id(obj)
		// init은 스코프에 없어 정점이 아직 없다 — 여기서 만들고 루트로 둔다. 이름이 init인 메서드는 초기화
		// 함수가 아니다.
		if d.Recv == nil && d.Name.Name == "init" {
			h.vertex(graph.Vertex{
				ID:       from,
				Kind:     graph.KindFunc,
				Name:     "init",
				Package:  p.PkgPath,
				Position: position(p, d.Pos()),
			})
			h.edge(p.PkgPath, from, graph.EdgeContains, nil)
			h.root(from)
		}
		// Test*/Benchmark*/Example*/Fuzz*는 go test 러너만 호출한다 —
		// 그래프에 호출자가 없으므로 루트로 잡지 않으면 --tests 수확에서
		// 테스트 전부가 unreachable로 보고된다.
		if d.Recv == nil && isTestEntry(p, d) {
			h.root(from)
		}
		// //deadcode:keep·//gartograph:keep은 선언 옆에 "의도적으로
		// 남긴다"를 적는 표지다 — 루트 목록은 그래프 사실이라 문서에 남는다.
		// cgo //export와 //go:wasmexport는 그래프 밖(C·wasm 호스트)이 부르는 진입점이다.
		if keepMarked(d.Doc) || cgoExported(d) || wasmExported(d) {
			h.root(from)
		}
		h.sigTypeEdges(p, d.Type, from)
		h.inspect(p, d, from)
	case *ast.GenDecl:
		var repeated *ast.ValueSpec // 암시적으로 되풀이되는, 타입이나 값을 적은 마지막 상수 항목
		for _, spec := range d.Specs {
			h.specEdges(p, spec, d.Doc, wantSymbols)
			vs, ok := spec.(*ast.ValueSpec)
			switch {
			case !ok || d.Tok != token.CONST || !wantSymbols:
			case vs.Type != nil || len(vs.Values) > 0:
				repeated = vs
			case repeated != nil:
				h.repeatedConstEdges(p, vs, repeated)
			}
		}
	}
}

// blankVertex는 패키지 초기화 루트 정점(pkg._)을 만들고 보존 루트로 둔다. 빈 식별자
// var·const 선언과 호출을 실행하는 이름 있는 변수 초기화식(initializerEdges)이 이
// 정점을 공유한다. var _ = f()·var x = f()는 프로그램 초기화 때 실행되고
// var _ I = (*T)(nil)은 T·I를 쓴다 — 정점이 없으면 그 참조가 조용히 버려져
// 초기화식에서만 쓰는 심볼이 unreachable로 보고된다. 이름으로 구분할 수 없어
// init처럼 한 정점으로 모이고, 위치는 손으로 쓴 기여 선언이 있으면 그쪽이다(preferHandWritten).
func (h *harvester) blankVertex(p *packages.Package, name *ast.Ident) {
	id := p.PkgPath + "._"
	pos := position(p, name.Pos())
	if i, ok := h.initRoots[id]; ok {
		h.preferHandWritten(&h.doc.Vertices[i], pos)
		return
	}
	h.initRoots[id] = len(h.doc.Vertices)
	h.vertex(graph.Vertex{ID: id, Kind: graph.KindVar, Name: "_", Package: p.PkgPath, Position: pos})
	h.edge(p.PkgPath, id, graph.EdgeContains, nil)
	h.root(id)
}

// preferHandWritten은 합쳐진 초기화 루트의 위치를 손으로 쓴 선언 쪽으로 옮긴다.
// generated는 위치의 파일로 정해지므로(markGenerated), 생성 파일 선언이 먼저 보였다고
// 손으로 쓴 선언까지 모인 정점이 generated가 되면 안 된다 — 기여한 선언이 전부 생성
// 파일일 때만 generated다.
func (h *harvester) preferHandWritten(v *graph.Vertex, pos *graph.Position) {
	if v.Position != nil && pos != nil && h.isGenerated(v.Position.File) && !h.isGenerated(pos.File) {
		v.Position = pos
	}
}

// isGenerated는 파일이 생성 파일인지 캐시해 본다(markGenerated와 같은 판정).
// 로드한 파일이 아니면 열지 않고 false다 — //line이 가리킨 경로는 markGenerated도 판정하지
// 않아 그 위치의 정점은 어차피 generated가 아니므로, 두 판정이 같은 파일만 보게 된다.
func (h *harvester) isGenerated(file string) bool {
	if !h.loadedFiles[file] {
		return false
	}
	gen, ok := h.generatedFiles[file]
	if !ok {
		gen = isGeneratedFile(file)
		h.generatedFiles[file] = gen
	}
	return gen
}

// packagePathSet은 패키지들의 PkgPath 집합이다. 테스트 변형("p [p.test]")은 원 패키지와 같은
// PkgPath라 한 원소로 합쳐진다.
func packagePathSet(pkgs []*packages.Package) map[string]bool {
	out := make(map[string]bool, len(pkgs))
	for _, p := range pkgs {
		out[p.PkgPath] = true
	}
	return out
}

// loadedFileSet은 패키지들이 로드한 Go 파일 경로 집합이다. 고르는 기준(CompiledGoFiles, 비면
// GoFiles)이 markGenerated와 같다 — 생성 판정의 키가 두 곳에서 갈라지지 않게 한다.
func loadedFileSet(pkgs []*packages.Package) map[string]bool {
	out := make(map[string]bool)
	for _, p := range pkgs {
		for _, syntax := range p.Syntax {
			out[p.Fset.PositionFor(syntax.Pos(), false).Filename] = true
		}
		for _, file := range p.GoFiles {
			out[file] = true
		}
		files := p.CompiledGoFiles
		if len(files) == 0 {
			files = p.GoFiles
		}
		for _, f := range files {
			out[f] = true
		}
	}
	return out
}

// keepMarked는 주석 그룹에 keep 표지가 있는지 본다.
// "//deadcode:keep"은 go-fynx/deadcode의 관례, "//gartograph:keep"은
// 이 도구의 표지다 — 둘 다 받는다. CommentGroup.Text()는 지시문 형태
// 주석을 빼 버리므로 원문(c.Text)을 훑어야 한다.
// 표지는 줄 첫 토큰이어야 한다 — "// see the deadcode:keep convention"
// 같은 인용 문장까지 루트로 만들면 keep이 선언 의도가 아니라 우연이 된다.
func keepMarked(cg *ast.CommentGroup) bool {
	if cg == nil {
		return false
	}
	for _, c := range cg.List {
		for _, line := range strings.Split(c.Text, "\n") {
			line = strings.TrimSpace(line)
			line = strings.TrimPrefix(line, "//")
			line = strings.TrimPrefix(line, "/*")
			line = strings.TrimSuffix(line, "*/")
			if f := strings.Fields(line); len(f) > 0 &&
				(f[0] == "deadcode:keep" || f[0] == "gartograph:keep") {
				return true
			}
		}
	}
	return false
}

// specEdges는 선언 스펙을 순회한다.
// type 레벨에서는 TypeSpec만 처리해 타입 간 관계만 남긴다.
func (h *harvester) specEdges(p *packages.Package, spec ast.Spec,
	declDoc *ast.CommentGroup, wantSymbols bool) {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		obj, ok := p.TypesInfo.Defs[s.Name].(*types.TypeName)
		if !ok || s.Name.Name == "_" { // 빈 타입은 참조될 수 없다 — 빈 변수 루트에 얹지 않는다
			return
		}
		id := h.id(obj)
		if keepMarked(declDoc) || keepMarked(s.Doc) || keepMarked(s.Comment) {
			h.root(id)
		}
		if wantSymbols {
			h.keepStructFields(s, obj)
		}
		// 제약도 공개 계약이다 — type Box[T db.C]는 func F[T db.C]처럼 db를 드러낸다.
		if s.TypeParams != nil {
			for _, param := range s.TypeParams.List {
				h.sigTypeEdges(p, param.Type, id)
			}
		}
		h.sigTypeEdges(p, s.Type, id)
		h.inspect(p, s, id)
	case *ast.ValueSpec:
		if !wantSymbols {
			return
		}
		keep := keepMarked(declDoc) || keepMarked(s.Doc) || keepMarked(s.Comment)
		for _, name := range s.Names {
			obj := p.TypesInfo.Defs[name]
			if obj == nil {
				continue
			}
			id := h.id(obj)
			from := id
			if name.Name == "_" {
				from = h.blankSource(p, s, name)
			}
			if keep {
				h.root(id)
			}
			if s.Type != nil {
				h.sigTypeEdges(p, s.Type, from)
			}
			h.inspect(p, s, from)
		}
		h.initializerEdges(p, s)
	}
}

// repeatedConstEdges는 값을 적지 않은 상수 항목(`const ( none level = iota; low )`의 low)에, 되풀이하는 항목 source의 타입과
// 같은 자리의 식이 쓰는 참조를 긋는다. 빠뜨리면 low만 쓰는 프로그램에서 level과 그 메서드가 unreachable로 나온다. 식은 source
// 쪽 순회가 이미 읽었으므로 생략한 참조를 다시 세지 않는다. 빈 이름은 실행되는 것도 부를 것도 없어 긋지 않는다 — 그으면
// 초기화 루트가 생겨 쓰이지 않는 타입을 살린다.
func (h *harvester) repeatedConstEdges(p *packages.Package, s, source *ast.ValueSpec) {
	counted, module := h.extRefs, h.moduleRefs
	for i, name := range s.Names {
		obj := p.TypesInfo.Defs[name]
		if obj == nil || name.Name == "_" {
			continue
		}
		from := h.id(obj)
		if source.Type != nil {
			h.sigTypeEdges(p, source.Type, from)
			h.inspect(p, source.Type, from)
		}
		if i < len(source.Values) {
			h.inspect(p, source.Values[i], from)
		}
	}
	h.extRefs, h.moduleRefs = counted, module
}

// initializerEdges는 실제로 호출을 실행하는 패키지 변수 초기화식의 참조를 패키지
// 초기화 루트(pkg._)에서도 긋는다. var registered = register()는 registered를 아무도
// 읽지 않아도 초기화 때 실행된다 — 변수에서만 간선을 그으면 register가 dead로
// 보고된다. 빈 선언은 이미 pkg._가 가져간다. 호출이 없는 초기화식(함수 값 표 등)은
// 실행되는 코드가 없어 변수를 거쳐서만 닿게 둔다 — 쓰이지 않는 표의 핸들러를 살리지 않게.
// 순회는 초기화 식만이다(선언 타입 제외). 호출이 있는 식은 그 식 전체(같은 식 안의
// 함수 값·리터럴 본문 포함)가 루트에 붙는다 — "살아 있다" 쪽 과대 근사다.
// 생략한 참조(모듈 밖·정점 없는 모듈 심볼)는 변수 쪽 순회가 이미 셌다 — 두 번 세면 limitation
// 수치가 부풀어서 이 순회의 증가분은 되돌린다.
func (h *harvester) initializerEdges(p *packages.Package, s *ast.ValueSpec) {
	if len(s.Names) == 0 || s.Names[0].Name == "_" || !executesCall(p, s.Values) ||
		!h.referencesModule(p, s.Values) {
		return
	}
	h.blankVertex(p, s.Names[0])
	counted, module := h.extRefs, h.moduleRefs
	for _, v := range s.Values {
		h.inspect(p, v, p.PkgPath+"._")
	}
	h.extRefs, h.moduleRefs = counted, module
}

// blankSource는 빈 선언의 간선 출발점을 정한다. 모듈 심볼을 참조하면 초기화 루트를
// 만들어 그 ID를, 아니면 패키지 ID를 돌려준다 — 모듈 목표가 없어 간선은 생기지 않고
// 모듈 밖 참조만 세어진다. 출발 정점이 없으면 edge가 세지 않아, 외부 참조 수가 같은
// 패키지의 다른 빈 선언이 루트를 먼저 만들었는지(선언 순서)에 따라 달라졌다.
func (h *harvester) blankSource(p *packages.Package, s *ast.ValueSpec, name *ast.Ident) string {
	if h.referencesModule(p, specExprs(s)) {
		h.blankVertex(p, name)
		return p.PkgPath + "._"
	}
	return p.PkgPath
}

// specExprs는 값 스펙의 선언 타입과 초기화 식을 모은다 — 빈 선언은 타입만으로도
// 모듈 심볼을 쓴다(var _ I = (*T)(nil)의 I).
func specExprs(s *ast.ValueSpec) []ast.Expr {
	if s.Type == nil {
		return s.Values
	}
	return append([]ast.Expr{s.Type}, s.Values...)
}

// referencesModule은 식들이 문서 정점인 모듈 심볼을 하나라도 참조하는지 본다.
// var ErrX = errors.New("x")처럼 외부 호출만 하는 초기화식은 루트에서 그을 간선이
// 없다 — 빈 루트 정점을 만들면 흔한 관용구마다 정점·루트 노이즈가 된다.
// 판정은 실제로 간선을 긋는 refObject와 같은 기준이다 — 지역 변수가 패키지 변수와
// 이름이 같아도 모듈 참조로 세지 않는다.
func (h *harvester) referencesModule(p *packages.Package, exprs []ast.Expr) bool {
	found := false
	for _, e := range exprs {
		ast.Inspect(e, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && !found {
				found = h.isVertexObject(p.TypesInfo.Uses[id])
			}
			return !found
		})
	}
	return found
}

// isVertexObject는 객체가 문서 정점(패키지 수준 심볼·메서드·필드)인지 본다.
func (h *harvester) isVertexObject(obj types.Object) bool {
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	if v, ok := obj.(*types.Var); ok && len(h.fieldRefs(v)) > 0 {
		return true
	}
	return isPackageLevel(obj) && h.vertices[h.id(obj)]
}

// executesCall은 식들이 초기화 때 사용자 코드를 호출하는지 본다. 형 변환(T(x))과
// builtin(len·make)은 호출이 아니고, 함수 리터럴 본문은 그 리터럴이 불려야 실행되므로
// 들어가지 않는다 — 인자 안의 호출(int64(f()))은 센다.
func executesCall(p *packages.Package, exprs []ast.Expr) bool {
	found := false
	for _, e := range exprs {
		ast.Inspect(e, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.CallExpr:
				tv := p.TypesInfo.Types[x.Fun]
				found = found || (!tv.IsType() && !tv.IsBuiltin())
			}
			return !found
		})
	}
	return found
}

// keepStructFields는 struct 선언 안의 필드 keep 표지를 루트로 기록한다.
// 필드 정점은 addSymbolVertices에서 이미 만들어졌다 — fieldIDs가 채워진
// 뒤에 이 패스가 도는 순서가 보장돼야 한다.
// AST 필드 항목과 types.Struct 필드는 선언 순서가 같다 — 이름 대신
// 인덱스로 대응시켜야 이름이 없는 임베드 필드(`struct { Base }`)의
// keep 표지도 루트가 된다.
func (h *harvester) keepStructFields(s *ast.TypeSpec, tn *types.TypeName) {
	st, ok := s.Type.(*ast.StructType)
	if !ok || st.Fields == nil {
		return
	}
	named, ok := tn.Type().(*types.Named)
	if !ok {
		return
	}
	tst, ok := named.Underlying().(*types.Struct)
	if !ok {
		return
	}
	idx := 0
	for _, f := range st.Fields.List {
		marked := keepMarked(f.Doc) || keepMarked(f.Comment)
		n := len(f.Names)
		if n == 0 {
			n = 1 // 임베드 필드는 Names가 비지만 struct 필드 하나를 선언한다
		}
		for k := 0; k < n; k++ {
			if marked && idx < tst.NumFields() {
				for _, id := range h.fieldRefs(tst.Field(idx)) {
					h.root(id) // 표지가 붙은 선언을 공유하는 정점 모두(type T2 T1의 (T2).F도)
				}
			}
			idx++
		}
	}
}

// fieldRefs는 struct 필드 객체의 선언을 공유하는 필드 정점 ID들이다(이름 있는 접근의 대상).
// 제네릭 타입의 인스턴스(Pair[int]) 경유로 만나는 필드는 origin 선언과
// 다른 Var 객체로 돌아오므로 Origin()까지 본다 — 인스턴스 경유 접근이
// 참조로 기록되지 않으면 살아 있는 필드가 unreachable로 오보된다.
// 선언을 공유하는 정점(type T2 T1의 (T1).F와 (T2).F, type H G[int]의 (H).F와 (G).F)은 전부 돌려준다:
// 필드 객체만으로는 어느 소유 타입으로 접근했는지 모르고, 예전처럼 나중에 쓴 하나만 고르면 실제로 접근한
// 타입의 필드가 unreachable로 나왔다. 한 정점에만 접근해도 그 선언 줄은 지울 수 없으므로 전부 잇는 것이
// "살아 있다" 쪽이다. 돌려준 목록을 고치지 않는다 — fieldIDs의 저장 배열을 그대로 내줄 수 있다.
func (h *harvester) fieldRefs(v *types.Var) []string {
	ids := h.fieldIDs[v]
	if orig := v.Origin(); orig != v {
		for _, id := range h.fieldIDs[orig] {
			if !slices.Contains(ids, id) {
				ids = append(slices.Clip(ids), id)
			}
		}
	}
	return ids
}

// fieldOf는 소유 타입 owner(포인터·별칭이면 벗긴다)를 거쳐 만난 필드 f의 정점 ID다 — 소유 타입이 정해진
// 사실(승격 경로의 단계, 이름 있는 접근의 거친 타입)에 쓴다. ID는 owner의 원형 선언에서 만들고, f의 선언을
// 공유하는 정점일 때만 돌려준다. 함수 안에서 선언한 타입은 정점이 없어 false다 — 이름이 패키지 타입과 같고
// 같은 struct로 정의했으면(func f() { type A2 B1 }) 필드 객체도 그 패키지 타입과 공유해 ID 문자열만으로는
// 패키지 A2의 정점과 구별되지 않으므로 선언 위치(declaredInFunction)로 거른다. 명명 타입이 아니거나(이름 없는
// struct) 정점이 없어도 false다.
func (h *harvester) fieldOf(owner types.Type, f *types.Var) (string, bool) {
	owner = types.Unalias(owner)
	if ptr, ok := owner.(*types.Pointer); ok {
		owner = types.Unalias(ptr.Elem())
	}
	named, ok := owner.(*types.Named)
	if !ok || named.Obj().Pkg() == nil || declaredInFunction(named) {
		return "", false
	}
	id := fieldID(named.Origin().Obj(), f)
	return id, slices.Contains(h.fieldRefs(f), id)
}

// fieldAccess는 소유 타입 owner로 이름 있게 읽은 필드 v의 references를 긋는다. owner의 정점은 확정 관계로,
// 선언을 공유하는 다른 정점(type T2 T1의 (T2).x)은 공유 관계(sharedEdge)로 긋는다 — 그 줄은 지울 수 없어 정점이
// 살아야 하지만, dead가 "자기 타입으로는 읽히지 않는다"를 세려면 둘을 갈라야 한다. owner가 이름 없는 struct면
// 확정 정점이 없어 모두 공유 관계다. owner를 모르면(nil — refObject로 오는 필드, 지금은 그런 지점이 없다) 선언을
// 공유하는 정점이 없을 때만 확정이고, 있으면 모두 공유 관계다: 어느 정점을 읽었는지 증명할 수 없으면 dead가 세는
// 쪽에 둔다(세지 않고 보고에서 빼지 않는다). 정점이 하나도 없으면(모듈 밖·이름 없는 struct만의 필드) false다.
func (h *harvester) fieldAccess(owner types.Type, v *types.Var, from string, pos *graph.Position) bool {
	ids := h.fieldRefs(v)
	if len(ids) == 0 {
		return false
	}
	own := ""
	switch {
	case owner != nil:
		own, _ = h.fieldOf(owner, v)
	case len(ids) == 1:
		own = ids[0]
	}
	for _, id := range ids {
		if id == own {
			h.edge(from, id, graph.EdgeReferences, pos)
		} else {
			h.sharedEdge(from, id, pos)
		}
	}
	return true
}

// selectionFieldOwner는 필드 선택 x.f에서 f를 담은 struct의 타입이다 — 승격 선택(a.X가 임베드 B의 X)이면 경로의
// 마지막 임베드 필드 타입이다. 경로 중간이 struct가 아니면 nil이다.
func selectionFieldOwner(s *types.Selection) types.Type {
	t := s.Recv()
	path := s.Index()
	for _, i := range path[:len(path)-1] {
		t = types.Unalias(t)
		if ptr, ok := t.(*types.Pointer); ok {
			t = ptr.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return nil
		}
		t = st.Field(i).Type()
	}
	return t
}

// inspect는 노드 아래의 호출·참조를 from 정점의 간선으로 기록한다.
// 선택자 x.Sel은 참조 지점 하나다 — selectorEdge가 선택자 위치로 이미 기록했으므로 ast.Inspect가
// Sel 식별자로 내려가도 identEdge를 다시 부르지 않는다(selectorIdents). 다시 부르면 같은 객체를
// 같은 지점에서 두 번 기록해 간선 위치가 둘(선택자 시작·Sel)이 되고, 모듈 밖 참조 수가 한 번 더
// 늘었다 — fmt.Println("x")가 3, 같은 호출을 점 import로 쓴 Println("x")가 2였다. X 쪽 식별자
// (pkgVar.Field의 pkgVar)는 다른 참조라 그대로 기록한다.
func (h *harvester) inspect(p *packages.Package, node ast.Node, from string) {
	selected := selectorIdents{}
	ast.Inspect(node, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			h.callEdge(p, x, from)
		case *ast.SelectorExpr:
			h.selectorEdge(p, x, from)
			selected.mark(x)
		case *ast.CompositeLit:
			h.compositeLitFields(p, x, from, selected)
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				h.structCompareFields(p, x.X, from)
				h.structCompareFields(p, x.Y, from)
			}
		case *ast.Ident:
			if !selected.has(x) {
				h.identEdge(p, x, from)
			}
		}
		return true
	})
}

// selectorIdents는 순회 중 이미 기록한 식별자 집합이다 — 선택자의 Sel 식별자와 struct 리터럴의 필드 키.
// ast.Inspect는 선택자·리터럴을 자식보다 먼저 방문하므로, 거기서 표시해 두면 곧이어 오는 식별자 방문을 가릴 수
// 있다. 선택자는 중첩되므로(a.b.c는 바깥 c, 안쪽 b) 마지막 하나가 아니라 집합으로 기억한다.
type selectorIdents map[*ast.Ident]bool

// mark는 선택자의 Sel 식별자를 이미 기록한 참조로 표시한다.
func (s selectorIdents) mark(sel *ast.SelectorExpr) { s[sel.Sel] = true }

// has는 식별자가 이미 선택자 지점으로 기록된 Sel인지 본다.
func (s selectorIdents) has(id *ast.Ident) bool { return s[id] }

// compositeLitFields는 위치 인자 struct 리터럴(T{a, b})이 모든 필드를
// 쓰는 사실을 references 간선으로 긋는다. 위치 리터럴은 필드명을 적지
// 않아서 Uses/Selections에 필드 참조가 남지 않는다 — 안 적으면 전부 쓴
// 리터럴인데도 필드가 unreachable로 나오는 오탐이다.
// 키 리터럴(T{f: v})의 필드 키는 리터럴 타입을 소유 타입으로 삼아 여기서 긋고, 그 키 식별자를 handled에 표시해
// identEdge가 소유 타입 없이 다시 긋지 않게 한다.
func (h *harvester) compositeLitFields(p *packages.Package, cl *ast.CompositeLit, from string, handled selectorIdents) {
	owner := p.TypesInfo.TypeOf(cl)
	positional := false
	for _, el := range cl.Elts {
		kv, keyed := el.(*ast.KeyValueExpr)
		if !keyed {
			positional = true
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if v, isVar := p.TypesInfo.Uses[key].(*types.Var); isVar && v.IsField() {
			h.fieldAccess(owner, v, from, position(p, key.Pos()))
			handled[key] = true
		}
	}
	if positional {
		h.markAllFields(owner, from, position(p, cl.Pos()))
	}
}

// markAllFields는 t의 필드와 필드 타입 안으로 파고들어 만나는 struct 잎
// 필드까지 전부 참조로 긋는다. 위치 인자 리터럴 대입과 == 비교는 필드명을
// 적지 않아도 중첩 필드 전체를 쓰고 읽는다 — 잎을 빼면 "살리는 쪽으로
// 기우는 과대 근사" 원칙을 어기는 오탐이 된다. 포인터·슬라이스·맵은
// 얕게 비교·복사되므로 파고들지 않는다.
// 재귀가 아니라 worklist다 — 자기 호출은 심볼 그래프에 자기 순환 간선으로
// 새어 나가 cycles 자기 분석을 오염시킨다.
func (h *harvester) markAllFields(t types.Type, from string, pos *graph.Position) {
	seen := map[types.Type]bool{}
	queue := []types.Type{t}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil || seen[cur] {
			continue
		}
		seen[cur] = true
		switch u := cur.Underlying().(type) {
		case *types.Struct:
			for i := 0; i < u.NumFields(); i++ {
				f := u.Field(i)
				h.fieldAccess(cur, f, from, pos)
				queue = append(queue, f.Type())
			}
		case *types.Array:
			queue = append(queue, u.Elem())
		}
	}
}

// structCompareFields는 ==/!= 비교의 struct 피연산자가 모든 필드를 읽는
// 사실을 references 간선으로 긋는다. 비교는 필드 이름을 적지 않지만
// 필드 전체를 실제로 읽는다 — 살아 있다 쪽으로 기우는 과대 근사다.
func (h *harvester) structCompareFields(p *packages.Package, e ast.Expr, from string) {
	h.markAllFields(p.TypesInfo.TypeOf(e), from, position(p, e.Pos()))
}

// callEdge는 호출식의 피호출자를 해석해 call 간선을 긋는다.
// 인터페이스 디스패치는 인터페이스 메서드와 모든 구현 메서드로 팬아웃한다(CHA).
func (h *harvester) callEdge(p *packages.Package, ce *ast.CallExpr, from string) {
	fun := unwrapCallee(ce.Fun)
	switch f := fun.(type) {
	case *ast.Ident:
		// Pkg()가 nil인 객체(universe 스코프의 error.Error 등)는 정점이
		// 될 수 없다 — 그대로 objectID에 넣으면 nil 역참조로 죽는다.
		if fn, ok := p.TypesInfo.Uses[f].(*types.Func); ok && fn.Pkg() != nil {
			h.edge(from, h.id(fn), graph.EdgeCall, position(p, ce.Pos()))
		}
	case *ast.SelectorExpr:
		if sel, ok := p.TypesInfo.Selections[f]; ok {
			fn, ok := sel.Obj().(*types.Func)
			if !ok || fn.Pkg() == nil {
				return
			}
			id := h.id(fn)
			pos := position(p, ce.Pos())
			if !h.unnamedModuleMethod(fn, id) { // 정점 없는 모듈 인터페이스 메서드는 모듈 밖 참조가 아니다
				h.edge(from, id, graph.EdgeCall, pos)
			}
			h.promotedFields(sel, from, pos)
			for _, impl := range h.dispatchTargets(sel, fn, id) {
				h.candidateEdge(from, impl, graph.EdgeCall, pos)
			}
		} else if fn, ok := p.TypesInfo.Uses[f.Sel].(*types.Func); ok && fn.Pkg() != nil {
			// pkg.F() — 패키지 한정 선택자는 Selections가 아니라 Uses로 해석된다.
			h.edge(from, h.id(fn), graph.EdgeCall, position(p, ce.Pos()))
		}
	}
}

// dispatchTargets는 인터페이스 메서드 선택의 CHA 구현 목록이다. 수신자가 인터페이스인
// 경우뿐 아니라, struct에 임베드한 인터페이스에서 승격된 메서드(s.M() — 수신자는 struct,
// 메서드는 인터페이스 소속)도 동적 디스패치다. 미리 계산한 impls가 있으면 그대로 쓴다 —
// 외부 제네릭 인터페이스를 임베드한 모듈 인터페이스도 여기로 모인다. 비었으면 인스턴스화된
// 모듈 제네릭 인터페이스(G[int])일 수 있다 — 원형은 타입 파라미터 때문에 Implements를
// 물을 수 없어 impls가 비므로, 호출 지점의 인스턴스로 구현자를 찾는다. 모듈 밖
// 인터페이스(io.Closer 등)는 그 경로로 가지 않는다 — satisfies·receiver 규칙이 리시버
// 도달성으로 더 정밀하게 다룬다(모든 모듈 구현자로 퍼뜨리면 죽은 구현까지 살린다).
func (h *harvester) dispatchTargets(sel *types.Selection, fn *types.Func, id string) []string {
	if h.vertexOnly { // 팬아웃은 간선뿐이다 — 호출 지점마다 구현자를 찾지 않는다.
		return nil
	}
	recv := fn.Signature().Recv()
	if !isInterface(sel.Recv()) && (recv == nil || !types.IsInterface(recv.Type())) {
		return nil
	}
	if h.unnamedModuleMethod(fn, id) {
		// 함수 안 인터페이스는 ID가 같은 이름의 패키지 인터페이스와 겹칠 수 있다 — 그 정점의 구현 목록을
		// 빌리지 않고 호출 지점의 인터페이스로 구현자를 찾는다.
		return h.instanceImplementers(recv.Type(), fn)
	}
	if impls := h.impls[id]; len(impls) > 0 || recv == nil || !h.vertices[id] {
		return impls
	}
	return h.instanceImplementers(recv.Type(), fn)
}

// unnamedModuleMethod는 fn이 패키지 스코프에 이름이 없는 모듈 인터페이스의 메서드인지 본다 —
// 선택적 인터페이스 단언(x.(interface{ M() })), type switch의 이름 없는 case, 함수 안에 선언한
// 인터페이스, 이름 없는 제네릭 제약. 정점이 없어 미리 계산한 구현 목록도 없지만 호출 지점이
// 모듈 안에 보이므로 호출 지점의 인터페이스로 구현자를 찾는다(AGENTS: 디스패치 과소 근사 금지).
// 모듈 밖 패키지의 이름 없는 인터페이스는 해당하지 않는다 — satisfies·receiver 규칙이 다룬다.
// 함수 안 명명 인터페이스는 정점 ID(패키지 경로.(이름).메서드)가 같은 이름의 패키지 수준 인터페이스와
// 겹칠 수 있으므로 정점이 있어도 이름 없는 쪽으로 다룬다 — 그 정점은 가려진 다른 타입의 것이다.
func (h *harvester) unnamedModuleMethod(fn *types.Func, id string) bool {
	if fn.Pkg() == nil || !h.modulePkgs[fn.Pkg().Path()] {
		return false
	}
	recv := fn.Signature().Recv()
	if recv == nil || !types.IsInterface(recv.Type()) {
		return false
	}
	return !h.vertices[id] || declaredInFunction(recv.Type())
}

// declaredInFunction은 t가 함수 안에서 선언한 명명 타입인지 본다. 객체의 스코프가 패키지 스코프가
// 아니면 그렇다. export data에서 읽은 객체는 스코프가 없어(nil) 해당하지 않는다.
func declaredInFunction(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	obj := n.Obj()
	return obj.Pkg() != nil && obj.Parent() != nil && obj.Parent() != obj.Pkg().Scope()
}

// instanceImplementers는 (인스턴스화된) 인터페이스 타입의 메서드 fn을 구현하는 모듈 구체
// 타입의 메서드 ID들이다. 메서드는 이름이 아니라 인터페이스 메서드 객체로 찾는다 — 비공개
// 메서드는 패키지까지 맞아야 찾힌다. 인터페이스 인스턴스에 타입 파라미터가 섞였거나(제네릭
// 함수 안의 G[X]) 구체 타입이 제네릭 원형(Box[X])이면 서명이 맞을 수 있는지로 과대 근사한다
// (concreteType.match — "살아 있다" 쪽). 결과는 캐시한다. 구현한다고 판정한 타입은
// 그 인터페이스의 모든 메서드에 쓰이는 임베드 필드를 승격 간선으로 잇는다(interfacePromotions) —
// 이름 없는 모듈 인터페이스는 implementsEdges가 보지 않아, 호출 지점에서 처음 판정할 때 긋는다.
func (h *harvester) instanceImplementers(iface types.Type, fn *types.Func) []string {
	cache, _ := h.instanceImpls.At(iface).(map[string][]string)
	if cache == nil {
		cache = map[string][]string{}
		h.instanceImpls.Set(iface, cache)
	}
	if out, ok := cache[fn.Id()]; ok {
		return out
	}
	var out []string
	target, ok := newImplTarget(iface)
	for _, t := range h.concrete {
		if !ok || t.match(target) == implNone {
			continue
		}
		h.interfacePromotions(t.mset, target.iface)
		sel := t.mset.Lookup(fn.Pkg(), fn.Name())
		if sel == nil {
			continue
		}
		if m, ok := sel.Obj().(*types.Func); ok && m.Pkg() != nil {
			out = append(out, h.id(m))
		}
	}
	sort.Strings(out)
	out = slices.Compact(out)
	cache[fn.Id()] = out
	return out
}

// sigTypeEdges는 선언의 타입 표현식 안 타입 참조를 signature 간선으로 긋는다.
// 같은 참조는 inspect가 references로도 남긴다 — 종류가 다른 두 사실이고,
// 중복 제거는 간선 키의 kind가 갈라 주므로 둘 다 살아남는다.
// 한정 이름 pkg.T는 선택자 위치 한 지점이다 — inspect처럼 Sel 식별자를 다시 기록하지 않는다.
func (h *harvester) sigTypeEdges(p *packages.Package, expr ast.Expr, from string) {
	selected := selectorIdents{}
	ast.Inspect(expr, func(n ast.Node) bool {
		switch t := n.(type) {
		case *ast.Ident:
			if !selected.has(t) {
				h.sigRef(p.TypesInfo.Uses[t], from, position(p, t.Pos()))
			}
		case *ast.SelectorExpr:
			h.sigRef(p.TypesInfo.Uses[t.Sel], from, position(p, t.Pos()))
			selected.mark(t)
		}
		return true
	})
}

// sigRef는 시그니처 타입 참조 하나를 간선으로 긴다. 모듈 밖 참조는
// inspect의 references 패스에서 이미 extRefs로 셌으므로 여기서는 건너뛴다 —
// 같은 참조를 두 번 세면 limitation 수치가 부푼다.
func (h *harvester) sigRef(obj types.Object, from string, pos *graph.Position) {
	if obj == nil || obj.Pkg() == nil || !isPackageLevel(obj) {
		return
	}
	id := h.id(obj)
	if !h.vertices[id] {
		return
	}
	h.edge(from, id, graph.EdgeSignature, pos)
}

// selectorEdge는 비호출 위치의 선택자(메서드 값, 필드 접근)를
// references 간선으로 기록한다. 호출 위치는 callEdge가 call로 이미 남긴다.
func (h *harvester) selectorEdge(p *packages.Package, sel *ast.SelectorExpr, from string) {
	if s, ok := p.TypesInfo.Selections[sel]; ok {
		pos := position(p, sel.Pos())
		if v, isField := s.Obj().(*types.Var); isField && s.Kind() == types.FieldVal {
			h.fieldAccess(selectionFieldOwner(s), v, from, pos)
		} else {
			h.refObject(s.Obj(), from, pos)
		}
		h.promotedFields(s, from, pos)
		// 인터페이스 메서드 값(f := i.M)·메서드 표현식(e := I.M)도 나중에 불린다 — 호출처럼
		// 구현으로 퍼뜨린다.
		if fn, ok := s.Obj().(*types.Func); ok && fn.Pkg() != nil {
			for _, impl := range h.dispatchTargets(s, fn, h.id(fn)) {
				h.candidateEdge(from, impl, graph.EdgeReferences, pos)
			}
		}
		return
	}
	h.refObject(p.TypesInfo.Uses[sel.Sel], from, position(p, sel.Pos()))
}

// promotedFields는 승격 선택의 중간 임베드 필드를 참조로 긋는다.
// "a.X"에서 X가 임베드 B의 필드면 Selections의 Index 경로는 [iB, iX]다 —
// Obj()는 도착 필드만 주므로 경유 필드 A.B는 여기서 직접 밟아야 한다.
// 안 밟으면 승격으로만 쓰이는 임베드 필드가 unreachable로 오보된다.
func (h *harvester) promotedFields(s *types.Selection, from string, pos *graph.Position) {
	idx := s.Index()
	if len(idx) < 2 {
		return
	}
	t := s.Recv()
	for _, i := range idx[:len(idx)-1] {
		// 포인터 별칭(type P = *S)도 포인터다 — 별칭을 먼저 풀지 않으면 경유 필드가 사라진다.
		t = types.Unalias(t)
		if ptr, ok := t.(*types.Pointer); ok {
			t = ptr.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return
		}
		f := st.Field(i)
		h.fieldAccess(t, f, from, pos)
		t = f.Type()
	}
}

// identEdge는 식별자 참조를 references 간선으로 기록한다.
// 지역 변수는 패키지 스코프 선언이 아니라 걸러진다 — 같은 이름의 지역 변수가
// 패키지 수준 심볼을 가리키는 가짜 간선을 막는다.
func (h *harvester) identEdge(p *packages.Package, id *ast.Ident, from string) {
	h.refObject(p.TypesInfo.Uses[id], from, position(p, id.Pos()))
}

// refObject는 모듈 안 객체를 가리키는 references 간선을 긋는다.
// 필드는 패키지 스코프 선언이 아니라 isPackageLevel이 걸러 버리므로
// fieldIDs로 먼저 해석한다 — 필드 접근이 그래프 사실이어야 필드의
// 도달성을 dead가 말할 수 있다. 여기로 오는 필드는 소유 타입을 모르는 지점이다(fieldAccess의 nil 소유 타입) —
// 선택자·리터럴 키·비교·위치 리터럴은 소유 타입을 알아 각자 fieldAccess를 부른다.
// 지역 선언·모듈 밖 심볼은 정점이 없으므로 외부 참조는 개수만 세어 둔다.
func (h *harvester) refObject(obj types.Object, from string, pos *graph.Position) {
	if obj == nil || obj.Pkg() == nil {
		return
	}
	if v, ok := obj.(*types.Var); ok && h.fieldAccess(nil, v, from, pos) {
		return
	}
	if !isPackageLevel(obj) {
		return
	}
	id := h.id(obj)
	if fn, ok := obj.(*types.Func); ok && h.unnamedModuleMethod(fn, id) {
		return // 모듈 안 인터페이스 메서드다 — 모듈 밖 참조로 세지 않고, 구현자는 dispatchTargets가 잇는다
	}
	if !h.vertices[id] {
		h.omitRef(obj.Pkg().Path())
		return
	}
	h.edge(from, id, graph.EdgeReferences, pos)
}

// isPackageLevel은 객체가 패키지 스코프 선언인지 확인한다.
// 메서드는 패키지 스코프에 들어가지 않아 리시버 유무로 판별한다.
func isPackageLevel(obj types.Object) bool {
	if obj.Parent() == obj.Pkg().Scope() {
		return true
	}
	if f, ok := obj.(*types.Func); ok && f.Signature() != nil {
		return f.Signature().Recv() != nil
	}
	return false
}

// unwrapCallee는 제네릭 인스턴스화와 괄호를 벗겨 진짜 피호출자를 꺼낸다.
func unwrapCallee(e ast.Expr) ast.Expr {
	for {
		switch w := e.(type) {
		case *ast.ParenExpr:
			e = w.X
		case *ast.IndexExpr:
			e = w.X
		case *ast.IndexListExpr:
			e = w.X
		default:
			return e
		}
	}
}

// vertex는 정점을 중복 없이 추가한다.
func (h *harvester) vertex(v graph.Vertex) {
	if h.vertices[v.ID] {
		return
	}
	h.vertices[v.ID] = true
	h.doc.Vertices = append(h.doc.Vertices, v)
}

// edge는 양 끝 정점이 있을 때만 간선을 추가한다.
// 의존 간선의 목적지가 없으면 모듈 밖 참조로 센다 — 없는 정점을 가리키는
// 간선은 유령이라 만들지 않고, 그 사실은 limitation으로 남긴다.
// pos는 이 관계가 성립하는 소스 지점이다 — 같은 관계가 지점마다 반복되면
// 간선은 하나인 채 positions에 지점만 쌓인다.
func (h *harvester) edge(from, to string, kind graph.EdgeKind, pos *graph.Position) {
	h.addEdge(from, to, kind, pos, false, false)
}

// sharedEdge는 선언을 공유하는 다른 타입의 필드를 읽은 지점에서 나온 references를 긋는다(Edge.Shared). 같은
// 관계가 자기 타입으로 읽은 지점에서도 그어지면 공유 표시가 빠진다.
func (h *harvester) sharedEdge(from, to string, pos *graph.Position) {
	h.addEdge(from, to, graph.EdgeReferences, pos, false, true)
}

// candidateEdge는 인터페이스 디스패치의 CHA 팬아웃 간선을 긋는다 — 대상은 가능한 구현일
// 뿐 컴파일러가 확정하지 않았다(Edge.Candidate). 같은 관계가 확정 지점에서도 그어지면
// 확정으로 남는다.
func (h *harvester) candidateEdge(from, to string, kind graph.EdgeKind, pos *graph.Position) {
	h.addEdge(from, to, kind, pos, true, false)
}

// addEdge는 edge·candidateEdge·sharedEdge의 공통 본체다. candidate는 이 지점이 팬아웃 전용인지, shared는
// 선언을 공유하는 다른 타입의 필드를 읽은 지점인지다.
// 정점 전용 수확(vertexOnly)은 간선을 기록하지 않는다 — 소비자가 정점만 읽어 간선 색인·위치 병합이 헛일이다.
func (h *harvester) addEdge(from, to string, kind graph.EdgeKind, pos *graph.Position, candidate, shared bool) {
	if h.vertexOnly {
		return
	}
	if !h.vertices[from] || !h.vertices[to] {
		if h.vertices[from] && kind != graph.EdgeContains {
			h.omitRef(idPackagePath(to))
		}
		return
	}
	key := from + "\x00" + to + "\x00" + string(kind)
	if i, ok := h.edgeIdx[key]; ok {
		if pos != nil {
			h.doc.Edges[i].Positions = append(h.doc.Edges[i].Positions, *pos)
		}
		if !candidate {
			h.doc.Edges[i].Candidate = false
		}
		if !shared {
			h.doc.Edges[i].Shared = false
		}
		return
	}
	e := graph.Edge{From: from, To: to, Kind: kind, Candidate: candidate, Shared: shared}
	if pos != nil {
		e.Positions = []graph.Position{*pos}
	}
	h.edgeIdx[key] = len(h.doc.Edges)
	h.doc.Edges = append(h.doc.Edges, e)
}

// isTestEntry는 go test 러너가 진입하는 패키지 레벨 함수인지 본다.
// _test.go 파일 안의 Test/Benchmark/Example/Fuzz 접두 함수가 대상이다.
func isTestEntry(p *packages.Package, d *ast.FuncDecl) bool {
	file := p.Fset.Position(d.Pos()).Filename
	if !strings.HasSuffix(file, "_test.go") {
		return false
	}
	if d.Recv != nil || d.Type.TypeParams != nil {
		return false
	}
	for prefix, argument := range map[string]string{"Test": "T", "Benchmark": "B", "Example": "", "Fuzz": "F"} {
		if !strings.HasPrefix(d.Name.Name, prefix) {
			continue
		}
		suffix := strings.TrimPrefix(d.Name.Name, prefix)
		if suffix != "" {
			next, _ := utf8.DecodeRuneInString(suffix)
			if unicode.IsLower(next) {
				continue
			}
		}
		object := p.TypesInfo.Defs[d.Name]
		if object == nil {
			return false
		}
		signature, ok := object.Type().(*types.Signature)
		if !ok || signature.Results().Len() != 0 {
			return false
		}
		if argument == "" {
			return signature.Params().Len() == 0
		}
		if signature.Params().Len() != 1 || signature.Variadic() {
			return false
		}
		pointer, ok := signature.Params().At(0).Type().(*types.Pointer)
		if !ok {
			return false
		}
		named, ok := types.Unalias(pointer.Elem()).(*types.Named)
		return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "testing" &&
			(named.Obj().Name() == argument || d.Name.Name == "TestMain" && named.Obj().Name() == "M")
	}
	return false
}

// root는 보존 루트를 중복 없이 기록한다.
func (h *harvester) root(id string) {
	if h.roots[id] {
		return
	}
	h.roots[id] = true
	h.doc.Roots = append(h.doc.Roots, id)
}

// disambiguate는 심볼 ID가 패키지 정점 ID와 겹치면 접미사(graph.CollisionSuffix)를 붙인다.
// 수확과 RTA가 같은 함수를 써야 두 그래프의 ID가 맞는다.
func disambiguate(id string, packageIDs map[string]bool) string {
	if packageIDs[id] {
		return id + graph.CollisionSuffix
	}
	return id
}

// id는 수확 중인 문서 기준의 심볼 정점 ID다.
func (h *harvester) id(obj types.Object) string {
	return disambiguate(objectID(obj), h.packageIDs)
}

// objectID는 심볼의 정점 ID를 만든다.
// 패키지 레벨 심볼은 "pkgpath.Name", 메서드는 "pkgpath.(Recv).Name"이다.
func objectID(obj types.Object) string {
	if f, ok := obj.(*types.Func); ok {
		if recv := recvName(f); recv != "" {
			return f.Pkg().Path() + ".(" + recv + ")." + f.Name()
		}
	}
	return obj.Pkg().Path() + "." + obj.Name()
}

// recvName은 메서드의 리시버 타입 이름을 돌려준다.
// 포인터 리시버는 벗겨 같은 타입 아래로 모은다 — "(T).M"과 "(*T).M"을
// 두 정점으로 갈라 내면 같은 선언이 둘이 된다. 별칭 리시버(type A = T;
// func (A) M())는 Unalias로 실체 타입 이름을 쓴다 — Go 1.23+의
// *types.Alias를 그대로 두면 t.String()으로 빠져 "pkg.pkg.A" 같은 깨진 ID가 된다.
func recvName(f *types.Func) string {
	sig := f.Signature()
	if sig == nil || sig.Recv() == nil {
		return ""
	}
	t := types.Unalias(sig.Recv().Type())
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	if named, ok := t.(*types.Named); ok {
		return named.Obj().Name()
	}
	return t.String()
}

// kindOf는 go/types 객체를 정점 종류로 번역한다.
// 정점이 없는 종류(Builtin·Label·PkgName 등)는 false다.
func kindOf(obj types.Object) (graph.VertexKind, bool) {
	switch obj.(type) {
	case *types.TypeName:
		return graph.KindType, true
	case *types.Func:
		return graph.KindFunc, true
	case *types.Var:
		return graph.KindVar, true
	case *types.Const:
		return graph.KindConst, true
	}
	return "", false
}

// namedOf는 타입에서 명명 타입을 꺼낸다. 포인터와 별칭을 한 겹 벗긴다.
func namedOf(t types.Type) *types.TypeName {
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	if alias, ok := t.(*types.Alias); ok {
		t = types.Unalias(alias)
	}
	// universe 타입(error·comparable)은 패키지가 없어 정점이 없다 — 돌려주면 임베드 간선
	// 대상의 ID를 만들다 nil 역참조로 죽는다(interface{ error; … }, struct{ error }).
	if named, ok := t.(*types.Named); ok && named.Obj().Pkg() != nil {
		return named.Obj()
	}
	return nil
}

// isInterface는 타입이 인터페이스로 해석되는지 확인한다.
// 셀렉터 리시버가 인터페이스면 호출은 동적 디스패치다.
func isInterface(t types.Type) bool {
	_, ok := t.Underlying().(*types.Interface)
	return ok
}

// position은 패키지 fset 기준 위치를 만든다.
func position(p *packages.Package, pos token.Pos) *graph.Position {
	return positionAt(p.Fset, pos)
}

// positionAt은 FileSet 기준의 소스 위치를 만든다.
// go/packages는 로드 세션에 하나의 FileSet을 공유하므로 다른 패키지의
// 심볼 위치도 같은 fset으로 해석할 수 있다.
func positionAt(fset *token.FileSet, pos token.Pos) *graph.Position {
	if fset == nil {
		return nil
	}
	p := fset.Position(pos)
	if !p.IsValid() {
		return nil
	}
	return &graph.Position{File: p.Filename, Line: p.Line, Column: p.Column}
}
