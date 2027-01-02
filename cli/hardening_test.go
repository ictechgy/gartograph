package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ictechgy/gartograph/internal/testutil"
)

// TestGitIgnoresInheritedRepository는 훅처럼 GIT_DIR·GIT_INDEX_FILE·GIT_CONFIG_*를 물려받아도 --dir의 저장소로
// 답하는지 본다. 물려받은 변수는 -C보다 우선해, 예전에는 다른 저장소의 커밋과 변경 파일이 오류 없이 실렸다.
func TestGitIgnoresInheritedRepository(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n\nfunc A() {}\n"})
	git := commitFixture(t, dir, nil)
	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	other := testutil.WriteModule(t, map[string]string{"b.go": "package fixture\n\nfunc B() {}\n"})
	commitFixture(t, other, nil)
	for key, value := range map[string]string{
		"GIT_DIR": filepath.Join(other, ".git"), "GIT_WORK_TREE": other, "Git_Index_File": filepath.Join(other, ".git", "index"),
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.bare", "GIT_CONFIG_VALUE_0": "true",
	} {
		t.Setenv(key, value)
	}
	if got, note := gitRevision(dir); got != head || note != "" {
		t.Errorf("revision must be the --dir repository's HEAD %s, got %q %q", head, got, note)
	}
	for _, kv := range gitProcess(nil).Env {
		if key, _, _ := strings.Cut(kv, "="); strings.EqualFold(key, "GIT_DIR") || strings.EqualFold(key, "GIT_INDEX_FILE") ||
			strings.HasPrefix(key, "GIT_CONFIG") {
			t.Errorf("inherited %s must not reach git", key)
		}
	}
	writeTestFile(t, filepath.Join(dir, "a.go"), "package fixture\n\nfunc A() { _ = 1 }\n", 0)
	if files, err := changedFilesSince(dir, "HEAD"); err != nil || !slices.Equal(files, []string{"a.go"}) {
		t.Errorf("changed files of --dir: %q %v", files, err)
	}
	code, out, errb := run(t, "impact", "--dir", dir, "--base", "HEAD", "--format", "json")
	if code != 0 || !strings.Contains(out, head) || !strings.Contains(out, "example.com/fixture.A") {
		t.Errorf("patch impact must capture --dir: %d %s%s", code, out, errb)
	}
}

// TestGitDeadline은 끝나지 않는 git이 기한 오류로 끝나는지 본다.
func TestGitDeadline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	bin := t.TempDir()
	writeTestFile(t, filepath.Join(bin, "git"), "#!/bin/sh\nexec sleep 60\n", 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	saved := gitDeadline
	gitDeadline = 200 * time.Millisecond
	defer func() { gitDeadline = saved }()
	testutil.FinishWithin(t, testutil.BlockDeadline, func() {
		if _, err := changedFilesSince(t.TempDir(), "HEAD"); err == nil || !strings.Contains(err.Error(), "did not finish within") {
			t.Errorf("a hanging git must stop at the deadline: %v", err)
		}
	})
}

// TestCaptureRefusesStdinIncludes는 설정의 include가 표준 입력·장치·파이프를 가리키면 객체 ID를 표준 입력으로 넘기는
// 캡처를 거부하고, 보통의 include와 없는 파일은 그대로 두는지 본다.
func TestCaptureRefusesStdinIncludes(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n\nfunc A() {}\n"})
	git := commitFixture(t, dir, nil)
	config := filepath.Join(dir, ".git", "config")
	plain, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(dir, ".git", "extra")
	writeTestFile(t, extra, "[core]\n\tabbrev = 12\n", 0)
	if err := os.Symlink("/dev/stdin", filepath.Join(dir, ".git", "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev", filepath.Join(dir, ".git", "devices")); err != nil {
		t.Fatal(err)
	}
	for include, refused := range map[string]bool{
		"[include]\n\tpath = extra\n":                             false,
		"[include]\n\tpath = missing\n":                           false,
		"[include]\n\tpath = /dev/null\n":                         false,
		"[include]\n\tpath = " + extra + "\n":                     false,
		"[include]\n\tpath = /dev/stdin\n":                        true,
		"[include]\n\tpath = /dev//fd/0\n":                        true,
		"[include]\n\tpath = /proc/self/fd/0\n":                   true,
		"[include]\n\tpath = alias\n":                             true,
		"[include]\n\tpath = devices/stdin\n":                     true,
		"[includeIf \"gitdir:/nowhere/\"]\n\tpath = /dev/stdin\n": true,
	} {
		writeTestFile(t, config, string(plain)+include, 0)
		captured, err := captureRevision(dir, "HEAD")
		if refused {
			if err == nil || !strings.Contains(err.Error(), "standard input") {
				t.Errorf("%q must be refused: %v", include, err)
			}
			continue
		}
		if err != nil || string(captured.files["a.go"]) != "package fixture\n\nfunc A() {}\n" {
			t.Errorf("%q must capture: %v", include, err)
		}
	}
	writeTestFile(t, config, string(plain), 0)
	git("status")
	testutil.MakeFIFO(t, filepath.Join(dir, ".git", "pipe"))
	if plainInclude("pipe", filepath.Join(dir, ".git")) {
		t.Error("a pipe is not a plain include")
	}
}

// TestParseBlobsRejectsMismatch는 cat-file 출력이 요청과 어긋나거나 잘리면 거부하는지 본다.
func TestParseBlobsRejectsMismatch(t *testing.T) {
	names, ids := []string{"a", "b"}, []string{"1", "2"}
	got, err := parseBlobs([]byte("1 blob 2\nx\n\n2 blob 0\n\n"), names, ids)
	if err != nil || string(got["a"]) != "x\n" || string(got["b"]) != "" || len(got) != 2 {
		t.Fatalf("%q %v", got, err)
	}
	for _, bad := range []string{"", "1 blob 2\nx\n", "1 blob 2\nx\n\n", "2 blob 0\n\n1 blob 0\n\n", "1 tree 0\n\n2 blob 0\n\n",
		"1 blob -1\n\n2 blob 0\n\n", "1 missing\n2 missing\n", "1 blob 1\nxy2 blob 0\n\n"} {
		if _, err := parseBlobs([]byte(bad), names, ids); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

// TestInputFilesRefusePipes는 인자로 받은 파일이 FIFO여도 막히지 않고 오류로 끝나는지 본다.
func TestInputFilesRefusePipes(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n"})
	fifo := filepath.Join(t.TempDir(), "pipe")
	testutil.MakeFIFO(t, fifo)
	for _, args := range [][]string{
		{"cycles", "--graph", fifo},
		{"diff", fifo, fifo},
		{"routes", "--role", "client", "--wrappers", fifo, "--dir", dir},
		{"cycles", "--baseline", fifo, "--dir", dir},
		{"reach", "--roots-from", fifo, "--dir", dir},
	} {
		testutil.FinishWithin(t, testutil.BlockDeadline, func() {
			if code, out, errb := run(t, args...); (code != 2 && code != 64) || !strings.Contains(errb, "not a regular file") {
				t.Errorf("%q: %d %s%s", args, code, out, errb)
			}
		})
	}
}

// TestBridgesStaysInsideProject는 프로젝트 밖을 가리키는 .go 링크를 읽지 않고 세며, 안을 가리키는 링크는 읽는지 본다.
func TestBridgesStaysInsideProject(t *testing.T) {
	const cgo = "package p\n\nimport \"C\"\n\n//export Secret\nfunc Secret() {}\n"
	dir := testutil.WriteModule(t, map[string]string{"in/real.go.txt": cgo})
	outside := filepath.Join(t.TempDir(), "secret.go")
	writeTestFile(t, outside, cgo, 0)
	for link, target := range map[string]string{
		"escaped.go": outside, "inside.go": filepath.Join(dir, "in", "real.go.txt"), "broken.go": filepath.Join(dir, "gone.go"),
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	code, out, errb := run(t, "bridges", "--dir", dir)
	if code != 0 || !strings.Contains(out, "1 Go source files use cgo interop (1 //export symbols)") ||
		!strings.Contains(out, "unparsed-sources: 2 Go files") {
		t.Fatalf("%d %s%s", code, out, errb)
	}
}

// TestSarifColumnsAreUTF16은 비ASCII 줄의 startColumn이 UTF-16 단위인지, 소스를 읽을 수 없는 저장 문서는 수확한 열을
// 그대로 싣는지 본다.
func TestSarifColumnsAreUTF16(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"a/a.go":          "package a\n\n/* 한글 😀 */ import _ \"example.com/fixture/b\"\n",
		"b/b.go":          "package b\n",
		".gartograph.yml": "components: {a: [a], b: [b]}\ndeny: {a: [b]}\n",
	})
	column := func(args ...string) int {
		t.Helper()
		code, out, errb := run(t, append([]string{"rules", "--format", "sarif"}, args...)...)
		var log sarifDoc
		if err := json.Unmarshal([]byte(out), &log); code != 0 || err != nil || len(log.Runs[0].Results) != 1 {
			t.Fatalf("%d %v %s%s", code, err, out, errb)
		}
		return log.Runs[0].Results[0].Locations[0].PhysicalLocation.Region.StartColumn
	}
	line := "/* 한글 😀 */ import "
	byteColumn, utf16Column := len(line)+1, len("/* xx yy */ import ")+1
	if got := column("--dir", dir); got != utf16Column {
		t.Errorf("startColumn %d, want %d (bytes would be %d)", got, utf16Column, byteColumn)
	}
	saved := filepath.Join(t.TempDir(), "g.json")
	if code, _, errb := run(t, "graph", "--dir", dir, "--out", saved); code != 0 {
		t.Fatal(errb)
	}
	config := filepath.Join(t.TempDir(), "rules.yml")
	if err := os.Rename(filepath.Join(dir, ".gartograph.yml"), config); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if got := column("--graph", saved, "--config", config); got != byteColumn {
		t.Errorf("without the source the harvested column stays: %d, want %d", got, byteColumn)
	}
}

// closedWriter는 닫힌 stdout이다.
type closedWriter struct{}

// Write는 늘 실패한다.
func (closedWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

// TestMcpSurvivesLongLines는 상한을 넘은 줄에 -32600으로 답하고 다음 요청을 계속 처리하는지, 상한에 딱 맞는 줄과 개행 없는
// 마지막 줄을 받는지, 모르는 규격 버전에 지원하는 버전으로 답하는지, stdout이 닫히면 끝내는지 본다.
func TestMcpSurvivesLongLines(t *testing.T) {
	ping := `{"jsonrpc":"2.0","id":7,"method":"ping"}`
	pad := func(n int) string { return ping + strings.Repeat(" ", n-len(ping)) }
	res := mcpSession(t, testMcpServer(), pad(maxRPCLine+1), pad(maxRPCLine), ping+"\r",
		`{"jsonrpc":"2.0","id":8,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	if len(res) != 4 {
		t.Fatalf("every line needs an answer: %v", res)
	}
	if rpcErr, _ := res[0]["error"].(map[string]any); rpcErr["code"] != float64(-32700) || res[0]["id"] != nil {
		t.Errorf("an oversized line is a parse error (-32700): %v", res[0])
	}
	for _, r := range res[1:3] {
		if r["error"] != nil || r["id"] != float64(7) {
			t.Errorf("the session must continue: %v", r)
		}
	}
	if got := res[3]["result"].(map[string]any)["protocolVersion"]; got != mcpProtocols[0] {
		t.Errorf("an unsupported protocol must be answered with a supported one: %v", got)
	}
	var out bytes.Buffer
	if code := testMcpServer().serve(strings.NewReader(ping), &out, io.Discard); code != 0 || !strings.Contains(out.String(), `"id":7`) {
		t.Errorf("a last line without a newline: %d %s", code, out.String())
	}
	var errOut bytes.Buffer
	if code := testMcpServer().serve(strings.NewReader(ping+"\n"+ping+"\n"), closedWriter{}, &errOut); code != 2 ||
		strings.Count(errOut.String(), "writing stdout") != 1 {
		t.Errorf("a closed stdout must end the server once: %d %s", code, errOut.String())
	}
}
