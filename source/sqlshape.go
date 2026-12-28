// 문자열이 SQL 문장의 모양인지 — DB 호출로 이어진다고 증명하지 못한 리터럴에만 묻는다.
//
// SQL 동사는 흔한 영어 낱말이라 동사 하나로 SQL이라고 보면 `"failed to update profile"`이 테이블 profile을 쓰는 사실이 된다.
// 대문자 동사만 받으면 Go에서 흔한 소문자 SQL을 잃으므로, 문장의 첫 낱말과 짝이 되는 절, 관계 이름 뒤에 올 수 있는 것을
// 본다. 버린 리터럴은 limitation으로 센다(skipped-sql-literals).
package source

import (
	"regexp"
	"strings"
)

// errorVerb는 fmt.Errorf의 `%w`다 — 이 동사가 든 문자열은 오류 문구다.
var errorVerb = regexp.MustCompile(`%(?:\[\d+\])?w`)

// joinWords는 관계 목록이 이어짐을 알리는 단어다.
var joinWords = map[string]bool{
	"join": true, "inner": true, "left": true, "right": true, "full": true, "cross": true, "natural": true,
	"straight_join": true,
}

// afterRelation은 관계 이름(과 별칭) 바로 뒤에 올 수 있는 단어다(joinWords 말고).
var afterRelation = map[string]bool{
	"where": true, "on": true, "group": true, "order": true, "having": true, "limit": true, "offset": true,
	"union": true, "intersect": true, "except": true, "returning": true, "using": true, "for": true, "fetch": true,
	"window": true, "tablesample": true, "partition": true, "force": true, "use": true, "ignore": true, "with": true,
	"set": true, "into": true, "output": true, "option": true, "start": true, "connect": true, "indexed": true,
	"not": true, "lateral": true, "qualify": true, "minus": true, "lock": true, "values": true,
}

// afterInsert는 `INSERT INTO t` 바로 뒤에 올 수 있는 단어다.
var afterInsert = map[string]bool{
	"values": true, "value": true, "select": true, "set": true, "default": true, "as": true, "with": true,
	"table": true, "overriding": true, "output": true, "partition": true, "exec": true, "execute": true,
}

// statementOpeners는 문장 머리에서 건너뛰는 단어다: 실행 계획, 블록과 커서의 여는 말.
var statementOpeners = map[string]bool{
	"explain": true, "analyze": true, "analyse": true, "verbose": true, "query": true, "plan": true, "begin": true,
}

// looksLikeSQL은 어휘 목록에 SQL 문장 모양이 하나라도 있는지 본다. 문장의 머리와 함께, 조각으로 만든 질의에 흔한 괄호 안
// 하위 질의와 UNION 뒤의 SELECT도 본다.
func looksLikeSQL(text string, tokens []sqlToken) bool {
	if errorVerb.MatchString(text) {
		return false
	}
	s := statementShape{text: text, tokens: tokens, shape: shapeSQL(tokens)}
	head := true // 다음 단어가 문장의 머리인지
	for i, tok := range tokens {
		switch {
		case symbolAt(tokens, i, ";"):
			head = true
			continue
		case head && !tok.quoted && (tok.text == "(" || statementOpeners[strings.ToLower(tok.text)]):
			continue
		case (head || s.branchBody(i)) && s.statement(i):
			return true
		case wordAt(tokens, i, "select") && s.opensSubquery(i) && s.selects(i):
			return true
		}
		head = false
	}
	return false
}

// statementShape는 모양 판정 한 번의 입력이다.
type statementShape struct {
	text   string
	tokens []sqlToken
	shape  sqlShape
}

// branchBody는 i번째 단어가 T-SQL `IF … IS NOT NULL DROP TABLE t`처럼 조건 바로 뒤의 문장 자리인지 본다.
func (s statementShape) branchBody(i int) bool {
	return wordAt(s.tokens, 0, "if") && (wordAt(s.tokens, i-1, "null") || symbolAt(s.tokens, i-1, ")") || wordAt(s.tokens, i-1, "begin"))
}

// opensSubquery는 i번째 SELECT가 괄호나 커서의 FOR, UNION·INTERSECT·EXCEPT [ALL] 바로 뒤인지 본다.
func (s statementShape) opensSubquery(i int) bool {
	if symbolAt(s.tokens, i-1, "(") || wordAt(s.tokens, i-1, "for") {
		return true
	}
	if wordAt(s.tokens, i-1, "all") || wordAt(s.tokens, i-1, "distinct") {
		i--
	}
	return wordAt(s.tokens, i-1, "union") || wordAt(s.tokens, i-1, "intersect") || wordAt(s.tokens, i-1, "except")
}

// statement는 i번째 단어가 여는 문장의 짝이 맞는지 본다.
func (s statementShape) statement(i int) bool {
	tokens := s.tokens
	switch {
	case tokens[i].quoted:
		return false
	case wordAt(tokens, i, "select"):
		return s.selects(i)
	case wordAt(tokens, i, "with"):
		return len(s.shape.ctes[s.shape.statement[i]]) > 0
	case wordAt(tokens, i, "insert"), wordAt(tokens, i, "replace"), wordAt(tokens, i, "merge"):
		return s.inserts(i)
	case wordAt(tokens, i, "update"):
		return s.updates(i)
	case wordAt(tokens, i, "delete"):
		return s.deletes(i)
	case wordAt(tokens, i, "create"):
		return s.creates(i)
	case wordAt(tokens, i, "alter"):
		// ALTER TABLE t ADD … — 이름 뒤에 동작이 있어야 한다.
		next, ok := s.table(i + 1)
		return ok && next < len(tokens) && (isNameToken(tokens[next]) || tokens[next].placeholder)
	case wordAt(tokens, i, "drop"):
		next, ok := s.table(i + 1)
		return ok && s.endsList(next)
	case wordAt(tokens, i, "truncate"):
		// TABLE 없는 TRUNCATE는 `truncate users`와 `truncate failed`를 가를 수 없어 대문자일 때만 받는다.
		if next, ok := s.table(i + 1); ok {
			return s.endsList(next)
		}
		next, ok := s.operand(i + 1)
		return ok && tokens[i].text == "TRUNCATE" && s.endsList(next)
	case wordAt(tokens, i, "do"):
		return symbolAt(tokens, i+1, ";") || wordAt(tokens, i+1, "language") // DO $$…$$의 본문은 새 문장으로 읽힌다
	}
	return false
}

// operand는 k에서 관계 자리의 값 하나(이름이나 자리표시자)를 지나 그다음 위치를 돌려준다.
func (s statementShape) operand(k int) (int, bool) {
	for wordAt(s.tokens, k, "only") {
		k++
	}
	if k >= len(s.tokens) {
		// `"SELECT * FROM " + name`처럼 이름을 이어 붙이는 조각이다.
		return k, strings.TrimRight(s.text, " \t\r\n") != s.text
	}
	if s.tokens[k].placeholder {
		return s.afterHole(k), true
	}
	name, next := readQualifiedName(s.tokens, k)
	if name == "" {
		return k, false
	}
	if next < len(s.tokens) && s.tokens[next].glued {
		return s.afterHole(next), true
	}
	if symbolAt(s.tokens, next, ".") && next+1 < len(s.tokens) && s.tokens[next+1].placeholder {
		return s.afterHole(next + 1), true
	}
	return next, true
}

// afterHole은 k의 자리표시자와 거기에 붙은 글자(`%s.users`, `{{.Table}}`, `:name`)를 지난 위치다.
func (s statementShape) afterHole(k int) int {
	space := strings.IndexAny(s.text[min(s.tokens[k].pos, len(s.text)):], " \t\r\n,;)")
	if space < 0 {
		return len(s.tokens)
	}
	end := s.tokens[k].pos + space
	for k < len(s.tokens) && s.tokens[k].pos < end {
		k++
	}
	return k
}

// table은 k에서 `TABLE [IF [NOT] EXISTS] name`을 지난 위치다.
func (s statementShape) table(k int) (int, bool) {
	if !wordAt(s.tokens, k, "table") {
		return k, false
	}
	for k++; k < len(s.tokens) && !s.tokens[k].quoted && isNameModifier(s.tokens[k].text, false); k++ {
	}
	return s.operand(k)
}

// endsList는 DROP·TRUNCATE의 이름 목록이 k에서 끝나거나 이어지는지 본다.
func (s statementShape) endsList(k int) bool {
	if k >= len(s.tokens) || s.closes(k) {
		return true
	}
	for _, word := range []string{"cascade", "restrict", "restart", "continue", "purge"} {
		if wordAt(s.tokens, k, word) {
			return true
		}
	}
	return false
}

// closes는 k의 기호가 관계 하나를 끝내는 기호인지 본다.
func (s statementShape) closes(k int) bool {
	return symbolAt(s.tokens, k, ",") || symbolAt(s.tokens, k, ";") || symbolAt(s.tokens, k, ")")
}

// follows는 k에 관계 이름 뒤에 올 수 있는 것이 있는지 본다. 별칭 하나는 건너뛴다.
func (s statementShape) follows(k int) bool {
	if wordAt(s.tokens, k, "as") {
		k++
	}
	if k < len(s.tokens) && s.isAlias(k) {
		k++
	}
	if k >= len(s.tokens) || s.closes(k) || s.tokens[k].placeholder {
		return true
	}
	word := strings.ToLower(s.tokens[k].text)
	return !s.tokens[k].quoted && (afterRelation[word] || joinWords[word])
}

// isAlias는 k의 토큰이 별칭일 수 있는 이름인지 본다.
func (s statementShape) isAlias(k int) bool {
	word := strings.ToLower(s.tokens[k].text)
	return s.tokens[k].quoted || (isNameToken(s.tokens[k]) && !clauseWords[word] && !afterRelation[word] && !joinWords[word])
}

// selects는 i번째 SELECT에 같은 깊이의 FROM과 관계가 이어지는지 본다.
func (s statementShape) selects(i int) bool {
	for k := i + 1; k < len(s.tokens) && s.shape.statement[k] == s.shape.statement[i]; k++ {
		if s.shape.group[k] == s.shape.group[i] && wordAt(s.tokens, k, "from") && !isDistinctFrom(s.tokens, k) {
			list := s.text[s.tokens[i].pos+len("select") : s.tokens[k].pos]
			return !proseList(list) && s.fromClause(k+1)
		}
	}
	return false
}

// fromClause는 FROM 뒤 k에 하위 질의나 함수, 관계 이름이 문장으로 이어지는지 본다.
func (s statementShape) fromClause(k int) bool {
	if symbolAt(s.tokens, k, "(") || wordAt(s.tokens, k, "lateral") {
		return true
	}
	next, ok := s.operand(k)
	return ok && (symbolAt(s.tokens, next, "(") || s.follows(next))
}

// proseWords는 고를 열이 글자뿐인 세 낱말 이상일 때도 SQL일 수 있게 하는 단어다.
var proseWords = regexp.MustCompile(`(?i)\b(?:distinct|all|as|top|case|null|not|and|or|is|in|like|between|sql_\w+)\b`)

// proseList는 SELECT와 FROM 사이가 산문인지 본다: 비었거나(`select from the menu`), 관사가 있거나, 쉼표도 기호도 없는 세 낱말
// 이상이다(`select one item from`). 열 하나와 별칭은 두 낱말이다.
func proseList(list string) bool {
	words := strings.Fields(list)
	if len(words) == 0 {
		return true
	}
	for _, word := range words {
		if strings.Trim(word, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_") != "" {
			return false
		}
	}
	if strings.EqualFold(words[0], "the") || strings.EqualFold(words[0], "an") {
		return true
	}
	return len(words) > 2 && !proseWords.MatchString(list)
}

// inserts는 `INSERT … INTO t`와 `REPLACE INTO t`, `MERGE INTO t` 뒤가 문장으로 이어지는지 본다.
func (s statementShape) inserts(i int) bool {
	k := i + 1
	for limit := k + 3; k < limit && k < len(s.tokens) && isNameToken(s.tokens[k]) && !wordAt(s.tokens, k, "into"); k++ {
	}
	if !wordAt(s.tokens, k, "into") {
		return false
	}
	next, ok := s.operand(k + 1)
	if !ok {
		return false
	}
	if wordAt(s.tokens, i, "merge") {
		return s.hasWord(next, "using")
	}
	return next >= len(s.tokens) || symbolAt(s.tokens, next, "(") || symbolAt(s.tokens, next, ";") || s.tokens[next].placeholder ||
		(!s.tokens[next].quoted && afterInsert[strings.ToLower(s.tokens[next].text)])
}

// updates는 `UPDATE t [별칭] SET`이나 `UPDATE a JOIN b … SET`인지 본다.
func (s statementShape) updates(i int) bool {
	joined := false
	for k := i + 1; k < len(s.tokens) && s.shape.statement[k] == s.shape.statement[i]; k++ {
		word := strings.ToLower(s.tokens[k].text)
		switch {
		case s.tokens[k].quoted:
		case word == "set":
			return k > i+1
		case joinWords[word]:
			joined = true
		case !joined && clauseWords[word] && word != "as" && word != "only":
			return false
		}
	}
	return false
}

// deletes는 `DELETE FROM t`나, 지울 테이블을 앞에 적는 `DELETE t FROM … JOIN|WHERE`인지 본다.
func (s statementShape) deletes(i int) bool {
	if wordAt(s.tokens, i+1, "from") {
		next, ok := s.operand(i + 2)
		return ok && s.follows(next)
	}
	for k := i + 1; k < len(s.tokens) && s.shape.statement[k] == s.shape.statement[i]; k++ {
		if wordAt(s.tokens, k, "from") {
			next, ok := s.operand(k + 1)
			return ok && s.follows(next) && (s.hasWord(next, "join") || s.hasWord(next, "where"))
		}
	}
	return false
}

// creates는 `CREATE … TABLE t (`과, 본문에 SQL을 담는 뷰·함수·트리거의 정의인지 본다.
func (s statementShape) creates(i int) bool {
	for k := i + 1; k < len(s.tokens) && k <= i+5; k++ {
		switch {
		case wordAt(s.tokens, k, "table"):
			next, ok := s.table(k)
			if !ok {
				return false
			}
			for _, word := range []string{"as", "like", "using", "of", "partition", "on", "select"} {
				if wordAt(s.tokens, next, word) {
					return true
				}
			}
			return next >= len(s.tokens) || symbolAt(s.tokens, next, "(") || symbolAt(s.tokens, next, ";") || s.tokens[next].placeholder
		case wordAt(s.tokens, k, "view"):
			return s.hasWord(k+1, "as") && s.hasWord(k+1, "select")
		case wordAt(s.tokens, k, "function"), wordAt(s.tokens, k, "procedure"):
			return symbolAt(s.tokens, k+2, "(") || symbolAt(s.tokens, k+4, "(") || s.hasWord(k+1, "begin")
		case wordAt(s.tokens, k, "trigger"):
			return s.hasWord(k+1, "on")
		}
	}
	return false
}

// hasWord는 k부터 같은 문장 안에 단어가 있는지 본다.
func (s statementShape) hasWord(k int, word string) bool {
	for j := k; j < len(s.tokens) && s.shape.statement[j] == s.shape.statement[k]; j++ {
		if wordAt(s.tokens, j, word) {
			return true
		}
	}
	return false
}
