package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/analysis"
	"github.com/ictechgy/gartograph/internal/testutil"
)

// agentDocument는 도달 심볼이 n개인 순회 문서다.
func agentDocument(n int) *traversalDocument {
	doc := &traversalDocument{Direction: analysis.DirectionDependents, Roots: []traversalRoot{{ID: "example.com/m/store.List",
		Symbol: &traversalSymbol{QualifiedName: "store.List", Location: &traversalLocation{Path: "store/store.go", Line: 5}}}}}
	for i := range n {
		doc.Reached = append(doc.Reached, traversalEntry{Depth: 1 + i/10, Evidence: "direct", Symbol: traversalSymbol{
			Usr: fmt.Sprintf("example.com/m/api.H%d", i), QualifiedName: fmt.Sprintf("api.H%d", i),
			Location: &traversalLocation{Path: "api/api.go", Line: i + 1}}})
	}
	return doc
}

// renderAgent는 문서를 미리보기 없이 압축 텍스트로 만든다.
func renderAgent(t *testing.T, doc *traversalDocument) string {
	t.Helper()
	var b bytes.Buffer
	if err := writeAgentTraversal(&b, doc, noPreview); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestAgentFormatCapsLines는 20줄까지는 전부 싣고, 넘으면 생략 수를 밝히는지 본다. 한계가 없으면
// unknown 줄도 없다.
func TestAgentFormatCapsLines(t *testing.T) {
	out := renderAgent(t, agentDocument(20))
	if strings.Count(out, "\n  d") != 20 || strings.Contains(out, "more") || strings.Contains(out, "unknown:") {
		t.Fatalf("20 symbols must be listed without an omission or unknown line:\n%s", out)
	}
	out = renderAgent(t, agentDocument(25))
	if !strings.HasPrefix(out, "[IMPACT] store.List (store/store.go:5) | reached:25 | depth:3\n") {
		t.Fatalf("header must describe every reached symbol, not only the listed ones:\n%s", out)
	}
	if strings.Count(out, "\n  d") != 20 ||
		!strings.HasSuffix(out, "\n  ... +5 more (re-run with --format json for full list)\n") {
		t.Fatalf("want 20 symbol lines and +5 more:\n%s", out)
	}
}

// TestAgentFormatDisclosesGaps는 잘림·정점이 아닌 root·모르는 위치와 등급·한계 수를 숨기지 않는지, 문서의
// 제어 문자가 줄을 늘리지 않는지 본다.
func TestAgentFormatDisclosesGaps(t *testing.T) {
	doc := agentDocument(1)
	doc.Direction = analysis.DirectionDependencies
	doc.Roots = append(doc.Roots, traversalRoot{ID: "nope"}, traversalRoot{ID: "gone"}, traversalRoot{ID: "lost"})
	doc.Reached[0].Evidence, doc.Reached[0].Symbol.Location = "", nil
	doc.Reached[0].Symbol.QualifiedName = "api.H0\n::error::x"
	doc.Truncated, doc.TruncationReasons = true, []string{"max-reached", "root-not-found"}
	doc.Limitations = []string{"a: 1", "b: 2"}
	want := `[REACH] store.List (store/store.go:5), nope (not-found) +2 | reached:1 | depth:1 | truncated:max-reached,root-not-found
  d1 example.com/m/api.H0 api.H0\x0a::error::x [unassessed]
not-found: nope, gone +1
unknown: 2 repo-wide limitation(s) (see --format json)
`
	if out := renderAgent(t, doc); out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

// TestSourcePreview는 공백을 접고 72자로 자르는지, 없는 줄·파일과 project 밖을 가리키는 링크는 읽지 않는지 본다.
func TestSourcePreview(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "p")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		filepath.Join(project, "a.go"): "package a\r\n\tvar  x\t= 1\r\n" + strings.Repeat("가", 100),
		filepath.Join(root, "secret"):  "secret\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	preview := sourcePreview(project)
	for _, c := range []struct {
		path string
		line int
		want string
	}{
		{"a.go", 1, "package a"}, {"a.go", 2, "var x = 1"}, {"a.go", 3, strings.Repeat("가", 72)},
		{"a.go", 4, ""}, {"gone.go", 1, ""},
	} {
		if got := preview(&traversalLocation{Path: c.path, Line: c.line}); got != c.want {
			t.Errorf("%s:%d: got %q, want %q", c.path, c.line, got, c.want)
		}
	}
	if err := os.Symlink(filepath.Join(root, "secret"), filepath.Join(project, "link.go")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	if got := preview(&traversalLocation{Path: "link.go", Line: 1}); got != "" {
		t.Errorf("a link that leaves the project must not be read, got %q", got)
	}
}

// TestAgentFormatCLI는 두 명령의 압축 출력과 종료 코드를 실제 모듈로 확인한다.
func TestAgentFormatCLI(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": "package main\n\nfunc leaf() {}\n\nfunc mid() { leaf() }\n\nfunc main() { mid() }\n"})
	code, out, errb := run(t, "impact", "--format", "agent", "--dir", dir, fx+".leaf")
	want := `[IMPACT] fixture.leaf (main.go:3) | reached:2 | depth:2
  d1 main.go:5 fixture.mid [direct] | func mid() { leaf() }
  d2 main.go:7 fixture.main [direct] | func main() { mid() }
`
	if code != 0 || out != want {
		t.Fatalf("impact: %d %s\ngot:\n%s\nwant:\n%s", code, errb, out, want)
	}
	code, out, errb = run(t, "reach", "--format=agent", "--dir", dir, fx+".main", "--depth", "1")
	want = `[REACH] fixture.main (main.go:7) | reached:1 | depth:1 | truncated:depth
  d1 main.go:5 fixture.mid [direct] | func mid() { leaf() }
`
	if code != 0 || out != want {
		t.Fatalf("reach: %d %s\ngot:\n%s\nwant:\n%s", code, errb, out, want)
	}
	code, out, _ = run(t, "impact", "--format", "agent", "--dir", dir, "nope")
	want = `[IMPACT] nope (not-found) | reached:0 | depth:0 | truncated:root-not-found
not-found: nope
unknown: 1 repo-wide limitation(s) (see --format json)
`
	if code != exitUsage || out != want {
		t.Fatalf("root-not-found: %d\ngot:\n%s\nwant:\n%s", code, out, want)
	}
	// 저장 문서로는 소스를 읽지 않는다 — 문서를 만든 뒤 줄이 밀렸을 수 있다.
	saved := filepath.Join(t.TempDir(), "g.json")
	if code, _, errb := run(t, "graph", "--level", "symbol", "--dir", dir, "--out", saved); code != 0 {
		t.Fatal(errb)
	}
	if _, out, _ = run(t, "impact", "--format", "agent", "--graph", saved, fx+".leaf"); !strings.Contains(out, "fixture.mid [direct]\n") {
		t.Fatalf("a saved graph must have no source preview:\n%s", out)
	}
}

// TestAgentFormatKeepsDefaults는 기본 형식이 그대로인지 본다 — impact는 json 리포트, reach는 순회 문서이고
// reach --format json은 그 문서의 다른 이름이다.
func TestAgentFormatKeepsDefaults(t *testing.T) {
	dir := traversalFixture(t)
	stamp := []string{"--generated-at", "2026-12-31T00:00:00Z", "--dir", dir, fx + ".handleDirect"}
	_, base, _ := run(t, append([]string{"reach"}, stamp...)...)
	if doc := parseTraversal(t, base); doc.Format != formatTraversal {
		t.Fatalf("reach default changed:\n%s", base)
	}
	for _, format := range []string{formatTraversal, "json"} {
		if code, out, errb := run(t, append([]string{"reach", "--format", format}, stamp...)...); code != 0 || out != base {
			t.Errorf("reach --format %s differs from the default: %d %s\n%s", format, code, errb, out)
		}
	}
	code, base, errb := run(t, "impact", "--dir", dir, fx+".handleDirect")
	if code != 0 || !strings.HasPrefix(base, "{") || strings.Contains(base, formatTraversal) {
		t.Fatalf("impact default changed: %d %s\n%s", code, errb, base)
	}
	if _, out, _ := run(t, "impact", "--format", "json", "--dir", dir, fx+".handleDirect"); out != base {
		t.Errorf("impact --format json differs from the default:\n%s", out)
	}
}
