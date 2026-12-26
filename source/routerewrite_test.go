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
		{name: "helper writes", want: base, unresolved: true, body: "\nfunc move(r *http.Request) { r.URL.Path = \"/x\" }\n" + wrap("\t\tmove(r)\n\t\tnext.ServeHTTP(w, r)")},
		{name: "unchanged copy variable", want: root, body: wrap("\t\ttmp := r.WithContext(r.Context())\n\t\tnext.ServeHTTP(w, tmp)")},
		{name: "unchanged clone", want: root, body: wrap("\t\tnext.ServeHTTP(w, r.Clone(r.Context()))")},
	})
}

// TestRoutersEscapeInContainers는 구조체·슬라이스·맵·반환값에 담겨 나간 라우터가 단독 root로 남지 않는지 본다.
func TestRoutersEscapeInContainers(t *testing.T) {
	const box = "\ntype Box struct{ M http.Handler }\n"
	const mux = "\tm := http.NewServeMux()\n\tm.HandleFunc(\"GET /a\", h)\n"
	base := []string{"GET /a base"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "struct", want: base, unresolved: true, body: box + "func F(send func(Box)) {\n" + mux + "\tsend(Box{M: m})\n}"},
		{name: "struct variable", want: base, unresolved: true, body: box + "func F(send func(Box)) {\n" + mux + "\tb := Box{M: m}\n\tsend(b)\n}"},
		{name: "struct pointer", want: base, unresolved: true, body: box + "func F(send func(*Box)) {\n" + mux + "\tsend(&Box{M: m})\n}"},
		{name: "assigned field", want: base, unresolved: true, body: box + "func F(send func(Box)) {\n" + mux + "\tvar b Box\n\tb.M = m\n\tsend(b)\n}"},
		{name: "slice", want: base, unresolved: true, body: "\nfunc F(send func([]http.Handler)) {\n" + mux + "\tsend([]http.Handler{m})\n}"},
		{name: "map", want: base, unresolved: true, body: "\nfunc F(send func(map[string]http.Handler)) {\n" + mux + "\tsend(map[string]http.Handler{\"a\": m})\n}"},
		{name: "slice of structs", want: base, unresolved: true, body: box + "func F(send func([]Box)) {\n" + mux + "\tsend([]Box{{M: m}})\n}"},
		{name: "returned struct", want: base, unresolved: true, body: box + "func F() Box {\n" + mux + "\treturn Box{M: m}\n}"},
		{name: "channel", want: base, unresolved: true, body: box + "func F(out chan Box) {\n" + mux + "\tout <- Box{M: m}\n}"},
		{name: "used in the module", want: []string{"GET /a root"}, body: box + "func F() {\n" + mux + "\tb := Box{M: m}\n\thttp.ListenAndServe(\":80\", b.M)\n}"},
	})
}
