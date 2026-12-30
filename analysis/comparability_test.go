package analysis

import (
	"slices"
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/graph"
)

// TestDiffComparability는 공개 타입이 비교 가능성을 잃을 때만 breaking이고, 한쪽이 그 사실을 모르는 문서면 판정 대신 안내를
// 내는지 본다.
func TestDiffComparability(t *testing.T) {
	doc := func(known, notComparable, exported bool) *graph.Document {
		return &graph.Document{Level: graph.LevelType, Comparability: known, Vertices: []graph.Vertex{
			{ID: "m.T", Kind: graph.KindType, Name: "T", Package: "m", Exported: exported, NotComparable: notComparable}}}
	}
	for _, tc := range []struct {
		name     string
		old, new *graph.Document
		breaking bool
		note     bool
	}{
		{"lost", doc(true, false, true), doc(true, true, true), true, false},
		{"gained", doc(true, true, true), doc(true, false, true), false, false},
		{"unchanged", doc(true, true, true), doc(true, true, true), false, false},
		{"unexported", doc(true, false, false), doc(true, true, false), false, false},
		{"old document", doc(false, false, true), doc(true, true, true), false, true},
		{"both old", doc(false, false, true), doc(false, false, true), false, false},
	} {
		d := DiffDocuments(tc.old, tc.new)
		if got := slices.Contains(d.Breaking, "exported type m.T is no longer comparable; == and map keys no longer compile"); got != tc.breaking || len(d.Breaking) > 1 {
			t.Errorf("%s: breaking = %q, want reported %v", tc.name, d.Breaking, tc.breaking)
		}
		if got := slices.ContainsFunc(d.Notes, func(n string) bool { return strings.Contains(n, "comparability") }); got != tc.note {
			t.Errorf("%s: notes = %q, want a comparability note %v", tc.name, d.Notes, tc.note)
		}
	}
}

// TestDiffComparableArgs는 비교하려면 더 많은 타입 인자가 비교할 수 있어야 하게 된 변경만 breaking으로 보고, 타입 파라미터가
// 바뀌어 번호를 견줄 수 없으면 안내로 적는지 본다.
func TestDiffComparableArgs(t *testing.T) {
	doc := func(signature string, args ...int) *graph.Document {
		return &graph.Document{Level: graph.LevelType, Comparability: true, Vertices: []graph.Vertex{
			{ID: "m.T", Kind: graph.KindType, Name: "T", Package: "m", Exported: true, Signature: signature, ComparableArgs: args}}}
	}
	for _, tc := range []struct {
		name           string
		old, new       *graph.Document
		breaking, note bool
	}{
		{"new condition", doc("[T any]"), doc("[T any]", 0), true, false},
		{"another condition", doc("[T, U any]", 0), doc("[T, U any]", 1), true, false},
		{"condition gone", doc("[T, U any]", 0, 1), doc("[T, U any]", 1), false, false},
		{"unchanged", doc("[T any]", 0), doc("[T any]", 0), false, false},
		{"type parameters changed", doc("[T comparable]"), doc("[T any]", 0), false, true},
	} {
		d := DiffDocuments(tc.old, tc.new)
		if got := slices.ContainsFunc(d.Breaking, func(b string) bool { return strings.Contains(b, "is now comparable only when type argument(s)") }); got != tc.breaking {
			t.Errorf("%s: breaking = %q, want reported %v", tc.name, d.Breaking, tc.breaking)
		}
		if got := slices.ContainsFunc(d.Notes, func(n string) bool { return strings.Contains(n, "type parameters of m.T changed") }); got != tc.note {
			t.Errorf("%s: notes = %q, want a note %v", tc.name, d.Notes, tc.note)
		}
	}
}
