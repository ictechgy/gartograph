package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/internal/testutil"
)

// promotionDeadFixture는 protoc-gen-go-grpc 꼴 모듈이다: 서비스 인터페이스에 비공개 표지 메서드가 있어 구현은
// Unimplemented…Server를 값으로 임베드해야 하고, 임베드 필드는 이름으로 읽히지 않는다. server는 등록돼 인터페이스로
// 불리고, spare는 같은 임베드를 갖지만 인터페이스로 쓰이지 않으며, idle의 임베드는 어떤 인터페이스 구현에도 쓰이지 않는다.
func promotionDeadFixture(t *testing.T) string {
	t.Helper()
	return testutil.WriteModule(t, map[string]string{
		"pb/pb.go": `package pb

type GreeterServer interface {
	SayHello(name string) string
	mustEmbedUnimplementedGreeterServer()
}

type UnimplementedGreeterServer struct{}

func (UnimplementedGreeterServer) SayHello(string) string               { return "unimplemented" }
func (UnimplementedGreeterServer) mustEmbedUnimplementedGreeterServer() {}

var registered []GreeterServer

func RegisterGreeterServer(s GreeterServer) { registered = append(registered, s) }

func Serve() {
	for _, s := range registered {
		_ = s.SayHello("x")
	}
}
`,
		"main.go": `package main

import "example.com/fixture/pb"

type server struct{ pb.UnimplementedGreeterServer }

type spare struct{ pb.UnimplementedGreeterServer }

type quiet struct{}

func (quiet) bye() string { return "bye" }

type idle struct{ quiet }

func main() {
	pb.RegisterGreeterServer(&server{})
	pb.Serve()
	_, _ = spare{}, idle{}
}
`,
	})
}

// TestDeadKeepsInterfacePromotedFields는 dead가 인터페이스 구현에 쓰이는 임베드 필드를 unreachable로 보고하지
// 않고, 그 규칙으로만 산 필드 수를 limitation으로 세는지(CLI 텍스트·JSON과 MCP가 같은 값), explain이 그 걸음을
// 표시하는지 본다. 예전에는
// server.UnimplementedGreeterServer가 unreachable로 나왔다 — 그 필드를 지우면 &server{}가 GreeterServer를 구현하지
// 못해 컴파일되지 않는다. spare는 인터페이스로 쓰이지 않아 실제로는 필드가 쓰이지 않을 수 있는 몫이라 수에 든다.
func TestDeadKeepsInterfacePromotedFields(t *testing.T) {
	dir := promotionDeadFixture(t)
	const limitation = "2 embedded fields count as reachable only because a reachable struct type that embeds " +
		"them (directly or through other embedded fields) implements an interface through methods promoted from them"
	code, out, errb := run(t, "dead", "--dir", dir)
	if code != 0 {
		t.Fatalf("dead exited %d: %s", code, errb)
	}
	for _, gone := range []string{"(server).UnimplementedGreeterServer", "(spare).UnimplementedGreeterServer"} {
		if strings.Contains(out, gone) {
			t.Fatalf("an embedded field that implements an interface must not be reported (%s):\n%s", gone, out)
		}
	}
	if !strings.Contains(out, "unreachable field: example.com/fixture.(idle).quiet") {
		t.Fatalf("an embedded field no interface needs must stay reported:\n%s", out)
	}
	if !strings.Contains(out, "  - "+limitation) {
		t.Fatalf("dead must count the fields kept only by promotion:\n%s", out)
	}

	answers := runMcpTools(t, []string{"--dir", dir}, mcpCall(1, "gartograph_dead", `{}`))
	requireCLIReport(t, "dead", answers[0], cliReport(t, "dead", "--format", "json", "--dir", dir))
	var rep deadReport
	if err := json.Unmarshal([]byte(answers[0].text), &rep); err != nil {
		t.Fatal(err)
	}
	if !hasLimitation(rep.Limitations, limitation, "") {
		t.Fatalf("MCP dead must carry the promotion count: %v", rep.Limitations)
	}

	// explain은 승격 간선 걸음을 표시한다 — 필드 이름을 적은 코드를 찾지 않게. 다른 걸음은 표시하지 않는다.
	code, out, errb = run(t, "dead", "--dir", dir, "--explain", "example.com/fixture.(server).UnimplementedGreeterServer")
	if code != 0 {
		t.Fatalf("dead --explain exited %d: %s", code, errb)
	}
	wantSteps := []string{
		"root: example.com/fixture.main",
		"  -> example.com/fixture.server",
		"  -> example.com/fixture.(server).UnimplementedGreeterServer (interface promotion: a struct embedding " +
			"this field implements an interface through it)",
	}
	if got := strings.Split(strings.TrimSpace(out), "\n"); !slices.Equal(got, wantSteps) {
		t.Fatalf("explain must mark the promotion step:\n got %q\nwant %q", got, wantSteps)
	}
}

// TestDeadCountsSharedDeclarationFields는 선언을 공유하는 타입(type Notice PgError — pgx pgconn의 모양)에서 자기
// 타입으로는 읽히지 않고 다른 타입으로만 읽힌 필드를 보고에서 빼되 limitation으로 세는지 본다(CLI 텍스트·JSON과
// MCP가 같은 값, explain은 그 걸음을 표시). (Notice).Message는 PgError로만 읽혀 세고, (Notice).Detail은 Notice로도
// 읽혀 세지 않으며, 아무도 읽지 않는 Code는 두 타입 모두 그대로 보고된다.
func TestDeadCountsSharedDeclarationFields(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": `package main

type PgError struct {
	Message string
	Detail  string
	Code    string
}

type Notice PgError

func main() {
	e := &PgError{}
	_ = e.Message
	_ = e.Detail
	n := (*Notice)(e)
	_ = n.Detail
}
`,
	})
	const limitation = "1 fields count as reachable only because another type that shares their declaration " +
		"(type T2 T1, type H G[int]) uses them; no reachable code names them through their own type"
	code, out, errb := run(t, "dead", "--dir", dir)
	if code != 0 {
		t.Fatalf("dead exited %d: %s", code, errb)
	}
	for _, want := range []string{"unreachable field: example.com/fixture.(Notice).Code (exported)\n",
		"unreachable field: example.com/fixture.(PgError).Code (exported)\n", "  - " + limitation + "\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dead output must contain %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "(Notice).Message") || strings.Contains(out, "(Notice).Detail") {
		t.Fatalf("fields whose shared declaration is read must not be reported:\n%s", out)
	}

	answers := runMcpTools(t, []string{"--dir", dir}, mcpCall(1, "gartograph_dead", `{}`))
	requireCLIReport(t, "dead", answers[0], cliReport(t, "dead", "--format", "json", "--dir", dir))
	var rep deadReport
	if err := json.Unmarshal([]byte(answers[0].text), &rep); err != nil {
		t.Fatal(err)
	}
	if !hasLimitation(rep.Limitations, limitation, "") {
		t.Fatalf("MCP dead must carry the shared-declaration count: %v", rep.Limitations)
	}

	code, out, errb = run(t, "dead", "--dir", dir, "--explain", "example.com/fixture.(Notice).Message")
	if code != 0 {
		t.Fatalf("dead --explain exited %d: %s", code, errb)
	}
	wantSteps := []string{"root: example.com/fixture.main",
		"  -> example.com/fixture.(Notice).Message (shared declaration: this step names it through another type that " +
			"shares its declaration)"}
	if got := strings.Split(strings.TrimSpace(out), "\n"); !slices.Equal(got, wantSteps) {
		t.Fatalf("explain must mark the shared-declaration step:\n got %q\nwant %q", got, wantSteps)
	}
}

// TestExplainSharedStepIsPerStep는 explain의 공유 선언 표시가 그 걸음만의 사실을 말하는지 본다. (P2).p는 f가 P1으로
// 읽고(짧은 경로), g → h에서 h가 P2로 읽는다(자기 타입, 도달함). 그래서 dead는 (P2).p를 보고하지도 공유 수로 세지도
// 않고, explain이 고른 짧은 경로의 공유 걸음은 "이 걸음은 다른 타입으로 읽는다"고만 말한다 — 예전 문구 "named only
// through another type"은 h의 읽기와 맞지 않는 거짓이었다.
func TestExplainSharedStepIsPerStep(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": `package main

type P1 struct{ p int }

type P2 P1

func f() int { return P1{}.p }
func g() int { return h() }
func h() int { return P2{}.p }

func main() {
	_ = f()
	_ = g()
}
`,
	})
	code, out, errb := run(t, "dead", "--dir", dir)
	if code != 0 || strings.Contains(out, "(P2).p") || strings.Contains(out, "count as reachable only because another") {
		t.Fatalf("(P2).p is read through P2 by the reachable h — neither reported nor counted (exit %d):\n%s%s",
			code, out, errb)
	}
	code, out, errb = run(t, "dead", "--dir", dir, "--explain", "example.com/fixture.(P2).p")
	if code != 0 {
		t.Fatalf("dead --explain exited %d: %s", code, errb)
	}
	want := []string{"root: example.com/fixture.main", "  -> example.com/fixture.f",
		"  -> example.com/fixture.(P2).p (shared declaration: this step names it through another type that shares " +
			"its declaration)"}
	if got := strings.Split(strings.TrimSpace(out), "\n"); !slices.Equal(got, want) {
		t.Fatalf("explain:\n got %q\nwant %q", got, want)
	}
}
