package source

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ictechgy/gartograph/internal/testutil"
)

// shell은 셸 스크립트를 돌리는 Process다.
func shell(t *testing.T, script string) Process {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	return Process{Args: []string{"/bin/sh", "-c", script}, Deadline: time.Minute, MaxStdout: 1024}
}

// TestProcessLimits는 자식의 출력·종료·표준 입력을 그대로 전하고, 기한과 출력 상한을 넘으면 끝내는지 본다. SIGTERM을
// 무시하는 자식과 파이프를 쥔 채 남는 손자도 기다리지 않는다.
func TestProcessLimits(t *testing.T) {
	echo := shell(t, "cat; echo oops >&2; exit 3")
	echo.Stdin = strings.NewReader("in")
	out, err := echo.Run()
	var exit *exec.ExitError
	if string(out) != "in" || !errors.As(err, &exit) || exit.ExitCode() != 3 || string(exit.Stderr) != "oops\n" {
		t.Fatalf("exit status, stdout, and stderr must pass through: %q %v", out, err)
	}
	if out, err := shell(t, "head -c 1024 /dev/zero").Run(); err != nil || len(out) != 1024 {
		t.Fatalf("output at the limit is fine: %d %v", len(out), err)
	}
	if out, err := shell(t, "head -c 3000000 /dev/zero >&2").Run(); err != nil || len(out) != 0 {
		t.Fatalf("long stderr must be drained, not fail the run: %v", err)
	}
	for name, script := range map[string]string{
		"endless output":    "while :; do echo xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; done",
		"output then sleep": "head -c 4096 /dev/zero; sleep 60",
	} {
		testutil.FinishWithin(t, testutil.BlockDeadline, func() {
			if out, err := shell(t, script).Run(); !errors.Is(err, ErrProcessOutput) || out != nil {
				t.Errorf("%s: %d bytes, %v", name, len(out), err)
			}
		})
	}
	for name, script := range map[string]string{
		"hang":               "sleep 60",
		"ignores SIGTERM":    "trap '' TERM; while :; do sleep 1; done",
		"grandchild remains": "sleep 60 & wait",
	} {
		p := shell(t, script)
		p.Deadline = 200 * time.Millisecond
		testutil.FinishWithin(t, testutil.BlockDeadline, func() {
			if _, err := p.Run(); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "did not finish within") {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
}

// TestLoaderDeadline은 끝나지 않는 go list가 기한 오류로 끝나는지 본다.
func TestLoaderDeadline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := testutil.WriteModule(t, map[string]string{"a.go": "package fixture\n"})
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	saved := loaderDeadline
	loaderDeadline = 200 * time.Millisecond
	defer func() { loaderDeadline = saved }()
	testutil.FinishWithin(t, testutil.BlockDeadline, func() {
		if _, err := Load(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "did not finish within") {
			t.Errorf("a hanging go list must stop at the deadline: %v", err)
		}
	})
}

// TestValidateCaptureRefusesPipes는 캡처 안의 go.mod가 FIFO여도 막히지 않는지 본다.
func TestValidateCaptureRefusesPipes(t *testing.T) {
	dir := t.TempDir()
	testutil.MakeFIFO(t, filepath.Join(dir, "go.mod"))
	testutil.FinishWithin(t, testutil.BlockDeadline, func() {
		if err := ValidateCapture(dir); err == nil {
			t.Error("a FIFO go.mod must be refused")
		}
	})
}
