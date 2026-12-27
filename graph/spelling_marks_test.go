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

// TestWithoutFieldMarksKeepsTags는 태그 안에 적힌 표지 모양 글자를 떼지 않는지 본다. 뒤따르는 실제 표지는 뗀다.
func TestWithoutFieldMarksKeepsTags(t *testing.T) {
	mark := FieldPackageMark("m")
	for spelling, want := range map[string]string{
		`struct{A int "doc:\"(package p) title\""; ` + mark + `b int}`:  `struct{A int "doc:\"(package p) title\""; b int}`,
		`struct{A int "(embedded) \\"; ` + EmbeddedFieldMark + `B m.B}`: `struct{A int "(embedded) \\"; B m.B}`,
		"struct{A int `(package p) x`; " + mark + "b int}":              "struct{A int `(package p) x`; b int}",
		`struct{` + mark + `a int "(package p) cut…sha256:00`:           `struct{a int "(package p) cut…sha256:00`,
	} {
		if got := WithoutFieldMarks(spelling); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
