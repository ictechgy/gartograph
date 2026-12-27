// 요청 경로를 고치거나 라우터를 추적 밖으로 내보내는 자리의 회귀 테스트 — 경로의 시작을 증명하지 못한 등록은 base로
// 남고 한계로 세야 한다. 경로를 보존하는 같은 모양의 대조군은 접두사까지 이어져야 한다.
package source

import (
	"strings"
	"testing"
)

// mountUnder는 m을 /api 아래에 handler로 감싸 놓고 서버 진입점까지 잇는 본문이다.
func mountUnder(handler string) string {
	return `
func Serve() {
	m := http.NewServeMux()
	m.HandleFunc("GET /b", h)
	root := http.NewServeMux()
	root.Handle("/api/", http.StripPrefix("/api", ` + handler + `))
	http.ListenAndServe(":80", root)
}
`
}

// TestStructMiddlewareRewrites는 ServeHTTP가 요청을 고치는 구조체 미들웨어를 투명한 전달로 잇지 않는지 본다.
func TestStructMiddlewareRewrites(t *testing.T) {
	header := strings.Replace(httpHeader, `import "net/http"`, "import (\n\t\"net/http\"\n\t\"net/url\"\n\t\"strings\"\n)\n\nvar _ = strings.TrimPrefix\nvar _ *url.URL", 1)
	guard := func(body string) string {
		return "\ntype guard struct{ next http.Handler }\n\nfunc (g guard) ServeHTTP(w http.ResponseWriter, r *http.Request) {\n" + body + "\n}\n" + mountUnder("guard{next: m}")
	}
	base, root := []string{"ANY /api/ root", "ANY /api/{**} root", "GET /b base"}, []string{"GET /api/b root"}
	runRouteCases(t, header, []routeCase{
		{name: "trimmed path", want: base, unresolved: true, body: guard(`	if !strings.HasPrefix(r.URL.Path, "/v2/") {
		http.NotFound(w, r)
		return
	}
	r.URL.Path = strings.TrimPrefix(r.URL.Path, "/v2")
	g.next.ServeHTTP(w, r)`)},
		{name: "url alias", want: base, unresolved: true, body: guard(`	u := r.URL
	u.Path = "/x"
	g.next.ServeHTTP(w, r)`)},
		{name: "shallow copy", want: base, unresolved: true, body: guard(`	tmp := r.WithContext(r.Context())
	tmp.URL.Path = "/x"
	g.next.ServeHTTP(w, r)`)},
		{name: "replaced url", want: base, unresolved: true, body: guard(`	r.URL = &url.URL{Path: "/x"}
	g.next.ServeHTTP(w, r)`)},
		{name: "unchanged", want: root, body: guard(`	if r.URL.Path == "/health" {
		return
	}
	g.next.ServeHTTP(w, r)`)},
		{name: "unchanged copy", want: root, body: guard(`	g.next.ServeHTTP(w, r.WithContext(r.Context()))`)},
	})
}

// TestFuncMiddlewareCopies는 요청의 얕은 복사가 URL을 공유한다는 것을 놓치지 않는지 본다.
func TestFuncMiddlewareCopies(t *testing.T) {
	wrap := func(body string) string {
		return "\nfunc mw(next http.Handler) http.Handler {\n\treturn http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {\n" + body + "\n\t})\n}\n" + mountUnder("mw(m)")
	}
	header := strings.Replace(httpHeader, `import "net/http"`, "import (\n\t\"net/http\"\n\t\"strings\"\n)\n\nvar _ = strings.TrimPrefix", 1)
	base, root := []string{"ANY /api/ root", "ANY /api/{**} root", "GET /b base"}, []string{"GET /api/b root"}
	const trim = "\n\t\ttmp.URL.Path = strings.TrimPrefix(tmp.URL.Path, \"/copy\")\n"
	runRouteCases(t, header, []routeCase{
		{name: "copy written and passed", want: base, unresolved: true, body: wrap("\t\ttmp := r.WithContext(r.Context())" + trim + "\t\tnext.ServeHTTP(w, tmp)")},
		{name: "copy written, original passed", want: base, unresolved: true, body: wrap("\t\ttmp := r.WithContext(r.Context())" + trim + "\t\tnext.ServeHTTP(w, r)")},
		{name: "clone written and passed", want: base, unresolved: true, body: wrap("\t\ttmp := r.Clone(r.Context())" + trim + "\t\tnext.ServeHTTP(w, tmp)")},
		{name: "struct copy", want: base, unresolved: true, body: wrap("\t\tc := *r\n\t\ttmp := &c" + trim + "\t\tnext.ServeHTTP(w, tmp)")},
		{name: "copy unmarshalled", want: base, unresolved: true, body: wrap("\t\ttmp := r.WithContext(r.Context())\n\t\ttmp.URL.UnmarshalBinary([]byte(strings.TrimPrefix(tmp.URL.Path, \"/v2\")))\n\t\tnext.ServeHTTP(w, tmp)")},
		{name: "url passed on", want: base, unresolved: true, body: "\nfunc edit(any) {}\n" + wrap("\t\tedit(r.URL)\n\t\tnext.ServeHTTP(w, r)")},
		{name: "url address passed on", want: base, unresolved: true, body: "\nfunc edit(any) {}\n" + wrap("\t\tedit(&r.URL)\n\t\tnext.ServeHTTP(w, r)")},
		{name: "url method value", want: base, unresolved: true, body: wrap("\t\tset := r.URL.UnmarshalBinary\n\t\tset([]byte(\"/x\"))\n\t\tnext.ServeHTTP(w, r)")},
		{name: "url reads", want: root, body: wrap("\t\t_, _ = r.URL.String(), r.URL.Query()\n\t\t_, _ = r.URL.Parse(\"/x\")\n\t\t_, _ = r.URL.Host, r.URL.User\n\t\tnext.ServeHTTP(w, r)")},
		{name: "helper writes", want: base, unresolved: true, body: "\nfunc move(r *http.Request) { r.URL.Path = \"/x\" }\n" + wrap("\t\tmove(r)\n\t\tnext.ServeHTTP(w, r)")},
		{name: "unchanged copy variable", want: root, body: wrap("\t\ttmp := r.WithContext(r.Context())\n\t\tnext.ServeHTTP(w, tmp)")},
		{name: "unchanged clone", want: root, body: wrap("\t\tnext.ServeHTTP(w, r.Clone(r.Context()))")},
	})
}

// TestRoutersEscapeInContainers는 구조체·슬라이스·맵·반환값에 담겨 나간 라우터가 단독 root로 남지 않는지 본다.
func TestRoutersEscapeInContainers(t *testing.T) {
	const box = "\ntype Box struct{ M http.Handler }\n"
	const mux = "\tm := http.NewServeMux()\n\tm.HandleFunc(\"GET /a\", h)\n"
	const inner = "\ntype inner struct{ M http.Handler }\n\ntype Box struct{ inner }\n\n"
	const build = "\nfunc build() (Box, error) {\n" + mux + "\treturn Box{M: m}, nil\n}\n"
	base, outer := []string{"GET /a base"}, []string{"GET /outer/a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "struct", want: base, unresolved: true, body: box + "func F(send func(Box)) {\n" + mux + "\tsend(Box{M: m})\n}"},
		{name: "struct variable", want: base, unresolved: true, body: box + "func F(send func(Box)) {\n" + mux + "\tb := Box{M: m}\n\tsend(b)\n}"},
		{name: "struct pointer", want: base, unresolved: true, body: box + "func F(send func(*Box)) {\n" + mux + "\tsend(&Box{M: m})\n}"},
		{name: "assigned field", want: base, unresolved: true, body: box + "func F(send func(Box)) {\n" + mux + "\tvar b Box\n\tb.M = m\n\tsend(b)\n}"},
		{name: "slice", want: base, unresolved: true, body: "\nfunc F(send func([]http.Handler)) {\n" + mux + "\tsend([]http.Handler{m})\n}"},
		{name: "map", want: base, unresolved: true, body: "\nfunc F(send func(map[string]http.Handler)) {\n" + mux + "\tsend(map[string]http.Handler{\"a\": m})\n}"},
		{name: "slice of structs", want: base, unresolved: true, body: box + "func F(send func([]Box)) {\n" + mux + "\tsend([]Box{{M: m}})\n}"},
		{name: "returned struct", want: base, unresolved: true, body: box + "func F() Box {\n" + mux + "\treturn Box{M: m}\n}"},
		{name: "named result", want: base, unresolved: true, body: box + "func F() (b Box) {\n" + mux + "\tb.M = m\n\treturn\n}"},
		{name: "named pointer result", want: base, unresolved: true, body: box + "func F() (b *Box, err error) {\n" + mux + "\tb = &Box{M: m}\n\treturn\n}"},
		{name: "forwarded results", want: base, unresolved: true, body: box + "func F() (Box, error) { return build() }\n\nfunc build() (Box, error) {\n" + mux + "\treturn Box{M: m}, nil\n}"},
		{name: "named handler result", want: base, unresolved: true, body: "\ntype pass struct{ next http.Handler }\n\nfunc (p pass) ServeHTTP(w http.ResponseWriter, r *http.Request) { p.next.ServeHTTP(w, r) }\n\nfunc F() (p pass) {\n" + mux + "\tp.next = m\n\treturn\n}"},
		{name: "tuple argument", want: base, unresolved: true, body: "\nfunc F(send func(http.Handler, int)) { send(build()) }\n\nfunc build() (http.Handler, int) {\n" + mux + "\treturn m, 0\n}"},
		{name: "tuple parameters", want: []string{"GET /a root"}, body: "\nfunc F() { serve(build()) }\n\nfunc serve(n int, m http.Handler) { http.ListenAndServe(\":80\", m) }\n\nfunc build() (int, http.Handler) {\n" + mux + "\treturn 0, m\n}"},
		{name: "channel", want: base, unresolved: true, body: box + "func F(out chan Box) {\n" + mux + "\tout <- Box{M: m}\n}"},
		{name: "promoted from an unexported struct", want: base, unresolved: true, body: inner + "func F() (b Box) {\n" + mux + "\tb.M = m\n\treturn\n}"},
		{name: "promoted through a pointer", want: base, unresolved: true, body: "\ntype inner struct{ M http.Handler }\n\ntype Box struct{ *inner }\n\nfunc F(send func(Box)) {\n" + mux + "\tsend(Box{&inner{M: m}})\n}"},
		{name: "unexported field", want: []string{"GET /a root"}, body: "\ntype inner struct{ M http.Handler }\n\ntype Box struct{ in inner }\n\nfunc F() (b Box) {\n" + mux + "\tb.in.M = m\n\treturn\n}"},
		{name: "tuple into a module function", want: []string{"GET /a root"}, body: box + build + "\nfunc F() { serve(build()) }\n\nfunc serve(b Box, e error) { http.ListenAndServe(\":80\", b.M) }"},
		{name: "tuple into a stored module function", want: []string{"GET /a root"}, body: box + build + "\nfunc F() { run := serve; run(build()) }\n\nfunc serve(b Box, e error) { http.ListenAndServe(\":80\", b.M) }"},
		{name: "tuple into an interface", want: base, unresolved: true, body: box + build + "\nfunc F() { keep(build()) }\n\nfunc keep(v any, e error) {}"},
		{name: "method value behind a prefix", want: outer, body: box + build + "\nfunc F() { http.ListenAndServe(\":80\", serve(build())) }\n\nfunc serve(b Box, e error) *http.ServeMux {\n\tf := b.M.ServeHTTP\n\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", http.StripPrefix(\"/outer\", http.HandlerFunc(f)))\n\treturn root\n}"},
		{name: "handler variable behind a prefix", want: outer, body: box + build + "\nfunc F() { serve(build()) }\n\nfunc serve(b Box, e error) {\n\tf := http.HandlerFunc(b.M.ServeHTTP)\n\tg := f\n\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", http.StripPrefix(\"/outer\", g))\n\thttp.ListenAndServe(\":80\", root)\n}"},
		{name: "method value served", want: []string{"GET /a root"}, body: "\nfunc F() {\n" + mux + "\tf := m.ServeHTTP\n\thttp.ListenAndServe(\":80\", http.HandlerFunc(f))\n}"},
		{name: "method value sent away", want: base, unresolved: true, body: "\nfunc F(send func(http.HandlerFunc)) {\n" + mux + "\tf := m.ServeHTTP\n\tsend(f)\n}"},
		{name: "method value returned", want: base, unresolved: true, body: "\nfunc F() http.HandlerFunc {\n" + mux + "\treturn m.ServeHTTP\n}"},
		{name: "method value reassigned", want: []string{"ANY /x/ root", "ANY /x/{**} root", "GET /a base"}, unresolved: true, body: "\nfunc F() {\n" + mux + "\tf := http.HandlerFunc(h)\n\tf = m.ServeHTTP\n\thttp.Handle(\"/x/\", http.StripPrefix(\"/x\", f))\n}"},
		{name: "method value called in a handler", want: []string{"ANY /x/ root", "ANY /x/{**} root", "GET /a base"}, unresolved: true, body: "\nfunc F() {\n" + mux + "\tf := m.ServeHTTP\n\thttp.HandleFunc(\"/x/\", func(w http.ResponseWriter, r *http.Request) { r.URL.Path = \"/a\"; f(w, r) })\n}"},
		{name: "tuple published", want: base, unresolved: true, body: box + build + "\nvar Exported Box\n\nfunc F() { publish(build()) }\n\nfunc publish(b Box, e error) { Exported = b }"},
		{name: "field published", want: base, unresolved: true, body: box + build + "\nvar Exported Box\n\nfunc F() { publish(build()) }\n\nfunc publish(b Box, e error) { Exported.M = b.M }"},
		{name: "tuple assigned to a published variable", want: base, unresolved: true, body: box + build + "\nvar Exported Box\n\nfunc F() { Exported, _ = build() }"},
		{name: "element published", want: base, unresolved: true, body: box + "\nvar Registry = map[string]Box{}\n\nfunc F() {\n" + mux + "\tRegistry[\"a\"] = Box{M: m}\n}"},
		{name: "kept in a private variable", want: []string{"GET /a root"}, body: box + build + "\nvar current Box\n\nfunc F() { keep(build()); http.ListenAndServe(\":80\", current.M) }\n\nfunc keep(b Box, e error) { current = b }"},
		{name: "kept in an interface field", want: base, unresolved: true, body: box + "\ntype holder struct{ V any }\n\nfunc F(s *holder) {\n" + mux + "\ts.V = Box{M: m}\n}"},
		{name: "used in the module", want: []string{"GET /a root"}, body: box + "func F() {\n" + mux + "\tb := Box{M: m}\n\thttp.ListenAndServe(\":80\", b.M)\n}"},
	})
}

// TestTupleReceivers는 메서드 식에 다중 결과를 넘길 때, 식을 변수에 담았다 불러도 첫 결과를 리시버로 읽는지 본다.
func TestTupleReceivers(t *testing.T) {
	const fixture = `
type S struct{}

func (S) mount(a, b *http.ServeMux) {
	root := http.NewServeMux()
	root.Handle("/one/", http.StripPrefix("/one", a))
	root.Handle("/two/", http.StripPrefix("/two", b))
	http.ListenAndServe(":80", root)
}

func parts() (S, *http.ServeMux, *http.ServeMux) {
	a, b := http.NewServeMux(), http.NewServeMux()
	a.HandleFunc("GET /a", h)
	b.HandleFunc("GET /b", h)
	return S{}, a, b
}

`
	want := []string{"GET /one/a root", "GET /two/b root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "direct", want: want, body: fixture + "func F() { S.mount(parts()) }"},
		{name: "variable", want: want, body: fixture + "func F() { mount := S.mount; mount(parts()) }"},
		{name: "variable of a variable", want: want, body: fixture + "func F() { mount := S.mount; again := mount; again(parts()) }"},
	})
}

// TestTupleRegistrations는 인자 전부를 다중 결과 호출로 받은 등록을 조용히 빠뜨리지 않는지 본다. 함께 넘긴 하위 라우터는
// 어느 접두사에 놓이는지 모른다.
func TestTupleRegistrations(t *testing.T) {
	const limitation = "route-coverage: 1 route registration call(s) take all their arguments"
	const mux = `
type fn = func(http.ResponseWriter, *http.Request)

func parts(m *http.ServeMux) (*http.ServeMux, string, fn) { return m, "GET /a", h }
func pair() (string, fn)                                  { return "GET /a", h }
`
	const sub = `
func parts() (string, http.Handler) {
	s := http.NewServeMux()
	s.HandleFunc("GET /inner", h)
	return "/api/", http.StripPrefix("/api", s)
}
`
	const chi = `
func parts(m chi.Router) (chi.Router, string, http.HandlerFunc) { return m, "/a", h }
func pair() (string, http.HandlerFunc)                          { return "/a", h }
`
	const gin = `package app

import "github.com/gin-gonic/gin"

func h(c *gin.Context) {}

func pair() (string, gin.HandlerFunc) { return "/a", h }

func F() { r := gin.New(); r.GET(pair()) }
`
	const echo = `package app

import "github.com/labstack/echo/v4"

func h(c echo.Context) error { return nil }

func pair() (string, echo.HandlerFunc) { return "/a", h }

func F() { e := echo.New(); e.GET(pair()) }
`
	for _, c := range []struct {
		name, source string
		stubs        []string
		want         []string
	}{
		{name: "method expression", source: httpHeader + mux + "func F() { m := http.NewServeMux(); (*http.ServeMux).HandleFunc(parts(m)) }"},
		{name: "stored method expression", source: httpHeader + mux + "func F() { m := http.NewServeMux(); handle := (*http.ServeMux).HandleFunc; handle(parts(m)) }"},
		{name: "bound method", source: httpHeader + mux + "func F() { m := http.NewServeMux(); m.HandleFunc(pair()) }"},
		{name: "package function", source: httpHeader + mux + "func F() { http.HandleFunc(pair()) }"},
		{name: "mounted router", source: httpHeader + sub + "func F() { m := http.NewServeMux(); m.Handle(parts()) }", want: []string{"GET /api/inner base"}},
		{name: "chi method expression", source: chiHeader + chi + "func F() { chi.Router.Get(parts(chi.NewRouter())) }", stubs: []string{"chi"}},
		{name: "chi bound", source: chiHeader + chi + "func F() { chi.NewRouter().Get(pair()) }", stubs: []string{"chi"}},
		{name: "chi route callback", source: chiHeader + "func group() (string, func(chi.Router)) { return \"/g\", func(r chi.Router) { r.Get(\"/x\", h) } }\n\nfunc F() { chi.NewRouter().Route(group()) }", stubs: []string{"chi"}, want: []string{"GET /x base"}},
		{name: "gin", source: gin, stubs: []string{"gin"}},
		{name: "echo", source: echo, stubs: []string{"echo"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": c.source}, c.stubs...))
			for i := range doc.Facts {
				doc.Facts[i].Symbol, doc.Facts[i].TrailingSlash = nil, ""
			}
			assertFacts(t, doc, append([]string{}, c.want...))
			assertLimitation(t, doc, limitation, "")
		})
	}
}
