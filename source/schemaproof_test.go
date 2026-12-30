// DB 호출로 증명된 SQL과 문장 모양으로 읽은 SQL에서 관계나 "못 봤다"는 기록을 잃지 않는지 보는 회귀 테스트.
package source

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// TestSchemaNamedConstants는 이름으로 DB 호출에 넘긴 상수를 모양과 상관없이 증명된 SQL로 읽는지 본다. 넘기지 않은 상수와
// 바인드 값은 증명되지 않는다.
func TestSchemaNamedConstants(t *testing.T) {
	doc := schemaDoc(t, map[string]string{
		"q/q.go": "package q\n\nconst Purge = \"truncate elsewhere\"\n\nconst Unused = \"truncate nowhere\"\n",
		"main.go": `package fixture

import (
	"database/sql"

	"example.com/fixture/q"
)

const report = "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM active_users(1)"
const purge = "truncate sessions"
const format = "truncate %s"
const alias = purge
const joined = "truncate " + "audits"
const bind = "truncate binds"
const help = "truncate help"

func run(db *sql.DB) {
	db.Query(report)
	db.Exec(purge, bind)
	db.Exec(format)
	db.Exec(alias)
	db.Exec(joined)
	db.Exec(q.Purge)
	println(help)
}
`}, Options{})
	assertRelations(t, doc, []string{"9 dynamic EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM active_users(1)", "10 sessions",
		"11 dynamic truncate %s", "13 audits", "19 sessions", "21 sessions", "22 audits", "23 elsewhere", "3 elsewhere"})
	for _, want := range []string{"unjoined-dynamic-relations: 1 table-valued", "skipped-sql-literals: 3 "} {
		if !slices.ContainsFunc(doc.Limitations, func(l string) bool { return strings.HasPrefix(l, want) }) {
			t.Errorf("limitations = %q, want %q", doc.Limitations, want)
		}
	}
}

// TestSchemaFormatVerbInSQL은 SQL 문자열 안의 %w를 오류 문구로 보지 않고, 인용 밖의 오류 서식은 여전히 버리는지 본다.
func TestSchemaFormatVerbInSQL(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": `package fixture

import (
	"database/sql"
	"fmt"
)

const info = "SELECT * FROM pragma_table_info('accounts') WHERE name LIKE '%widget%'"

func run(db *sql.DB, err error) error {
	db.Query(info)
	q := "SELECT * FROM users WHERE name LIKE '%widget%'"
	db.Query(q)
	r := "select strftime('%w', ts) from events"
	db.Query(r)
	return fmt.Errorf("select a file from disk: %w", err)
}
`}, Options{})
	assertRelations(t, doc, []string{"8 dynamic SELECT * FROM pragma_table_info('accounts') WHERE name LIKE '%widget%'",
		"12 users", "13 dynamic q", "14 events", "15 dynamic r"})
	for text, want := range map[string]bool{
		"delete from cart: %w": false, "delete from cart: %[1]w": false, "select a from t: %w": false,
		"select a from t where b like '%w'": true, "select a from t where b like '%[1]w'": true,
	} {
		if got := readsAsStatement(text); got != want {
			t.Errorf("readsAsStatement(%q) = %v, want %v", text, got, want)
		}
	}
}

// TestSchemaStatementShapes는 규칙 표에 없는 함수에 넘긴 SQL에서도 관계를 잃지 않는지 본다. 이어 붙인 식은 조각이 아니라 빈자리가
// 있는 한 문장으로 읽는다.
func TestSchemaStatementShapes(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": "package fixture\n\nfunc use(string) {}\n\nfunc run(t, w string) {\n" +
		strings.Join([]string{
			"\tuse(\"EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM users15 WHERE id = 1\")",
			"\tuse(\"SELECT * FROM users14 AS OF SYSTEM TIME '-1s'\")",
			"\tuse(\"INSERT INTO \" + t + \" (a) SELECT a FROM src07\")",
			"\tuse(\"with x as (select \" + w + \" from users18) select * from x\")",
			"\tuse(\"SELECT * FROM events_\" + t)",
			"\tuse(\"SELECT * FROM \" + t)",
			"\tuse(\"SELECT * FROM `\" + t + \"` WHERE id=1\")",
			"\tuse(\"DELETE FROM \" + t + \" WHERE id=1\")",
			"\tuse(\"SELECT \" + w + \" FROM users\")",
			"\tuse(\"cannot select \" + w + \" from the menu\")",
			"\tuse(\"update of \" + t + \" failed\")",
		}, "\n") + "\n}\n"}, Options{})
	assertRelations(t, doc, []string{"6 users15", "7 users14", "8 dynamic INSERT INTO", "8 src07", "9 users18",
		"10 dynamic SELECT * FROM events_", "11 dynamic SELECT * FROM", "12 dynamic SELECT * FROM `",
		"13 dynamic DELETE FROM", "14 users"})
}

// TestStatementShapeScales는 짝이 없는 동사가 되풀이되는 리터럴도 길이에 비례하는 시간에 판정하는지 본다. 앞 판은 이 입력마다
// 수십 초가 걸렸다(제곱).
func TestStatementShapeScales(t *testing.T) {
	const limit = 5 * time.Second
	for name, text := range map[string]string{
		"union select":        "x " + strings.Repeat("union select a ", 85000),
		"open subquery":       strings.Repeat("(select a ", 85000),
		"delete":              "if " + strings.Repeat("null delete x ", 85000),
		"update join":         "if " + strings.Repeat("null update a join b ", 60000),
		"union all":           strings.Repeat("SELECT 1 UNION ALL ", 60000) + "SELECT 1",
		"union all with FROM": strings.Repeat("SELECT 1 UNION ALL ", 60000) + "SELECT 1 FROM t",
		"explain":             strings.Repeat("explain ( ", 85000),
	} {
		start := time.Now()
		readsAsStatement(text)
		readSQL(text)
		if took := time.Since(start); took > limit {
			t.Errorf("%s: %d bytes took %v, want under %v", name, len(text), took, limit)
		}
	}
}
