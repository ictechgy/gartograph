// 문자열이 SQL 문장의 모양인지 — DB 호출로 이어진다고 증명하지 못한 리터럴에만 묻는다.
//
// SQL 동사는 흔한 영어 낱말이라 동사 하나로 SQL이라고 보면 `"failed to update profile"`이 테이블 profile을 쓰는 사실이 된다.
// 대문자 동사만 받으면 Go에서 흔한 소문자 SQL을 잃으므로, 문장의 첫 낱말과 짝이 되는 절, 관계 이름 뒤에 올 수 있는 것을
// 본다. 버린 리터럴은 limitation으로 센다(skipped-sql-literals).
package source

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

// errorVerb는 fmt.Errorf의 `%w`다 — 이 동사가 따옴표 밖에 있는 문자열은 오류 문구다. 따옴표 안의 `%w`는 SQL의
// 값(`LIKE '%widget%'`, `strftime('%w', ts)`)이라 보지 않는다.
var errorVerb = regexp.MustCompile(`^%(?:\[\d+\])?w\b`)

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

// statementOpeners는 문장 머리에서 건너뛰는 단어다: 실행 계획(explained)과 블록의 여는 말.
var statementOpeners = map[string]bool{
	"analyze": true, "analyse": true, "verbose": true, "query": true, "plan": true, "begin": true,
}

// looksLikeSQL은 어휘 목록에 SQL 문장 모양이 하나라도 있는지 본다. 문장의 머리와 함께, 조각으로 만든 질의에 흔한 괄호 안
// 하위 질의와 UNION 뒤의 SELECT도 본다. 이어 붙인 값(sqlHole) 뒤도 문장의 머리일 수 있다.
func looksLikeSQL(text string, tokens []sqlToken) bool {
	if slices.ContainsFunc(tokens, func(tok sqlToken) bool {
		return tok.placeholder && tok.text == "%" && errorVerb.MatchString(text[tok.pos:])
	}) {
		return false
	}
	s := newStatementShape(text, tokens)
	head := true // 다음 단어가 문장의 머리인지
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case symbolAt(tokens, i, ";") || tok.hole:
			head = true
			continue
		case head && wordAt(tokens, i, "explain"):
			i = s.explained(i) - 1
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

// statementShape는 모양 판정 한 번의 입력과 색인이다. 동사마다 짝이 되는 절을 문장 끝까지 찾으면 짝 없는 동사가 늘어선
// 입력에서 작업이 길이의 제곱이 되므로, 토큰을 한 번 훑어 찾을 위치를 미리 적는다.
type statementShape struct {
	text   string
	tokens []sqlToken
	shape  sqlShape
	// listEnd는 토큰 → 그 뒤 같은 괄호 깊이의 첫 FROM이다. 집합 연산으로 이어진 다음 SELECT는 넘지 않는다. nextFrom·nextSet·
	// nextJoin·nextClause는 토큰부터 같은 문장의 첫 FROM, SET, 조인 단어, 그 밖의 절 키워드다. 없으면 토큰 수다.
	listEnd, nextFrom, nextSet, nextJoin, nextClause []int
	// last는 단어 → 문장 번호 → 그 문장의 마지막 위치다(hasWord가 묻는 단어만).
	last map[string]map[int]int
	// ends는 자리표시자에 붙은 글자가 끝나는 문자의 위치들이다. operands는 operand의 답이다(여러 동사가 한 절을 본다).
	ends     []int
	operands map[int]operandEnd
}

// operandEnd는 operand의 답이다.
type operandEnd struct {
	next int
	ok   bool
}

// pairedWords는 문장 어디엔가 있는지를 묻는 짝 단어다.
var pairedWords = map[string]bool{
	"using": true, "join": true, "where": true, "as": true, "select": true, "begin": true, "on": true,
}

// newStatementShape는 색인을 만든다.
func newStatementShape(text string, tokens []sqlToken) statementShape {
	n := len(tokens)
	s := statementShape{text: text, tokens: tokens, shape: shapeSQL(tokens), last: map[string]map[int]int{}, operands: map[int]operandEnd{},
		listEnd: make([]int, n), nextFrom: make([]int, n), nextSet: make([]int, n), nextJoin: make([]int, n), nextClause: make([]int, n)}
	for i := range text {
		if strings.IndexByte(" \t\r\n,;)", text[i]) >= 0 {
			s.ends = append(s.ends, i)
		}
	}
	lists := map[[2]int]int{} // (문장, 괄호) → 오른쪽에서 가장 가까운 FROM
	from, set, join, clause := n, n, n, n
	for i := n - 1; i >= 0; i-- {
		if i+1 < n && s.shape.statement[i+1] != s.shape.statement[i] {
			from, set, join, clause = n, n, n, n
		}
		level := [2]int{s.shape.statement[i], s.shape.group[i]}
		if s.listEnd[i] = n; lists[level] > 0 {
			s.listEnd[i] = lists[level]
		}
		if word := strings.ToLower(tokens[i].text); !tokens[i].quoted {
			switch {
			case word == "from":
				from = i
				if !isDistinctFrom(tokens, i) {
					lists[level] = i
				}
			case word == "select" && s.followsSetOperator(i):
				delete(lists, level)
			}
			switch {
			case word == "set":
				set = i
			case joinWords[word]:
				join = i
			case clauseWords[word] && word != "as" && word != "only":
				clause = i
			}
			if pairedWords[word] {
				if s.last[word] == nil {
					s.last[word] = map[int]int{}
				}
				if _, seen := s.last[word][s.shape.statement[i]]; !seen {
					s.last[word][s.shape.statement[i]] = i
				}
			}
		}
		s.nextFrom[i], s.nextSet[i], s.nextJoin[i], s.nextClause[i] = from, set, join, clause
	}
	return s
}

// explained는 i번째 EXPLAIN의 선택 사항을 지나 설명할 문장이 시작하는 위치다: `ANALYZE VERBOSE`, `(ANALYZE, BUFFERS)`,
// `FORMAT=JSON`.
func (s statementShape) explained(i int) int {
	for i++; i < len(s.tokens); i++ {
		switch {
		case wordAt(s.tokens, i, "extended"), wordAt(s.tokens, i, "partitions"),
			!s.tokens[i].quoted && statementOpeners[strings.ToLower(s.tokens[i].text)]:
		case wordAt(s.tokens, i, "format") && i+1 < len(s.tokens) &&
			strings.TrimSpace(s.text[s.tokens[i].pos+len("format"):s.tokens[i+1].pos]) == "=":
			i++
		case symbolAt(s.tokens, i, "(") && !wordAt(s.tokens, i+1, "select") && !wordAt(s.tokens, i+1, "with") && !symbolAt(s.tokens, i+1, "("):
			i = s.shape.closeAfter[i] - 1
		default:
			return i
		}
	}
	return i
}

// branchBody는 i번째 단어가 T-SQL `IF … IS NOT NULL DROP TABLE t`처럼 조건 바로 뒤의 문장 자리인지 본다.
func (s statementShape) branchBody(i int) bool {
	return wordAt(s.tokens, 0, "if") && (wordAt(s.tokens, i-1, "null") || symbolAt(s.tokens, i-1, ")") || wordAt(s.tokens, i-1, "begin"))
}

// opensSubquery는 i번째 SELECT가 괄호나 커서의 FOR, UNION·INTERSECT·EXCEPT [ALL] 바로 뒤인지 본다.
func (s statementShape) opensSubquery(i int) bool {
	return symbolAt(s.tokens, i-1, "(") || wordAt(s.tokens, i-1, "for") || s.followsSetOperator(i)
}

// followsSetOperator는 i번째 단어가 UNION·INTERSECT·EXCEPT [ALL|DISTINCT] 바로 뒤인지 본다.
func (s statementShape) followsSetOperator(i int) bool {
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
	end, seen := s.operands[k]
	if !seen {
		end.next, end.ok = s.readOperand(k)
		s.operands[k] = end
	}
	return end.next, end.ok
}

// readOperand는 operand의 답을 구한다.
func (s statementShape) readOperand(k int) (int, bool) {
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
	i := sort.SearchInts(s.ends, s.tokens[k].pos)
	if i == len(s.ends) {
		return len(s.tokens)
	}
	rest := s.tokens[k:]
	return k + sort.Search(len(rest), func(j int) bool { return rest[j].pos >= s.ends[i] })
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

// follows는 k에 관계 이름 뒤에 올 수 있는 것이 있는지 본다. 별칭 하나는 건너뛴다. `AS OF`는 별칭이 아니라 시점 조회다.
func (s statementShape) follows(k int) bool {
	if wordAt(s.tokens, k, "as") {
		if wordAt(s.tokens, k+1, "of") {
			return true
		}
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
	k := s.listEnd[i]
	return k < len(s.tokens) && !proseList(s.text[s.tokens[i].pos+len("select"):s.tokens[k].pos]) && s.fromClause(k+1)
}

// fromClause는 FROM 뒤 k에 하위 질의나 함수, 관계 이름이 문장으로 이어지는지 본다.
func (s statementShape) fromClause(k int) bool {
	if symbolAt(s.tokens, k, "(") || wordAt(s.tokens, k, "lateral") {
		return true
	}
	next, ok := s.operand(k)
	return ok && (symbolAt(s.tokens, next, "(") || s.follows(next))
}

// listWords는 고를 열이 글자뿐인 세 낱말 이상일 때도 SQL일 수 있게 하는 단어다(MySQL의 `sql_…` 말고).
var listWords = map[string]bool{
	"distinct": true, "all": true, "as": true, "top": true, "case": true, "null": true, "not": true, "and": true,
	"or": true, "is": true, "in": true, "like": true, "between": true,
}

// maxProseWords는 산문인지 보려고 읽는 낱말 수의 상한이다. 글자뿐인 낱말이 이만큼 이어지면 열 목록이 아니다. 상한이
// 없으면 FROM 하나를 함께 보는 SELECT마다 같은 낱말을 다시 읽는다.
const maxProseWords = 64

// proseList는 SELECT와 FROM 사이가 산문인지 본다: 비었거나(`select from the menu`), 관사가 있거나, 쉼표도 기호도 없는 세 낱말
// 이상이다(`select one item from`). 열 하나와 별칭은 두 낱말이다.
func proseList(list string) bool {
	count, article, listed := 0, false, false
	for word := range strings.FieldsSeq(list) {
		if strings.Trim(word, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_"+sqlHole) != "" {
			return false
		}
		word = strings.ToLower(word)
		article = article || (count == 0 && (word == "the" || word == "an"))
		listed = listed || listWords[word] || strings.HasPrefix(word, "sql_")
		if count++; count >= maxProseWords {
			break
		}
	}
	return count == 0 || article || (count > 2 && !listed)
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

// updates는 `UPDATE t [별칭] SET`이나 `UPDATE a JOIN b … SET`인지 본다. 조인이 아니면 SET 앞에 다른 절이 오지 않는다.
func (s statementShape) updates(i int) bool {
	k := i + 1
	if k >= len(s.tokens) || s.shape.statement[k] != s.shape.statement[i] {
		return false
	}
	set := s.nextSet[k]
	return set < len(s.tokens) && set > k && (s.nextClause[k] > set || s.nextJoin[k] < s.nextClause[k])
}

// deletes는 `DELETE FROM t`나, 지울 테이블을 앞에 적는 `DELETE t FROM … JOIN|WHERE`인지 본다.
func (s statementShape) deletes(i int) bool {
	from := s.nextFrom[i]
	if from >= len(s.tokens) {
		return false
	}
	next, ok := s.operand(from + 1)
	return ok && s.follows(next) && (from == i+1 || s.hasWord(next, "join") || s.hasWord(next, "where"))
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

// hasWord는 k부터 같은 문장 안에 짝 단어(pairedWords)가 있는지 본다.
func (s statementShape) hasWord(k int, word string) bool {
	if k >= len(s.tokens) {
		return false
	}
	at, ok := s.last[word][s.shape.statement[k]]
	return ok && at >= k
}
