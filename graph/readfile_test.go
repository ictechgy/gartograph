package graph_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/internal/testutil"
)

// TestReadRegularFile은 상한 이하의 정규 파일(링크 포함)만 온전히 읽고, FIFO·디렉터리·큰 파일은 막히거나 자르지 않고
// 종류가 있는 오류로 거부하는지 본다.
func TestReadRegularFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, path := range []string{file, link} {
		if data, err := graph.ReadRegularFile(path, 5); err != nil || string(data) != "12345" {
			t.Errorf("%s: %q %v", path, data, err)
		}
	}
	if data, err := graph.ReadRegularFile(file, 4); !errors.Is(err, graph.ErrTooLarge) || data != nil {
		t.Errorf("a file over the limit must be refused whole: %q %v", data, err)
	}
	if _, err := graph.ReadRegularFile(filepath.Join(dir, "missing"), 5); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	fifo := filepath.Join(dir, "fifo")
	testutil.MakeFIFO(t, fifo)
	testutil.FinishWithin(t, testutil.BlockDeadline, func() {
		for _, path := range []string{dir, fifo} {
			if _, err := graph.ReadRegularFile(path, 5); !errors.Is(err, graph.ErrNotRegular) {
				t.Errorf("%s: %v", path, err)
			}
		}
	})
}
