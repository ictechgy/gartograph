// http.Server의 Handler를 덮어쓰는 순서, 공개 변수 안쪽의 접근 메서드, ServeHTTP 전달자 증명의 회귀 테스트.
package source

import (
	"strings"
	"testing"
)

// TestServerHandlerOverwrites는 서버를 시작할 때 담긴 Handler만 최상위로 보고, 덮어썼는지 모르면 한계를 남기는지 본다.
func TestServerHandlerOverwrites(t *testing.T) {
	const mux = "\tm := http.NewServeMux()\n\tm.HandleFunc(\"GET /a\", h)\n"
	const strip = "http.StripPrefix(\"/outer\", m)"
	body := func(code string) string { return "\nfunc F(on bool) *http.Server {\n" + mux + code + "\n}" }
	outer, root, both := []string{"GET /outer/a root"}, []string{"GET /a root"}, []string{"GET /a root", "GET /outer/a root"}
	unsure := []string{"GET /a base", "GET /outer/a root"}
	runRouteCases(t, strings.Replace(httpHeader, "import ", "import \"net\"\n\nimport ", 1)+"\nvar _ net.Listener\n", []routeCase{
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
		{name: "method value stored before the overwrite", want: outer, body: "\nfunc F() func(net.Listener) error {\n" + mux + "\ts := &http.Server{Handler: m}\n\trun := s.Serve\n\ts.Handler = " + strip + "\n\treturn run\n}\n"},
		{name: "method value called before the overwrite", want: both, body: "\nfunc F(ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\trun := s.Serve\n\tgo run(ln)\n\ts.Handler = " + strip + "\n}\n"},
		{name: "method value called after the overwrite", want: outer, body: "\nfunc F(ln net.Listener) {\n" + mux + "\ts := &http.Server{}\n\trun := s.Serve\n\ts.Handler = m\n\ts.Handler = " + strip + "\n\trun(ln)\n}\n"},
		{name: "method value passed on", want: unsure, unresolved: true, body: "\nfunc start(run func() error) { go run() }\n" + body("\ts := &http.Server{Handler: m}\n\tstart(s.ListenAndServe)\n\ts.Handler = "+strip+"\n\treturn s")},
		{name: "closure called after the overwrite", want: outer, body: body("\ts := &http.Server{Handler: m}\n\tstart := func() { s.ListenAndServe() }\n\ts.Handler = " + strip + "\n\tstart()\n\treturn s")},
		{name: "closure called before the overwrite", want: both, body: body("\ts := &http.Server{Handler: m}\n\tstart := func() { s.ListenAndServe() }\n\tgo start()\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "deferred start", want: outer, body: body("\ts := &http.Server{Handler: m}\n\tdefer s.ListenAndServe()\n\ts.Handler = " + strip + "\n\treturn nil")},
		{name: "returned early", want: both, body: body("\ts := &http.Server{Handler: m}\n\tif on {\n\t\treturn s\n\t}\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "running before both writes", want: both, body: body("\ts := &http.Server{}\n\tgo s.ListenAndServe()\n\ts.Handler = m\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "new with a value", want: root, body: body("\ts := new(http.Server{Handler: m})\n\treturn s")},
		{name: "new with a value overwritten", want: outer, body: body("\ts := new(http.Server{Handler: m})\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "new of a copied server", want: both, body: body("\tvar s http.Server\n\ts.Handler = m\n\tt := new(s)\n\tt.Handler = " + strip + "\n\tgo t.ListenAndServe()\n\treturn &s")},
		{name: "copied before the overwrite", want: both, body: body("\tvar s http.Server\n\ts.Handler = m\n\tt := s\n\ts.Handler = " + strip + "\n\tgo t.ListenAndServe()\n\treturn &s")},
		{name: "fields of two values", want: both, body: "\ntype holder struct{ s *http.Server }\n" + body("\tx := holder{&http.Server{Handler: m}}\n\ty := holder{&http.Server{}}\n\ty.s.Handler = "+strip+"\n\tgo x.s.ListenAndServe()\n\treturn y.s")},
		{name: "assigned fields of two values", want: both, body: "\ntype holder struct{ s *http.Server }\n" + body("\tvar x, y holder\n\tx.s, y.s = &http.Server{Handler: m}, &http.Server{}\n\ty.s.Handler = "+strip+"\n\tgo x.s.ListenAndServe()\n\treturn y.s")},
		{name: "server values in two values", want: both, body: "\ntype holder struct{ s http.Server }\n" + body("\tvar x, y holder\n\tx.s.Handler = m\n\ty.s.Handler = "+strip+"\n\tgo x.s.ListenAndServe()\n\treturn &y.s")},
		{name: "same field through an alias", want: outer, body: "\ntype holder struct{ s *http.Server }\n" + body("\tx := &holder{&http.Server{Handler: m}}\n\ty := x\n\ty.s.Handler = "+strip+"\n\treturn x.s")},
		{name: "fields of two parameters", want: unsure, unresolved: true, body: "\ntype holder struct{ s *http.Server }\n\nfunc F(x, y *holder) {\n" + mux + "\tx.s.Handler = m\n\ty.s.Handler = " + strip + "\n}"},
		{name: "reassigned alias", want: both, body: body("\ts := &http.Server{Handler: m}\n\tt := s\n\tt = &http.Server{}\n\tt.Handler = " + strip + "\n\tgo t.ListenAndServe()\n\treturn s")},
		{name: "alias reassigned in a branch", want: unsure, unresolved: true, body: body("\ts := &http.Server{Handler: m}\n\tt := s\n\tif on {\n\t\tt = &http.Server{}\n\t}\n\tt.Handler = " + strip + "\n\tgo t.ListenAndServe()\n\treturn s")},
		{name: "stored method value returned early", want: both, body: "\nfunc F(on bool, ln net.Listener) func(net.Listener) error {\n" + mux + "\ts := &http.Server{Handler: m}\n\trun := s.Serve\n\tif on {\n\t\treturn run\n\t}\n\ts.Handler = " + strip + "\n\treturn run\n}"},
		{name: "method value returned early", want: both, body: "\nfunc F(on bool, ln net.Listener) func(net.Listener) error {\n" + mux + "\ts := &http.Server{Handler: m}\n\tif on {\n\t\treturn s.Serve\n\t}\n\ts.Handler = " + strip + "\n\treturn s.Serve\n}"},
		{name: "named result returned early", want: both, body: "\nfunc F(on bool, ln net.Listener) (run func(net.Listener) error) {\n" + mux + "\ts := &http.Server{Handler: m}\n\trun = s.Serve\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n\treturn\n}"},
		{name: "named server returned early", want: both, body: "\nfunc F(on bool) (s *http.Server) {\n" + mux + "\ts = &http.Server{Handler: m}\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n\treturn\n}"},
		{name: "returned before the first write", want: outer, body: body("\ts := &http.Server{}\n\tif on {\n\t\treturn nil\n\t}\n\ts.Handler = m\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "error returned before the overwrite", want: outer, body: body("\ts := &http.Server{Handler: m}\n\tif on {\n\t\treturn nil\n\t}\n\ts.Handler = " + strip + "\n\treturn s")},
		{name: "holder returned early", want: unsure, unresolved: true, body: "\ntype holder struct{ run func(net.Listener) error }\n\nfunc F(on bool) (h holder) {\n" + mux + "\ts := &http.Server{Handler: m}\n\th.run = s.Serve\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n\treturn\n}"},
		{name: "interface returned early", want: unsure, unresolved: true, body: "\ntype starter interface{ ListenAndServe() error }\n\nfunc F(on bool) starter {\n" + mux + "\ts := &http.Server{Handler: m}\n\tvar x starter = s\n\tif on {\n\t\treturn x\n\t}\n\ts.Handler = " + strip + "\n\treturn x\n}"},
		{name: "parameter returned early", want: unsure, unresolved: true, body: "\nfunc F(on bool, s *http.Server) {\n" + mux + "\ts.Handler = m\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred start with an early return", want: both, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tdefer s.Serve(ln)\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred variable with an early return", want: both, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\trun := s.Serve\n\tdefer run(ln)\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred closure with an early return", want: both, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tdefer func() { s.Serve(ln) }()\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred closure with a panic", want: both, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tdefer func() { s.Serve(ln) }()\n\tif on {\n\t\tpanic(1)\n\t}\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred closure", want: outer, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tdefer func() { s.Serve(ln) }()\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred before both writes", want: both, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{}\n\tdefer s.Serve(ln)\n\ts.Handler = m\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred after the early return", want: outer, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tif on {\n\t\treturn\n\t}\n\tdefer s.Serve(ln)\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred in a loop", want: both, body: "\nfunc F(on []bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{}\n\tfor _, stop := range on {\n\t\ts.Handler = m\n\t\tif stop {\n\t\t\treturn\n\t\t}\n\t\ts.Handler = " + strip + "\n\t\tdefer s.Serve(ln)\n\t}\n}"},
		{name: "deferred helper with an early return", want: unsure, unresolved: true, body: "\nfunc start(s *http.Server) { s.ListenAndServe() }\n\nfunc F(on bool) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tdefer start(s)\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = " + strip + "\n}"},
		{name: "deferred receiver kept after a reassignment", want: both, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tif on {\n\t\tdefer s.Serve(ln)\n\t}\n\ts = &http.Server{Handler: " + strip + "}\n\tif !on {\n\t\ts.Serve(ln)\n\t}\n}"},
		{name: "return inside a called closure", want: outer, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tdefer s.Serve(ln)\n\tfunc() {\n\t\tif on {\n\t\t\treturn\n\t\t}\n\t}()\n\ts.Handler = " + strip + "\n}"},
		{name: "wrapped after an early return", want: outer, body: "\nfunc F(on bool, ln net.Listener) {\n" + mux + "\ts := &http.Server{Handler: m}\n\tif on {\n\t\treturn\n\t}\n\ts.Handler = http.StripPrefix(\"/outer\", s.Handler)\n\ts.Serve(ln)\n}"},
		{name: "new copies the server", want: both, body: body("\ts := http.Server{Handler: m}\n\tt := new(s)\n\ts.Handler = " + strip + "\n\tgo t.ListenAndServe()\n\treturn &s")},
		{name: "holder of a server copied", want: both, body: "\ntype holder struct{ s http.Server }\n\nfunc F() *http.Server {\n" + mux + "\tx := holder{s: http.Server{Handler: m}}\n\ty := x\n\tx.s.Handler = " + strip + "\n\tgo y.s.ListenAndServe()\n\treturn &x.s\n}"},
		{name: "server elements copied by range", want: both, body: "\nfunc F() *http.Server {\n" + mux + "\tvar all [1]http.Server\n\tall[0].Handler = m\n\tfor _, s := range all {\n\t\tgo s.ListenAndServe()\n\t}\n\tall[0].Handler = " + strip + "\n\treturn &all[0]\n}"},
		{name: "slice element", want: outer, body: body("\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\tall[0].Handler = " + strip + "\n\tgo all[0].ListenAndServe()\n\treturn s")},
		{name: "slice element replaced by copy", want: both, body: body("\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\tcopy(all, []*http.Server{{}})\n\tall[0].Handler = " + strip + "\n\tgo all[0].ListenAndServe()\n\treturn s")},
		{name: "slice element replaced by append", want: both, body: body("\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\t_ = append(all[:0], &http.Server{})\n\tall[0].Handler = " + strip + "\n\tgo all[0].ListenAndServe()\n\treturn s")},
		{name: "slice element replaced through a second name", want: both, body: body("\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\tp := all[:0]\n\t_ = append(p, &http.Server{})\n\tall[0].Handler = " + strip + "\n\tgo all[0].ListenAndServe()\n\treturn s")},
		{name: "slice element replaced by a helper", want: both, body: "\nfunc swap(all []*http.Server) { all[0] = &http.Server{} }\n\nfunc F() *http.Server {\n" + mux + "\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\tswap(all)\n\tall[0].Handler = " + strip + "\n\tgo all[0].ListenAndServe()\n\treturn s\n}"},
		{name: "slice reassigned through its address", want: both, body: "\nfunc swap(all *[]*http.Server) { *all = []*http.Server{{}} }\n\nfunc F() *http.Server {\n" + mux + "\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\tswap(&all)\n\tall[0].Handler = " + strip + "\n\tgo all[0].ListenAndServe()\n\treturn s\n}"},
		{name: "field replaced by a helper", want: unsure, unresolved: true, body: "\ntype holder struct{ s *http.Server }\n\nfunc swap(h *holder) { h.s = &http.Server{} }\n\nfunc F() *http.Server {\n" + mux + "\ts := &http.Server{Handler: m}\n\th := &holder{s: s}\n\tswap(h)\n\th.s.Handler = " + strip + "\n\tgo h.s.ListenAndServe()\n\treturn s\n}"},
		{name: "field replaced by a method", want: unsure, unresolved: true, body: "\ntype holder struct{ s *http.Server }\n\nfunc (h *holder) swap() { h.s = &http.Server{} }\n\nfunc F() *http.Server {\n" + mux + "\ts := &http.Server{Handler: m}\n\th := &holder{s: s}\n\th.swap()\n\th.s.Handler = " + strip + "\n\tgo h.s.ListenAndServe()\n\treturn s\n}"},
		{name: "field kept by a helper", want: unsure, unresolved: true, body: "\ntype holder struct{ s *http.Server }\n\nfunc (h *holder) keep() {}\n\nfunc F() *http.Server {\n" + mux + "\ts := &http.Server{Handler: m}\n\th := &holder{s: s}\n\th.keep()\n\th.s.Handler = " + strip + "\n\tgo h.s.ListenAndServe()\n\treturn s\n}"},
		{name: "array element", want: root, body: body("\tvar servers [1]http.Server\n\tservers[0].Handler = m\n\treturn &servers[0]")},
		{name: "array element beside a mount", want: both, body: body("\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", " + strip + ")\n\tgo http.ListenAndServe(\":80\", root)\n\tvar servers [1]http.Server\n\tservers[0].Handler = m\n\treturn &servers[0]")},
		{name: "array element overwritten", want: outer, body: body("\tvar servers [1]http.Server\n\tservers[0].Handler = m\n\tservers[0].Handler = " + strip + "\n\treturn &servers[0]")},
		{name: "array element started", want: both, body: body("\tvar servers [1]http.Server\n\tservers[0].Handler = m\n\tgo servers[0].ListenAndServe()\n\tservers[0].Handler = " + strip + "\n\treturn &servers[0]")},
		{name: "two array elements", want: both, body: body("\tservers := make([]http.Server, 2)\n\tservers[0].Handler = m\n\tservers[1].Handler = " + strip + "\n\treturn &servers[0]")},
		{name: "unknown array element", want: unsure, unresolved: true, body: "\nfunc F(i int) *http.Server {\n" + mux + "\tvar servers [2]http.Server\n\tservers[0].Handler = m\n\tservers[i].Handler = " + strip + "\n\treturn &servers[0]\n}"},
		{name: "started through a slice", want: unsure, unresolved: true, body: "\nfunc start(all []*http.Server) { go all[0].ListenAndServe() }\n" + body("\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\tstart(all)\n\ts.Handler = "+strip+"\n\treturn s")},
		{name: "kept in a slice and replaced", want: both, body: body("\ts := &http.Server{Handler: m}\n\tall := []*http.Server{s}\n\ts = &http.Server{Handler: " + strip + "}\n\tgo all[0].ListenAndServe()\n\treturn s")},
		{name: "one server per iteration", want: outer, body: body("\tvar s *http.Server\n\tfor range 2 {\n\t\ts = &http.Server{Handler: m}\n\t\ts.Handler = " + strip + "\n\t}\n\treturn s")},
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
		{name: "method value of a server without a handler", want: []string{"GET /outer/a root"}, body: serve("s := &http.Server{}\n\trun := s.ListenAndServe\n\ts.Handler = root\n\tgo run()")},
		{name: "new with a handler", want: []string{"GET /outer/a root"}, body: serve("s := new(http.Server{Handler: root})\n\tgo s.ListenAndServe()")},
		{name: "maybe without a handler", want: []string{"GET /a base", "GET /outer/a root"}, unresolved: true, body: "\nfunc set(s *http.Server, h http.Handler) { s.Handler = h }\n" + serve("s := &http.Server{}\n\tset(s, root)\n\tgo s.ListenAndServe()")},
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
		{name: "closure never called", want: lost, unresolved: true, body: typed("\t_ = func() { http.HandlerFunc(f).ServeHTTP(w, r) }\n\tw.WriteHeader(404)")},
		{name: "closure passed on", want: lost, unresolved: true, body: "\nfunc skip(func()) {}\n" + typed("\tskip(func() { f(w, r) })\n\tw.WriteHeader(404)")},
		{name: "closure called at once", want: joined, body: typed("\tfunc() { f(w, r) }()")},
		{name: "closure deferred", want: joined, body: typed("\tdefer (func() { f(w, r) })()")},
		{name: "middleware closure never called", want: lost, unresolved: true, body: wrapped("\t\t_ = func() { next.ServeHTTP(w, r) }\n\t\tw.WriteHeader(404)")},
		{name: "middleware never calls", want: lost, unresolved: true, body: wrapped("\t\tw.WriteHeader(404)")},
		{name: "calls", want: joined, body: typed("\tw.Header().Set(\"a\", \"b\")\n\tf(w, r)")},
		{name: "calls through HandlerFunc", want: joined, body: typed("\thttp.HandlerFunc(f).ServeHTTP(w, r)")},
		{name: "mutator in another branch", want: joined, body: typed("\tif r.Method == \"PUT\" {\n\t\tmutator{}.ServeHTTP(w, r)\n\t\treturn\n\t}\n\tf(w, r)")},
		{name: "mutator afterwards", want: joined, body: typed("\tf(w, r)\n\tmutator{}.ServeHTTP(w, r)")},
		{name: "middleware mutator first", want: lost, unresolved: true, body: wrapped("\t\tmutator{}.ServeHTTP(w, r)\n\t\tnext.ServeHTTP(w, r)")},
		{name: "middleware mutator in else", want: joined, body: wrapped("\t\tif r.Method == \"PUT\" {\n\t\t\tnext.ServeHTTP(w, r)\n\t\t} else {\n\t\t\tmutator{}.ServeHTTP(w, r)\n\t\t}")},
	})
}
