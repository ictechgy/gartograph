// go list 출력 상한의 회귀 테스트 — 상한을 넘으면 일부만 읽은 문서 대신 오류를 낸다.
package source

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/internal/testutil"
)

// setLoaderBudget은 테스트 동안 go list 출력 상한을 바꾼다.
func setLoaderBudget(t *testing.T, budget int64) {
	t.Helper()
	old := loaderMaxOutput
	loaderMaxOutput = budget
	t.Cleanup(func() { loaderMaxOutput = old })
}

// wideModule은 패키지가 n개인 모듈이다.
func wideModule(t *testing.T, n int) string {
	t.Helper()
	files := map[string]string{"go.mod": "module example.com/fixture\n\ngo 1.27\n"}
	for i := range n {
		files[fmt.Sprintf("p%d/p.go", i)] = fmt.Sprintf("package p%d\n\nfunc F() {}\n", i)
	}
	return testutil.WriteModule(t, files)
}

// TestLoaderOutputCap은 상한을 넘은 go list가 ErrProcessOutput으로 끝나고 문서가 나오지 않는지 본다.
func TestLoaderOutputCap(t *testing.T) {
	dir := wideModule(t, 8)
	setLoaderBudget(t, 256)
	doc, err := Load(Options{Dir: dir})
	if !errors.Is(err, ErrProcessOutput) || doc != nil {
		t.Fatalf("doc = %v, err = %v", doc, err)
	}
	routes, err := RouteFacts(RouteOptions{Harvest: Options{Dir: dir}, GeneratedAt: fixedTime}, "test")
	if !errors.Is(err, ErrProcessOutput) || routes != nil {
		t.Fatalf("routes = %v, err = %v", routes, err)
	}
	setLoaderBudget(t, 1<<20)
	if doc, err := Load(Options{Dir: dir}); err != nil || doc == nil {
		t.Fatalf("within the budget: %v", err)
	}
}

// TestLoaderCapsAdhocFileQuery는 디렉터리 질의가 Go 파일을 찾지 못해 go/packages가 파일을 임시 패키지로 다시 물을 때 그
// 출력도 상한에 드는지 본다.
func TestLoaderCapsAdhocFileQuery(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"go.mod":          "module example.com/fixture\n\ngo 1.27\n",
		"feature/main.go": "//go:build feature\n\npackage main\n\nimport \"net/http\"\n\nfunc main() { http.ListenAndServe(\"\", nil) }\n",
	})
	for _, tags := range []string{"", "feature"} {
		opts := Options{Dir: dir, Patterns: []string{"file=feature/main.go"}, Level: graph.LevelSymbol, Tags: tags}
		setLoaderBudget(t, 4096)
		if doc, err := Load(opts); !errors.Is(err, ErrProcessOutput) || doc != nil {
			t.Errorf("tags %q: doc = %v, err = %v", tags, doc != nil, err)
		}
		setLoaderBudget(t, 4<<20)
		if doc, err := Load(opts); err != nil || doc == nil {
			t.Errorf("tags %q within the budget: %v", tags, err)
		}
	}
}

// TestLoaderBudgetIsShared는 질의 여럿이 상한 하나를 나눠 쓰는지 본다 — 하나씩은 들어가도 합치면 넘는다.
func TestLoaderBudgetIsShared(t *testing.T) {
	dir := wideModule(t, 4)
	opts := Options{Dir: dir, Patterns: []string{"file=p0/p.go"}}
	budget := int64(64)
	for ; budget < 1<<16; budget += 64 {
		setLoaderBudget(t, budget)
		if _, err := Load(opts); err == nil {
			break
		}
	}
	opts.Patterns = []string{"file=p0/p.go", "file=p1/p.go", "file=p2/p.go"}
	if _, err := Load(opts); !errors.Is(err, ErrProcessOutput) {
		t.Fatalf("three queries fit in the budget of one (%d bytes): %v", budget, err)
	}
}

// TestLoaderIgnoresPackagesDriver는 환경의 드라이버를 실행하지 않는지 본다. 드라이버 출력에는 상한이 걸리지 않는다.
func TestLoaderIgnoresPackagesDriver(t *testing.T) {
	t.Setenv("GOPACKAGESDRIVER", "/nonexistent/gartograph-driver")
	if _, err := Load(Options{Dir: wideModule(t, 1)}); err != nil {
		t.Fatalf("the driver must not run: %v", err)
	}
}

// TestLoaderQueries는 file= 질의의 파일과 나머지 패턴을 가르는지 본다.
func TestLoaderQueries(t *testing.T) {
	words, files := loaderQueries([]string{"./a", "file=b/x.go", "pattern=./c", "file=/abs/y.go"})
	if !slices.Equal(words, []string{"./a", "./c"}) || !slices.Equal(files, []string{"b/x.go", "/abs/y.go"}) {
		t.Fatalf("words = %q, files = %q", words, files)
	}
}
