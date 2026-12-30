// 접두사를 떼지 않은 마운트에서 요청을 실제로 받는 핸들러만 그 경로의 선언으로 남는지 보는 회귀 테스트.
package source

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// mountedMux는 안쪽 ServeMux의 패턴들과 그것을 올린 바깥 패턴들이다. 핸들러 이름은 안쪽 패턴의 순번이다.
type mountedMux struct {
	name         string
	inner, outer []string
	// facts는 `동사 템플릿 핸들러`, served는 실제 라우터에 보낼 GET 경로와 받는 핸들러(-1이면 닿지 않음)다.
	facts  []string
	served map[string]int
}

// mountedMuxes의 기대는 TestMountedHandlers가 표준 라이브러리의 라우터로도 확인한다.
var mountedMuxes = []mountedMux{
	{name: "exact mount of a catch-all", inner: []string{"GET /"}, outer: []string{"/{$}"},
		facts: []string{"GET / 0"}, served: map[string]int{"/": 0, "/x": -1}},
	{name: "parameter mount of a catch-all", inner: []string{"GET /"}, outer: []string{"/{id}"},
		facts: []string{"GET /{} 0"}, served: map[string]int{"/one": 0, "/": -1, "/one/two": -1}},
	{name: "root mount keeps the prefix pair", inner: []string{"GET /"}, outer: []string{"/"},
		facts: []string{"GET / 0", "GET /{**} 0"}, served: map[string]int{"/": 0, "/x/y": 0}},
	{name: "specific handler at an exact mount", inner: []string{"GET /", "GET /v1/items"}, outer: []string{"/v1/items"},
		facts: []string{"GET /v1/items 1"}, served: map[string]int{"/v1/items": 1}},
	{name: "specific handler under a subtree", inner: []string{"GET /", "GET /v1/items"}, outer: []string{"/v1/"},
		facts:  []string{"GET /v1/ 0", "GET /v1/items 1", "GET /v1/{**} 0"},
		served: map[string]int{"/v1/": 0, "/v1/items": 1, "/v1/other": 0}},
	{name: "narrower of two catch-alls", inner: []string{"/", "/v1/"}, outer: []string{"/v1/"},
		facts: []string{"ANY /v1/ 1", "ANY /v1/{**} 1"}, served: map[string]int{"/v1/": 1, "/v1/x": 1}},
	{name: "specific handler for another method", inner: []string{"/", "POST /v1/items"}, outer: []string{"/v1/items"},
		facts: []string{"ANY /v1/items 0", "POST /v1/items 1"}, served: map[string]int{"/v1/items": 0}},
	{name: "parameter meets a literal mount", inner: []string{"/", "GET /{v}/a/a/"}, outer: []string{"/a/a/"},
		facts:  []string{"ANY /a/a/ 0", "ANY /a/a/{**} 0", "GET /a/a/a/ 1", "GET /a/a/a/{**} 1"},
		served: map[string]int{"/a/a/": 0, "/a/a/b": 0, "/a/a/a/": 1, "/a/a/a/x": 1}},
	{name: "two mounts of one mux", inner: []string{"GET /", "GET /a"}, outer: []string{"/a", "/b/"},
		facts:  []string{"GET /a 1", "GET /b/ 0", "GET /b/{**} 0"},
		served: map[string]int{"/a": 1, "/b/": 0, "/b/a": 0, "/c": -1}},
}

// source는 사례를 한 함수로 쓴다.
func (m mountedMux) source(i int) string {
	var b strings.Builder
	body := fmt.Sprintf("\nfunc F%d() {\n\tinner := http.NewServeMux()\n", i)
	for j, pattern := range m.inner {
		fmt.Fprintf(&b, "\nfunc h%d_%d(w http.ResponseWriter, r *http.Request) {}\n", i, j)
		body += fmt.Sprintf("\tinner.HandleFunc(%q, h%d_%d)\n", pattern, i, j)
	}
	body += "\touter := http.NewServeMux()\n"
	for _, pattern := range m.outer {
		body += fmt.Sprintf("\touter.Handle(%q, inner)\n", pattern)
	}
	return b.String() + body + "\thttp.ListenAndServe(\":80\", outer)\n}\n"
}

// serve는 같은 패턴을 실제 라우터에 등록해 GET 요청을 받는 핸들러를 돌려준다.
func (m mountedMux) serve(path string) int {
	inner, outer := http.NewServeMux(), http.NewServeMux()
	for j, pattern := range m.inner {
		inner.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Handler", strconv.Itoa(j)) })
	}
	for _, pattern := range m.outer {
		outer.Handle(pattern, inner)
	}
	w := httptest.NewRecorder()
	outer.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	handler, err := strconv.Atoi(w.Header().Get("Handler"))
	if err != nil {
		return -1
	}
	return handler
}

// TestMountedHandlers는 좁힌 선언이 문서의 자기 검증을 깨지 않고, 실제로 요청을 받는 핸들러에만 경로를 붙이는지 본다.
func TestMountedHandlers(t *testing.T) {
	src := "package app\n\nimport \"net/http\"\n"
	for i, m := range mountedMuxes {
		src += m.source(i)
	}
	doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": src}))
	got := make([][]string, len(mountedMuxes))
	for _, f := range doc.Facts {
		var i, j int
		name := f.Symbol.QualifiedName[strings.LastIndexByte(f.Symbol.QualifiedName, '.')+1:]
		if _, err := fmt.Sscanf(name, "h%d_%d", &i, &j); err != nil {
			t.Fatalf("handler %q: %v", f.Symbol.QualifiedName, err)
		}
		got[i] = append(got[i], fmt.Sprintf("%s %s %d", f.Method, f.Channel, j))
		if f.PathAnchor != "root" {
			t.Errorf("%s: %s is anchored at %q, want root", mountedMuxes[i].name, f.Channel, f.PathAnchor)
		}
	}
	for i, m := range mountedMuxes {
		t.Run(m.name, func(t *testing.T) {
			slices.Sort(got[i])
			if !slices.Equal(got[i], m.facts) {
				t.Errorf("facts = %q, want %q", got[i], m.facts)
			}
			for path, want := range m.served {
				if handler := m.serve(path); handler != want {
					t.Errorf("GET %s reaches handler %d, want %d", path, handler, want)
				}
			}
		})
	}
}

// TestMountedAndServedDirectly는 한 자리의 전용 핸들러가 다른 자리의 대체 핸들러까지 지우지 않는지 본다.
func TestMountedAndServedDirectly(t *testing.T) {
	doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": httpHeader + `
func fallback(w http.ResponseWriter, r *http.Request) {}

func F() {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /", fallback)
	inner.HandleFunc("GET /v1/items", h)
	outer := http.NewServeMux()
	outer.Handle("/v1/items", inner)
	go http.ListenAndServe(":81", inner)
	http.ListenAndServe(":80", outer)
}`}))
	assertFacts(t, doc, []string{
		"GET / root cap usr=app.fallback", "GET /v1/items root ts=strict usr=app.h", "GET /{**} root usr=app.fallback"})
}

// TestMountedEchoLeaf는 자식 없는 echo 끝 파라미터가 여러 세그먼트를 받아야만 닿는 마운트에서 선언과 한계를 함께 지키고,
// 자식이 있으면 내지 않는지 본다. 실제 echo v4.16.0에서 앞의 `GET /orders/a/b`는 200, 자식이 있으면 404다.
func TestMountedEchoLeaf(t *testing.T) {
	const leaf = "GET /orders/{} root ts=optional usr=app.h"
	cases := []struct {
		name, routes, mount string
		want                []string
		limited             bool
	}{
		{name: "longer path", mount: "/orders/a/b", want: []string{leaf}, limited: true},
		{name: "longer subtree", mount: "/orders/a/b/", want: []string{leaf}, limited: true},
		{name: "one segment", mount: "/orders/a", want: []string{leaf}, limited: true},
		{name: "another path", mount: "/users/a/b", want: []string{}},
		{name: "child behind the mount", mount: "/orders/a/b", routes: "\te.GET(\"/orders/:id/items/all\", h)\n", want: []string{}},
		{name: "leaf ahead of a catch-all", mount: "/orders/a/b", routes: "\te.GET(\"/*\", all)\n", want: []string{leaf}, limited: true},
		{name: "catch-all takes the longer path", mount: "/orders/a/b", want: []string{"GET /orders/a/b root ts=strict usr=app.all"},
			routes: "\te.GET(\"/*\", all)\n\te.GET(\"/orders/:id/items/all\", h)\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": `package app

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

func h(c echo.Context) error { return nil }

func all(c echo.Context) error { return nil }

func F() {
	e := echo.New()
	e.GET("/orders/:id", h)
` + c.routes + `	outer := http.NewServeMux()
	outer.Handle("` + c.mount + `", e)
	http.ListenAndServe(":80", outer)
}
`}, "echo"))
			assertFacts(t, doc, c.want)
			if !c.limited {
				if len(doc.Limitations) != 0 {
					t.Errorf("limitations = %q, want none", doc.Limitations)
				}
				return
			}
			scope := scopeOf(doc, assertLimitation(t, doc, "route-coverage:", "echo route(s) end in a path parameter"))
			if scope == nil || !slices.Equal(scope.TemplatePrefixes, []string{"/orders/{}"}) || !slices.Equal(scope.Methods, []string{"GET"}) {
				t.Errorf("scope = %+v, want GET under /orders/{}", scope)
			}
		})
	}
}

// TestMountedConstraints는 정규식 제약이 있는 등록이 일부 경로만 받는다고 보아 넓은 등록을 지우지 않는지 본다.
func TestMountedConstraints(t *testing.T) {
	doc := routeDoc(t, routeModule(t, "1.27", map[string]string{"app/app.go": chiHeader + `
func fallback(w http.ResponseWriter, r *http.Request) {}

func F() {
	r := chi.NewRouter()
	r.Get("/v1/{id:[0-9]+}", h)
	r.Get("/*", fallback)
	outer := http.NewServeMux()
	outer.Handle("/v1/{id}", r)
	http.ListenAndServe(":80", outer)
}`}, "chi"))
	assertFacts(t, doc, []string{"GET /v1/{} root ts=strict c1=int usr=app.h", "GET /v1/{} root ts=strict usr=app.fallback"})
}

// TestSegmentsCover는 한 템플릿이 다른 템플릿의 모든 경로를 받는다고 증명한 때만 참인지 본다.
func TestSegmentsCover(t *testing.T) {
	lit := func(v string) templateSegment { return templateSegment{kind: segLiteral, value: v} }
	param, rest := templateSegment{kind: segParam}, templateSegment{kind: segCatchAll}
	json := templateSegment{kind: segPartial, suffix: ".json"}
	path := func(s ...templateSegment) []templateSegment { return s }
	for _, c := range []struct {
		name       string
		a, b       []templateSegment
		leaf, want bool
	}{
		{name: "same", a: path(lit("a"), param), b: path(lit("a"), param), want: true},
		{name: "parameter covers a literal", a: path(param), b: path(lit("a")), want: true},
		{name: "literal does not cover a parameter", a: path(lit("a")), b: path(param)},
		{name: "parameter does not cover an empty value", a: path(param), b: path(lit(""))},
		{name: "partial covers its literal", a: path(json), b: path(lit("x.json")), want: true},
		{name: "partial does not cover another partial", a: path(json), b: path(templateSegment{kind: segPartial, suffix: ".xml"})},
		{name: "catch-all covers the rest", a: path(lit("a"), rest), b: path(lit("a"), param, lit("b")), want: true},
		{name: "parameter does not cover the rest", a: path(param), b: path(rest), leaf: true},
		{name: "longer path", a: path(param), b: path(lit("a"), lit("b"))},
		{name: "longer path of a leaf", a: path(param), b: path(lit("a"), lit("b")), leaf: true, want: true},
		{name: "shorter path", a: path(param, param), b: path(param), leaf: true},
	} {
		if got := segmentsCover(c.a, c.b, c.leaf); got != c.want {
			t.Errorf("%s: segmentsCover = %v, want %v", c.name, got, c.want)
		}
	}
}
