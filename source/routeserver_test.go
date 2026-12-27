// http.Server의 Handler를 덮어쓰는 순서, 공개 변수 안쪽의 접근 메서드, ServeHTTP 전달자 증명의 회귀 테스트.
package source

import "testing"

// TestServerHandlerOverwrites는 서버를 시작할 때 담긴 Handler만 최상위로 보고, 덮어썼는지 모르면 한계를 남기는지 본다.
func TestServerHandlerOverwrites(t *testing.T) {
	const mux = "\tm := http.NewServeMux()\n\tm.HandleFunc(\"GET /a\", h)\n"
	const strip = "http.StripPrefix(\"/outer\", m)"
	body := func(code string) string { return "\nfunc F(on bool) *http.Server {\n" + mux + code + "\n}" }
	outer, root, both := []string{"GET /outer/a root"}, []string{"GET /a root"}, []string{"GET /a root", "GET /outer/a root"}
	unsure := []string{"GET /a base", "GET /outer/a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "overwritten literal", want: outer, body: body("\ts := &http.Server{Handler: m}\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "overwritten assignment", want: outer, body: body("\tvar s http.Server\n\ts.Handler = m\n\ts.Addr = \":80\"\n\ts.Handler = " + strip + "\n\treturn &s")},
		{name: "overwritten through an alias", want: outer, body: body("\ts := &http.Server{Handler: m}\n\tt := s\n\tt.Handler = " + strip + "\n\treturn s")},
		{name: "overwritten new", want: outer, body: body("\ts := new(http.Server)\n\ts.Handler = m\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "overwritten embedded server", want: outer, body: "\ntype app struct{ *http.Server }\n" + body("\ta := app{&http.Server{Handler: m}}\n\ta.Handler = "+strip+"\n\treturn a.Server")},
		{name: "wrapping its own handler", want: outer, body: body("\ts := &http.Server{Handler: m}\n\ts.Handler = http.StripPrefix(\"/outer\", s.Handler)\n\treturn s")},
		{name: "wrapped twice", want: []string{"GET /x/outer/a root"}, body: body("\ts := &http.Server{Handler: m}\n\ts.Handler = http.StripPrefix(\"/outer\", s.Handler)\n\ts.Handler = http.StripPrefix(\"/x\", s.Handler)\n\treturn s")},
		{name: "abandoned server", want: outer, body: body("\ts := &http.Server{Handler: m}\n\ts = &http.Server{Handler: " + strip + "}\n\treturn s")},
		{name: "started before the overwrite", want: both, body: body("\ts := &http.Server{Handler: m}\n\tgo s.ListenAndServe()\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "started in a goroutine", want: both, body: body("\ts := &http.Server{Handler: m}\n\tgo func() { s.ListenAndServe() }()\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "conditional overwrite", want: unsure, unresolved: true, body: body("\ts := &http.Server{Handler: m}\n\tif on {\n\t\ts.Handler = " + strip + "\n\t}\n\treturn s")},
		{name: "conditional wrapping of the same router", want: root, body: body("\ts := &http.Server{Handler: m}\n\tif on {\n\t\ts.Handler = http.HandlerFunc(m.ServeHTTP)\n\t}\n\treturn s")},
		{name: "exclusive branches", want: both, body: body("\ts := &http.Server{}\n\tif on {\n\t\ts.Handler = m\n\t} else {\n\t\ts.Handler = " + strip + "\n\t}\n\treturn s")},
		{name: "returned before the overwrite", want: both, body: body("\ts := &http.Server{}\n\tif on {\n\t\ts.Handler = m\n\t\treturn s\n\t}\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "overwritten in a helper", want: unsure, unresolved: true, body: "\nfunc wrap(s *http.Server, m http.Handler) { s.Handler = " + strip + " }\n" + body("\ts := &http.Server{Handler: m}\n\twrap(s, m)\n\treturn s")},
		{name: "set by a helper first", want: []string{"GET /a root", "GET /outer/a base"}, unresolved: true, body: "\nfunc wrap(s *http.Server, m http.Handler) { s.Handler = " + strip + " }\n" + body("\ts := &http.Server{}\n\twrap(s, m)\n\ts.Handler = m\n\treturn s")},
		{name: "two servers", want: both, body: body("\ts, u := &http.Server{Handler: m}, &http.Server{}\n\tu.Handler = " + strip + "\n\tgo u.ListenAndServe()\n\treturn s")},
		{name: "one constructor for two servers", want: both, body: "\nfunc server(h http.Handler) *http.Server { return &http.Server{Handler: h} }\n" + body("\tgo server(m).ListenAndServe()\n\treturn server("+strip+")")},
		{name: "server field", want: root, body: "\ntype app struct{ srv http.Server }\n\nfunc F(a *app) {\n" + mux + "\ta.srv.Handler = m\n\ta.srv.ListenAndServe()\n}"},
	})
}

// TestDefaultMuxServedAndMounted는 기본 mux도 직접 서빙한 경로와 마운트한 경로를 모두 내는지 본다.
func TestDefaultMuxServedAndMounted(t *testing.T) {
	serve := func(handler string) string {
		return "\nfunc F() {\n\thttp.HandleFunc(\"GET /a\", h)\n\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", http.StripPrefix(\"/outer\", http.DefaultServeMux))\n\t" + handler + "\n\thttp.ListenAndServe(\":80\", root)\n}"
	}
	both := []string{"GET /a root", "GET /outer/a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "explicit", want: both, body: serve("go http.ListenAndServe(\":81\", http.DefaultServeMux)")},
		{name: "nil", want: both, body: serve("go http.ListenAndServe(\":81\", nil)")},
		{name: "server without a handler", want: both, body: serve("s := &http.Server{Addr: \":81\"}\n\tgo s.ListenAndServe()")},
		{name: "only mounted", want: []string{"GET /outer/a root"}, body: serve("s := &http.Server{Addr: \":81\"}\n\ts.Handler = root\n\tgo s.ListenAndServe()")},
	})
}

// TestNestedAccessors는 공개 변수의 공개 필드·원소 안에 있는 값의 접근 메서드도 라우터를 내주는 것으로 보는지 본다.
func TestNestedAccessors(t *testing.T) {
	const server = boxFixture + "\ntype Server struct{ m http.Handler }\n\nfunc (s Server) Handler() http.Handler { return s.m }\n"
	base, root := []string{"GET /a base"}, []string{"GET /a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "field", want: base, unresolved: true, body: server + "\nvar Public struct{ Inner Server }\n\nfunc init() { Public.Inner.m = box().M }"},
		{name: "array element", want: base, unresolved: true, body: server + "\nvar Public [1]Server\n\nfunc init() { Public[0].m = box().M }"},
		{name: "map of pointers", want: base, unresolved: true, body: server + "\nvar Public = map[string]*Server{}\n\nfunc init() { Public[\"a\"] = &Server{m: box().M} }"},
		{name: "embedded unexported struct", want: base, unresolved: true, body: server + "\ntype inner struct{ S Server }\n\nvar Public struct{ inner }\n\nfunc init() { Public.S.m = box().M }"},
		{name: "recursive type", want: base, unresolved: true, body: server + "\ntype Node struct {\n\tNext *Node\n\tS    []Server\n}\n\nvar Public Node\n\nfunc init() { Public.S = []Server{{m: box().M}} }"},
		{name: "interface field", want: base, unresolved: true, body: server + "\nvar Public = struct{ V any }{V: Server{m: box().M}}"},
		{name: "interface elements", want: base, unresolved: true, body: server + "\nvar Public = []any{Server{m: box().M}}"},
		{name: "method result", want: base, unresolved: true, body: server + "\ntype App struct{ s Server }\n\nfunc (a App) Server() Server { return a.s }\n\nvar Public App\n\nfunc init() { Public.s.m = box().M }"},
		{name: "unexported field", want: root, body: server + "\nvar Public struct{ inner Server }\n\nfunc F() {\n\tPublic.inner.m = box().M\n\thttp.ListenAndServe(\":80\", Public.inner.Handler())\n}"},
		{name: "slice parameter beside a router", want: root, body: boxFixture + "\nvar Public []any\n\nfunc F() { publish(nil, box()) }\n\nfunc publish(tags []any, b Box) { Public = tags; http.ListenAndServe(\":80\", b.M) }"},
		{name: "variadic parameter", want: base, unresolved: true, body: boxFixture + "\nvar Public []any\n\nfunc F() { publish(1, 2, box()) }\n\nfunc publish(n int, tags ...any) { Public = tags }"},
	})
}

// TestForwarderProof는 함수 타입의 ServeHTTP와 미들웨어가 실제로 받은 요청을 고치지 않고 넘길 때만 전달자로 인정하는지 본다.
func TestForwarderProof(t *testing.T) {
	const mutator = "\ntype mutator struct{}\n\nfunc (mutator) ServeHTTP(w http.ResponseWriter, r *http.Request) { r.URL.Path = \"/no\" }\n"
	typed := func(code string) string {
		return boxFixture + mutator + "\ntype pass func(http.ResponseWriter, *http.Request)\n\nfunc (f pass) ServeHTTP(w http.ResponseWriter, r *http.Request) {\n" + code + "\n}\n\nfunc F() {\n\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", http.StripPrefix(\"/outer\", pass(box().M.ServeHTTP)))\n\thttp.ListenAndServe(\":80\", root)\n}"
	}
	wrapped := func(code string) string {
		return boxFixture + mutator + "\nfunc wrap(next http.Handler) http.Handler {\n\treturn http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {\n" + code + "\n\t})\n}\n\nfunc F() {\n\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", http.StripPrefix(\"/outer\", wrap(box().M)))\n\thttp.ListenAndServe(\":80\", root)\n}"
	}
	lost, joined := []string{"ANY /outer/ root", "ANY /outer/{**} root", "GET /a base"}, []string{"GET /outer/a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "never calls", want: lost, unresolved: true, body: typed("\tw.WriteHeader(404)")},
		{name: "mutator first", want: lost, unresolved: true, body: typed("\tmutator{}.ServeHTTP(w, r)\n\tf(w, r)")},
		{name: "helper first", want: lost, unresolved: true, body: "\nfunc edit(r *http.Request) { r.URL.Path = \"/no\" }\n" + typed("\tedit(r)\n\tf(w, r)")},
		{name: "calls", want: joined, body: typed("\tw.Header().Set(\"a\", \"b\")\n\tf(w, r)")},
		{name: "calls through HandlerFunc", want: joined, body: typed("\thttp.HandlerFunc(f).ServeHTTP(w, r)")},
		{name: "mutator in another branch", want: joined, body: typed("\tif r.Method == \"PUT\" {\n\t\tmutator{}.ServeHTTP(w, r)\n\t\treturn\n\t}\n\tf(w, r)")},
		{name: "mutator afterwards", want: joined, body: typed("\tf(w, r)\n\tmutator{}.ServeHTTP(w, r)")},
		{name: "middleware mutator first", want: lost, unresolved: true, body: wrapped("\t\tmutator{}.ServeHTTP(w, r)\n\t\tnext.ServeHTTP(w, r)")},
		{name: "middleware mutator in else", want: joined, body: wrapped("\t\tif r.Method == \"PUT\" {\n\t\t\tnext.ServeHTTP(w, r)\n\t\t} else {\n\t\t\tmutator{}.ServeHTTP(w, r)\n\t\t}")},
	})
}
