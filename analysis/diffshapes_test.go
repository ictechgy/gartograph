package analysis

import (
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/graph"
)

// TestIsAliasText는 표시가 없는 문서의 표기에서 별칭 선언만 별칭으로 읽는지 본다.
func TestIsAliasText(t *testing.T) {
	cut := graph.SpellingDigestMarker + strings.Repeat("0f", 32)
	for text, want := range map[string]bool{
		"":                                       false,
		"int":                                    false,
		"= a.inner":                              true,
		"[any]= a.inner[P0]":                     true,
		"[~[3]int, any]= []P0":                   true,
		"[~[]int]":                               false,
		"[any][]= ":                              false,
		"[any":                                   false,
		"[]= a.inner":                            true,
		`[~struct{A int "]= x"}]`:                false,
		`[~struct{A int "\"]= x"}]= a.inner[P0]`: true,
		"[~struct{A int `]= x`}][]P0":            false,
		"[interface{~struct{A [" + cut + "}]= a.inner[P0]":   true,
		"[interface{~struct{A int \"a[" + cut + "}]= x[P0]":  true,
		"[interface{~struct{A int \"a[" + cut + "}, any]int": false,
	} {
		if got := isAliasText(text); got != want {
			t.Errorf("isAliasText(%q) = %v, want %v", text, got, want)
		}
	}
}
