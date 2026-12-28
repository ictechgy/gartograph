// 요청이 닿지 않는 경로를 root로 확정하지 않는지 보는 회귀 테스트 — 자기를 감싼 라우터 변수와 접두사를 떼지 않은 마운트.
package source

import "testing"

// TestRewrappedRouters는 다시 대입해 감싼 라우터의 옛 경로를 내지 않고, 두 값이 모두 가능하면 둘 다 내는지 본다.
func TestRewrappedRouters(t *testing.T) {
	const mux = "\tm := http.NewServeMux()\n\tm.HandleFunc(\"GET /a\", h)\n\tvar hd http.Handler = m\n"
	const wrap = "\thd = http.StripPrefix(\"/app\", hd)\n"
	const serve = "\thttp.ListenAndServe(\":80\", hd)\n"
	body := func(code string) string { return "\nfunc F(on bool, ps []string) {\n" + mux + code + "}" }
	outer, both := []string{"GET /app/a root"}, []string{"GET /a root", "GET /app/a root"}
	runRouteCases(t, httpHeader, []routeCase{
		{name: "rewrapped", want: outer, body: body(wrap + serve)},
		{name: "server literal", want: outer, body: body(wrap + "\ts := &http.Server{Handler: hd}\n\ts.ListenAndServe()\n")},
		{name: "rewrapped twice", want: []string{"GET /x/app/a root"}, body: body(wrap + "\thd = http.StripPrefix(\"/x\", hd)\n" + serve)},
		{name: "served inside a branch", want: outer, body: body(wrap + "\tif on {\n\t" + serve + "\t}\n")},
		{name: "mounted after the wrap", want: outer, body: body(wrap + "\troot := http.NewServeMux()\n\troot.Handle(\"/app/\", hd)\n\thttp.ListenAndServe(\":80\", root)\n")},
		{name: "wrapped parameter", want: outer, body: "\nfunc wrap(hd http.Handler) http.Handler {\n" + wrap + "\treturn hd\n}\n" + body("\thttp.ListenAndServe(\":80\", wrap(hd))\n")},
		{name: "conditional wrap", want: both, body: body("\tif on {\n\t" + wrap + "\t}\n" + serve)},
		{name: "served before the wrap", want: both, body: body("\tgo http.ListenAndServe(\":81\", hd)\n" + wrap + serve)},
		{name: "not rewrapped", want: []string{"GET /a root"}, body: body(serve)},
	})
}

// TestUnstrippedMounts는 바깥 등록이 넘겨주지 않는 안쪽 경로를 내지 않고, 넘겨주는 경로는 지키는지 본다.
func TestUnstrippedMounts(t *testing.T) {
	inner := func(pattern, mount string) string {
		return "\nfunc F() {\n\tinner := http.NewServeMux()\n\tinner.HandleFunc(\"GET /v1/items\", h)\n\tinner.HandleFunc(\"" + pattern +
			"\", h)\n\touter := http.NewServeMux()\n\touter.Handle(\"" + mount + "\", inner)\n\thttp.ListenAndServe(\":80\", outer)\n}"
	}
	items := "GET /v1/items root"
	runRouteCases(t, httpHeader, []routeCase{
		{name: "unreachable path", want: []string{items}, body: inner("GET /list", "/v1/")},
		{name: "reachable parameter", want: []string{items, "GET /{}/list root"}, body: inner("GET /{v}/list", "/v1/")},
		{name: "mounted at the root", want: []string{"GET /list root", items}, body: inner("GET /list", "/")},
		{name: "outer parameter", want: []string{items}, body: inner("GET /list", "/{v}/items")},
		{name: "mount path itself", want: []string{"GET /v1/ root", items}, body: inner("GET /v1/{$}", "/v1/")},
		{name: "wider catch-all", want: []string{"GET /v1/ root", items, "GET /v1/{**} root"}, body: inner("GET /", "/v1/")},
		{name: "also served directly", want: []string{"GET /list root"}, body: `
func F() {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /list", h)
	outer := http.NewServeMux()
	outer.Handle("/v1/", inner)
	go http.ListenAndServe(":81", inner)
	http.ListenAndServe(":80", outer)
}`},
		{name: "through a stripped router", want: []string{"GET /api/v1/items root"}, body: `
func F() {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /v1/items", h)
	inner.HandleFunc("GET /list", h)
	mid := http.NewServeMux()
	mid.Handle("/v1/", inner)
	http.ListenAndServe(":80", http.StripPrefix("/api", mid))
}`},
	})
	runRouteCases(t, chiHeader, []routeCase{
		{name: "chi mount of a mux", want: []string{items}, body: `
func F() {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /v1/items", h)
	inner.HandleFunc("GET /list", h)
	r := chi.NewRouter()
	r.Route("/v1", func(r chi.Router) { r.Mount("/", inner) })
	http.ListenAndServe(":80", r)
}`},
	}, "chi")
}
