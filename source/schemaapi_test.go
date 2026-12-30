// 관계를 다 읽지 못하는 DB API를 "못 봤다"고 말하는지 보는 회귀 테스트. 네트워크 없이 돌도록 시그니처만 같은 스텁을 쓴다.
package source

import (
	"slices"
	"strings"
	"testing"
)

// dbStubs는 DB 패키지들의 스텁 모듈이다. 키는 모듈 경로, 값은 모듈 안의 파일이다.
var dbStubs = map[string]map[string]string{
	"github.com/jackc/pgx/v5": {
		"pgx.go": `package pgx

import (
	"context"

	"github.com/jackc/pgx/v5/pgconn"
)

type Rows interface{ Close() }
type Row interface{ Scan(dest ...any) error }
type Identifier []string

func (Identifier) Sanitize() string { return "" }

type Conn struct{}

func (*Conn) Query(ctx context.Context, sql string, args ...any) (Rows, error)               { return nil, nil }
func (*Conn) QueryRow(ctx context.Context, sql string, args ...any) Row                      { return nil }
func (*Conn) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)   { return pgconn.CommandTag{}, nil }
func (*Conn) CopyFrom(ctx context.Context, table Identifier, columns []string) (int64, error) { return 0, nil }
func (*Conn) Ping(ctx context.Context) error                                                 { return nil }

type Batch struct{}

func (*Batch) Queue(query string, args ...any) {}
`,
		"pgconn/pgconn.go": "package pgconn\n\ntype CommandTag struct{}\n",
	},
	"github.com/jmoiron/sqlx": {"sqlx.go": `package sqlx

import "database/sql"

type Rows struct{ *sql.Rows }
type DB struct{ *sql.DB }

type Queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	Queryx(query string, args ...any) (*Rows, error)
}

func Select(q Queryer, dest any, query string, args ...any) error { return nil }
func In(query string, args ...any) (string, []any, error)         { return query, args, nil }
`},
	"gorm.io/gorm": {"gorm.go": `package gorm

type DB struct{ Error error }

func (db *DB) Table(name string, args ...any) *DB        { return db }
func (db *DB) Model(value any) *DB                       { return db }
func (db *DB) Raw(sql string, values ...any) *DB         { return db }
func (db *DB) Where(query any, args ...any) *DB          { return db }
func (db *DB) Joins(query string, args ...any) *DB       { return db }
func (db *DB) Preload(query string, args ...any) *DB     { return db }
func (db *DB) Find(dest any, conds ...any) *DB           { return db }
func (db *DB) Create(value any) *DB                      { return db }
func (db *DB) Count(count *int64) *DB                    { return db }
func (db *DB) Scan(dest any) *DB                         { return db }
`},
	"github.com/uptrace/bun": {"bun.go": `package bun

import "context"

type DB struct{}
type SelectQuery struct{}

func (db *DB) NewSelect() *SelectQuery                               { return nil }
func (q *SelectQuery) Model(model any) *SelectQuery                  { return q }
func (q *SelectQuery) Scan(ctx context.Context, dest ...any) error   { return nil }
`},
	"entgo.io/ent": {"dialect/sql/sqlgraph/graph.go": `package sqlgraph

import "context"

type QuerySpec struct{}

func QueryNodes(ctx context.Context, drv any, spec *QuerySpec) error { return nil }
func NewStep() *QuerySpec                                            { return nil }
`},
}

// withDBStubs는 main.go와 스텁 모듈들로 된 fixture다.
func withDBStubs(main string, paths ...string) map[string]string {
	files := map[string]string{"main.go": main}
	mod := "module example.com/fixture\n\ngo 1.27\n"
	for _, path := range paths {
		version, dir := "v0.0.0", "stub"+strings.NewReplacer("/", "", ".", "").Replace(path)
		if strings.HasSuffix(path, "/v5") {
			version = "v5.0.0"
		}
		mod += "\nrequire " + path + " " + version + "\nreplace " + path + " => ./" + dir + "\n"
		files[dir+"/go.mod"] = "module " + path + "\n\ngo 1.27\n"
		for name, body := range dbStubs[path] {
			files[dir+"/"+name] = body
		}
	}
	files["go.mod"] = mod
	return files
}

// assertUnread는 관계를 읽지 못한 DB 호출 수의 한계를 본다(0이면 없어야 한다).
func assertUnread(t *testing.T, doc *BridgeFactsDocument, want string) {
	t.Helper()
	i := slices.IndexFunc(doc.Limitations, func(l string) bool { return strings.Contains(l, "run SQL that is not in their arguments") })
	if want == "" {
		if i >= 0 {
			t.Errorf("limitation %q, want none", doc.Limitations[i])
		}
		return
	}
	if i < 0 || !strings.HasPrefix(doc.Limitations[i], "unjoined-dynamic-relations: "+want+" database call(s)") {
		t.Errorf("limitations = %q, want %s unread database call(s)", doc.Limitations, want)
	}
}

// TestSchemaPgx는 pgx 호출의 SQL을 인자로 읽고, 이름을 모르면 dynamic으로 남기는지 본다. sqlc의 DBTX처럼 연결을 받는
// 인터페이스도 같고, 결과가 다른 같은 이름의 메서드는 DB 호출이 아니다.
func TestSchemaPgx(t *testing.T) {
	doc := schemaDoc(t, withDBStubs(`package fixture

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DBTX interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type shell interface {
	Exec(context.Context, string, ...any) (int, error)
}

func run(ctx context.Context, c *pgx.Conn, d DBTX, s shell, table string) {
	q := "SELECT * FROM " + table
	c.Query(ctx, q)
	c.Exec(ctx, "DELETE FROM "+pgx.Identifier{table}.Sanitize())
	c.QueryRow(ctx, "truncate sessions", "select a from bind")
	d.Exec(ctx, "truncate audits")
	new(pgx.Batch).Queue("truncate queued")
	c.CopyFrom(ctx, pgx.Identifier{"copied"}, nil)
	c.Ping(ctx)
	s.Exec(ctx, "truncate disk")
}
`, "github.com/jackc/pgx/v5"), Options{})
	assertRelations(t, doc, []string{
		"19 dynamic SELECT * FROM", "20 dynamic q", `21 dynamic "DELETE FROM " + pgx.Identifier{table}.Sanitize()`,
		"22 sessions", "23 audits", "24 queued",
		`25 dynamic c.CopyFrom(ctx, pgx.Identifier{"copied"}, nil)`,
	})
	assertUnread(t, doc, "1")
}

// TestSchemaSqlxFunctions는 sqlx의 패키지 함수와 인터페이스로 부른 SQL을 읽는지 본다. SQL을 고치기만 하는 In은 실행이 아니다.
func TestSchemaSqlxFunctions(t *testing.T) {
	doc := schemaDoc(t, withDBStubs(`package fixture

import "github.com/jmoiron/sqlx"

func run(q sqlx.Queryer, s string) {
	sqlx.Select(q, nil, s)
	sqlx.Select(q, nil, "truncate sessions", "select a from bind")
	q.Queryx(s)
	f := sqlx.Select
	f(q, nil, "truncate audits")
	sqlx.In("truncate nothing")
}
`, "github.com/jmoiron/sqlx"), Options{})
	assertRelations(t, doc, []string{"6 dynamic s", "7 sessions", "8 dynamic s", "10 audits"})
	assertUnread(t, doc, "")
}

// TestSchemaGormDestinations는 gorm이 인자의 타입에서 정하는 테이블을 모델에 붙이고, 모르면 dynamic으로 남기는지 본다. 앞에서
// 테이블을 정한 사슬은 한 번만 센다.
func TestSchemaGormDestinations(t *testing.T) {
	doc := schemaDoc(t, withDBStubs(`package fixture

import "gorm.io/gorm"

type User struct{}

func (User) TableName() string { return "users" }

type Order struct{}

func run(db *gorm.DB, n *int64) {
	var users []User
	var orders []Order
	db.Find(&users)
	db.Create(&Order{})
	db.Joins("LEFT JOIN emails ON emails.user_id = users.id").Find(&users)
	db.Joins("Company").Find(&users)
	db.Preload("Orders").Find(&users)
	db.Table("widgets").Find(&orders)
	db.Model(&User{}).Where("id = 1").Count(n)
	db.Raw("truncate raw").Scan(&orders)
	db.Count(n)
	db.Where("id = 1")
}
`, "gorm.io/gorm"), Options{})
	assertRelations(t, doc, []string{
		"7 users", "14 users", "15 dynamic &Order{}", "16 emails", "16 users",
		`17 dynamic db.Joins("Company")`, "17 users", `18 dynamic db.Preload("Orders")`, "18 users",
		"19 widgets", "20 users", "21 raw", "22 dynamic db.Count(n)",
	})
	assertUnread(t, doc, "3")
}

// TestSchemaQueryBuilders는 SQL을 만들어 실행하는 라이브러리의 호출을 dynamic으로 남기고, 만들기만 한 질의는 세지 않는지 본다.
func TestSchemaQueryBuilders(t *testing.T) {
	doc := schemaDoc(t, withDBStubs(`package fixture

import (
	"context"

	"entgo.io/ent/dialect/sql/sqlgraph"
	"github.com/uptrace/bun"
)

func run(ctx context.Context, db *bun.DB) {
	db.NewSelect().Model(nil).Scan(ctx)
	db.NewSelect().Model(nil)
	sqlgraph.QueryNodes(ctx, nil, sqlgraph.NewStep())
}
`, "github.com/uptrace/bun", "entgo.io/ent"), Options{})
	assertRelations(t, doc, []string{
		"11 dynamic db.NewSelect().Model(nil).Scan(ctx)", "13 dynamic sqlgraph.QueryNodes(ctx, nil, sqlgraph.NewStep())"})
	assertUnread(t, doc, "2")
}
