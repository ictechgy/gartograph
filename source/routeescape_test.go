// 라우터가 추적 밖으로 나가는 경우의 회귀 테스트 — root 앵커는 경로의 시작을 증명한 등록에만 붙어야 한다.
package source

import (
	"fmt"
	"strings"
	"testing"
)

// httpHeader는 net/http fixture의 공통 머리다. opaque는 요청 경로를 고칠 수 있는 미들웨어라 추적하지 않는다.
const httpHeader = `package app

import "net/http"

func h(w http.ResponseWriter, r *http.Request) {}

func opaque(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/moved" + r.URL.Path
		next.ServeHTTP(w, r)
	})
}

func logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			return
		}
		next.ServeHTTP(w, r.WithContext(r.Context()))
	})
}
`

// chiHeader는 chi fixture의 공통 머리다.
const chiHeader = `package app

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func h(w http.ResponseWriter, r *http.Request) {}

func opaque(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/moved" + r.URL.Path
		next.ServeHTTP(w, r)
	})
}
`

// routeCase는 본문 하나와 기대 사실이다. unresolved면 unresolved-route-prefix 한계가 있어야 하고, 아니면 없어야 한다.
type routeCase struct {
	name, body string
	want       []string
	unresolved bool
}

// runRouteCases는 사례마다 모듈을 만들어 사실과 한계를 대조한다. usr는 h 하나라 비교에서 뗀다.
func runRouteCases(t *testing.T, header string, cases []routeCase, frameworks ...string) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": header + c.body}, frameworks...))
			for i := range doc.Facts {
				doc.Facts[i].Symbol = nil
				doc.Facts[i].TrailingSlash = ""
			}
			assertFacts(t, doc, c.want)
			unresolved := false
			for _, l := range doc.Limitations {
				unresolved = unresolved || strings.HasPrefix(l, "unresolved-route-prefix:")
			}
			if unresolved != c.unresolved {
				t.Errorf("unresolved-route-prefix = %v, want %v: %q", unresolved, c.unresolved, doc.Limitations)
			}
		})
	}
}

// TestStripPrefixRouters는 StripPrefix가 변수·래퍼·서버 진입점을 거쳐도 접두사를 잃지 않는지 본다.
func TestStripPrefixRouters(t *testing.T) {
	runRouteCases(t, httpHeader, []routeCase{
		{name: "variable", body: `
func Serve() {
	sub := http.NewServeMux()
	sub.HandleFunc("GET /users", h)
	stripped := http.StripPrefix("/api", sub)
	root := http.NewServeMux()
	root.Handle("/api/", stripped)
	http.ListenAndServe(":80", root)
}`, want: []string{"GET /api/users root"}},
		{name: "listen and serve", body: `
func Serve() {
	v1 := http.NewServeMux()
	v1.HandleFunc("GET /orders", h)
	http.ListenAndServe(":80", http.StripPrefix("/v1", v1))
}`, want: []string{"GET /v1/orders root"}},
		{name: "server handler field", body: `
func Serve() {
	v1 := http.NewServeMux()
	v1.HandleFunc("GET /orders", h)
	srv := &http.Server{Handler: http.StripPrefix("/v1", v1)}
	srv.ListenAndServe()
}`, want: []string{"GET /v1/orders root"}},
		{name: "opaque middleware", body: `
func Serve() {
	sub := http.NewServeMux()
	sub.HandleFunc("GET /users", h)
	root := http.NewServeMux()
	root.Handle("/api/", opaque(http.StripPrefix("/api", sub)))
	http.ListenAndServe(":80", root)
}`, want: []string{"ANY /api/ root", "ANY /api/{**} root", "GET /api/users base"}, unresolved: true},
		{name: "proven pass-through middleware", body: `
func Serve() {
	sub := http.NewServeMux()
	sub.HandleFunc("GET /users", h)
	root := http.NewServeMux()
	root.Handle("/api/", logged(http.StripPrefix("/api", sub)))
	http.ListenAndServe(":80", logged(root))
}`, want: []string{"GET /api/users root"}},
		{name: "pass-through middleware keeps two routers apart", body: `
func Serve() {
	a, b := http.NewServeMux(), http.NewServeMux()
	a.HandleFunc("GET /x", h)
	b.HandleFunc("GET /y", h)
	root := http.NewServeMux()
	root.Handle("/a/", http.StripPrefix("/a", logged(a)))
	root.Handle("/b/", http.StripPrefix("/b", logged(b)))
}`, want: []string{"GET /a/x root", "GET /b/y root"}},
		{name: "external parent", body: `
func Register(parent *http.ServeMux) {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /mux", h)
	parent.Handle("/api/", http.StripPrefix("/api", inner))
}`, want: []string{"GET /api/mux base"}, unresolved: true},
		{name: "external parent without strip", body: `
func Register(parent *http.ServeMux) {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /api/mux", h)
	parent.Handle("/api/", inner)
}`, want: []string{"GET /api/mux base"}, unresolved: true},
		{name: "strip through a nested mux", body: `
func Serve() {
	leaf, mid, root := http.NewServeMux(), http.NewServeMux(), http.NewServeMux()
	leaf.HandleFunc("GET /in/leaf", h)
	mid.Handle("/in/", leaf)
	root.Handle("/api/", http.StripPrefix("/api", mid))
}`, want: []string{"GET /api/in/leaf root"}},
		{name: "strip never served", body: `
func Handler() http.Handler {
	sub := http.NewServeMux()
	sub.HandleFunc("GET /users", h)
	return http.StripPrefix("/api", sub)
}`, want: []string{"GET /api/users base"}, unresolved: true},
		{name: "strip of a file server stays opaque", body: `
func Serve() {
	root := http.NewServeMux()
	root.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("."))))
}`, want: []string{"ANY /static/ root", "ANY /static/{**} root"}},
	})
}

// TestEscapedRouters는 모델링하지 않은 자리로 나간 라우터가 root를 주장하지 않는지 본다.
func TestEscapedRouters(t *testing.T) {
	runRouteCases(t, httpHeader+"\nvar sink any\n", []routeCase{
		{name: "opaque function argument", body: `
func Serve() { m := http.NewServeMux(); m.HandleFunc("GET /a", h); http.ListenAndServe(":80", opaque(m)) }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "function value argument", body: `
func Serve(wrap func(http.Handler) http.Handler) { m := http.NewServeMux(); m.HandleFunc("GET /a", h); wrap(m) }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "slice literal", body: `
func Serve() []http.Handler { m := http.NewServeMux(); m.HandleFunc("GET /a", h); return []http.Handler{m} }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "map element", body: `
func Serve(all map[string]http.Handler) { m := http.NewServeMux(); m.HandleFunc("GET /a", h); all["a"] = m }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "any variable", body: `
func Serve() { m := http.NewServeMux(); m.HandleFunc("GET /a", h); sink = m }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "any struct field", body: `
type box struct{ v any }
func Serve() box { m := http.NewServeMux(); m.HandleFunc("GET /a", h); return box{v: m} }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "channel", body: `
func Serve(c chan http.Handler) { m := http.NewServeMux(); m.HandleFunc("GET /a", h); c <- m }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "append", body: `
func Serve(all []http.Handler) { m := http.NewServeMux(); m.HandleFunc("GET /a", h); _ = append(all, m) }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "address taken", body: `
func swap(p **http.ServeMux) {}
func Serve() { m := http.NewServeMux(); swap(&m); m.HandleFunc("GET /a", h) }`,
			want: []string{"GET /a base"}, unresolved: true},
		{name: "handler that rewrites the request", body: `
func Serve() {
	m, root := http.NewServeMux(), http.NewServeMux()
	m.HandleFunc("GET /a", h)
	root.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { r.URL.Path = r.URL.Path[4:]; m.ServeHTTP(w, r) })
}`, want: []string{"ANY /api/ root", "ANY /api/{**} root", "GET /a base"}, unresolved: true},
		{name: "handler type serving its field", body: `
type guard struct{ next http.Handler }
func (g guard) ServeHTTP(w http.ResponseWriter, r *http.Request) { g.next.ServeHTTP(w, r) }
func Serve() {
	m, root := http.NewServeMux(), http.NewServeMux()
	m.HandleFunc("GET /a", h)
	root.Handle("/api/", http.StripPrefix("/api", guard{next: m}))
}`, want: []string{"GET /api/a root"}},
		{name: "curried pass-through middleware", body: `
func auth(key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })
	}
}
func Serve() { m := http.NewServeMux(); m.HandleFunc("GET /a", h); http.ListenAndServe(":80", auth("k")(m)) }`,
			want: []string{"GET /a root"}},
		{name: "module field and constructor stay root", body: `
type Server struct{ mux *http.ServeMux }
func New(m *http.ServeMux) *Server { return &Server{mux: m} }
func Serve() { s := New(http.NewServeMux()); s.mux.HandleFunc("GET /a", h); http.ListenAndServe(":80", s.mux) }`,
			want: []string{"GET /a root"}},
		{name: "module interface argument stays root", body: `
type module interface{ Register(m *http.ServeMux) }
type users struct{}
func (users) Register(m *http.ServeMux) { m.HandleFunc("GET /users", h) }
func Serve(all []module) { m := http.NewServeMux(); for _, x := range all { x.Register(m) } }`,
			want: []string{"GET /users root"}},
	})
}

// TestReturnedRouters는 라우터가 함수 결과로 나오는 여러 모양의 마운트를 고정한다.
func TestReturnedRouters(t *testing.T) {
	sub := func(path string) string { return fmt.Sprintf("r := chi.NewRouter(); r.Get(%q, h)", path) }
	runRouteCases(t, chiHeader, []routeCase{
		{name: "bare named return", body: `
func bare() (r chi.Router) { r = chi.NewRouter(); r.Get("/bare", h); return }
func Serve() { m := chi.NewRouter(); m.Mount("/api", bare()) }`, want: []string{"GET /api/bare root"}},
		{name: "tuple pass-through", body: `
func one() (chi.Router, error) { ` + sub("/t") + `; return r, nil }
func two() (chi.Router, error) { return one() }
func Serve() { m := chi.NewRouter(); x, _ := two(); m.Mount("/api", x) }`, want: []string{"GET /api/t root"}},
		{name: "function literal", body: `
func Serve() {
	lit := func() chi.Router { ` + sub("/lit") + `; return r }
	m := chi.NewRouter()
	m.Mount("/api", lit())
}`, want: []string{"GET /api/lit root"}},
		{name: "constructors in a slice", body: `
func build() chi.Router { ` + sub("/s") + `; return r }
func Serve() {
	m := chi.NewRouter()
	for _, f := range []func() chi.Router{build} { m.Mount("/api", f()) }
}`, want: []string{"ANY /api root", "ANY /api/ root", "ANY /api/{**} root", "GET /s base"}, unresolved: true},
		{name: "opaque mount", body: `
func Serve() { ` + sub("/users") + `; m := chi.NewRouter(); m.Mount("/api", opaque(r)) }`,
			want: []string{"ANY /api root", "ANY /api/ root", "ANY /api/{**} root", "GET /users base"}, unresolved: true},
		{name: "external parent", body: `
func Register(parent chi.Router) { ` + sub("/users") + `; parent.Mount("/api", r) }`,
			want: []string{"GET /api/users base"}, unresolved: true},
		{name: "registrar called directly and through a slice", body: `
func reg(r chi.Router) { r.Get("/reg", h) }
func Serve() {
	m := chi.NewRouter()
	reg(m)
	for _, f := range []func(chi.Router){reg} { m.Route("/dyn", func(r chi.Router) { f(r) }) }
}`, want: []string{"GET /reg base", "GET /reg root"}, unresolved: true},
		{name: "chi handle with strip", body: `
func Serve() {
	mux := http.NewServeMux(); mux.HandleFunc("GET /x", h)
	m := chi.NewRouter(); m.Handle("/api/*", http.StripPrefix("/api", mux))
}`, want: []string{"ANY /api/ root", "ANY /api/{**} root", "GET /api/x root"}},
		{name: "method expression", body: `
func Serve() { c := chi.NewRouter(); (*chi.Mux).Get(c, "/method", h) }`, want: []string{"GET /method root"}},
		{name: "method values", body: `
func Serve() {
	c := chi.NewRouter()
	get, post := c.Get, (*chi.Mux).Post
	get("/value", h)
	post(c, "/expr", h)
}`, want: []string{"GET /value root", "POST /expr root"}},
	}, "chi")
}

// TestFunctionValueRegistrationIsCounted는 따라가지 못한 등록 함수 값이 조용히 사라지지 않는지 본다.
func TestFunctionValueRegistrationIsCounted(t *testing.T) {
	doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": httpHeader + `
func each(add func(string, func(http.ResponseWriter, *http.Request))) { add("/x", h) }
func Serve() { m := http.NewServeMux(); each(m.HandleFunc) }
`}))
	assertFacts(t, doc, []string{})
	assertLimitation(t, doc, "route-coverage: 1 use(s) of a route registration method", "")
}

// ginGroups는 그룹 변수를 다른 식으로 다시 대입하는 gin fixture다.
func ginGroups(assign, rest string) string {
	return `package app

import "github.com/gin-gonic/gin"

func h(c *gin.Context) {}

func Serve() {
	g := gin.New()
	a, b := g.Group("/one"), g.Group("/two")
	groups := []*gin.RouterGroup{a, b}
	_ = groups
	target := a
	target = ` + assign + `
	target.GET("/gin", h)
}
` + rest
}

// TestReassignedRouters는 풀지 못한 재대입 뒤에 옛 그룹만 확정하지 않는지 본다.
func TestReassignedRouters(t *testing.T) {
	runRouteCases(t, "", []routeCase{
		{name: "slice element", body: ginGroups("groups[1]", ""), want: []string{"GET /gin base"}, unresolved: true},
		{name: "known group", body: ginGroups("b", ""), want: []string{"GET /one/gin root", "GET /two/gin root"}},
		{name: "range variable", body: ginGroups("a\n\tfor _, target = range groups {\n\t}", ""),
			want: []string{"GET /gin base"}, unresolved: true},
	}, "gin")
}

// delegates는 g.Group("/two")를 n단 위임으로 돌려주는 함수들이다. reverse면 호출되는 쪽을 먼저 선언한다.
func delegates(n int, reverse bool) string {
	var out string
	for i := 0; i <= n; i++ {
		body := fmt.Sprintf("return f%d(g)", i+1)
		if i == n {
			body = `return g.Group("/two")`
		}
		decl := fmt.Sprintf("func f%d(g *gin.RouterGroup) *gin.RouterGroup { %s }\n", i, body)
		if reverse {
			out = decl + out
		} else {
			out += decl
		}
	}
	return out
}

// TestLongDelegationConverges는 위임 사슬의 길이와 선언 순서가 결과를 바꾸지 않는지 본다.
func TestLongDelegationConverges(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		src := ginGroups("f0(&g.RouterGroup)", delegates(230, reverse))
		doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": src}, "gin"))
		assertFacts(t, doc, []string{"GET /one/gin root ts=optional usr=app.h", "GET /two/gin root ts=optional usr=app.h"})
	}
}

// TestCappedFlowIsReported는 전파가 상한에서 멈추면 경로를 확정하지 않고 공백으로 알리는지 본다.
func TestCappedFlowIsReported(t *testing.T) {
	old := maxFlowSteps
	maxFlowSteps = 10
	t.Cleanup(func() { maxFlowSteps = old })
	doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": ginGroups("f0(&g.RouterGroup)", delegates(30, false))}, "gin"))
	assertFacts(t, doc, []string{"GET /gin base usr=app.h"})
	assertLimitation(t, doc, "route-coverage:", "step limit")
	assertLimitation(t, doc, "unresolved-route-prefix:", "")
}

// TestEchoDynamicMethodScope는 동사를 모르는 echo 등록의 한계가 실제로 처리하는 여러 세그먼트 요청까지 덮는지 본다.
func TestEchoDynamicMethodScope(t *testing.T) {
	doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": `package app

import "github.com/labstack/echo/v4"

func ok(c echo.Context) error { return nil }

func Serve(method string) {
	e := echo.New()
	e.Add(method, "/echo/:id", ok)
}
`}, "echo"))
	assertFacts(t, doc, []string{})
	scope := scopeOf(doc, assertLimitation(t, doc, "route-coverage:", "non-constant value"))
	if scope == nil || fmt.Sprint(scope.TemplatePrefixes) != "[/echo]" || len(scope.Templates) != 0 || len(scope.Methods) != 0 {
		t.Fatalf("scope = %+v, want templatePrefixes [/echo] for every method", scope)
	}
	for _, path := range []string{"/echo/a", "/echo/a/b"} {
		if !scopeApplies(scope.asJSON(), scopeProbe{Side: "call", Method: "GET", Template: path}) {
			t.Errorf("the scope does not cover GET %s", path)
		}
	}
}

// TestDotDotDirectoriesAreInside는 `..`로 시작하는 디렉터리의 사실이 빠지지 않는지 본다.
func TestDotDotDirectoriesAreInside(t *testing.T) {
	dir := routeModule(t, "1.27", map[string]string{
		"main.go":         "package main\n\nimport (\n\t\"net/http\"\n\n\tapi \"example.com/fixture/..api\"\n)\n\nfunc main() { api.Reg(http.NewServeMux()) }\n",
		"..api/server.go": "package api\n\nimport \"net/http\"\n\nfunc h(w http.ResponseWriter, r *http.Request) {}\n\nfunc Reg(m *http.ServeMux) { m.HandleFunc(\"GET /hidden\", h) }\n"})
	assertFacts(t, routeDoc(t, dir), []string{"GET /hidden root ts=strict"})
}

// TestDynamicRouteTextKeepsRunes는 긴 동적 경로 식을 문자 경계에서 자르는지 본다.
func TestDynamicRouteTextKeepsRunes(t *testing.T) {
	doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": httpHeader + `
func Serve(m *http.ServeMux, s string) { m.HandleFunc("` + strings.Repeat("가", 74) + `"+s, h) }
`}))
	if len(doc.Facts) != 1 || strings.ContainsRune(doc.Facts[0].Channel, '\uFFFD') || len(doc.Facts[0].Channel) > 200 {
		t.Errorf("facts = %+v, want one channel cut on a rune boundary", doc.Facts)
	}
}
