// SQL 텍스트의 어휘 분할 — 방언마다 다른 인용 규칙(역슬래시, 달러 인용, 겹친 인용 부호, 배열 첨자)을
// 여기서만 다룬다. 관계 판정(readRelations)은 토큰만 본다.
package source

import (
	"sort"
	"strings"
)

// lexSQLReadings는 SQL 텍스트를 어휘로 나눈다 — 인용 식별자는 내용을 보존하고 그 외엔 식별자 문자열과 단일 기호
// 토큰만 만든다. `;`는 문장 경계로, 자리표시자 기호와 `$1`은 관계 자리의 미해석 판정용으로 남긴다. 역슬래시
// 해석에 따라 갈리는 다른 해석이 있으면 함께 돌려준다.
//
// 작은따옴표 문자열의 `\'`는 MySQL에서는 문자이고 ANSI·PostgreSQL·SQLite에서는 문자열의 끝이다. 방언을 알 수
// 없으므로 두 해석을 모두 만들고 문자열이 끝까지 닫히는 쪽을 고른다 — 틀린 해석은 대개 따옴표 짝이 어긋난다.
// 둘 다 닫히면 어느 쪽도 증명하지 못한 것이라 두 해석을 함께 돌려준다.
func lexSQLReadings(text string) (tokens, other []sqlToken, ambiguous bool) {
	escaped, escapedClosed := lexSQLAs(text, true)
	if !strings.Contains(text, `\'`) {
		return escaped, nil, false
	}
	standard, standardClosed := lexSQLAs(text, false)
	switch {
	case standardClosed && escapedClosed:
		return escaped, standard, true
	case standardClosed:
		return standard, nil, false
	}
	return escaped, nil, false
}

// sqlHole은 이어 붙인 문자열에서 상수가 아닌 값이 채우는 자리다. 상수 텍스트에는 나오지 않게 지우고 넣는다(concatText).
const sqlHole = "\x00"

// sqlLexer는 어휘 분할 한 번의 상태다.
type sqlLexer struct {
	text string
	pos  int
	// escapes는 작은따옴표 문자열 안의 역슬래시를 escape로 읽는지다(E'…'는 늘 escape다).
	escapes bool
	tokens  []sqlToken
	// closed는 모든 문자열 리터럴이 닫혔는지다.
	closed bool
	// arrays는 열린 배열 첨자·생성자 대괄호 수다 — 그 안의 `[`는 식별자 인용이 아니다.
	arrays int
	// tags는 달러 인용 표식(`$tag$`) → 텍스트 속 위치들(오름차순)이다. 처음 필요할 때 만든다.
	tags map[string][]int
	// codeEnd는 읽고 있는 달러 인용 코드 본문이 끝나는 위치이고 codeTag는 닫는 표식의 길이다(본문 밖이면 -1).
	codeEnd, codeTag int
}

// lexSQLAs는 역슬래시 해석 하나로 텍스트를 나누고, 문자열이 모두 닫혔는지를 함께 돌려준다.
func lexSQLAs(text string, escapes bool) ([]sqlToken, bool) {
	l := &sqlLexer{text: text, escapes: escapes, closed: true, codeEnd: -1}
	for l.pos < len(text) {
		l.next()
	}
	return l.tokens, l.closed
}

// next는 지금 위치의 어휘 하나를 읽고 위치를 옮긴다.
func (l *sqlLexer) next() {
	text, i := l.text, l.pos
	c := text[i]
	switch {
	case i == l.codeEnd:
		// 코드 본문의 닫는 표식 — 본문 뒤 절(`LANGUAGE sql`)과 문장을 나눈다.
		l.symbol(';')
		l.pos, l.codeEnd = i+l.codeTag, -1
	case c == '"' || c == '`':
		l.quotedIdentifier(c)
	case c == '[':
		if l.opensArray() {
			l.arrays++
			l.symbol(c)
			l.pos++
			return
		}
		l.quotedIdentifier(']')
	case c == ']' && l.arrays > 0:
		l.arrays--
		l.symbol(c)
		l.pos++
	case c == '$' && i+1 < len(text) && isDigit(text[i+1]):
		// `$1` 위치 매개변수는 이름이 아니라 자리표시자다 — `$`는 식별자 시작 문자라 따로 읽지
		// 않으면 `FROM $1`이 관계 이름 `$1`이 된다. `$name`은 식별자다.
		j := i + 1
		for j < len(text) && isDigit(text[j]) {
			j++
		}
		l.tokens = append(l.tokens, sqlToken{text: text[i:j], pos: i, placeholder: true})
		l.pos = j
	case c == '$' && l.dollarQuote():
	case isIdentStart(c):
		j := i + 1
		for j < len(text) && j != l.codeEnd && isIdentPart(text[j]) {
			j++
		}
		l.tokens = append(l.tokens, sqlToken{text: text[i:j], pos: i})
		l.pos = j
	case strings.HasPrefix(text[i:], "--"):
		l.skipPast("\n")
	case strings.HasPrefix(text[i:], "/*"):
		l.pos += 2
		l.skipPast("*/")
	case c == '\'':
		l.stringLiteral()
	default:
		l.other(c)
	}
}

// symbol은 기호 토큰 하나를 담는다.
func (l *sqlLexer) symbol(c byte) {
	l.tokens = append(l.tokens, sqlToken{text: string(c), pos: l.pos})
}

// other는 이름도 인용도 아닌 문자를 읽는다 — 관계 판정에 쓰는 기호만 토큰이 된다.
func (l *sqlLexer) other(c byte) {
	switch {
	case strings.IndexByte(".,();}", c) >= 0:
		l.symbol(c)
	case c == sqlHole[0]:
		l.tokens = append(l.tokens, sqlToken{text: sqlHole, pos: l.pos, placeholder: true, hole: true,
			glued: l.pos > 0 && isIdentPart(l.text[l.pos-1])})
	case strings.IndexByte(placeholderSymbols, c) >= 0:
		l.tokens = append(l.tokens, sqlToken{text: string(c), pos: l.pos,
			placeholder: opensPlaceholder(l.text, l.pos), glued: l.gluedHole()})
	}
	if c == ';' {
		// 짝이 어긋난 대괄호가 다음 문장의 [이름]까지 배열로 읽지 않게 한다.
		l.arrays = 0
	}
	l.pos++
}

// gluedHole은 지금 위치의 자리표시자 기호가 앞 이름에 바로 붙어 그 이름의 일부를 채우는지 본다(`logs_%s`, `t_{}`).
// `?`·`:name`·`@name`은 이름 속에 올 수 없다.
func (l *sqlLexer) gluedHole() bool {
	c := l.text[l.pos]
	return (c == '%' || c == '{') && opensPlaceholder(l.text, l.pos) && l.pos > 0 && isIdentPart(l.text[l.pos-1])
}

// skipPast는 표식 뒤로 옮긴다. 표식이 없으면 나머지를 모두 건너뛴다.
func (l *sqlLexer) skipPast(mark string) {
	if n := strings.Index(l.text[l.pos:], mark); n >= 0 {
		l.pos += n + len(mark)
		return
	}
	l.pos = len(l.text)
}

// quotedIdentifier는 인용 식별자를 읽는다. 겹친 닫는 부호(큰따옴표 둘, 백틱 둘, `]]`)는 이름 속의 한 글자다.
func (l *sqlLexer) quotedIdentifier(end byte) {
	var name strings.Builder
	j := l.pos + 1
	for ; j < len(l.text); j++ {
		if l.text[j] == end {
			if j+1 >= len(l.text) || l.text[j+1] != end {
				break
			}
			j++
		}
		name.WriteByte(l.text[j])
	}
	l.tokens = append(l.tokens, sqlToken{text: name.String(), pos: l.pos, quoted: true})
	l.pos = j + 1
}

// opensArray는 지금 위치의 `[`가 배열 첨자나 생성자(`tags[1]`, `ARRAY[…]`)인지 본다. 이름이나 닫는 괄호에
// 바로 붙은 것만 그렇다 — `FROM[users]`처럼 키워드에 붙은 것은 T-SQL의 인용 식별자다.
func (l *sqlLexer) opensArray() bool {
	if l.arrays > 0 {
		return true
	}
	if l.pos == 0 || len(l.tokens) == 0 {
		return false
	}
	switch prev := l.text[l.pos-1]; {
	case prev == ')' || prev == ']' || prev == '"':
		return true
	case !isIdentPart(prev):
		return false
	}
	word := strings.ToLower(l.tokens[len(l.tokens)-1].text)
	return !clauseWords[word] && !relationKeywords[word]
}

// dollarQuote는 PostgreSQL 달러 인용(`$$…$$`, `$tag$…$tag$`)을 읽었는지 돌려준다. 닫는 표식이 없으면 달러
// 인용이 아니다. DO 블록과 함수 본문(`AS $$…$$`)은 문자열이 아니라 실행되는 SQL이라 내용을 계속 읽는다.
func (l *sqlLexer) dollarQuote() bool {
	end := l.pos + 1
	for end < len(l.text) && l.text[end] != '$' && isIdentPart(l.text[end]) {
		end++
	}
	if end >= len(l.text) || l.text[end] != '$' {
		return false
	}
	tag := l.text[l.pos : end+1]
	at := l.tagAfter(tag, end+1)
	if at < 0 {
		return false
	}
	if l.codeEnd < 0 && l.beforeCodeBody() {
		l.symbol(';')
		l.codeEnd, l.codeTag = at, len(tag)
		l.pos = end + 1
		return true
	}
	l.pos = at + len(tag)
	return true
}

// tagAfter는 from부터 처음 나오는 달러 인용 표식의 위치다(없으면 -1). 표식마다 텍스트 끝까지 찾으면 닫히지 않은
// 표식이 늘어선 입력에서 작업이 길이의 제곱이 되므로, 텍스트를 한 번 훑어 표식별 위치를 색인해 둔다.
func (l *sqlLexer) tagAfter(tag string, from int) int {
	if l.tags == nil {
		l.tags = map[string][]int{}
		open := -1 // 표식을 열 수 있는 마지막 `$`의 위치
		for i := 0; i < len(l.text); i++ {
			switch {
			case l.text[i] == '$':
				if open >= 0 {
					found := l.text[open : i+1]
					l.tags[found] = append(l.tags[found], open)
				}
				open = i
			case !isIdentPart(l.text[i]):
				open = -1
			}
		}
	}
	at := l.tags[tag]
	if i := sort.SearchInts(at, from); i < len(at) {
		return at[i]
	}
	return -1
}

// beforeCodeBody는 바로 앞 토큰이 코드 본문을 여는지 본다 — `DO`, `DO LANGUAGE plpgsql`, 함수 정의의 `AS`.
func (l *sqlLexer) beforeCodeBody() bool {
	n := len(l.tokens)
	return wordAt(l.tokens, n-1, "do") || wordAt(l.tokens, n-1, "as") ||
		(wordAt(l.tokens, n-2, "language") && wordAt(l.tokens, n-3, "do"))
}

// stringLiteral은 작은따옴표 문자열을 건너뛴다 — 이름이 아니다. 겹친 작은따옴표는 어느 방언에서나 따옴표 한 글자다.
func (l *sqlLexer) stringLiteral() {
	escapes := l.escapes || l.extendedString()
	l.pos++
	for l.pos < len(l.text) {
		c := l.text[l.pos]
		switch {
		case c == '\\' && escapes:
			l.pos += 2
		case c != '\'':
			l.pos++
		case l.pos+1 < len(l.text) && l.text[l.pos+1] == '\'':
			l.pos += 2
		default:
			l.pos++
			return
		}
	}
	l.closed = false
}

// extendedString은 지금 위치의 따옴표가 PostgreSQL 확장 문자열(`E'…'`)을 여는지 본다.
func (l *sqlLexer) extendedString() bool {
	i := l.pos
	return i > 0 && (l.text[i-1] == 'E' || l.text[i-1] == 'e') && (i == 1 || !isIdentPart(l.text[i-2]))
}
