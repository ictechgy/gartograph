// go list 출력 상한의 회귀 테스트 — 상한을 넘으면 일부만 읽은 문서 대신 오류를 낸다.
package source

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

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

// TestLoaderIgnoresPackagesDriver는 환경의 드라이버를 실행하지 않는지 본다. 드라이버 출력에는 상한이 걸리지 않는다.
func TestLoaderIgnoresPackagesDriver(t *testing.T) {
	t.Setenv("GOPACKAGESDRIVER", "/nonexistent/gartograph-driver")
	if _, err := Load(Options{Dir: wideModule(t, 1)}); err != nil {
		t.Fatalf("the driver must not run: %v", err)
	}
}

// TestLoaderQueries는 file= 질의가 디렉터리로, 나머지가 한 묶음으로 가는지 본다.
func TestLoaderQueries(t *testing.T) {
	got := loaderQueries("/m", []string{"./a", "file=b/x.go", "pattern=./c", "file=/abs/y.go"})
	want := []string{"/m/b", "/abs", "./a ./c"}
	var flat []string
	for _, words := range got {
		flat = append(flat, strings.Join(words, " "))
	}
	if !slices.Equal(flat, want) {
		t.Fatalf("got %q, want %q", flat, want)
	}
	if got := loaderQueries("/m", nil); len(got) != 1 || len(got[0]) != 0 {
		t.Fatalf("no pattern still runs one query: %q", got)
	}
}
