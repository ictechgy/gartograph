// ServeHTTP를 새로 정의한 함수 타입, 바로 부른 함수 값, 서버에 직접 올리면서 마운트도 한 라우터, 공개 변수로 나간
// 라우터의 회귀 테스트.
package source

import "testing"

// boxFixture는 라우터를 담아 돌려주는 공통 선언이다.
const boxFixture = `
type Box struct{ M http.Handler }

func box() Box {
	m := http.NewServeMux()
	m.HandleFunc("GET /a", h)
	return Box{M: m}
}
`

// buildFixture와 boxedFixture는 같은 값을 튜플과 인터페이스로 돌려준다. 부르지 않는 함수의 결과는 바깥으로 나간 것으로
// 보므로 쓰는 사례에만 붙인다.
const (
	buildFixture = boxFixture + "\nfunc build() (Box, error) { return box(), nil }\n"
	boxedFixture = boxFixture + "\nfunc boxed() any { return box() }\n"
)

// TestHandlerFuncTypes는 자신의 ServeHTTP가 경로를 고치는 함수 타입으로의 변환을 투명하게 잇지 않고, 받은 요청을 그대로
// 넘기는 타입만 잇는지 본다.
func TestHandlerFuncTypes(t *testing.T) {
	const rewrite = "\ntype rewrite func(http.ResponseWriter, *http.Request)\n\nfunc (f rewrite) ServeHTTP(w http.ResponseWriter, r *http.Request) {\n\thttp.StripPrefix(\"/inner\", http.HandlerFunc(f)).ServeHTTP(w, r)\n}\n"
	const forward = "\ntype forward func(http.ResponseWriter, *http.Request)\n\nfunc (f forward) ServeHTTP(w http.ResponseWriter, r *http.Request) { f(w, r) }\n"
	const edit = "\ntype edit func(http.ResponseWriter, *http.Request)\n\nfunc (f edit) ServeHTTP(w http.ResponseWriter, r *http.Request) { r.URL.Path = \"/a\"; f(w, r) }\n"
	const alias = "\ntype handler = http.HandlerFunc\n"
	mount := func(setup string) string {
		return boxFixture + "\nfunc F() {\n\tb := box()\n\t" + setup + "\n\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", http.StripPrefix(\"/outer\", f))\n\thttp.ListenAndServe(\":80\", root)\n}"
	}
	lost := []string{"ANY /outer/ root", "ANY /outer/{**} root", "GET /a base"}
	joined := []string{"GET /outer/a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "rewriting type", want: lost, unresolved: true, body: rewrite + mount("f := rewrite(b.M.ServeHTTP)")},
		{name: "rewriting type through a variable", want: lost, unresolved: true, body: rewrite + mount("g := b.M.ServeHTTP\n\tvar f rewrite = g")},
		{name: "rewriting type as an interface", want: lost, unresolved: true, body: rewrite + mount("var f http.Handler = rewrite(b.M.ServeHTTP)")},
		{name: "rewriting type as an argument", want: lost, unresolved: true, body: rewrite + "\nfunc wrap(f rewrite) http.Handler { return f }\n" + mount("f := wrap(b.M.ServeHTTP)")},
		{name: "middleware returning a rewriting type", want: lost, unresolved: true, body: rewrite + "\nfunc wrap(next http.Handler) http.Handler {\n\treturn rewrite(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })\n}\n" + mount("f := wrap(b.M)")},
		{name: "middleware with a rewriting result", want: lost, unresolved: true, body: rewrite + "\nfunc wrap(next http.Handler) rewrite {\n\treturn func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }\n}\n" + mount("f := wrap(b.M)")},
		{name: "middleware returning a forwarding type", want: joined, body: forward + "\nfunc wrap(next http.Handler) http.Handler {\n\treturn forward(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })\n}\n" + mount("f := wrap(b.M)")},
		{name: "editing type", want: lost, unresolved: true, body: edit + mount("f := edit(b.M.ServeHTTP)")},
		{name: "forwarding type", want: joined, body: forward + mount("f := forward(b.M.ServeHTTP)")},
		{name: "alias of HandlerFunc", want: joined, body: alias + mount("f := handler(b.M.ServeHTTP)")},
		{name: "HandlerFunc", want: joined, body: mount("f := http.HandlerFunc(b.M.ServeHTTP)")},
	})
}

// TestFuncValueCalls는 라우터의 ServeHTTP를 담은 함수 값을 바로 부르는 것이 `f.ServeHTTP(w, r)`와 같은지 본다.
func TestFuncValueCalls(t *testing.T) {
	wrap := func(setup, call string) string {
		return boxFixture + "\nfunc F() {\n\tb := box()\n\t" + setup + "\n\thttp.HandleFunc(\"/x/\", func(w http.ResponseWriter, r *http.Request) { r.URL.Path = \"/a\"; " + call + " })\n}"
	}
	want := []string{"ANY /x/ root", "ANY /x/{**} root", "GET /a base"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "method call", want: want, unresolved: true, body: wrap("f := http.HandlerFunc(b.M.ServeHTTP)", "f.ServeHTTP(w, r)")},
		{name: "direct call", want: want, unresolved: true, body: wrap("f := http.HandlerFunc(b.M.ServeHTTP)", "f(w, r)")},
		{name: "second variable", want: want, unresolved: true, body: wrap("f := http.HandlerFunc(b.M.ServeHTTP)\n\tg := f", "g(w, r)")},
		{name: "converted in place", want: want, unresolved: true, body: wrap("m := b.M", "http.HandlerFunc(m.ServeHTTP)(w, r)")},
	})
}

// TestServedAndMounted는 다른 라우터 아래에 놓이면서 서버에도 바로 올라간 라우터가 두 자리의 경로를 모두 내는지 본다.
func TestServedAndMounted(t *testing.T) {
	serve := func(setup, handler, second string) string {
		return boxFixture + "\nfunc F() {\n\tb := box()\n\t" + setup + "\n\troot := http.NewServeMux()\n\troot.Handle(\"/outer/\", " + handler + ")\n\tgo http.ListenAndServe(\":81\", " + second + ")\n\thttp.ListenAndServe(\":80\", root)\n}"
	}
	both := []string{"GET /a root", "GET /outer/a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "handler variable", want: both, body: serve("f := http.HandlerFunc(b.M.ServeHTTP)", "http.StripPrefix(\"/outer\", f)", "f")},
		{name: "router variable", want: both, body: serve("m := b.M", "http.StripPrefix(\"/outer\", m)", "m")},
		{name: "stripped handler", want: []string{"GET /outer/a root"}, body: serve("s := http.StripPrefix(\"/outer\", b.M)", "s", "s")},
	})
}

// TestPublishedRouters는 공개 변수로 바깥에 나간 라우터만 base로 두는지 본다.
func TestPublishedRouters(t *testing.T) {
	base, root := []string{"GET /a base"}, []string{"GET /a root"}
	const accessor = "\ntype Server struct{ m http.Handler }\n\nfunc (s *Server) Handler() http.Handler { return s.m }\n"
	runRouteCases(t, httpHeader, []routeCase{
		{name: "package tuple", want: base, unresolved: true, body: buildFixture + "\nvar Exported, _ = build()"},
		{name: "package value", want: base, unresolved: true, body: boxFixture + "\nvar Exported = box()"},
		{name: "package interface", want: base, unresolved: true, body: boxFixture + "\nvar Exported any = box()"},
		{name: "interface result", want: base, unresolved: true, body: boxedFixture + "\nvar Exported = boxed()"},
		{name: "interface variable", want: base, unresolved: true, body: boxFixture + "\nvar Exported any\n\nfunc F() {\n\tb := box()\n\tvar s any = b\n\tExported = s\n}"},
		{name: "interface parameter", want: base, unresolved: true, body: boxFixture + "\nvar Exported any\n\nfunc F() { publish(box()) }\n\nfunc publish(v any) { Exported = v }"},
		{name: "interface tuple parameter", want: base, unresolved: true, body: buildFixture + "\nvar Exported any\n\nfunc F() { publish(build()) }\n\nfunc publish(v any, _ error) { Exported = v }"},
		{name: "interface chain", want: base, unresolved: true, body: buildFixture + "\nvar Exported any\n\nfunc F() {\n\tvar s any\n\ts, _ = build()\n\tu := any(s)\n\tExported = u\n}"},
		{name: "interface sent away", want: base, unresolved: true, body: boxFixture + "\nfunc F(send func(any)) {\n\tvar s any = box()\n\tsend(s)\n}"},
		{name: "interface element", want: base, unresolved: true, body: boxFixture + "\nfunc F(m map[string]any) { m[\"a\"] = box() }"},
		{name: "interface kept private", want: root, body: boxFixture + "\nfunc F() {\n\tvar s any = box()\n\thttp.ListenAndServe(\":80\", s.(Box).M)\n}"},
		{name: "accessor", want: base, unresolved: true, body: boxFixture + accessor + "\nvar Public Server\n\nfunc F() { Public.m = box().M }"},
		{name: "accessor through an interface", want: base, unresolved: true, body: boxFixture + accessor + "\nvar Public any = &Server{m: box().M}"},
		{name: "private variable with an accessor", want: root, body: boxFixture + accessor + "\nvar public Server\n\nfunc F() { public.m = box().M; http.ListenAndServe(\":80\", public.Handler()) }"},
		{name: "unexported field", want: root, body: boxFixture + "\nvar Public struct{ m http.Handler }\n\nfunc F() {\n\tPublic.m = box().M\n\thttp.ListenAndServe(\":80\", Public.m)\n}"},
		{name: "private package value", want: root, body: boxFixture + "\nvar current = box()\n\nfunc F() { http.ListenAndServe(\":80\", current.M) }"},
	})
}
