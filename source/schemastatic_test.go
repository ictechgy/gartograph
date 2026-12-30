// schema가 없는 테이블·열을 정적 사실로 단정하지 않는지 보는 회귀 테스트 — SQL 어휘·문맥, 상수 접기, 수신자
// 해석, 모델 타입의 신원, 빌드 제약을 다룬다.
package source

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ictechgy/gartograph/internal/testutil"
)

// lexSQL은 첫 해석의 어휘만 본다.
func lexSQL(text string) []sqlToken {
	tokens, _, _ := lexSQLReadings(text)
	return tokens
}

// sqlRelations는 첫 해석의 관계 이름과 미해석 수를 본다.
func sqlRelations(text string) (relations []string, functions, placeholders int) {
	return tally(readRelations(lexSQL(text)))
}

// tally는 피연산자를 관계 이름과 종류별 미해석 수로 나눈다. 이어 붙인 값의 자리는 자리표시자와 함께 센다.
func tally(operands []sqlOperand) (relations []string, functions, placeholders int) {
	for _, o := range operands {
		switch o.kind {
		case operandFunction:
			functions++
		case operandPlaceholder, operandHole:
			placeholders++
		}
	}
	return relationNames(operands), functions, placeholders
}

// TestSQLUpdateContext는 문장이 아닌 UPDATE 뒤의 단어를 테이블로 읽지 않고, 같은 이름의 진짜 테이블은 읽는지 본다.
func TestSQLUpdateContext(t *testing.T) {
	cases := map[string][]string{
		"SELECT id FROM jobs WHERE done = false FOR UPDATE SKIP LOCKED":                       {"jobs"},
		"SELECT id FROM jobs FOR UPDATE NOWAIT":                                               {"jobs"},
		"SELECT j.id FROM jobs j FOR UPDATE OF j":                                             {"jobs"},
		"SELECT j.id FROM jobs j JOIN users u ON true FOR NO KEY UPDATE OF j, u":              {"jobs", "users"},
		"INSERT INTO counters (id, n) VALUES (1, 1) ON DUPLICATE KEY UPDATE n=VALUES(n), m=2": {"counters"},
		"INSERT INTO t (a) VALUES (1) ON CONFLICT (a) DO UPDATE SET a = 2":                    {"t"},
		"CREATE TABLE a (b int REFERENCES c ON UPDATE NO ACTION)":                             {"a"},
		"CREATE TRIGGER x AFTER INSERT OR UPDATE OF price ON items":                           nil,
		"CREATE TRIGGER x INSTEAD OF UPDATE ON items":                                         nil,
		"UPDATE skip SET a = 1; UPDATE nowait SET a = 1; UPDATE locked SET a=1":               {"skip", "nowait", "locked"},
		"SELECT * FROM a FOR UPDATE; UPDATE b SET x = 1":                                      {"a", "b"},
	}
	for sql, want := range cases {
		if got, _, _ := sqlRelations(sql); !slices.Equal(got, want) {
			t.Errorf("sqlRelations(%q) = %q, want %q", sql, got, want)
		}
	}
}

// TestSQLQuoting은 방언마다 다른 인용을 끝까지 읽는지 본다 — 짝을 잘못 맞추면 문자열 안의 산문이 테이블이 되고
// 진짜 테이블이 사라진다.
func TestSQLQuoting(t *testing.T) {
	cases := map[string][]string{
		`SELECT * FROM "my""table"`:                                               {`my"table`},
		"SELECT * FROM `my``table`":                                               {"my`table"},
		"SELECT * FROM [my]]table]":                                               {"my]table"},
		`SELECT "" FROM t`:                                                        {"t"},
		"SELECT[id]FROM[users]":                                                   {"users"},
		"SELECT tags[1], m[2][3] FROM posts":                                      {"posts"},
		"SELECT ARRAY[[1,2],[3,4]] FROM grid":                                     {"grid"},
		"SELECT a[b[1]] FROM nested JOIN [other]]t] ON true":                      {"nested", "other]t"},
		"SELECT ARRAY[1; SELECT * FROM [next one]":                                {"next one"},
		"SELECT $$copied from ghost$$ FROM t":                                     {"t"},
		"SELECT $q$it's from ghost $$ from ghost$q$ FROM t":                       {"t"},
		"SELECT $open FROM t":                                                     {"t"},
		"DO $$ BEGIN DELETE FROM old_rows; END$$; SELECT * FROM t":                {"old_rows", "t"},
		"DO LANGUAGE plpgsql $b$ BEGIN UPDATE u SET a = $$from g$$; END $b$":      {"u"},
		"CREATE FUNCTION f() RETURNS int AS $$ SELECT n FROM src $$ LANGUAGE sql": {"src"},
		`SELECT '\' AS sep, 'not from ghost' FROM real_t JOIN o ON true`:          {"real_t", "o"},
		`SELECT * FROM t WHERE a LIKE 'x\_%' ESCAPE '\'`:                          {"t"},
		`SELECT 'it\'s from ghost' FROM t`:                                        {"t"},
		`SELECT E'it\'s from ghost' FROM t`:                                       {"t"},
		`SELECT e'\'', E'a\' from ghost' FROM t`:                                  {"t"},
	}
	for sql, want := range cases {
		if got, _, _ := sqlRelations(sql); !slices.Equal(got, want) {
			t.Errorf("sqlRelations(%q) = %q, want %q", sql, got, want)
		}
	}
}

// TestSQLAmbiguousBackslash는 두 해석이 모두 닫히는데 관계가 다르면 공통 관계만 정적으로 남기는지 본다.
func TestSQLAmbiguousBackslash(t *testing.T) {
	operands, ambiguous := readSQL(`SELECT * FROM t WHERE a IN ('a\' FROM u ', 'b\'c')`)
	got := relationNames(operands)
	if !ambiguous || !slices.Equal(got, []string{"t"}) {
		t.Errorf("readSQL = %q, ambiguous %v; want only t and ambiguous", got, ambiguous)
	}
	if operands, ambiguous := readSQL(`SELECT 'it\'s', 'that\'s' FROM t`); ambiguous || !slices.Equal(relationNames(operands), []string{"t"}) {
		t.Errorf("same relations in both readings = %q, ambiguous %v; want t and not ambiguous", got, ambiguous)
	}
}

// schemaDoc은 파일 묶음을 모듈로 써서 schema 문서를 만든다.
func schemaDoc(t *testing.T, files map[string]string, opts Options) *BridgeFactsDocument {
	t.Helper()
	opts.Dir = testutil.WriteModule(t, files)
	doc, err := SchemaFacts(opts, time.Time{}, "test")
	if err != nil {
		t.Fatalf("SchemaFacts: %v", err)
	}
	return doc
}

// assertRelations는 사실을 `행 [dynamic ]채널[.열]`로 적어 순서대로 대조한다.
func assertRelations(t *testing.T, doc *BridgeFactsDocument, want []string) {
	t.Helper()
	var got []string
	for _, f := range doc.Facts {
		fact := f.(RelationFact)
		text := fact.Channel
		if fact.Dynamic {
			text = "dynamic " + text
		}
		if fact.Method != "" {
			text += "." + fact.Method
		}
		got = append(got, fmt.Sprintf("%d %s", fact.Location.Line, text))
	}
	if !slices.Equal(got, want) {
		t.Errorf("relations mismatch\n got: %s\nwant: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
}

// TestSchemaConstantSQL은 상수 SQL을 완성된 값으로 한 번만 읽고 dynamic으로 세지 않는지 본다.
func TestSchemaConstantSQL(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": `package fixture

import "database/sql"

const table = "orders"
const byID = "SELECT * FROM named"
const joined = "SELECT * FROM jo" +
	"ined"

func run(db *sql.DB, suffix string) {
	db.Query("SELECT * FROM us" + "ers")
	db.Query("SELECT * FR" + "OM split")
	db.Query("SELECT * FROM " + table)
	db.Query(byID)
	db.Query((joined))
	db.Query("SELECT * FROM kept WHERE a = " + suffix)
	db.Query("SELECT * FROM unnest($1)" + " x")
}
`}, Options{})
	assertRelations(t, doc, []string{
		"6 named", "7 joined",
		"11 users", "12 split", "13 orders", "14 named", "15 joined",
		`16 dynamic "SELECT * FROM kept WHERE a = " + suffix`, "16 kept",
		"17 dynamic SELECT * FROM unnest($1) x",
	})
	want := []string{
		"unjoined-dynamic-relations: 1 table-valued SQL function operand(s) have unmodeled relation dependencies",
		"unjoined-dynamic-relations: 1 SQL argument(s) were not literals; their relations are uncounted",
	}
	if !slices.Equal(doc.Limitations, want) {
		t.Errorf("limitations = %q, want %q", doc.Limitations, want)
	}
}

// TestSchemaReceivers는 준비된 문장의 바인드 값을 SQL로 보지 않고, 승격·별칭·인터페이스·메서드 표현식으로 부른
// 동적 SQL은 놓치지 않는지 본다.
func TestSchemaReceivers(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": `package fixture

import (
	"context"
	"database/sql"
)

type wrapped struct{ *sql.DB }
type alias = *sql.Tx
type dbtx interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...interface{}) (sql.Result, error)
}
type bound interface{ Query(args ...any) (*sql.Rows, error) }
type search interface{ Query(text string) ([]string, error) }

func run(ctx context.Context, q, id string, st *sql.Stmt, w wrapped, tx alias, d dbtx, b bound, s search, raw *sql.DB) {
	st.Query(id)
	st.QueryRowContext(ctx, id)
	st.Exec(id)
	w.Query(q)
	tx.Exec(q)
	d.QueryContext(ctx, q)
	d.ExecContext(ctx, "DELETE FROM literal")
	b.Query(id)
	s.Query(q)
	(*sql.DB).Query(raw, q)
}
`}, Options{})
	assertRelations(t, doc, []string{
		"21 dynamic q", "22 dynamic q", "23 dynamic q", "24 literal", "27 dynamic q",
	})
}

// TestSchemaStatementBinds는 준비된 문장에 넘긴 값이 SQL처럼 보여도 관계로 읽지 않고, 진짜 SQL 인자와 값 자리 안의
// 중첩 호출은 읽는지 본다.
func TestSchemaStatementBinds(t *testing.T) {
	doc := schemaDoc(t, map[string]string{"main.go": `package fixture

import (
	"context"
	"database/sql"
)

func id(rows *sql.Rows, err error) string { return "" }

func run(ctx context.Context, db *sql.DB, st *sql.Stmt, q string) {
	st.Query("SELECT * FROM bind_only")
	st.QueryContext(ctx, "SELECT * FROM bind_only")
	st.QueryRow("SELECT * FROM bind_only")
	st.QueryRowContext(ctx, "SELECT * FROM bind_only")
	st.Exec("SELECT * FROM bind_only", "DELETE FROM bind_only")
	st.ExecContext(ctx, "DELETE FROM bind_only")
	(*sql.Stmt).Query(st, "SELECT * FROM bind_only")
	prepared, _ := db.Prepare("SELECT * FROM prepared")
	prepared.Query(id(db.Query("SELECT * FROM nested")))
	st.Query(db.QueryRow("SELECT * FROM nested_users").Err() == nil)
	st.Query(db.QueryRow(q).Err() == nil)
	st.Query([]any{"SELECT * FROM bind_only", id(db.Query("SELECT * FROM in_slice"))}...)
	st.Query("SELECT * FROM bind_only " + id(nil, nil))
	db.Query("SELECT * FROM texts WHERE body = ?", "SELECT * FROM bind_only")
	st.Query(sql.Named("body", "SELECT * FROM bind_named"))
	st.Query([]any{"SELECT * FROM bind_slice"}[:]...)
	st.Query(append([]any{"SELECT * FROM bind_slice"}, "SELECT * FROM bind_appended")...)
	st.Query(sql.Named("body", db.QueryRow("SELECT * FROM in_named").Err() == nil))
	db.Query("SELECT * FROM named", sql.Named("body", "SELECT * FROM bind_named"))
	st.Query([]string{"SELECT * FROM bind_index"}[0])
	st.Query([]string{id(db.Query("SELECT * FROM in_index"))}[len(id(db.Query("SELECT * FROM in_key")))])
}
`}, Options{})
	assertRelations(t, doc, []string{"18 prepared", "19 nested", "20 nested_users", "21 dynamic q", "22 in_slice", "24 texts", "28 in_named", "29 named", "31 in_index", "31 in_key"})
}

// gormFiles는 gorm 스텁을 붙인 모듈이다.
func gormFiles(files map[string]string) map[string]string {
	out := map[string]string{
		"go.mod":           "module example.com/fixture\n\ngo 1.27\n\nrequire gorm.io/gorm v0.0.0\n\nreplace gorm.io/gorm => ./gormstub\n",
		"gormstub/go.mod":  "module gorm.io/gorm\n\ngo 1.27\n",
		"gormstub/gorm.go": "package gorm\n\ntype DB struct{}\n\nfunc (d *DB) Table(name string) *DB { return d }\nfunc (d *DB) Model(v any) *DB { return d }\nfunc (d *DB) AutoMigrate(v ...any) error { return nil }\n",
	}
	for name, body := range files {
		out[name] = body
	}
	return out
}

// TestSchemaModelIdentity는 테이블을 타입 객체로 붙이는지 본다 — 지역 구조체·다른 패키지의 같은 이름은 섞이지 않고,
// 제네릭·별칭·다른 패키지·임베드 모델은 풀린다.
func TestSchemaModelIdentity(t *testing.T) {
	doc := schemaDoc(t, gormFiles(map[string]string{
		"a/a.go": `package a

const usersTable = "users"

type User struct {
	ID   int    ` + "`db:\"id\"`" + `
	Name string ` + "`sql:\"type:varchar(100);unique\"`" + `
	Mail string ` + "`sql:\"mail\"`" + `
}

func (User) TableName() string { return usersTable }

type Page[T any] struct {
	Items []T ` + "`db:\"items\"`" + `
}

func (*Page[T]) TableName() string { return "pages" }

type Pair[K, V any] struct{ Key K }

func (Pair[K, V]) TableName() string { return "pairs" }
`,
		"b/b.go": `package b

import (
	"example.com/fixture/a"
	"gorm.io/gorm"
)

type Alias = a.User
type Admin struct{ a.User }
type User struct{ ID int }

const widgets = "widgets"

func run(db *gorm.DB, u *a.User, models []any) {
	type User struct {
		Temp string ` + "`db:\"scratch\"`" + `
	}
	db.Model(&User{})
	db.Model(&Alias{})
	db.Model(Admin{})
	db.Model(u)
	db.Model([]*a.User{})
	db.Model(&a.Page[int]{})
	db.AutoMigrate(&a.User{}, &a.Page[string]{}, new(a.Pair[int, string]))
	db.AutoMigrate(models...)
	db.Table(widgets)
}
`}), Options{})
	assertRelations(t, doc, []string{
		"6 users.id", "8 users.mail", "11 users", "14 pages.items", "17 pages", "21 pairs",
		"18 dynamic &User{}", "19 users", "20 users", "21 users", "22 users", "23 pages",
		"24 users", "24 pages", "24 pairs", "25 dynamic models", "26 widgets",
	})
	for _, want := range []string{
		"unattributed-column-tags: 1 struct tag(s) named a column without a TableName binding",
		"unresolved-model-types: 2 gorm model argument(s) had no TableName binding",
	} {
		if !slices.Contains(doc.Limitations, want) {
			t.Errorf("limitations = %q, want %q", doc.Limitations, want)
		}
	}
}

// TestSchemaBuildConstraints는 제외된 파일을 한계로 세고, 태그·플랫폼을 주면 읽는지 본다.
func TestSchemaBuildConstraints(t *testing.T) {
	files := map[string]string{
		"main.go":  "package fixture\n",
		"pg.go":    "//go:build pgsql\n\npackage fixture\n\nconst q = \"SELECT * FROM only_pg\"\n",
		"plan9.go": "//go:build plan9 && arm\n\npackage fixture\n\nconst p = \"SELECT * FROM only_plan9\"\n",
	}
	count := func(n int) string {
		return fmt.Sprintf("unparsed-sources: %d source files were excluded by build constraints (use --tags for custom tags or "+
			"--goos/--goarch for platform-specific files to include); relation uses there are uncounted", n)
	}
	doc := schemaDoc(t, files, Options{})
	assertRelations(t, doc, nil)
	if !slices.Equal(doc.Limitations, []string{count(2)}) {
		t.Errorf("limitations = %q, want %q", doc.Limitations, count(2))
	}
	doc = schemaDoc(t, files, Options{Tags: "pgsql"})
	assertRelations(t, doc, []string{"5 only_pg"})
	doc = schemaDoc(t, files, Options{Tags: "pgsql", GOOS: "plan9", GOARCH: "arm"})
	assertRelations(t, doc, []string{"5 only_pg", "5 only_plan9"})
	if len(doc.Limitations) != 0 {
		t.Errorf("limitations = %q, want none", doc.Limitations)
	}
}

// TestSchemaDotDotDirectory는 `..`으로 시작하는 이름의 디렉터리가 모듈 밖으로 취급되지 않는지 본다.
func TestSchemaDotDotDirectory(t *testing.T) {
	doc := schemaDoc(t, map[string]string{
		"main.go":     "package fixture\n\nimport _ \"example.com/fixture/..db\"\n",
		"..db/sql.go": "package db\n\nconst Q = \"SELECT * FROM hidden\"\n",
	}, Options{})
	assertRelations(t, doc, []string{"3 hidden"})
}
