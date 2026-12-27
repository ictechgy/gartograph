package graph

import (
	"regexp"
	"strings"
)

// SpellingDigestMarker는 축약한 정규 타입 표기에서 앞부분과 구조 해시 사이의 표지다. fields·methods·
// typeSet·satisfies의 타입 표기 하나가 수확 상한을 넘으면 "앞부분…sha256:<구조 해시 hex 64자>"가 된다.
// 수확(source)이 붙이고 순회(analysis의 --type-edges members)가 알아본다 — 규칙이 한 곳에 있어야 두
// 쪽이 어긋나지 않는다.
const SpellingDigestMarker = "…sha256:"

// spellingDigestHexLen은 표지 뒤 구조 해시(SHA-256)의 hex 길이다.
const spellingDigestHexLen = 64

// AbbreviatedSpelling은 정규 타입 표기 하나(필드의 타입 부분 등)가 축약된 것인지 본다 — 마지막 표지
// 뒤가 소문자 hex 64자로 끝나야 한다. 축약하지 않은 표기는 이렇게 끝날 수 없다: "…"는 식별자·import
// 경로에 쓸 수 없고, struct 태그 안에 있으면 닫는 따옴표가 뒤따른다. 축약된 표기는 앞부분 밖의
// 타입도 담을 수 있다는 뜻이라, 앞부분만 보고 "이 타입은 없다"고 판정하면 안 된다.
func AbbreviatedSpelling(spelling string) bool {
	i := strings.LastIndex(spelling, SpellingDigestMarker)
	if i < 0 {
		return false
	}
	digest := spelling[i+len(SpellingDigestMarker):]
	return len(digest) == spellingDigestHexLen && strings.Trim(digest, "0123456789abcdef") == ""
}

// EmbeddedFieldMark는 struct 표기 안에서 임베드 필드의 이름 앞에 붙는 표지다. Go 식별자에 올 수 없는 괄호라 필드
// 이름과 섞이지 않는다. 문서 표시 APIShapes와 함께 생겼다 — 없는 옛 문서의 표기에는 임베드 여부가 없다.
const EmbeddedFieldMark = "(embedded) "

// PointerMethodMark는 Vertex.Promoted·MethodSet에서 포인터 메서드 집합에만 있는 메서드 앞에 붙는 표지다.
const PointerMethodMark = "(*) "

// fieldPackageMark는 FieldPackageMark가 붙인 표지다. package는 예약어라 표기의 다른 자리에 나오지 않는다.
var fieldPackageMark = regexp.MustCompile(`\(package [^()]*\) `)

// FieldPackageMark는 struct 표기 안에서 비공개 필드의 이름 앞에 붙는, 그 이름이 속한 패키지의 표지다. EmbeddedFieldMark와
// 같이 문서 표시 APIShapes와 함께 생겼다.
func FieldPackageMark(path string) string { return "(package " + path + ") " }

// WithoutFieldMarks는 표기에서 임베드 표지와 패키지 표지를 뗀다 — 표지를 적지 않던 옛 문서의 표기와 견줄 때 쓴다.
func WithoutFieldMarks(spelling string) string {
	return fieldPackageMark.ReplaceAllString(strings.ReplaceAll(spelling, EmbeddedFieldMark, ""), "")
}
