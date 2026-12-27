package source

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestParseAssemblyStopsNestedHeaders는 되읽기와 깊이가 상한 안이면 끝까지 읽고, 넘으면 끊은 것을 세는지 본다.
func TestParseAssemblyStopsNestedHeaders(t *testing.T) {
	for name, tc := range map[string]struct {
		depth  int
		unread int
	}{
		"within the limit": {depth: maxAsmDepth, unread: 0},
		"past the limit":   {depth: maxAsmDepth + 1, unread: 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for i := 1; i <= tc.depth; i++ {
				text := fmt.Sprintf("#include \"h%d.h\"\n", i+1)
				if i == tc.depth {
					text = "#define INVOKE CALL ·helper(SB)\n"
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("h%d.h", i)), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			file := parseAssembly(filepath.Join(dir, "a.s"), "#include \"h1.h\"\n")
			if file.unread != tc.unread || file.defs.of("INVOKE").external != (tc.unread > 0) {
				t.Fatalf("want %d headers left unread, got %d (%+v)", tc.unread, file.unread, file.defs)
			}
		})
	}
}

// TestParseAssemblyBoundsRepeatedHeaders는 상태를 바꾸며 지수로 되읽는 헤더가 횟수 상한에서 끝나는지 본다.
func TestParseAssemblyBoundsRepeatedHeaders(t *testing.T) {
	dir := t.TempDir()
	text := ""
	for i := range 20 {
		text += fmt.Sprintf("#ifndef S%d\n#define S%d\n#include \"h.h\"\n#include \"h.h\"\n#undef S%d\n#endif\n", i, i, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "h.h"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if file := parseAssembly(filepath.Join(dir, "a.s"), "#include \"h.h\"\n"); file.unread == 0 {
		t.Fatal("the headers cut off by the limit must be counted")
	}
}
