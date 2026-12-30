// Package graph는 gartograph의 순수 도메인이다.
//
// 이 프로젝트의 설계는 한 문장이다. 그래프가 산출물이고, 나머지는 전부 그 위의
// 질의다. 이 패키지는 go/packages·SSA 같은 수확 기술을 모른다 — 직렬화 가능한
// 사실과 결정적 정렬만 담으므로 외부 의존 없이 전 계층을 테스트할 수 있다.
package graph

// Version은 Document 와이어 형식의 버전이다.
// 형식이 바뀌면 올리고, isthmus의 GRAPH-EXCHANGE 계약과 함께 갱신한다.
// 2: Edge에 positions — "의존이 어디서 일어나는가"를 남겨 파일 스코프
// 규칙과 위반 위치 보고의 재료가 된다.
const Version = 2

// Tool은 Document를 만든 생산자 식별자다.
const Tool = "gartograph"

// Level은 그래프 정점의 분해 단계다.
// Go 컴파일러가 패키지 순환 import를 막으므로, 모듈/패키지 레벨 검사만으로
// "순환 없음"을 주장하지 않고 타입·심볼 레벨까지 내려가는 것이 실전이다.
type Level string

const (
	LevelModule  Level = "module"
	LevelPackage Level = "package"
	LevelType    Level = "type"
	LevelSymbol  Level = "symbol"
)

// ParseLevel은 문자열을 Level로 해석한다.
// CLI 입력 경계에서만 쓰고, 알 수 없는 값은 에러로 돌린다.
func ParseLevel(s string) (Level, error) {
	switch l := Level(s); l {
	case LevelModule, LevelPackage, LevelType, LevelSymbol:
		return l, nil
	default:
		return "", &UnknownLevelError{Value: s}
	}
}

// UnknownLevelError는 지원하지 않는 레벨 문자열이다.
type UnknownLevelError struct{ Value string }

// Error는 소비자가 곧바로 고칠 수 있는 형태로 알린다.
func (e *UnknownLevelError) Error() string {
	return "unknown level " + quote(e.Value) + ": want module|package|type|symbol"
}

// VertexKind는 정점의 종류다.
// kind를 보면 같은 이름의 다른 존재(패키지와 심볼)를 구분할 수 있다.
type VertexKind string

const (
	KindModule  VertexKind = "module"
	KindPackage VertexKind = "package"
	KindType    VertexKind = "type"
	KindFunc    VertexKind = "func"
	KindMethod  VertexKind = "method"
	// KindField는 struct 필드다 — 심볼 레벨에서만 수확된다.
	// 메서드와 같은 멤버 단위라 ID는 "pkgpath.(Recv).Name" 형태를 공유한다.
	// 필드는 나가는 의존을 만들지 않으므로(값은 담지만 코드는 아님)
	// 들어오는 references만이 도달성을 결정한다.
	KindField VertexKind = "field"
	KindVar   VertexKind = "var"
	KindConst VertexKind = "const"
)

// EdgeKind는 간선의 관계 종류다.
// contains는 소유(담기) 방향이고 나머지는 의존 방향이다 — 둘을 섞으면
// 패키지의 dependsOn이 비어 "아무것도 의존하지 않는다"로 오독된다.
type EdgeKind string

const (
	EdgeImport     EdgeKind = "import"
	EdgeCall       EdgeKind = "call"
	EdgeImplements EdgeKind = "implements"
	EdgeEmbeds     EdgeKind = "embeds"
	EdgeReferences EdgeKind = "references"
	// EdgeSignature는 선언의 타입 표현식(파라미터·결과·타입 정의)이
	// 참조하는 타입을 가리킨다. references의 부분집합이 아니라 별도 관계다 —
	// "본문 의존은 허용, 공개 API 타입 누출은 금지" 규칙을 세우려면
	// 시그니처만 따로 질의할 수 있어야 한다. 의존 관계이므로
	// contains와 달리 전이에 포함된다.
	EdgeSignature EdgeKind = "signature"
	EdgeContains  EdgeKind = "contains"
)

// Position은 소스 위치다.
// 패키지·모듈 정점처럼 한 지점이 없는 정점은 생략한다.
type Position struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column,omitempty"`
}

// Vertex는 그래프의 정점이다.
// ID는 안정 식별자로, 패키지 경로 또는 "pkgpath.Name"·"pkgpath.(Recv).Name"
// 형태를 쓴다 — 이름 충돌이 나면 reader가 분리해 부여한다.
// Exported는 도달성 루트 확장(retain_public)의 기준이다 —
// 수확 시점의 types.Object.Exported()를 그대로 옮긴다.
type Vertex struct {
	ID       string     `json:"id"`
	Kind     VertexKind `json:"kind"`
	Name     string     `json:"name"`
	Package  string     `json:"package,omitempty"`
	Position *Position  `json:"position,omitempty"`
	Exported bool       `json:"exported,omitempty"`
	// External은 패키지 정점이 주 모듈 밖에 속한다는 표시다 — --deps로
	// 수확된 의존이나 중첩 모듈 패키지. 경로 접두사 추론은 중첩 모듈에서
	// 틀리므로 수확 시점의 모듈 소속 사실을 그대로 옮긴다.
	External bool `json:"external,omitempty"`
	// Module은 go.work 워크스페이스에서 패키지 정점이 속한 주 모듈의 경로다 — 문서 Module이 아닌 주 모듈
	// (형제 워크스페이스 모듈)의 패키지에만 싣는다. 컴포넌트·exclude 패턴은 패키지마다 그 패키지가 속한 모듈
	// 기준 상대 경로로 맞추는데, 문서 Module 하나로 벗기면 형제 모듈 패키지가 전체 경로로 남아 패턴에 맞지
	// 않는다. 경로 접두사로는 소속을 알 수 없어(모듈 경로가 서로의 접두사일 수 있다) 수확 사실을 옮긴다.
	// 부재의 뜻은 문서의 WorkspaceModules가 가른다.
	Module string `json:"module,omitempty"`
	// Generated는 `// Code generated ... DO NOT EDIT.` 마커 파일 출신이다.
	// 생성 코드를 그래프에서 숨기면 사실이 사라진다 — 표시만 하고
	// 제외 여부는 소비자가 정한다.
	Generated bool `json:"generated,omitempty"`
	// Interface는 type 정점이 인터페이스 타입이라는 표시다 —
	// implements 간선이 없어도(모듈 안 구현체가 없어도) 알 수 있어야
	// "인터페이스에 메서드가 추가됐다"는 breaking 신호를 diff가 잡는다.
	// 인터페이스를 가리키는 별칭(`type T = inner`)도 표시하고 Methods·TypeSet을 함께 담는다 — 가리키는 타입이 비공개면
	// 그 계약은 별칭으로만 바깥에 보인다.
	Interface bool `json:"interface,omitempty"`
	// Alias는 type 정점이 별칭 선언(`type T = inner`)이라는 표시다. 별칭의 Struct·Interface와 그 형태는 가리키는 타입의
	// 것이다. 부재의 뜻은 문서의 AliasShapes가 가른다.
	Alias bool `json:"alias,omitempty"`
	// Underlying은 Signature가 이름만 적은 밑 타입이다: 별칭이 가리키는 이름 있는 타입의 밑 타입(`[]int`)과, 포인터 타입이
	// 가리키는 이름 있는 타입의 밑 종류(`*struct`)다. struct·인터페이스를 바로 가리키면 Struct·Interface가 말하므로 비운다.
	// 부재의 뜻은 문서의 AliasShapes가 가른다.
	Underlying string `json:"underlying,omitempty"`
	// Pointee는 Signature와 Underlying이 말하지 않는, 포인터가 가리키는 타입이다: 이름 있는 포인터 타입의 별칭이면 그 밑
	// 타입의 표기(`*struct{X int}`)이고, 가리키는 것이 이름 있는 인터페이스면 `*interface{…}`에 그 메서드와 타입 원소를 적는다.
	// 부재의 뜻은 문서의 PointeeShapes가 가른다.
	Pointee string `json:"pointee,omitempty"`
	// PointeeMethods는 정의한 포인터 타입(`type T *elem`과 그 별칭)을 역참조한 값의 공개 메서드 집합이다(정렬, MethodSet과 같은
	// 표기). T에는 메서드가 없지만 `(*t).M()`은 부를 수 있어 elem이 메서드를 잃으면 깨진다. 이름 있는 구체 타입을 가리킬 때만
	// 싣고, 메서드가 없으면 빈 목록이다 — 그런 정점에 이 필드가 없으면 적지 않던 문서라 "몰랐다"다.
	PointeeMethods []string `json:"pointeeMethods,omitzero"`
	// Fields는 struct 타입 정점의 필드 목록을 "name:Type" 형태로 선언
	// 순서대로 담는다 — unkeyed composite literal의 컴파일 계약은 필드
	// 목록·순서·타입이기 때문에 diff의 breaking 판정 재료다.
	// struct가 아닌 타입이나 필드를 수확하지 않은 옛 문서는 nil이다.
	Fields []string `json:"fields,omitempty"`
	// Struct는 type 정점의 밑 타입이 struct라는 표시다 — 빈 struct는 Fields가 omitempty로 빠져 struct가 아닌
	// 타입과 구분되지 않는다. 부재의 뜻은 문서의 APIShapes가 가른다.
	Struct bool `json:"struct,omitempty"`
	// Embedded는 Fields 중 임베드 필드의 이름이다(선언 순서). `struct{ Base }`와 `struct{ Base Base }`는
	// Fields가 같지만 승격 필드·메서드가 다르다. 부재의 뜻은 문서의 APIShapes가 가른다.
	Embedded []string `json:"embedded,omitempty"`
	// Promoted는 struct 타입 정점이 임베드 필드에서 승격해 내보내는 공개 멤버다(정렬). 필드는 "Name:Type", 메서드는
	// "Name(params) results"이고, 포인터 메서드 집합에만 있는 메서드는 앞에 PointerMethodMark가 붙는다. 임베드 필드의 이름이
	// 비공개여도(`struct{ error }`) 사라지면 소비자의 컴파일이 깨진다. 이름 있는 struct의 포인터
	// 타입(`type T = *inner`)이면 그 값에서 바로 고를 수 있는 공개 필드다. 부재의 뜻은 문서의 APIShapes가, 별칭과 포인터
	// 타입에서는 AliasShapes가 가른다.
	Promoted []string `json:"promoted,omitempty"`
	// MethodSet은 인터페이스가 아닌 type 정점의 공개 메서드 집합이다(정렬). 선언한 메서드와 임베드에서 승격한 메서드를 가리지
	// 않고 "Name(params) results"로 적으며, *T에만 있는 메서드는 앞에 PointerMethodMark가 붙는다. 같은 메서드를 임베드로
	// 내놓든 선언하든 소비자에게는 같은 계약이고, 선언이 승격을 가리면 집합이 달라진다. 부재의 뜻은 문서의 APIShapes가 가른다.
	MethodSet []string `json:"methodSet,omitempty"`
	// NotComparable은 인터페이스가 아닌 type 정점의 값을 `==`로 견주거나 맵 키로 쓸 수 없다는 표시다. 비공개 필드 하나가
	// 슬라이스로 바뀌어도 소비자의 `map[T]V`와 `a == b`가 깨진다. 제네릭 타입은 제약이 허용하는 어떤 타입 인자로도 견줄 수
	// 없을 때다. 부재의 뜻은 문서의 Comparability가 가른다.
	NotComparable bool `json:"notComparable,omitempty"`
	// ComparableArgs는 제네릭 type 정점의 값을 견주려면 비교할 수 있는 타입을 넣어야 하는 타입 파라미터의 번호다(0부터,
	// 오름차순). `struct{ x *T }`에는 없고 `struct{ x T }`에는 있다. 제약이 이미 비교할 수 있는 타입만 받는 파라미터는
	// 싣지 않는다. 부재의 뜻은 문서의 Comparability가 가른다.
	ComparableArgs []int `json:"comparableArgs,omitempty"`
	// PointerReceiver는 method 정점의 리시버가 포인터라는 표시다 — ID는 (T).M으로 같아도 값 T의 메서드 집합에는 없다.
	// 부재의 뜻은 문서의 APIShapes가 가른다.
	PointerReceiver bool `json:"pointerReceiver,omitempty"`
	// Signature는 선언의 정규 타입 표기다 — func·method는 "[제약](params) results"(파라미터 이름 없음), var·const는
	// 타입, type은 타입 파라미터 제약과 struct·인터페이스가 아닌 밑 타입(별칭이면 실체 타입)이다. signature 간선은
	// 모듈 안 타입만 가리켜 `func F(int)`가 `func F(string)`이 된 변경이 보이지 않는다. 메서드는 선언(제네릭
	// 원형)의 서명이다. 부재의 뜻은 문서의 APIShapes가 가른다.
	Signature string `json:"signature,omitempty"`
	// TypeRefs는 field 정점의 선언 타입이 직접 이름 부른 모듈 심볼(타입, 배열 길이 식의 상수 등) 정점 ID다(정렬). 별칭은 별칭에서 멈추고 이름
	// 없는 struct·함수 타입 안의 이름과 배열 길이 식이 쓰는 심볼은 담으며 태그 문자열은 담지 않는다. Fields의 표기는 별칭을 풀고 태그를
	// 담아서 문자열로 찾으면 실제 참조를 잃거나 지어낸다. 부재의 뜻은 문서의 FieldTypeRefs가 가른다.
	TypeRefs []string `json:"typeRefs,omitempty"`
	// TagKeys는 field 정점의 struct tag 키를 정렬해 담는다(`json:"a" yaml:"b"`면 json·yaml).
	// 태그는 reflection으로만 읽히므로 키가 있는 필드는 인코더·ORM·검증기처럼 그래프가 못 보는
	// 접근 경로를 가진다는 수확 사실이다 — 판정(보존 여부)은 analysis·소비자가 한다. 값이 정확히
	// "-"인 키(그 인코더가 건너뛰는 필드)와 reflect.StructTag.Lookup이 찾지 못하는 키는 싣지 않는다.
	TagKeys []string `json:"tagKeys,omitempty"`
	// Methods는 인터페이스 타입 정점의 전체 메서드 집합(임베드 포함, 모듈 밖 인터페이스
	// 임베드도)을 "Name(params) results" 형태로 정렬해 담는다(파라미터 이름 없음,
	// 비공개 메서드는 패키지 경로 한정). 모듈 밖 인터페이스 임베드(io.Reader)는 간선이
	// 생략돼 정점만으로는 메서드 집합이 늘어난 걸 알 수 없다 — diff의 breaking 재료다.
	// 빈 인터페이스는 omitempty로 빠지므로 "몰랐다"와의 구분은 문서의
	// InterfaceMethodSets가 한다.
	Methods []string `json:"methods,omitempty"`
	// TypeSet은 제약 인터페이스의 명시적 타입 원소(~int | ~int64 같은 유니언, 비인터페이스
	// 타입)를 원소마다 한 항목으로 정렬해 담는다. 유니언 항도 정렬된 정규 표기라 순서·별칭
	// 차이에 흔들리지 않는다. 메서드 집합만으로는 제약의 좁힘·넓힘이 안 보인다 — diff의
	// breaking 재료다. 부재의 뜻은 문서의 InterfaceTypeSets가 가른다.
	TypeSet []string `json:"typeSet,omitempty"`
	// Value는 const 정점의 상수 값을 Go 리터럴 형태로 담는다 —
	// 상수는 컴파일 시 소비자 코드에 인라인되므로 값 변경은 재컴파일을
	// 깨지는 않아도 API 계약의 변경이다. diff의 breaking 분류 재료다.
	// const가 아닌 정점이나 값을 수확하지 않은 옛 문서는 비어 있다.
	Value string `json:"value,omitempty"`
	// Satisfies는 method 정점이 모듈 밖에서 선언된 인터페이스의 메서드를
	// 구현한다는 사실이다 — 명명 인터페이스는 "경로.이름"(universe는 "error"),
	// 의존 소스의 이름 없는 표기는 파라미터 이름 없는 메서드 집합
	// ("interface{Unwrap() error}")으로
	// 정렬해 담는다. 모듈 밖 코드(fmt, flag, encoding/json 등)의 호출 지점은
	// 그래프에 없으므로, 이 사실 없이는 error.Error·flag.Value.Set 같은
	// 메서드가 살아 있어도 unreachable로 보인다. 판정은 analysis가 한다.
	// 비공개·internal 경로 명명 인터페이스(context.stringer 등)는 다른 인터페이스
	// (공개 명명·error·이름 없는 표기)가 같은 메서드를 설명하지 못할 때만 싣는다 — 목록이 비지 않는 한 도달성은 같고, 늘 붙는
	// 비공개 이름은 triage만 흐린다.
	Satisfies []string `json:"satisfies,omitempty"`
	// Receiver는 Satisfies가 있는 method 정점의 리시버 타입 정점 ID다 —
	// "리시버 타입이 도달하면 외부 디스패치로 이 메서드도 도달할 수 있다"를
	// ID 문자열 파싱 없이 계산하기 위한 짝 사실이다. Satisfies가 없으면 비어 있다.
	Receiver string `json:"receiver,omitempty"`
}

// Edge는 방향 있는 관계다.
// 의존 간선은 From이 To를 필요로 한다(From → To).
// Positions는 이 관계가 성립하는 사용 지점들이다 — 같은 From→To 호출이
// 파일 여럿에 흩어져 있으면 지점이 여러 개다. 정렬돼 있고, 한 지점이
// 없는 관계(contains·implements·모듈 import)는 비어 있다.
type Edge struct {
	From      string     `json:"from"`
	To        string     `json:"to"`
	Kind      EdgeKind   `json:"kind"`
	Positions []Position `json:"positions,omitempty"`
	// Candidate는 이 관계가 컴파일러가 확정한 호출·참조가 아니라는 표시다 — 인터페이스
	// 디스패치의 CHA 팬아웃(가능한 구현 메서드)이나 //go:linkname 묶음(본문 없는 선언 →
	// 링커가 잇는 본문)에서만 나왔다. 컴파일러가 대상을 확정한 지점이 하나라도 있으면
	// 거짓이다. 순회 문서의 근거 등급(candidate)이 이 사실로 정해지고 cycles는 이 관계를
	// 순환 근거로 쓰지 않는다. 부재의 뜻은 문서의 DispatchEvidence가 가른다(표시 없는
	// 옛 문서에서는 "몰랐다").
	Candidate bool `json:"candidate,omitempty"`
	// Shared는 대상 필드 정점을 이름으로 읽은 지점이 하나도 없고, 그 정점과 선언을 공유하는 다른 타입의 필드를
	// 읽은 지점에서만 나온 관계라는 표시다 — type T2 T1·type H G[int]은 필드 선언을 공유해, T1 값으로 읽은 t.x는
	// (T1).x를 읽고 (T2).x와는 이 관계로 이어진다(그 선언 줄은 한쪽만 읽혀도 지울 수 없다). 자기 타입으로 읽은
	// 지점이 하나라도 있으면 거짓이다. dead는 이 관계로만 산 필드 수를 limitation으로 센다. 이 관계를 긋기 전의
	// 옛 문서에는 이런 간선이 없어 따로 가를 표시가 필요 없다.
	Shared bool `json:"shared,omitempty"`
}

// Document는 버전ed 그래프 산출물이다.
// 리포트 diff와 캐시가 성립하려면 같은 입력이 같은 바이트가 되어야 하므로,
// 내보내기 전에 반드시 Sort로 정규화한다.
type Document struct {
	Version int    `json:"version"`
	Tool    string `json:"tool"`
	Level   Level  `json:"level"`
	// Root는 수확 시점의 --dir을 절대 경로로 적는다 — Position.File이
	// 절대 경로이므로 파일→정점 해석의 기준점도 절대여야 한다.
	Root string `json:"root"`
	// Module은 주 모듈 경로다 — 규칙의 컴포넌트 패턴이 파일시스템이 아니라
	// 모듈 상대 경로로 매칭되도록 한다.
	Module string `json:"module,omitempty"`
	// ModuleDir은 주 모듈의 go.mod가 있는 디렉터리다 — --dir이 모듈의
	// 하위 디렉터리를 가리킬 때 Root와 ModuleDir이 갈라지므로, 파일→패키지
	// 해석은 ModuleDir을 기준으로 해야 한다. 없으면 Root가 그 역할이다.
	ModuleDir string `json:"moduleDir,omitempty"`
	// WorkspaceModules는 go.work 워크스페이스에서 그래프에 패키지 정점이 있는 주 모듈들(문서 Module 포함)의
	// 경로와 go.mod 디렉터리다. 경로순이고, 그런 모듈이 둘 이상일 때만 싣는다 — 단일 모듈 문서는 Module
	// 하나로 모든 패키지를 해석할 수 있어 바이트가 그대로여야 한다. 이 목록이 있는 문서는 패키지 정점의 모듈
	// 소속을 담는다: 정점 Module이 있으면 그 모듈, 없으면 문서 Module이고, External은 빠짐없이 수확한
	// 사실이다. 파일→패키지 해석과 fileRules의 파일 경로는 파일을 담는 모듈 디렉터리를 기준으로 한다.
	// 목록이 없는 문서(단일 모듈, 이 사실을 수확하기 전의 옛 문서)는 Module 하나를 기준으로 해석한다.
	WorkspaceModules []WorkspaceModule `json:"workspaceModules,omitempty"`
	// Roots는 수확 시점의 보존 루트(main·init)다 — 루트는 입력 사실이라 문서에 남긴다.
	Roots       []string `json:"roots,omitempty"`
	Vertices    []Vertex `json:"vertices"`
	Edges       []Edge   `json:"edges"`
	Limitations []string `json:"limitations,omitempty"`
	// AnonymousDispatch는 이 문서의 Satisfies가 의존 소스의 이름 없는 인터페이스
	// 표기까지 담았다는 수확 사실이다. 이 수확 이전 문서(false)에도 명명
	// 인터페이스의 Satisfies는 있어서, Satisfies 존재만으로는 "이름 없는 것도
	// 셌다"를 말할 수 없다 — 소비자가 거짓 한계 문구를 내지 않게 하는 표시다.
	AnonymousDispatch bool `json:"anonymousDispatch,omitempty"`
	// InterfaceMethodSets는 인터페이스 정점의 Methods를 수확했다는 표시다 — 이 표시가
	// 있는 문서에서 Methods가 없으면 "메서드 없음"이고, 없는 옛 문서에서는 "몰랐다"다.
	InterfaceMethodSets bool `json:"interfaceMethodSets,omitempty"`
	// InterfaceTypeSets는 인터페이스 정점의 TypeSet을 수확했다는 표시다 — 있으면 TypeSet
	// 부재는 "타입 원소 없음", 없는 옛 문서에서는 "몰랐다"다.
	InterfaceTypeSets bool `json:"interfaceTypeSets,omitempty"`
	// InitializerRoots는 패키지 초기화 루트(pkg._ — 빈 선언과 호출하는 변수 초기화식)를
	// 수확했다는 표시다. 이 표시가 없는 옛 문서에서는 초기화식에서만 쓰는 심볼이 거짓으로
	// dead일 수 있다 — dead가 재수확을 권하는 근거다.
	InitializerRoots bool `json:"initializerRoots,omitempty"`
	// DispatchEvidence는 간선의 Candidate(CHA 팬아웃·linkname 묶음 전용 관계)를 수확했다는 표시다.
	// 있으면 Candidate가 없는 간선은 확정 관계이고, 없는 옛 문서에서는 팬아웃 간선과
	// 확정 간선을 구분할 수 없다 — 순회가 근거 등급을 싣지 않는 근거다.
	DispatchEvidence bool `json:"dispatchEvidence,omitempty"`
	// ModuleLocalDispatch는 패키지 스코프에 이름이 없는 모듈 인터페이스(단언·type switch의
	// 리터럴, 함수 안 선언, 이름 없는 제약)의 메서드 호출까지 CHA로 퍼뜨렸다는 수확 표시다.
	// 없는 옛 문서에서는 그런 선택적 인터페이스 관용구로만 불리는 메서드가 거짓으로 dead일 수
	// 있다 — dead가 재수확을 권하는 근거다.
	ModuleLocalDispatch bool `json:"moduleLocalDispatch,omitempty"`
	// APIShapes는 정점의 Struct·Embedded·Promoted·MethodSet·PointerReceiver·Signature를 수확했다는 표시다 — 없는 옛 문서에서 그 필드의 부재는
	// "몰랐다"이고, diff는 필드·간선 사실로 증명되는 차이만 판정한다.
	APIShapes bool `json:"apiShapes,omitempty"`
	// AliasShapes는 별칭과 포인터 타입의 정점에 가리키는 타입의 형태(Alias·Underlying과, 별칭의 Struct·Fields·Interface·
	// Methods 등)를 실었다는 표시다. APIShapes만 있는 옛 문서에서 별칭의 Interface가 없는 것은 "인터페이스가 아니다"가 아니라
	// "몰랐다"다.
	AliasShapes bool `json:"aliasShapes,omitempty"`
	// PointeeShapes는 정점의 Pointee를 실었다는 표시다. AliasShapes만 있는 옛 문서에서 Pointee의 부재는 "몰랐다"다.
	// PointeeMethods는 정점마다 있고 없음으로 가른다.
	PointeeShapes bool `json:"pointeeShapes,omitempty"`
	// Comparability는 type 정점의 NotComparable·ComparableArgs를 수확했다는 표시다 — 없는 옛 문서에서 그 필드의 부재는 "몰랐다"다.
	Comparability bool `json:"comparability,omitempty"`
	// FieldTypeRefs는 field 정점의 TypeRefs를 수확했다는 표시다 — 없는 옛 문서에서는 members 순회가 필드 표기의
	// 문자열로 필드의 타입을 짐작한다.
	FieldTypeRefs bool `json:"fieldTypeRefs,omitempty"`
	// PackageOwnership은 패키지 정점의 External이 빠짐없는 수확 사실이라는 표시다 — 있으면 External 패키지는
	// 경로가 문서 Module로 시작해도(중첩 모듈) 전체 import 경로로 패턴에 맞춘다. 없는 옛 문서는 예전처럼
	// 접두사를 벗긴다.
	PackageOwnership bool `json:"packageOwnership,omitempty"`
}

// WorkspaceModule은 워크스페이스 주 모듈 하나의 경로와 go.mod 디렉터리(Dir, 절대 경로)다.
type WorkspaceModule struct {
	Path string `json:"path"`
	Dir  string `json:"dir,omitempty"`
}

// Limitation은 분석이 보지 못한 것을 그 입력에서 실제로 세어 적는다.
// 상투적 경고는 읽히지 않으므로, 알릴 것이 없으면 비워 둔다.
func (d *Document) Limitation(msg string) {
	d.Limitations = append(d.Limitations, msg)
}
