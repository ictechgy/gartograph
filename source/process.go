// 자식 프로세스(git·go) 실행기. 분석 대상 저장소는 신뢰하지 않는 입력이라, 설정의 include가 FIFO를 가리키거나
// 손상된 pack·느린 네트워크 드라이브를 만나면 자식이 끝나지 않거나 출력을 끝없이 낸다 — 기한과 출력 상한을 두지
// 않으면 CI 작업과 요청을 순서대로 처리하는 MCP 서버가 함께 멈춘다.
package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// processGrace는 기한을 넘긴 자식이 SIGTERM을 받고 스스로 정리할 시간이다 — 지나면 강제로 끝낸다. 자식이 남긴 손자가
// 파이프를 쥐고 있어도 이 시간 뒤에는 기다리지 않는다.
const processGrace = 2 * time.Second

// maxProcessStderr는 오류 문구를 만들려고 간직하는 표준 오류의 상한이다. 넘은 몫은 읽어서 버린다.
const maxProcessStderr = 1 << 20

// ErrProcessOutput은 자식의 표준 출력이 상한을 넘어 끝냈다는 오류다. 잘린 출력은 돌려주지 않는다.
var ErrProcessOutput = errors.New("process output is too large")

// Process는 실행할 자식 하나다. Args의 첫 항목이 프로그램이다.
type Process struct {
	Args      []string
	Dir       string
	Env       []string
	Stdin     io.Reader // nil이면 빈 입력이다
	Deadline  time.Duration
	MaxStdout int64
	// Discard는 표준 출력을 간직하지 않고 크기만 잰다 — Run은 빈 출력을 돌려준다.
	Discard bool
}

// Run은 자식을 실행해 표준 출력을 돌려준다. 기한을 넘으면 SIGTERM 뒤 강제 종료하고, 표준 출력이 상한을 넘으면
// 곧바로 끝낸다. 0이 아닌 종료는 Stderr를 채운 *exec.ExitError다(exec.Cmd.Output과 같다).
func (p Process) Run() ([]byte, error) {
	out, _, err := p.run()
	return out, err
}

// run은 Run에 읽은 표준 출력의 크기를 더한다 — 여러 자식이 상한 하나를 나눠 쓸 때 뺄 몫이다.
func (p Process) run() ([]byte, int64, error) {
	deadline, stopTimer := context.WithTimeout(context.Background(), p.Deadline)
	defer stopTimer()
	ctx, stop := context.WithCancelCause(deadline)
	defer stop(nil)
	cmd := exec.CommandContext(ctx, p.Args[0], p.Args[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdin = p.Dir, p.Env, p.Stdin
	cmd.WaitDelay = processGrace
	cmd.Cancel = func() error {
		// windows에는 SIGTERM이 없다 — 곧바로 끝낸다.
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return cmd.Process.Kill()
		}
		return nil
	}
	stdout := &cappedBuffer{max: p.MaxStdout, discard: p.Discard, overflow: func() { stop(ErrProcessOutput) }}
	stderr := &cappedBuffer{max: maxProcessStderr, overflow: func() {}}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	name := p.Args[0]
	switch {
	case stdout.exceeded:
		return nil, stdout.size, fmt.Errorf("%s: %w (limit %d bytes)", name, ErrProcessOutput, p.MaxStdout)
	case errors.Is(deadline.Err(), context.DeadlineExceeded) && err != nil:
		return nil, stdout.size, fmt.Errorf("%s did not finish within %s and was stopped: %w", name, p.Deadline, context.DeadlineExceeded)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		exit.Stderr = stderr.data.Bytes()
	}
	return stdout.data.Bytes(), stdout.size, err
}

// cappedBuffer는 max 바이트까지만 간직하는 writer다. 넘은 몫은 버리되 쓰기는 성공으로 답한다 — 오류를 돌리면 자식이
// SIGPIPE로 끝나 원래 오류 문구를 잃는다. 처음 넘을 때 overflow를 부른다.
type cappedBuffer struct {
	data     bytes.Buffer
	size     int64
	max      int64
	discard  bool // 간직하지 않고 세기만 한다
	exceeded bool
	overflow func()
}

// Write는 io.Writer다.
func (b *cappedBuffer) Write(p []byte) (int, error) {
	kept := p[:min(int64(len(p)), b.max-b.size)]
	b.size += int64(len(kept))
	if !b.discard {
		b.data.Write(kept) // bytes.Buffer의 Write는 오류를 내지 않는다(문서화된 계약)
	}
	if len(kept) < len(p) && !b.exceeded {
		b.exceeded = true
		b.overflow()
	}
	return len(p), nil
}
