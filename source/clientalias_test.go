// route-call의 거짓 확정 회귀 테스트 — 값이 다른 이름으로 바뀌거나 요청마다 설정이 다르면 정적 경로를 주장하지 않는다.
package source

import (
	"strings"
	"testing"
)

// callCase는 본문 하나와 기대 사실이다(usr는 비교에서 뗀다).
type callCase struct {
	name, body string
	want       []string
	// rewrites는 url-rewrite-interceptors 한계의 기대 개수다(0이면 없어야 한다).
	rewrites string
}

// runCallCases는 사례마다 모듈을 만들어 사실과 한계를 대조한다.
func runCallCases(t *testing.T, header string, cases []callCase, stubs ...string) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := clientDoc(t, clientModule(t, "", map[string]string{"c/c.go": header + c.body}, stubs...), nil)
			for i := range doc.Facts {
				doc.Facts[i].Symbol = nil
			}
			assertCalls(t, doc, c.want)
			got := ""
			for _, l := range doc.Limitations {
				if rest, ok := strings.CutPrefix(l, "url-rewrite-interceptors: "); ok {
					got, _, _ = strings.Cut(rest, " ")
				}
			}
			if got != c.rewrites {
				t.Errorf("url-rewrite-interceptors = %q, want %q: %q", got, c.rewrites, doc.Limitations)
			}
		})
	}
}

// urlHeader는 *url.URL 별칭 fixture의 공통 머리다.
const urlHeader = `package c

import (
	"fmt"
	"net/http"
	"net/url"
)

var _ = fmt.Sprint

type box struct{ base *url.URL }

func setPath(u *url.URL)      { u.Path = "/helper" }
func forward(u *url.URL)      { setPath(u) }
func same(u *url.URL) *url.URL { return u }
func show(u *url.URL) string  { return u.Host }
`

// TestURLAliasMutation은 *url.URL을 다른 이름으로 고친 요청이 옛 경로로 확정되지 않는지 본다.
func TestURLAliasMutation(t *testing.T) {
	const parse = `u, _ := url.Parse("https://h.example/old"); `
	dynamic, static := []string{"GET <dynamic> base"}, []string{"GET /old root host=h.example"}
	runCallCases(t, urlHeader, []callCase{
		{name: "alias", body: `func F() { ` + parse + `v := u; v.Path = "/new"; http.Get(u.String()) }`, want: dynamic},
		{name: "source of the alias", body: `func F() { ` + parse + `v := u; u.Path = "/new"; http.Get(v.String()) }`, want: dynamic},
		{name: "helper", body: `func F() { ` + parse + `setPath(u); http.Get(u.String()) }`, want: dynamic},
		{name: "nested helper", body: `func F() { ` + parse + `forward(u); http.Get(u.String()) }`, want: dynamic},
		{name: "returned alias", body: `func F() { ` + parse + `v := same(u); v.Host = "x"; http.Get(u.String()) }`, want: dynamic},
		{name: "struct field", body: `func F() { ` + parse + `c := box{base: u}; c.base.Path = "/new"; http.Get(u.String()) }`, want: dynamic},
		{name: "whole value", body: `func F() { ` + parse + `v := u; *v = url.URL{Path: "/new"}; http.Get(u.String()) }`, want: dynamic},
		{name: "field address", body: `func F() { ` + parse + `v := u; p := &v.Path; *p = "/new"; http.Get(u.String()) }`, want: dynamic},
		{name: "slice element", body: `func F() { ` + parse + `all := []*url.URL{u}; all[0].Path = "/new"; http.Get(u.String()) }`, want: dynamic},
		{name: "function value", body: `func F(edit func(*url.URL)) { ` + parse + `edit(u); http.Get(u.String()) }`, want: dynamic},
		{name: "value copy", body: `func F() { ` + parse + `c := *u; c.Path = "/new"; http.Get(u.String()) }`, want: static},
		{name: "read-only helper", body: `func F() { ` + parse + `_ = show(u); fmt.Println(u); http.Get(u.String()) }`, want: static},
		{name: "read-only helper shared with a changed URL", body: `func F() { ` + parse +
			`w, _ := url.Parse("https://w.example/w"); w.Path = "/x"; _ = show(w); _ = show(u); http.Get(u.String()) }`, want: static},
	})
}

// TestRequestURLRewrites는 만든 요청의 URL을 별칭·도우미로 고친 자리를 세고, query만 붙이는 관용구는 세지 않는지 본다.
func TestRequestURLRewrites(t *testing.T) {
	const make = `req, _ := http.NewRequest("GET", "https://h.example/old", nil); `
	want := []string{"GET /old root host=h.example"}
	runCallCases(t, urlHeader, []callCase{
		{name: "query", body: `func F() { ` + make + `q := req.URL.Query(); q.Set("a", "b"); req.URL.RawQuery = q.Encode(); req.URL.Fragment = "x" }`, want: want},
		{name: "query through an alias", body: `func F() { ` + make + `u := req.URL; u.RawQuery = "a=b" }`, want: want},
		{name: "path", body: `func F() { ` + make + `req.URL.Path = "/new"; req.URL.Host = "x" }`, want: want, rewrites: "2"},
		{name: "alias", body: `func F() { ` + make + `u := req.URL; u.Path = "/new" }`, want: want, rewrites: "1"},
		{name: "helper", body: `func F() { ` + make + `setPath(req.URL); _ = show(req.URL) }`, want: want, rewrites: "1"},
	})
}

// TestInPlaceTextMutation은 바이트 슬라이스와 문자열 포인터를 제자리에서 고친 값을 믿지 않는지 본다.
// 호스트 바로 뒤에 모르는 값이 붙으면 호스트 이름도 이어질 수 있어 기준점까지 미정이다.
func TestInPlaceTextMutation(t *testing.T) {
	runCallCases(t, `package c

import "net/http"

type Path string

func (p *Path) Set(v string) { *p = Path(v) }

func poke(b []byte) { b[1] = 'z' }

const host = "https://h.example"
`, []callCase{
		{name: "index", body: `func F() { b := []byte("/a/0"); b[3] = '9'; http.Get(host + string(b)) }`, want: []string{"GET <dynamic> base"}},
		{name: "helper", body: `func F() { b := []byte("/a/0"); poke(b); http.Get(host + string(b)) }`, want: []string{"GET <dynamic> base"}},
		{name: "copy", body: `func F() { b := []byte("/a/0"); copy(b, "/b"); http.Get(host + string(b)) }`, want: []string{"GET <dynamic> base"}},
		{name: "untouched", body: `func F() { b := []byte("/a/0"); http.Get(host + string(b)) }`, want: []string{"GET /a/0 root host=h.example"}},
		{name: "pointer receiver", body: `func F() { var p Path = "/a"; p.Set("/b"); http.Get(host + string(p)) }`, want: []string{"GET <dynamic> base"}},
	})
}

// TestSliceBackingArrayWrites는 결과를 버린 append와 Read·Append 계열이 원래 배열을 덮어쓴 것을 놓치지 않는지 본다.
func TestSliceBackingArrayWrites(t *testing.T) {
	header := `package c

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const host = "https://h.example"

func add(b []byte) { _ = append(b, "/new"...) }

func dstAndText() ([]byte, string)     { return nil, "" }
func parts(b []byte) ([]byte, []byte)  { return b, []byte("/") }
func second(b []byte) ([]byte, []byte) { return []byte("/x"), b }
func prefix(b []byte) ([]byte, byte)   { return b[:0], 'n' }

type label []byte

func (v label) String() string { copy(v, "/new"); return string(v) }
func (v label) set()           { v[0] = 'n' }

type plain []byte

func (p plain) Len() int           { return len(p) }
func (p plain) String(n int) string { return "" }

type ptr []byte

func (p *ptr) set()     { copy(*p, "/new") }
func (p *ptr) outer()   { p.set() }
func (p *ptr) size() int { return len(*p) }

type format []byte

func (v format) Format(s fmt.State, verb int32) { copy(v, "/new") }

type goString []byte

func (v goString) GoString() string { copy(v, "/new"); return "" }

type failure []byte

func (v failure) Error() string { copy(v, "/new"); return "" }

type octet = byte

type fault = error

type scanned []byte

func (v scanned) Scan(s fmt.ScanState, verb int32) fault { copy(v, "/new"); return nil }

type scannedPtr []byte

func (v *scannedPtr) Scan(fmt.ScanState, rune) error { copy(*v, "/new"); return nil }

type notScanner []byte

func (v notScanner) Scan(any) error { return nil }

type marshaled []byte

func (v marshaled) MarshalJSON() ([]octet, error) { copy(v, "/new"); return []byte("1"), nil }

type texted []byte

func (v texted) MarshalText() ([]uint8, fault) { copy(v, "/new"); return nil, nil }

type appended []byte

func (v appended) AppendText(b []octet) ([]byte, error) { copy(v, "/new"); return b, nil }

type notMarshaler []byte

func (v notMarshaler) MarshalJSON() []byte { return nil }

type notAppender []byte

func (v notAppender) AppendText(b ...byte) ([]byte, error) { return b, nil }

type scannedWrap struct{ scanned }

type scannedHolder struct{ S scanned }

func args(v []byte) (string, fmt.Stringer) { return "x", scannedText(v) }
func anyArgs(v []byte) (string, any)      { return "x", scannedText(v) }
func cast(v []byte) fmt.Stringer          { return scannedText(v) }
func castLocal(v []byte) any              { var x fmt.Stringer = scannedText(v); return x }
func relay(v []byte) (string, any)        { return anyArgs(v) }
func either(v []byte, o any) any          { if o != nil { return o }; return v }
func bare(v []byte) (out any)             { out = plain(v); return }
func plainArgs(v []byte) (string, any)    { return "x", plain(v) }
func labelArgs(v []byte) (string, any)    { return "x", label(v) }
func held(v []byte) any                   { return holder{L: label(v)} }

type scannedText []byte

func (v scannedText) String() string                    { return "" }
func (v scannedText) Scan(fmt.ScanState, rune) error { copy(v, "/new"); return nil }

type readText []byte

func (v readText) String() string { return string(v) }

type ptrText []byte

func (v *ptrText) String() string                    { copy(*v, "/new"); return "" }
func (v *ptrText) MarshalJSON() ([]byte, error)     { copy(*v, "/new"); return nil, nil }
func (v *ptrText) MarshalText() ([]byte, error)     { copy(*v, "/new"); return nil, nil }

type ptrHolder struct{ P ptrText }

type ptrRef struct{ P *ptrText }

type binaryText []byte

func (v binaryText) MarshalBinary() ([]byte, error)      { copy(v, "/new"); return nil, nil }
func (v binaryText) AppendBinary(b []byte) ([]byte, error) { copy(v, "/new"); return b, nil }

type zeroText []byte

func (v zeroText) IsZero() bool { copy(v, "/new"); return false }

type zeroHolder struct{ Z zeroText }

type zeroOmitted struct {
	Z zeroText "json:\"z,omitzero\""
}

type ptrZero []byte

func (v *ptrZero) IsZero() bool { copy(*v, "/new"); return false }

type ptrZeroHolder struct{ Z ptrZero }

type ptrZeroOmitted struct {
	Z ptrZero "json:\",omitzero\""
}

type ptrZeroOuter struct{ H ptrZeroOmitted }

type ptrZeroEmbedded struct {
	ptrZeroOmitted
}

type ptrZeroRef struct {
	Z *ptrZero "json:\",omitzero\""
}

type newScanned []byte

func (v newScanned) Scan(fmt.ScanState, rune) error { p := new(v); copy(*p, "/new"); return nil }

type newString []byte

func (v newString) String() string { p := new(v); copy(*p, "/new"); return "" }

type newCopied []byte

func (v newCopied) String() string { p := new([]byte(string(v))); copy(*p, "/new"); return "" }

type xmlText []byte

func (v xmlText) MarshalXML(e *xml.Encoder, s xml.StartElement) error { copy(v, "/new"); return nil }

type hiddenHolder struct{ l label }

type inner struct{ R *holder }

type wrap struct{ label }

type wrapPtr struct{ ptr }

type holder struct{ L label }

type plainHolder struct{ L plain }

type nested struct{ H []holder }

var _, _, _ = parts, second, prefix

var _, _ = strings.NewReader, fmt.Append
var _, _, _ = bytes.Equal, strconv.AppendInt, dstAndText
var _ io.Reader
var _ = binary.BigEndian
var _ = json.Valid
var _ xml.Name

`
	dynamic, static := []string{"GET <dynamic> base"}, []string{"GET /old root host=h.example"}
	run := func(body string) string {
		return `func F(r io.Reader) { b := []byte("/old"); ` + body + `; http.Get(host + string(b)) }`
	}
	runCallCases(t, header, []callCase{
		{name: "append to a prefix", body: run(`_ = append(b[:0], "/new"...)`), want: dynamic},
		{name: "append elements", body: run(`_ = append(b[0:1], 'n', 'e', 'w')`), want: dynamic},
		{name: "append to a prefix variable", body: run(`p := b[:0]; _ = append(p, "/new"...)`), want: dynamic},
		{name: "append in a helper", body: run(`add(b[:0])`), want: dynamic},
		{name: "strings reader", body: run(`strings.NewReader("/new").Read(b)`), want: dynamic},
		{name: "reader interface", body: run(`r.Read(b[1:])`), want: dynamic},
		{name: "read full", body: run(`io.ReadFull(r, b)`), want: dynamic},
		{name: "byte order", body: run(`binary.BigEndian.PutUint32(b, 1)`), want: dynamic},
		{name: "fmt append", body: run(`_ = fmt.Appendf(b[:0], "/new")`), want: dynamic},
		{name: "append to the whole slice", body: run(`c := append(b, "/new"...); _ = c`), want: static},
		{name: "append from it", body: run(`c := append([]byte(nil), b...); _ = append(c, 'x')`), want: static},
		{name: "printed", body: run(`fmt.Println(b)`), want: static},
		{name: "fmt append argument", body: run(`_ = fmt.Appendf(nil, "%s", b)`), want: static},
		{name: "fmt append operands", body: run(`_ = fmt.Append(nil, b); _ = fmt.Appendln([]byte{}, b)`), want: static},
		{name: "fmt append to a trimmed slice", body: run(`_ = fmt.Append(bytes.TrimSuffix(b, []byte("old")), "new")`), want: dynamic},
		{name: "strconv append argument", body: run(`_ = strconv.AppendQuote(nil, string(b))`), want: static},
		{name: "strconv append destination", body: run(`_ = strconv.AppendInt(b[:1], 1, 10)`), want: dynamic},
		{name: "strings functions", body: run(`_ = strings.ToUpper(string(b)); var sb strings.Builder; sb.Write(b)`), want: static},
		{name: "bytes functions", body: run(`_ = bytes.Equal(b, nil) || bytes.HasPrefix(bytes.TrimSpace(b), []byte("/")); _ = bytes.ToUpper(b)`), want: static},
		{name: "bytes copy", body: run(`c := bytes.Clone(b); c[0] = 'x'`), want: static},
		{name: "bytes trim alias", body: run(`c := bytes.TrimSpace(b); c[0] = 'x'`), want: dynamic},
		{name: "trimmed tuple", body: run(`p := bytes.TrimPrefix(parts(b)); p[0] = 'n'`), want: dynamic},
		{name: "trimmed tuple of another slice", body: run(`p := bytes.TrimPrefix(second(b)); p[0] = 'n'`), want: static},
		{name: "append to a tuple prefix", body: run(`_ = append(prefix(b))`), want: dynamic},
		{name: "copy into a tuple", body: run(`copy(parts(b))`), want: dynamic},
		{name: "array pointer", body: run(`a := (*[4]byte)(bytes.TrimSpace(b)); a[1] = 'n'`), want: dynamic},
		{name: "dereferenced array pointer", body: run(`a := (*[4]byte)(b); (*a)[1] = 'n'`), want: dynamic},
		{name: "whole array write", body: run(`a := (*[4]byte)(b); *a = [4]byte{}`), want: dynamic},
		{name: "slice of an array pointer", body: run(`a := (*[4]byte)(b); s := (*a)[:]; s[1] = 'n'`), want: dynamic},
		{name: "array copy", body: run(`a := [4]byte(b); a[1] = 'n'`), want: static},
		{name: "array pointer read", body: run(`a := (*[4]byte)(b); _ = a[1]`), want: static},
		{name: "formatted stringer", body: run(`_ = fmt.Appendf(nil, "%s", label(b))`), want: dynamic},
		{name: "printed stringer", body: run(`l := label(b); fmt.Println(l)`), want: dynamic},
		{name: "formatted plain type", body: run(`_ = fmt.Appendf(nil, "%s", plain(b))`), want: static},
		{name: "receiver write", body: run(`label(b).set()`), want: dynamic},
		{name: "stored receiver write", body: run(`f := label(b).set; f()`), want: dynamic},
		{name: "method expression write", body: run(`label.set(b)`), want: dynamic},
		{name: "copied into a string", body: run(`[]byte(string(b))[1] = 'n'`), want: static},
		{name: "copied into runes", body: run(`r := []rune(string(b)); r[1] = 'n'`), want: static},
		{name: "copied through a defined string", body: run(`type text string; c := []byte(text(b)); c[1] = 'n'`), want: static},
		{name: "defined slice write", body: run(`label(b)[1] = 'n'`), want: dynamic},
		{name: "converted twice", body: run(`[]byte(label(b))[1] = 'n'`), want: dynamic},
		{name: "converted array pointer write", body: run(`(*[4]byte)(b)[1] = 'n'`), want: dynamic},
		{name: "literal field write", body: run(`w := wrap{label(b)}; w.label[1] = 'n'`), want: dynamic},
		{name: "interface holds the slice", body: run(`x := any(label(b)); x.(label)[1] = 'n'`), want: dynamic},
		{name: "pointer receiver write", body: run(`l := ptr(b); l.set()`), want: dynamic},
		{name: "pointer receiver stored", body: run(`l := ptr(b); f := l.set; f()`), want: dynamic},
		{name: "pointer receiver through a method", body: run(`l := ptr(b); l.outer()`), want: dynamic},
		{name: "pointer receiver read", body: run(`l := ptr(b); _ = l.size()`), want: static},
		{name: "promoted receiver write", body: run(`w := wrap{label(b)}; w.set()`), want: dynamic},
		{name: "promoted method expression", body: run(`wrap.set(wrap{label(b)})`), want: dynamic},
		{name: "promoted pointer receiver write", body: run(`w := wrapPtr{ptr(b)}; w.set()`), want: dynamic},
		{name: "foreign pointer receiver", body: run(`m := json.RawMessage(b); m.UnmarshalJSON([]byte("/new"))`), want: dynamic},
		{name: "formatted any", body: run(`_ = fmt.Appendf(nil, "%s", any(label(b)))`), want: dynamic},
		{name: "formatted interface", body: run(`_ = fmt.Appendf(nil, "%s", fmt.Stringer(label(b)))`), want: dynamic},
		{name: "formatted embedding struct", body: run(`_ = fmt.Appendf(nil, "%s", wrap{label(b)})`), want: dynamic},
		{name: "formatted struct in any", body: run(`_ = fmt.Appendf(nil, "%s", any(wrap{label(b)}))`), want: dynamic},
		{name: "formatted field", body: run(`fmt.Print(holder{L: label(b)})`), want: dynamic},
		{name: "formatted struct pointer", body: run(`fmt.Print(&holder{L: label(b)})`), want: dynamic},
		{name: "formatted nested field", body: run(`fmt.Print(nested{H: []holder{{L: label(b)}}})`), want: dynamic},
		{name: "formatted plain field", body: run(`fmt.Print(plainHolder{L: plain(b)}, any(plain(b)))`), want: static},
		{name: "formatter", body: run(`fmt.Print(format(b))`), want: dynamic},
		{name: "go stringer", body: run(`fmt.Printf("%#v", goString(b))`), want: dynamic},
		{name: "error value", body: run(`fmt.Fprintln(io.Discard, failure(b))`), want: dynamic},
		{name: "marshaled stringer", body: run(`_, _ = json.Marshal(holder{L: label(b)})`), want: static},
		{name: "scanner", body: run(`_, _ = fmt.Sscan("x", scanned(b))`), want: dynamic},
		{name: "scanner with a format", body: run(`_, _ = fmt.Fscanf(r, "%s", scanned(b))`), want: dynamic},
		{name: "scanner from input", body: run(`_, _ = fmt.Scanln(scanned(b))`), want: dynamic},
		{name: "pointer scanner", body: run(`v := scannedPtr(b); _, _ = fmt.Sscanln("x", &v)`), want: dynamic},
		{name: "embedded scanner", body: run(`_, _ = fmt.Sscan("x", scannedWrap{scanned(b)})`), want: dynamic},
		{name: "scanner in a field", body: run(`_, _ = fmt.Sscan("x", scannedHolder{S: scanned(b)})`), want: static},
		{name: "scan of another signature", body: run(`_, _ = fmt.Sscan("x", notScanner(b))`), want: static},
		{name: "scan does not print", body: run(`_, _ = fmt.Sscan("x", label(b))`), want: static},
		{name: "printed and scanned", body: run(`_, _ = fmt.Sscan("x", holder{L: label(b)}); fmt.Print(holder{L: label(b)})`), want: dynamic},
		{name: "print does not scan", body: run(`fmt.Print(scanned(b))`), want: static},
		{name: "marshaler through an alias", body: run(`_, _ = json.Marshal(marshaled(b))`), want: dynamic},
		{name: "text marshaler", body: run(`_ = json.NewEncoder(io.Discard).Encode(texted(b))`), want: dynamic},
		{name: "text appender", body: run(`_, _ = json.Marshal([]appended{appended(b)})`), want: dynamic},
		{name: "marshaler of another signature", body: run(`_, _ = json.Marshal(notMarshaler(b))`), want: static},
		{name: "variadic appender", body: run(`_, _ = json.Marshal(notAppender(b))`), want: static},
		{name: "scanner in a tuple", body: run(`_, _ = fmt.Sscan(args(b))`), want: dynamic},
		{name: "scanner in an any tuple", body: run(`_, _ = fmt.Sscan(anyArgs(b))`), want: dynamic},
		{name: "scanner behind a stringer", body: run(`_, _ = fmt.Sscan("x", cast(b))`), want: dynamic},
		{name: "scanner behind a returned variable", body: run(`_, _ = fmt.Sscan("x", castLocal(b))`), want: dynamic},
		{name: "scanner in a relayed tuple", body: run(`_, _ = fmt.Sscan(relay(b))`), want: dynamic},
		{name: "unknown dynamic type", body: run(`_, _ = fmt.Sscan("x", either(b, nil))`), want: dynamic},
		{name: "bare return", body: run(`_, _ = fmt.Sscan("x", bare(b))`), want: dynamic},
		{name: "plain tuple", body: run(`_, _ = fmt.Sscan(plainArgs(b)); fmt.Print(plainArgs(b))`), want: static},
		{name: "scanned tuple without a scanner", body: run(`_, _ = fmt.Sscan(labelArgs(b))`), want: static},
		{name: "printed tuple", body: run(`fmt.Print(labelArgs(b))`), want: dynamic},
		{name: "returned holder", body: run(`fmt.Print(held(b))`), want: dynamic},
		{name: "holder in a variable", body: run(`var x any = holder{L: label(b)}; fmt.Print(x)`), want: dynamic},
		{name: "holder in an unknown value", body: `func show(x any) { fmt.Print(x) }; ` + run(`show(holder{L: label(b)})`), want: dynamic},
		{name: "asserted result", body: run(`cast(b).(scannedText)[1] = 'n'`), want: dynamic},
		{name: "asserted result variable", body: run(`l, _ := cast(b).(scannedText); l[1] = 'n'`), want: dynamic},
		{name: "switched result", body: run(`switch l := cast(b).(type) { case scannedText: l[1] = 'n' }`), want: dynamic},
		{name: "result in an interface variable", body: run(`_, x := anyArgs(b); x.(scannedText)[1] = 'n'`), want: dynamic},
		{name: "interface method", body: run(`_ = fmt.Stringer(label(b)).String()`), want: dynamic},
		{name: "reading interface method", body: run(`_ = cast(b).String()`), want: static},
		{name: "reading stringer", body: run(`fmt.Print(readText(b), any(readText(b)))`), want: static},
		{name: "pointer methods of a value", body: run(`fmt.Print(ptrText(b)); _, _ = fmt.Sscan("x", scannedPtr(b)); _, _ = json.Marshal(ptrText(b))`), want: static},
		{name: "pointer methods of a field", body: run(`fmt.Print(&ptrHolder{P: ptrText(b)}); _, _ = json.Marshal(ptrHolder{P: ptrText(b)})`), want: static},
		{name: "pointer marshaler in a pointed struct", body: run(`_, _ = json.Marshal(&ptrHolder{P: ptrText(b)})`), want: dynamic},
		{name: "pointer marshaler in a slice", body: run(`_, _ = json.Marshal([]ptrHolder{{P: ptrText(b)}})`), want: dynamic},
		{name: "pointer marshaler in a map", body: run(`_, _ = json.Marshal(map[string]ptrHolder{"a": {P: ptrText(b)}})`), want: static},
		{name: "pointer stringer", body: run(`p := ptrText(b); fmt.Print(ptrRef{P: &p})`), want: dynamic},
		{name: "binary marshaler", body: run(`_, _ = json.Marshal(binaryText(b))`), want: static},
		{name: "zero method", body: run(`_, _ = json.Marshal(zeroHolder{Z: zeroText(b)})`), want: static},
		{name: "omitted zero", body: run(`_, _ = json.Marshal(zeroOmitted{Z: zeroText(b)})`), want: dynamic},
		{name: "pointer zero method", body: run(`_, _ = json.Marshal(ptrZeroHolder{Z: ptrZero(b)})`), want: static},
		{name: "omitted pointer zero", body: run(`_, _ = json.Marshal(ptrZeroOmitted{Z: ptrZero(b)})`), want: dynamic},
		{name: "omitted pointer zero in xml", body: run(`_, _ = xml.Marshal(ptrZeroOmitted{Z: ptrZero(b)})`), want: static},
		{name: "omitted pointer zero in a struct", body: run(`_, _ = json.Marshal(ptrZeroOuter{H: ptrZeroOmitted{Z: ptrZero(b)}})`), want: dynamic},
		{name: "omitted pointer zero in an embedded struct", body: run(`_, _ = json.Marshal(ptrZeroEmbedded{ptrZeroOmitted{Z: ptrZero(b)}})`), want: dynamic},
		{name: "omitted pointer zero in a slice", body: run(`_, _ = json.Marshal([]ptrZeroOmitted{{Z: ptrZero(b)}})`), want: dynamic},
		{name: "omitted pointer zero in a map", body: run(`_, _ = json.Marshal(map[string]ptrZeroOmitted{"a": {Z: ptrZero(b)}})`), want: dynamic},
		{name: "omitted pointer zero through a pointer", body: run(`_, _ = json.Marshal(&ptrZeroOmitted{Z: ptrZero(b)})`), want: dynamic},
		{name: "omitted pointer zero field", body: run(`z := ptrZero(b); _, _ = json.Marshal(ptrZeroRef{Z: &z})`), want: dynamic},
		{name: "omitted pointer zero encoded", body: run(`_ = json.NewEncoder(io.Discard).Encode(ptrZeroOmitted{Z: ptrZero(b)})`), want: dynamic},
		{name: "omitted pointer zero in an unknown value", body: `func show(x any) { _, _ = json.Marshal(x) }; ` + run(`show(ptrZeroOmitted{Z: ptrZero(b)})`), want: dynamic},
		{name: "new of a slice in a scanner", body: run(`_, _ = fmt.Sscan("x", newScanned(b))`), want: dynamic},
		{name: "new of a slice in a stringer", body: run(`_ = fmt.Sprint(newString(b))`), want: dynamic},
		{name: "new of a copied slice in a stringer", body: run(`_ = fmt.Sprint(newCopied(b))`), want: static},
		{name: "new of a slice", body: run(`p := new(b); copy(*p, "/new")`), want: dynamic},
		{name: "new of a slice written directly", body: run(`(*new(b))[1] = 'n'`), want: dynamic},
		{name: "new of a converted slice", body: run(`p := new(label(b)); (*p)[1] = 'n'`), want: dynamic},
		{name: "new of a prefix", body: run(`p := new(b[:1]); _ = append(*p, "new"...)`), want: dynamic},
		{name: "append to an asserted prefix", body: run(`_ = append(any(b[:1]).([]byte), "new"...)`), want: dynamic},
		{name: "new of a pointer to a slice", body: run(`p := new(&b); (**p)[1] = 'n'`), want: dynamic},
		{name: "new of an interface", body: run(`p := new(any(b)); (*p).([]byte)[1] = 'n'`), want: dynamic},
		{name: "new in a helper", body: `func box(v []byte) *[]byte { return new(v) }; ` + run(`copy(*box(b), "/new")`), want: dynamic},
		{name: "new of a copy", body: run(`p := new([]byte(string(b))); copy(*p, "/new")`), want: static},
		{name: "new of an array copy", body: run(`p := new([4]byte(b)); p[1] = 'n'`), want: static},
		{name: "new slice variable", body: run(`p := new([]byte); *p = append(*p, b...); (*p)[1] = 'n'`), want: static},
		{name: "new read only", body: run(`p := new(b); fmt.Println(len(*p))`), want: static},
		{name: "xml marshaler", body: run(`_, _ = xml.Marshal(xmlText(b))`), want: dynamic},
		{name: "xml of a json marshaler", body: run(`_, _ = xml.Marshal(marshaled(b))`), want: static},
		{name: "json of an xml marshaler", body: run(`_, _ = json.Marshal(xmlText(b))`), want: static},
		{name: "unexported field", body: run(`fmt.Print(hiddenHolder{l: label(b)})`), want: static},
		{name: "nested pointer prints an address", body: run(`fmt.Print(inner{R: &holder{L: label(b)}})`), want: static},
		{name: "raw message", body: run(`_, _ = json.Marshal(json.RawMessage(b))`), want: static},
		{name: "stringer converted back", body: run(`_ = bytes.Equal(label(b), nil)`), want: static},
		{name: "bytes split alias", body: run(`for _, c := range bytes.Split(b, nil) { c[0] = 'x' }`), want: dynamic},
		{name: "bytes buffer alias", body: run(`bytes.NewBuffer(b[:0]).WriteString("/new")`), want: dynamic},
		{name: "bytes reader target", body: run(`bytes.NewReader([]byte("/new")).Read(b)`), want: dynamic},
	})
}

// TestFormattedValues는 fmt가 메서드로 찍는 값과 문자 변환을 원시 상수로 풀지 않는지 본다.
func TestFormattedValues(t *testing.T) {
	runCallCases(t, `package c

import (
	"fmt"
	"net/http"
	"net/url"
)

var _ url.URL

type Kind int

const User Kind = 1

func (Kind) String() string { return "users" }

type Env string

const Prod Env = "prod"

func (e Env) String() string { return "env-" + string(e) }

type Fail string

func (Fail) Error() string { return "failed" }

type Hex int

func (Hex) Format(s fmt.State, verb rune) {}

type Plain int

const host = "https://h.example"
`, []callCase{
		{name: "stringer", body: `func F() { http.Get(fmt.Sprintf(host+"/v1/%v/%d", User, User)) }`, want: []string{"GET /v1/{}/1 root host=h.example"}},
		{name: "string stringer", body: `func F() { http.Get(fmt.Sprintf(host+"/v1/%s", Prod)) }`, want: []string{"GET /v1/{} root host=h.example"}},
		{name: "stringer variable", body: `func F() { e := Prod; http.Get(fmt.Sprintf(host+"/v1/%s", e)) }`, want: []string{"GET /v1/{} root host=h.example"}},
		{name: "error", body: `func F() { http.Get(fmt.Sprintf(host+"/v1/%s", Fail("x"))) }`, want: []string{"GET /v1/{} root host=h.example"}},
		{name: "formatter", body: `func F() { http.Get(fmt.Sprintf(host+"/v1/%d", Hex(3))) }`, want: []string{"GET /v1/{} root host=h.example"}},
		{name: "plain", body: `func F() { http.Get(fmt.Sprintf(host+"/v1/%v", Plain(3))) }`, want: []string{"GET /v1/3 root host=h.example"}},
		{name: "concatenation keeps the raw text", body: `func F() { http.Get(host + "/v1/" + string(Prod)) }`, want: []string{"GET /v1/prod root host=h.example"}},
		{name: "rune conversion", body: `func F() { r := 'x'; http.Get(host + "/r/" + string(r)) }`, want: []string{"GET /r/{} root host=h.example"}},
		{name: "int conversion", body: `func F() { n := 65; http.Get(host + "/r/" + string(rune(n))) }`, want: []string{"GET /r/{} root host=h.example"}},
		{name: "constant rune conversion", body: `func F() { http.Get(host + "/r/" + string('x')) }`, want: []string{"GET /r/x root host=h.example"}},
		{name: "whole path value", body: `func F(p string) { u := url.URL{Scheme: "https", Host: "h.example", Path: p}; http.Get(u.String()) }`,
			want: []string{"GET <dynamic> root prefix=/ host=h.example"}},
		{name: "path value after a literal", body: `func F(p string) { u := url.URL{Scheme: "https", Host: "h.example", Path: "/a/" + p}; http.Get(u.String()) }`,
			want: []string{"GET /a/{} root host=h.example"}},
	})
}

// TestFunctionValueRequests는 함수 값으로 보낸 요청을 따라가고, 못 따라가면 공백으로 세는지 본다.
func TestFunctionValueRequests(t *testing.T) {
	dir := clientModule(t, "", map[string]string{"c/c.go": `package c

import "net/http"

type api struct{ get func(string) (*http.Response, error) }

func Local() { get := http.Get; get("https://h.example/value") }

func Injected() { a := api{get: http.Get}; a.get("https://h.example/field") }

func Expr(c *http.Client) { head := (*http.Client).Head; head(c, "https://h.example/expr") }
`})
	doc := clientDoc(t, dir, nil)
	assertCalls(t, doc, []string{"GET /value root host=h.example usr=c.Local", "HEAD /expr root host=h.example usr=c.Expr"})
	assertClientLimitation(t, doc, "route-call-coverage: 1 use(s) of an HTTP request function as a value", "")
}

// restyHeader는 resty fixture의 공통 머리다.
const restyHeader = `package c

import "github.com/go-resty/resty/v2"

`

// TestRestyRequestsAreIsolated는 한 요청의 path param이 같은 클라이언트의 다른 요청에 섞이지 않는지 본다.
func TestRestyRequestsAreIsolated(t *testing.T) {
	const client = `c := resty.New().SetBaseURL("http://h.example"); `
	one := `c.R().SetPathParam("id", "one").Get("/a/{id}"); `
	raw := `c.R().SetRawPathParam("id", "two/three").Get("/b/{id}"); `
	none := `c.R().Get("/c/{id}"); `
	want := []string{"GET /a/{} root host=h.example", "GET <dynamic> root prefix=/b/ host=h.example", "GET /c/%7Bid%7D root host=h.example"}
	runCallCases(t, restyHeader, []callCase{
		{name: "in order", body: "func F() { " + client + one + raw + none + "}", want: append([]string(nil), want...)},
		{name: "reversed", body: "func F() { " + client + none + raw + one + "}", want: append([]string(nil), want...)},
		{name: "request helper", body: `type api struct{ c *resty.Client }
func (a *api) req() *resty.Request { return a.c.R().SetHeader("a", "b") }
func F() {
	a := &api{c: resty.New().SetBaseURL("http://h.example")}
	a.req().SetPathParam("id", "one").Get("/a/{id}")
	a.req().Get("/c/{id}")
}`, want: []string{"GET /a/{} root host=h.example", "GET /c/%7Bid%7D root host=h.example"}},
		{name: "request variable", body: "func F() { " + client + `r := c.R(); r.SetPathParam("id", "one"); r.Get("/a/{id}") }`,
			want: []string{"GET /a/{} root host=h.example"}},
		{name: "client default is inherited", body: "func F() { " + client + `c.SetPathParam("id", "one"); c.R().Get("/a/{id}") }`,
			want: []string{"GET /a/{} root host=h.example"}},
		{name: "raw wins when both are set", body: "func F() { " + client + `c.SetRawPathParam("id", "a/b"); c.R().SetPathParam("id", "one").Get("/a/{id}") }`,
			want: []string{"GET <dynamic> root prefix=/a/ host=h.example"}},
	}, "resty")
}

// TestConditionalBaseURL은 분기 안에서만 정한 base가 유일한 base로 확정되지 않는지 본다.
func TestConditionalBaseURL(t *testing.T) {
	staging := "GET /s/x root host=s.example"
	runCallCases(t, restyHeader, []callCase{
		{name: "only in a branch", body: `func F(on bool) { c := resty.New(); if on { c.SetBaseURL("http://s.example/s") }; c.R().Get("/x") }`,
			want: []string{staging, "GET /x base"}},
		{name: "field in a branch", body: `func F(on bool) { c := resty.New(); switch { case on: c.BaseURL = "http://s.example/s" }; c.R().Get("/x") }`,
			want: []string{staging, "GET /x base"}},
		{name: "every branch", body: `func F(on bool) { c := resty.New(); if on { c.SetBaseURL("http://s.example/s") } else { c.SetBaseURL("http://p.example") }; c.R().Get("/x") }`,
			want: []string{staging, "GET /x root host=p.example"}},
		{name: "override of a default", body: `func F(on bool) { c := resty.New().SetBaseURL("http://p.example"); if on { c.SetBaseURL("http://s.example/s") }; c.R().Get("/x") }`,
			want: []string{staging, "GET /x root host=p.example"}},
	}, "resty")
}

// TestAliasAndShadowedWrappers는 공개 타입 별칭으로 선언한 래퍼는 풀리고, 함수 안의 같은 이름 타입은 래퍼가 아닌지 본다.
func TestAliasAndShadowedWrappers(t *testing.T) {
	dir := clientModule(t, "", map[string]string{
		"raw/raw.go": `package raw

type Client struct{}

func (c *Client) Fetch(path string) {}

type Endpoint struct{ Path string }
`,
		"pub/pub.go": `package pub

import "example.com/fixture/raw"

type Client = raw.Client

type Endpoint = raw.Endpoint
`,
		"app/app.go": `package app

import "example.com/fixture/pub"

type Endpoint struct{ Path string }

func Fetch(c *pub.Client) { c.Fetch("/v1/items") }

func Public() any { return pub.Endpoint{Path: "/alias"} }

func Package() any { return Endpoint{Path: "/real"} }

func Local() any {
	type Endpoint struct{ Path string }
	return Endpoint{Path: "/local"}
}
`})
	path := &WrapperArgRef{Label: "Path"}
	doc := clientDoc(t, dir, &WrapperFile{Format: "http-wrappers", Version: 1, Wrappers: []WrapperDecl{
		{Language: "go", Kind: "function", Owner: "example.com/fixture/pub.Client", Name: "Fetch", PathArg: &WrapperArgRef{Label: "path"}, DefaultMethod: "GET", PathAnchor: "root"},
		{Language: "go", Kind: "constructor", Owner: "example.com/fixture/pub.Endpoint", Name: "Endpoint", PathArg: path, DefaultMethod: "GET", PathAnchor: "root"},
		{Language: "go", Kind: "constructor", Owner: "example.com/fixture/app.Endpoint", Name: "Endpoint", PathArg: path, DefaultMethod: "GET", PathAnchor: "root"},
	}})
	assertCalls(t, doc, []string{"GET /v1/items root usr=app.Fetch", "GET /alias root usr=app.Public", "GET /real root usr=app.Package"})
	if len(doc.Limitations) != 0 {
		t.Errorf("limitations = %q, want none", doc.Limitations)
	}
}

// TestBaseRefOwner는 필드 선언을 공유하는 두 타입의 baseRef가 각자의 필드를 가리키는지 본다.
func TestBaseRefOwner(t *testing.T) {
	doc := clientDoc(t, clientModule(t, "", map[string]string{"c/c.go": `package c

import "net/http"

type A struct{ Base string }

type Z A

type W struct{ A }

func FA(a A) { http.Get(a.Base + "/a") }
func FZ(z Z) { http.Get(z.Base + "/z") }
func FW(w W) { http.Get(w.Base + "/w") }
`}), nil)
	assertCalls(t, doc, []string{
		"GET /a base baseRef=example.com/fixture/c.(A).Base usr=c.FA",
		"GET /z base baseRef=example.com/fixture/c.(Z).Base usr=c.FZ",
		"GET /w base baseRef=example.com/fixture/c.(A).Base usr=c.FW"})
}

// TestURLAliasForms는 역참조·승격 필드·append를 거친 쓰기를 원래 포인터에 잇고, 값 복사와 쿼리 쓰기는 잇지 않는지 본다.
func TestURLAliasForms(t *testing.T) {
	header := "package c\n\nimport (\n\t\"net/http\"\n\t\"net/url\"\n)\n\ntype holder struct{ *url.URL }\n\nvar _ holder\n\n"
	const parse = `u, _ := url.Parse("https://old.example/old"); `
	const get = `; http.Get(u.String()) }`
	const request = `req, _ := http.NewRequest("GET", "https://h.example/v1", nil); http.DefaultClient.Do(req); `
	dynamic, static := []string{"GET <dynamic> base"}, []string{"GET /old root host=old.example"}
	sent := []string{"GET /v1 root host=h.example"}
	runCallCases(t, header, []callCase{
		{name: "dereferenced alias", body: `func F() { ` + parse + `v := u; (*v).Path = "/new"` + get, want: dynamic},
		{name: "promoted field", body: `func F() { ` + parse + `h := holder{u}; h.Path = "/new"` + get, want: dynamic},
		{name: "named embedded field", body: `func F() { ` + parse + `h := holder{URL: u}; h.URL.Host = "x"` + get, want: dynamic},
		{name: "append", body: `func F() { ` + parse + `xs := append([]*url.URL{}, u); xs[0].Host = "new.example"` + get, want: dynamic},
		{name: "append spread", body: `func F() { ` + parse + `ys := []*url.URL{u}; xs := append([]*url.URL{}, ys...); xs[0].Host = "new.example"` + get, want: dynamic},
		{name: "pointer to pointer", body: `func F() { ` + parse + `p := &u; (*p).Path = "/new"` + get, want: dynamic},
		{name: "dereferenced receiver", body: `func F() { ` + parse + `v := u; (*v).UnmarshalBinary([]byte("https://new.example/new"))` + get, want: dynamic},
		{name: "promoted receiver", body: `func F() { ` + parse + `h := holder{u}; h.UnmarshalBinary([]byte("/new"))` + get, want: dynamic},
		{name: "stored promoted receiver", body: `func F() { ` + parse + `h := holder{u}; set := h.UnmarshalBinary; set([]byte("/new"))` + get, want: dynamic},
		{name: "promoted receiver as a callback", body: `func run(f func([]byte) error) { f(nil) }; func F() { ` + parse + `h := holder{u}; run(h.UnmarshalBinary)` + get, want: dynamic},
		{name: "promoted method expression", body: `func F() { ` + parse + `h := holder{u}; (*holder).UnmarshalBinary(&h, []byte("/new"))` + get, want: dynamic},
		{name: "stored promoted method expression", body: `func F() { ` + parse + `h := holder{u}; set := holder.UnmarshalBinary; set(h, []byte("/new"))` + get, want: dynamic},
		{name: "promoted method expression with a tuple", body: `func F() { ` + parse + `h := holder{u}; both := func() (holder, []byte) { return h, nil }; holder.UnmarshalBinary(both())` + get, want: dynamic},
		{name: "stored receiver", body: `func F() { ` + parse + `set := u.UnmarshalBinary; set([]byte("/new"))` + get, want: dynamic},
		{name: "stored read", body: `func F() { ` + parse + `h := holder{u}; text := h.String; _ = text()` + get, want: static},
		{name: "value receiver", body: `func F() { u := url.URL{Scheme: "https", Host: "old.example", Path: "/old"}; u.UnmarshalBinary([]byte("/new"))` + get, want: dynamic},
		{name: "receiver copy", body: `func F() { ` + parse + `c := *u; c.UnmarshalBinary([]byte("/new"))` + get, want: static},
		{name: "request receiver", body: `func F() { ` + request + `v := req.URL; (*v).UnmarshalBinary([]byte("/new")) }`, want: sent, rewrites: "1"},
		{name: "value copy", body: `func F() { ` + parse + `c := *u; c.Path = "/new"; _ = c` + get, want: static},
		{name: "query of a dereferenced alias", body: `func F() { ` + parse + `v := u; (*v).RawQuery = "a=b"` + get, want: static},
		{name: "request alias", body: `func F() { ` + request + `v := req.URL; (*v).Path = "/new" }`, want: sent, rewrites: "1"},
		{name: "request holder", body: `func F() { ` + request + `h := holder{req.URL}; h.Path = "/new" }`, want: sent, rewrites: "1"},
		{name: "request query", body: `func F() { ` + request + `v := req.URL; (*v).RawQuery = "a=b"; h := holder{req.URL}; h.RawQuery = "" }`, want: sent},
		{name: "stored request receiver", body: `func F() { ` + request + `h := holder{req.URL}; set := h.UnmarshalBinary; set([]byte("/new")) }`, want: sent, rewrites: "1"},
		{name: "request method expression", body: `func F() { ` + request + `h := holder{req.URL}; (*holder).UnmarshalBinary(&h, []byte("/new")) }`, want: sent, rewrites: "1"},
		{name: "request value copy", body: `func F() { ` + request + `c := *req.URL; c.Path = "/new"; _ = c }`, want: sent},
	})
}

// TestTupleArguments는 여러 값을 돌려주는 호출이 인자 목록 전체인 유효한 코드에서 패닉하지 않고 dynamic으로 남는지 본다.
func TestTupleArguments(t *testing.T) {
	header := `package c

import (
	"io"
	"net/http"
	"net/url"
)

func pair() (*url.URL, *url.URL) {
	return &url.URL{Scheme: "https", Host: "site.example"}, &url.URL{Path: "/users"}
}
func join() (string, string)                     { return "https://h.example", "a" }
func request() (string, string, io.Reader)       { return "GET", "https://h.example/a", nil }
func clientAndURL() (*http.Client, string)       { return http.DefaultClient, "https://h.example/a" }

var _, _, _ = pair, join, request
var _ = clientAndURL

`
	dynamic := []string{"GET <dynamic> base"}
	runCallCases(t, header, []callCase{
		{name: "method expression", body: `func F() { http.Get((*url.URL).ResolveReference(pair()).String()) }`, want: dynamic},
		{name: "join path", body: `func F() { s, _ := url.JoinPath(join()); http.Get(s) }`, want: dynamic},
		{name: "client method expression", body: `func F() { (*http.Client).Get(clientAndURL()) }`, want: dynamic},
		{name: "new request", body: `func F() { req, _ := http.NewRequest(request()); http.DefaultClient.Do(req) }`, want: []string{"? <dynamic> base"}},
	})
}

// TestRestySharedRequests는 저장해 둔 요청을 돌려주는 도우미가 설정을 공유하고, 매번 새로 만드는 도우미만 떼어지는지 본다.
func TestRestySharedRequests(t *testing.T) {
	header := `package c

import "github.com/go-resty/resty/v2"

type API struct {
	c   *resty.Client
	req *resty.Request
}

`
	const stored = `func F() {
	a := API{req: resty.New().SetBaseURL("https://one.example").R()}
	a.Current().SetRawPathParam("id", "a/b")
	a.Current().Get("/stored/{id}")
}
`
	const fresh = `func F() {
	a := API{c: resty.New().SetBaseURL("https://one.example")}
	a.Current().SetRawPathParam("id", "a/b")
	a.Current().Get("/fresh/{id}")
}
`
	freshPointer := strings.Replace(fresh, "a := API", "a := &API", 1)
	shared := []string{"GET <dynamic> root prefix=/stored/ host=one.example"}
	isolated := []string{"GET /fresh/%7Bid%7D root host=one.example"}
	runCallCases(t, header, []callCase{
		{name: "stored", body: "func (a API) Current() *resty.Request { return a.req }\n" + stored, want: shared},
		{name: "captured by a closure", body: "func F() { c := resty.New().SetBaseURL(\"https://one.example\"); r := c.R(); current := func() *resty.Request { return r }; current().SetRawPathParam(\"id\", \"a/b\"); current().Get(\"/stored/{id}\") }", want: shared},
		{name: "made inside a closure", body: "func F() { c := resty.New().SetBaseURL(\"https://one.example\"); current := func() *resty.Request { r := c.R(); return r }; current().SetRawPathParam(\"id\", \"a/b\"); current().Get(\"/fresh/{id}\") }", want: isolated},
		{name: "named result", body: "func (a API) Current() (r *resty.Request) { r = a.c.R(); return }\n" + fresh, want: isolated},
		{name: "named result returned", body: "func (a API) Current() (r *resty.Request) { r = a.c.R(); return r }\n" + fresh, want: isolated},
		{name: "stored named result", body: "func (a API) Current() (r *resty.Request) { r = a.req; return }\n" + stored, want: shared},
		{name: "stored through a local", body: "func (a API) Current() *resty.Request { r := a.req; return r }\n" + stored, want: shared},
		{name: "lazily stored", body: "func (a *API) Current() *resty.Request { if a.req == nil { a.req = a.c.R() }; return a.req }\n" + stored, want: append([]string{"GET <dynamic> base prefix=/stored/"}, shared...)},
		{name: "local moved into a named result", body: "func (a API) Current() (r *resty.Request) { tmp := a.c.R(); r = tmp; return }\n" + fresh, want: isolated},
		{name: "local moved through locals", body: "func (a API) Current() *resty.Request { tmp := a.c.R(); var other = tmp; last := other.SetHeader(\"a\", \"b\"); return last }\n" + fresh, want: isolated},
		{name: "moved local also stored", body: "func (a *API) Current() (r *resty.Request) { tmp := a.c.R(); r = tmp; a.req = r; return }\n" + freshPointer, want: []string{"GET <dynamic> root prefix=/fresh/ host=one.example"}},
		{name: "alias of a moved local stored", body: "func (a *API) Current() (r *resty.Request) { tmp := a.c.R(); keep := tmp; a.req = keep; r = tmp; return }\n" + freshPointer, want: []string{"GET <dynamic> root prefix=/fresh/ host=one.example"}},
		{name: "stored moved into a named result", body: "func (a API) Current() (r *resty.Request) { tmp := a.req; r = tmp; return }\n" + stored, want: shared},
		{name: "fresh", body: "func (a API) Current() *resty.Request { return a.c.R().SetHeader(\"a\", \"b\") }\n" + fresh, want: isolated},
		{name: "fresh local", body: "func (a API) Current() *resty.Request { r := a.c.R(); r.SetHeader(\"a\", \"b\"); return r }\n" + fresh, want: isolated},
	}, "resty")
}

// TestConditionalBaseReceivers는 다른 클라이언트의 설정이나 조건부 도우미가 base 미설정 분기를 지우지 않는지 본다.
func TestConditionalBaseReceivers(t *testing.T) {
	header := "package c\n\nimport \"github.com/go-resty/resty/v2\"\n\nfunc set(c *resty.Client) { c.SetBaseURL(\"https://x.example/one\") }\n\nvar _ = set\n\n"
	const two = "a, b := resty.New(), resty.New(); "
	one, bare := "GET /one/get root host=x.example", "GET /get base"
	runCallCases(t, header, []callCase{
		{name: "other receiver", body: `func F(on bool) { ` + two + `if on { a.SetBaseURL("https://x.example/one") } else { b.SetBaseURL("https://y.example/two") }; a.R().Get("/get") }`,
			want: []string{one, bare}},
		{name: "conditional helper", body: `func F(on bool) { a := resty.New(); if on { set(a) }; a.R().Get("/get") }`, want: []string{one, bare}},
		{name: "helper on the other client", body: `func F() { ` + two + `set(b); a.R().Get("/get") }`, want: []string{bare}},
		{name: "request before the base in a branch", body: `func F(on bool) { a := resty.New(); if on { a.SetBaseURL("https://x.example/one") } else { a.R().Get("/get"); a.SetBaseURL("https://x.example/one") } }`, want: []string{one, bare}},
		{name: "request after the base in a branch", body: `func F(on bool) { a := resty.New(); if on { a.SetBaseURL("https://x.example/one") } else { a.SetBaseURL("https://x.example/one"); a.R().Get("/get") } }`, want: []string{one}},
		{name: "request between two chains", body: `func F(on bool) { a := resty.New(); a.R().Get("/get"); if on { a.SetBaseURL("https://x.example/one") } else { a.SetBaseURL("https://x.example/one") } }`, want: []string{one, bare}},
		{name: "field in both branches", body: `func F(on bool) { a := resty.New(); if on { a.BaseURL = "https://x.example/one" } else { a.R().Get("/get"); a.BaseURL = "https://x.example/one" } }`, want: []string{one, bare}},
		{name: "callback before the base", body: `func do(f func()) { f() }; func F() { a := resty.New(); do(func() { a.R().Get("/get") }); a.SetBaseURL("https://x.example/one") }`, want: []string{one, bare}},
		{name: "stored callback before the base", body: `func run(f func()) { f() }; func F() { a := resty.New(); get := func() { a.R().Get("/get") }; run(get); a.SetBaseURL("https://x.example/one"); get() }`, want: []string{one, bare}},
		{name: "stored callback after the base", body: `func run(f func()) { f() }; func F() { a := resty.New(); get := func() { a.R().Get("/get") }; a.SetBaseURL("https://x.example/one"); run(get); get() }`, want: []string{one}},
		{name: "compared with nil before the base", body: `func F() { a := resty.New(); get := func() { a.R().Get("/get") }; if get == nil || nil == (get) { return }; a.SetBaseURL("https://x.example/one"); get() }`, want: []string{one}},
		{name: "called before the base", body: `func F() { a := resty.New(); get := func() { a.R().Get("/get") }; get(); a.SetBaseURL("https://x.example/one"); get() }`, want: []string{one, bare}},
		{name: "callback of another name", body: `func run(f func()) { f() }; func F() { a := resty.New(); get := func() { a.R().Get("/get") }; again := get; run(again); a.SetBaseURL("https://x.example/one"); get() }`, want: []string{one, bare}},
		{name: "skipped by a labelled break", body: `func F(on bool) { a := resty.New(); set: if true { if on { break set }; a.SetBaseURL("https://x.example/one") } else { a.SetBaseURL("https://x.example/one") }; a.R().Get("/get") }`, want: []string{one, bare}},
		{name: "unconditional helper", body: `func F() { a := resty.New(); set(a); a.R().Get("/get") }`, want: []string{one}},
		// 한 갈래만 도우미를 거치면 모든 갈래의 설정을 증명하지 않는다 — 남는 `/get base`는 보수적 후보다.
		{name: "every branch, one through a helper", body: `func F(on bool) { a := resty.New(); if on { set(a) } else { a.SetBaseURL("https://y.example/two") }; a.R().Get("/get") }`,
			want: []string{bare, one, "GET /two/get root host=y.example"}},
	}, "resty")
}
