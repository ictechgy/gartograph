package graph

import "testing"

// TestWithoutFieldMarks는 표지를 적지 않던 옛 문서의 표기로 되돌리는지 본다. 함수 타입의 괄호는 그대로 둔다.
func TestWithoutFieldMarks(t *testing.T) {
	spelling := "func(struct{" + EmbeddedFieldMark + FieldPackageMark("example.com/m/p") + "base example.com/m/p.base; " +
		FieldPackageMark("m") + "x func(m.T) error; Y int})"
	const want = "func(struct{base example.com/m/p.base; x func(m.T) error; Y int})"
	if got := WithoutFieldMarks(spelling); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
