// 산문을 테이블로 읽지 않고, 별칭·이어 붙인 이름·함수 값으로 부른 SQL을 놓치거나 지어내지 않는지 보는 회귀 테스트.
package source

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestSQLAliasedLists는 별칭이 있는 쉼표 목록의 뒤쪽 테이블을 읽고, 별칭이 아닌 단어 뒤의 쉼표는 목록으로 보지 않는지 본다.
func TestSQLAliasedLists(t *testing.T) {
	for sql, want := range map[string][]string{
		"SELECT * FROM users u, orders o WHERE u.id = o.uid":       {"users", "orders"},
		"SELECT * FROM users AS u, orders AS o, items":             {"users", "orders", "items"},
		"SELECT * FROM s.users u, s.orders \"o\", items i":         {"s.users", "s.orders", "items"},
		"UPDATE f2 a, f3 b SET a.x = b.x":                          {"f2", "f3"},
		"DELETE FROM a USING x":                                    {"a"},
		"SELECT * FROM a JOIN b x, c":                              {"a", "b", "c"},
		"SELECT * FROM (SELECT id FROM inner_t) x, orders o":       {"orders", "inner_t"},
		"SELECT * FROM a1, b1":                                     {"a1", "b1"},
		"INSERT INTO t SELECT 1, name FROM src":                    {"t", "src"},
		"CREATE TABLE t AS SELECT 1, name FROM src":                {"t", "src"},
		"ALTER TABLE t AUTO_INCREMENT=5, COMMENT='x'":              {"t"},
		"SELECT * FROM t LIMIT 5, 10":                              {"t"},
		"SELECT (SELECT max(id) FROM users u), name FROM orders o": {"users", "orders"},
		"SELECT a FROM t ORDER BY 1, name":                         {"t"},
	} {
		if got, _, _ := sqlRelations(sql); !slices.Equal(got, want) {
			t.Errorf("sqlRelations(%q) = %q, want %q", sql, got, want)
		}
	}
	if got, functions, _ := sqlRelations("SELECT * FROM f(1) AS p(a, b), users"); functions != 1 || !slices.Equal(got, []string{"users"}) {
		t.Errorf("a function alias with columns must not end the list: %q, functions %d", got, functions)
	}
}

// TestSQLPartialNames는 실행 때 이어지는 이름의 앞부분을 테이블로 확정하지 않는지 본다.
func TestSQLPartialNames(t *testing.T) {
	for _, tc := range []struct {
		sql          string
		open         bool
		want         []string
		placeholders int
	}{
		{"SELECT * FROM logs_%s", false, nil, 1},
		{"SELECT * FROM public.logs_%d WHERE id = 1", false, nil, 1},
		{`SELECT * FROM "logs_%s"`, false, nil, 1},
		{"SELECT * FROM `%s`", false, nil, 1},
		{"SELECT * FROM logs_{{.Year}} JOIN users ON true", false, []string{"users"}, 1},
		{"SELECT * FROM events_", true, nil, 1},
		{"SELECT * FROM a, public.", true, []string{"a"}, 1},
		{`SELECT * FROM "events_`, true, nil, 1},
		{"SELECT * FROM events_", false, []string{"events_"}, 0},
		{"SELECT * FROM events WHERE id = ", true, []string{"events"}, 0},
		{"SELECT * FROM events ", true, []string{"events"}, 0},
		{"SELECT * FROM events WHERE kind", true, []string{"events"}, 0},
		{"SELECT * FROM events WHERE a % 2 = 0", false, []string{"events"}, 0},
	} {
		sql := tc.sql
		if tc.open {
			sql += sqlHole
		}
		operands, _ := readSQL(sql)
		got, _, placeholders := tally(operands)
		if !slices.Equal(got, tc.want) || placeholders != tc.placeholders {
			t.Errorf("readSQL(%q, %v) = %q, placeholders %d; want %q, %d", tc.sql, tc.open, got, placeholders, tc.want, tc.placeholders)
		}
	}
}

// TestLooksLikeSQL은 흔한 오류 문구와 도움말을 버리고, 소문자·방언·조각 SQL은 남기는지 본다.
func TestLooksLikeSQL(t *testing.T) {
	for _, text := range []string{
		"failed to update profile", "cannot delete item from cart", "update profile", "update the cache from the database",
		"create zip from directory", "Mmap of %s for UUID update failed, %v", "select one single item from options",
		"select the entry from history", "select from the menu", "delete item from cart", "insert into cache failed",
		"delete from cart: %w", "drop table failed: %v", "create table failed: %v", "alter table: %v", "truncate failed",
		"delete old rows from users. Then retry", "replace a with b from c", "update user profile to set a flag",
		"select a file from disk: %v", "with a grain of salt delete from it", "merge into main", "create view from template",
	} {
		if readsAsStatement(text) {
			t.Errorf("prose %q must not read as SQL", text)
		}
	}
	for _, text := range []string{
		"select id from users", "select * from users", "SELECT id, name FROM users u, orders o", "select u.id uid from users u",
		"select distinct a b from t", "-- name: Get\nselect id from users where id = $1", "(SELECT a FROM t) UNION (SELECT b FROM u)",
		"insert into users (id) values ($1)", "INSERT INTO users", "insert or ignore into users values (1)", "replace into t values (1)",
		"MERGE INTO t USING s ON (1=1)", "update users set a = 1", "UPDATE users AS u SET a = 1", "update a join b on a.id=b.id set a.x=1",
		"UPDATE %s SET a = 1", "delete from users", "delete from users where id = ?", "DELETE a FROM a JOIN b ON true",
		"create table if not exists t (id int)", "CREATE TEMPORARY TABLE t AS SELECT 1", "alter table t add column x int",
		"drop table if exists t cascade", "drop table a, b", "TRUNCATE users", "truncate table users",
		"with x as (select 1) select * from x join y on true", "explain analyze select * from t", "begin; update t set a = 1; commit",
		"DO $$ BEGIN DELETE FROM old_rows; END$$", "CREATE VIEW v AS SELECT * FROM t",
		"CREATE FUNCTION f() RETURNS int AS $$ SELECT n FROM src $$", "CREATE TRIGGER x AFTER INSERT ON t BEGIN DELETE FROM u; END",
		"IF OBJECT_ID('t') IS NOT NULL DROP TABLE t", " AND id IN (SELECT user_id FROM orders)", " UNION ALL SELECT id FROM b",
		"SELECT * FROM {{.Table}} WHERE id = 1", "SELECT * FROM %s.users WHERE id = 1", "SELECT * FROM ", "SELECT * FROM users %s",
		"DECLARE c CURSOR FOR SELECT id FROM t", "SELECT * FROM LATERAL f(x)", "SELECT EXTRACT(YEAR FROM d) FROM t",
	} {
		if !readsAsStatement(text) {
			t.Errorf("SQL %q must read as a statement", text)
		}
	}
}

// TestSchemaProse는 산문 리터럴을 사실로 내지 않고 센 수를 한계로 알리며, DB 인자는 모양을 묻지 않는지 본다.
func TestSchemaProse(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": `package fixture

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var errProfile = errors.New("failed to update profile")

func run(db *sql.DB, id string) {
	fmt.Println("cannot delete item from cart")
	fmt.Println("nothing to update")
	q := "select id from users"
	db.Query(q)
	db.Exec("truncate sessions")
	db.Exec(fmt.Sprintf("truncate audits; -- %s", id))
	db.Exec(strings.TrimSpace("truncate trimmed"))
}
`}, Options{})
	assertRelations(t, doc, []string{
		"15 users", "16 dynamic q", "17 sessions",
		`18 dynamic fmt.Sprintf("truncate audits; -- %s", id)`, "18 audits",
		`19 dynamic strings.TrimSpace("truncate trimmed")`, "19 trimmed",
	})
	want := "skipped-sql-literals: 2 string literal(s)"
	if !slices.ContainsFunc(doc.Limitations, func(l string) bool { return strings.HasPrefix(l, want) }) {
		t.Errorf("limitations = %q, want %q", doc.Limitations, want)
	}
}

// TestSchemaConcatenation은 변수를 이어 붙인 문자열에서 끊긴 이름만 버리고, 다 적힌 이름과 조각에 걸친 이름은 읽는지 본다.
func TestSchemaConcatenation(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": `package fixture

import "database/sql"

const prefix = "SELECT * FROM "

func run(db *sql.DB, y string) {
	db.Query("SELECT * FROM events_" + y)
	db.Query("SELECT * FROM kept WHERE id = " + y + " AND 1 = 1")
	db.Query(y + "SELECT * FROM us" + "ers WHERE 1 = 1")
	db.Query(prefix + "logs_" + y)
	db.Query("SELECT * FROM a_" + pick(db.QueryRow("SELECT * FROM nested")) + "_b JOIN c ON true")
	q := "SELECT * FROM parts_" + y
	_ = q
	st, _ := db.Prepare("SELECT 1")
	st.Query("SELECT * FROM bind " + y)
}

func pick(*sql.Row) string { return "" }
`}, Options{})
	assertRelations(t, doc, []string{
		`8 dynamic "SELECT * FROM events_" + y`,
		`9 dynamic "SELECT * FROM kept WHERE id = " + y + " AND 1 = 1"`, "9 kept",
		`10 dynamic y + "SELECT * FROM us" + "ers WHERE 1 = 1"`, "10 users",
		`11 dynamic prefix + "logs_" + y`,
		`12 dynamic "SELECT * FROM a_" + pick(db.QueryRow("SELECT * FROM nested")) + "_b JOIN c ON true"`, "12 nested", "12 c",
		"13 dynamic SELECT * FROM parts_",
	})
}

// TestSchemaMethodValues는 함수 값에 담아 부른 DB 메서드의 SQL과 바인드를 자리대로 읽고, 다른 곳에 넘긴 메서드는 dynamic
// 사실과 한계로 남기는지 본다.
func TestSchemaMethodValues(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": `package fixture

import "database/sql"

var shared *sql.DB
var package1 = shared.Query

type other struct{}

func (other) Query(string) {}

func use(any) {}

func run(db *sql.DB, y string) {
	f := db.Query
	f(y)
	f("SELECT * FROM literal WHERE a = ?", "SELECT * FROM bind")
	g := (*sql.DB).Exec
	g(db, y)
	package1(y)
	o := other{}.Query
	o(y)
	use(other{}.Query)
	use(db.Query)
	h := db.Exec
	use(h)
	db.Query(y)
}
`}, Options{})
	assertRelations(t, doc, []string{
		"16 dynamic y", "17 literal", "19 dynamic y", "20 dynamic y", "24 dynamic db.Query", "26 dynamic h", "27 dynamic y",
	})
	want := []string{
		"unjoined-dynamic-relations: 4 SQL argument(s) were not literals; their relations are uncounted",
		"unjoined-dynamic-relations: 2 database method value(s) are passed on instead of called; the SQL they run is uncounted",
	}
	if !slices.Equal(doc.Limitations, want) {
		t.Errorf("limitations = %q, want %q", doc.Limitations, want)
	}
}

// TestDollarQuoteScales는 닫히지 않은 달러 인용 표식이 늘어선 입력이 선형으로 끝나고, 표식의 짝은 그대로인지 본다.
func TestDollarQuoteScales(t *testing.T) {
	var b strings.Builder
	b.WriteString("SELECT * FROM t WHERE a = ")
	for i := range 200_000 {
		fmt.Fprintf(&b, "$t%d$ ", i)
	}
	start := time.Now()
	got, _, _ := sqlRelations(b.String())
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("200,000 unclosed tags took %v", elapsed)
	}
	if !slices.Equal(got, []string{"t"}) {
		t.Errorf("relations = %q, want t", got)
	}
	for sql, want := range map[string][]string{
		"SELECT $a$ from ghost $b$ from ghost $a$ FROM t":            {"t"},
		"SELECT $a$x$a$, $a$ from ghost $a$ FROM t":                  {"t"},
		"SELECT $a$ FROM t":                                          {"t"},
		"DO $x$ BEGIN DELETE FROM u; END $x$; SELECT $x$ $x$ FROM t": {"u", "t"},
	} {
		if got, _, _ := sqlRelations(sql); !slices.Equal(got, want) {
			t.Errorf("sqlRelations(%q) = %q, want %q", sql, got, want)
		}
	}
}
