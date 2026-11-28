package source

import (
	"slices"
	"sort"
	"testing"

	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/internal/testutil"
)

// promotionFixture는 인터페이스 메서드를 임베드 필드에서 승격해 구현하는 모양과, 승격이 인터페이스 구현에
// 쓰이지 않는 이웃 모양을 함께 담은 두 패키지 모듈이다. 모듈 인터페이스(greeter·two·q.Sealed)와 모듈 밖
// 인터페이스(io.Writer, universe error)를 둘 다 쓴다.
func promotionFixture(t *testing.T) string {
	t.Helper()
	return testutil.WriteModule(t, map[string]string{
		"q/q.go": `package q

type Sealed interface {
	Name() string
	seal()
}

type Base struct{}

func (Base) seal() {}

func Accept(s Sealed) string { return s.Name() }
`,
		"main.go": `package main

import (
	"bytes"
	"io"

	"example.com/fixture/q"
)

type greeter interface{ hello() string }

type two interface {
	shout() string
	other() int
}

type base struct{}

func (base) hello() string { return "hi" }

type base2 struct{}

func (base2) hello() string { return "hi2" }

type loud struct{}

func (loud) shout() string { return "HI" }

type quiet struct{}

func (quiet) bye() string { return "bye" }

type gen[T any] struct{ v T }

func (gen[T]) hello() string { return "g" }

// 값 임베드로 모듈 인터페이스를 구현한다.
type direct struct{ base }

// 자기 메서드가 승격 메서드를 가린다 — base는 구현에 쓰이지 않는다.
type shadow struct{ base }

func (shadow) hello() string { return "own" }

// 같은 깊이의 두 hello가 서로를 가려 메서드 집합에 hello가 없다.
type ambiguous struct {
	base
	base2
}

// 여러 단계 승격 — mid는 shout만 있어 어떤 인터페이스도 혼자 구현하지 않는다.
type mid struct{ loud }
type outer struct{ mid }

func (outer) other() int { return 1 }

// 모듈 밖 인터페이스(io.Writer)를 모듈 밖 타입의 포인터 임베드로 구현한다.
type writer struct{ *bytes.Buffer }

// universe error를 임베드한 인터페이스 필드로 구현한다.
type wrapped struct{ error }

// 임베드한 인터페이스 필드로 구현한다.
type holder struct{ greeter }

// 인스턴스화한 제네릭 타입을 임베드한다.
type instance struct{ gen[int] }

// 다른 패키지의 비공개 메서드(봉인)를 임베드로 얻는다.
type sealed struct{ q.Base }

func (sealed) Name() string { return "n" }

// 승격 메서드가 어떤 인터페이스에도 쓰이지 않는다.
type idle struct{ quiet }

// greeter 구현에는 base만 쓰인다 — quiet의 승격 메서드는 어떤 인터페이스에도 들지 않는다.
type mixed struct {
	base
	quiet
}

type pingBase struct{}

func (pingBase) ping() int { return 2 }

type pongBase struct{}

func (pongBase) pong() int { return 3 }

// 함수 안 인터페이스(패키지 스코프 이름 없음)로 ping만 부른다 — 구현에는 pong도 쓰인다.
type local struct {
	pingBase
	pongBase
}

type knockBase struct{}

func (knockBase) knock() string { return "k" }

// 단언 리터럴 인터페이스로 부른다.
type asserted struct{ knockBase }

// 다른 struct 타입으로 정의한 타입 — direct의 필드 객체를 공유한다.
type redefined direct

type genBase[T any] struct {
	base
	v T
}

// 제네릭 인스턴스로 정의한 타입 — genUser가 임베드한 genBase[int]와 인스턴스 필드 객체를 공유한다.
type genDefined genBase[int]

type genUser struct{ genBase[int] }

func main() {
	var g greeter = direct{}
	g = shadow{}
	var t two = outer{}
	var w io.Writer = writer{}
	var e error = wrapped{}
	g = holder{}
	g = instance{}
	_ = q.Accept(sealed{})
	g = mixed{}
	type pinger interface {
		ping() int
		pong() int
	}
	var p pinger = local{}
	_ = p.ping()
	var a any = asserted{}
	_ = a.(interface{ knock() string }).knock()
	g = redefined{}
	g = genUser{}
	_ = genDefined{}
	_, _, _, _, _, _ = g, t, w, e, ambiguous{}, idle{}
}
`,
	})
}

// typeFieldEdges는 문서에서 타입 정점이 필드 정점을 가리키는 간선 전부를 "from -> to" 목록으로 돌려준다. 승격
// 간선은 references이고 위치가 없으며 자기 필드만 가리켜야 하므로, 다른 종류·위치·남의 필드에는 표시를 붙인다.
func typeFieldEdges(doc *graph.Document) []string {
	kinds := map[string]graph.VertexKind{}
	for _, v := range doc.Vertices {
		kinds[v.ID] = v.Kind
	}
	var out []string
	for _, e := range doc.Edges {
		if kinds[e.From] != graph.KindType || kinds[e.To] != graph.KindField {
			continue
		}
		s := e.From + " -> " + e.To
		if e.Kind != graph.EdgeReferences {
			s += " (" + string(e.Kind) + ")"
		}
		if len(e.Positions) > 0 {
			s += " (with positions)"
		}
		if owner, ok := graph.MemberOwner(e.To); !ok || owner != e.From {
			s += " (not its own field)"
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// TestPromotedInterfaceFieldsAreReferencedByOwner는 인터페이스 구현에 쓰이는 승격의 임베드 필드를 소유 타입이
// references로 가리키는지 본다. 예전에는 이름 있는 접근만 간선이 돼, 지우면 인터페이스 만족이 깨져 컴파일되지
// 않는 필드(direct.base, gRPC Unimplemented…Server 꼴의 sealed.Base, writer.Buffer)가 dead에 unreachable로
// 나왔다. 가려진 승격(shadow)·모호한 승격(ambiguous)·인터페이스에 쓰이지 않는 승격(idle, mixed의 quiet)에는
// 간선이 없고, 여러 단계 승격은 단계마다 자기 소유 타입에서 긋는다. 이름 없는 모듈 인터페이스(함수 안 선언,
// 단언 리터럴)는 그 인터페이스로 메서드를 부르는 지점에서 판정해, 부르지 않은 메서드(pong)의 임베드도 잇는다.
// 필드 객체를 공유하는 타입(type redefined direct, type genDefined genBase[int])도 각 소유 타입이 자기 필드만
// 가리킨다 — 필드 객체로 ID를 찾던 때는 direct → (redefined).base, genBase → (genDefined).base처럼 남의 필드를
// 가리켜, dead가 그 필드를 세지 않은 채 보고에서 뺐다.
func TestPromotedInterfaceFieldsAreReferencedByOwner(t *testing.T) {
	dir := promotionFixture(t)
	doc, err := Load(Options{Dir: dir, Level: graph.LevelSymbol})
	if err != nil {
		t.Fatal(err)
	}
	m := "example.com/fixture."
	want := []string{
		m + "asserted -> " + m + "(asserted).knockBase",
		m + "direct -> " + m + "(direct).base",
		m + "genBase -> " + m + "(genBase).base",
		m + "genDefined -> " + m + "(genDefined).base",
		m + "genUser -> " + m + "(genUser).genBase",
		m + "holder -> " + m + "(holder).greeter",
		m + "instance -> " + m + "(instance).gen",
		m + "local -> " + m + "(local).pingBase",
		m + "local -> " + m + "(local).pongBase",
		m + "mid -> " + m + "(mid).loud",
		m + "mixed -> " + m + "(mixed).base",
		m + "outer -> " + m + "(outer).mid",
		m + "redefined -> " + m + "(redefined).base",
		m + "sealed -> " + m + "(sealed).Base",
		m + "wrapped -> " + m + "(wrapped).error",
		m + "writer -> " + m + "(writer).Buffer",
	}
	if got := typeFieldEdges(doc); !slices.Equal(got, want) {
		t.Fatalf("type-to-field edges:\n got %q\nwant %q", got, want)
	}
}

// TestPromotionEdgesNeedFieldVertices는 필드 정점이 없는 type 레벨에서 승격 간선도, 그 때문에 늘어난 생략
// 참조 수도 없는지 본다 — addEdge는 없는 대상을 생략 참조로 세므로 정점을 먼저 확인해야 한다.
func TestPromotionEdgesNeedFieldVertices(t *testing.T) {
	dir := promotionFixture(t)
	doc, err := Load(Options{Dir: dir, Level: graph.LevelType})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range doc.Edges {
		if _, member := graph.MemberOwner(e.To); member {
			t.Fatalf("type level must have no member edges: %+v", e)
		}
	}
	if _, module := omittedCounts(t, doc); module != 0 {
		t.Fatalf("promotion must not count omitted module references at type level: %q", doc.Limitations)
	}
}
