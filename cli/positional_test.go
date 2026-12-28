package cli

import (
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/internal/testutil"
)

// TestPositionalArgumentsRejected는 위치 인자를 받지 않는 명령이 그 뒤의 플래그를 조용히 버리지 않고 2로 끝나는지 본다.
// 예전에는 `rules . --strict`가 --strict를 버려 위반이 있어도 0이었다.
func TestPositionalArgumentsRejected(t *testing.T) {
	takesIDs := map[string]bool{"query": true, "impact": true, "reach": true, "path": true, "shared": true, "diff": true}
	for _, cmd := range usageCommands {
		if takesIDs[cmd] {
			continue
		}
		for _, args := range [][]string{{cmd, ".", "--dir", "/nonexistent"}, {cmd, "--dir", "/nonexistent", "./..."}} {
			code, out, errb := run(t, args...)
			if code != 2 || out != "" || !strings.Contains(errb, "unexpected argument") || !strings.Contains(errb, "--dir") {
				t.Errorf("%q = %d, stdout %q, stderr %q; want 2 and an unexpected-argument error", args, code, out, errb)
			}
		}
	}
}

// TestStrictGateStillFires는 위치 인자가 없는 --strict가 그대로 위반을 1로 알리는지 본다(대조).
func TestStrictGateStillFires(t *testing.T) {
	dir := testutil.WriteModule(t, map[string]string{
		"main.go": "package main\n\nfunc main() {}\n\nfunc unused() {}\n",
	})
	if code, _, errb := run(t, "dead", "--strict", "--dir", dir); code != 1 {
		t.Errorf("dead --strict = %d, want 1: %s", code, errb)
	}
	if code, _, _ := run(t, "dead", ".", "--strict", "--dir", dir); code != 2 {
		t.Errorf("dead . --strict = %d, want 2", code)
	}
}
