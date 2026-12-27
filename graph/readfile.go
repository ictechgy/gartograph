package graph

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrNotRegular는 읽으려던 경로가 정규 파일이 아니라는 오류다(FIFO·장치·소켓·디렉터리).
var ErrNotRegular = errors.New("not a regular file")

// ErrTooLarge는 입력이 정한 상한보다 크다는 오류다.
var ErrTooLarge = errors.New("input is too large")

// OpenRegular는 정규 파일만 연다. 분석 대상 저장소나 명령 인자가 고른 경로는 쓰는 쪽이 없는 FIFO나 /dev/zero를
// 가리키는 링크일 수 있다 — 보통의 open은 FIFO에서 영원히 막히고 장치는 끝없이 읽힌다. 막히지 않게 연 뒤
// (readFlags) 연 파일을 fstat로 보므로 확인과 읽기 사이에 파일이 바뀌어도 안전하다. 정규 파일을 가리키는 링크는
// 그대로 연다. 여러 계층(config·source·export·cli)이 같은 방어를 쓰도록 의존이 없는 이 패키지에 둔다.
func OpenRegular(path string) (*os.File, os.FileInfo, error) {
	f, err := os.OpenFile(path, readFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s: %w (mode %s)", path, ErrNotRegular, info.Mode())
	}
	if err != nil {
		return nil, nil, errors.Join(err, f.Close())
	}
	return f, info, nil
}

// ReadRegularFile은 정규 파일을 max 바이트까지 읽는다. 더 크면 잘라서 돌려주지 않고 ErrTooLarge다 — 잘린 입력을
// 온전한 것으로 읽으면 결과가 조용히 틀린다.
func ReadRegularFile(path string, max int64) ([]byte, error) {
	f, _, err := OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%s: %w (limit %d bytes)", path, ErrTooLarge, max)
	}
	return data, nil
}
