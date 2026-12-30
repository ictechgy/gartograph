// 관계를 다 읽지 못하는 DB 접근 API와, 메서드가 어떤 규칙에 드는지의 판정.
//
// 관계를 읽지 못하는 호출도 "못 봤다"고 말해야 한다. isthmus는 dynamic 사실이 하나도 없으면 쓰이는 테이블을 확정 미사용으로
// 보고한다. 그래서 알려진 패키지의 실행 호출은 규칙이 없으면 argUnread로 올려 호출마다 dynamic 사실을 낸다. 시그니처의 근거는
// pgx v4.18·v5.14, sqlx 1.4, gorm 1.31(v1은 1.9), bun 1.3, ent 0.14의 소스다.
package source

import (
	"go/ast"
	"go/types"
	"regexp"
	"strings"

	"golang.org/x/tools/go/packages"
)

// dbAPI는 규칙이 같은 메서드 묶음이다. owners가 비면 패키지 함수다.
type dbAPI struct {
	pkg, owners, names string
	rule               sqlMethodRule
}

// dbAPIs는 dbMethods에 더하는 규칙이다. 패키지 경로는 dbPackage가 정리한 꼴이다.
var dbAPIs = []dbAPI{
	{pgxPath, "Conn Tx", "Query QueryRow QueryFunc Exec", sqlMethodRule{1, argSQL}},
	{pgxPath, "Conn Tx", "Prepare", sqlMethodRule{2, argSQL}},
	{pgxPath, "Conn Tx", "CopyFrom", sqlMethodRule{0, argUnread}},
	{pgxPath, "Batch", "Queue", sqlMethodRule{0, argSQL}},
	{pgxPath + "/pgxpool", "Pool Conn Tx", "Query QueryRow QueryFunc Exec", sqlMethodRule{1, argSQL}},
	{pgxPath + "/pgxpool", "Tx", "Prepare", sqlMethodRule{2, argSQL}},
	{pgxPath + "/pgxpool", "Pool Conn Tx", "CopyFrom", sqlMethodRule{0, argUnread}},
	{pgxPath + "/pgconn", "PgConn", "Exec ExecParams", sqlMethodRule{1, argSQL}},
	{pgxPath + "/pgconn", "PgConn", "Prepare", sqlMethodRule{2, argSQL}},
	{pgxPath + "/pgconn", "PgConn", "CopyFrom CopyTo", sqlMethodRule{0, argUnread}},
	{pgxPath + "/pgconn", "Batch", "ExecParams", sqlMethodRule{0, argSQL}},
	{pgxPath + "/pgconn", "Pipeline", "SendQueryParams", sqlMethodRule{0, argSQL}},
	{pgxPath + "/pgconn", "Pipeline", "SendPrepare", sqlMethodRule{1, argSQL}},

	{sqlxPath, "", "NamedQuery NamedExec MustExec Preparex", sqlMethodRule{1, argSQL}},
	{sqlxPath, "", "Select Get NamedQueryContext NamedExecContext MustExecContext PreparexContext", sqlMethodRule{2, argSQL}},
	{sqlxPath, "", "SelectContext GetContext", sqlMethodRule{3, argSQL}},
	{sqlxPath, "", "LoadFile LoadFileContext", sqlMethodRule{0, argUnread}},
	{sqlxPath, "Queryer", "Queryx QueryRowx", sqlMethodRule{0, argSQL}},
	{sqlxPath, "QueryerContext", "QueryxContext QueryRowxContext", sqlMethodRule{1, argSQL}},
	{sqlxPath, "Tx", "NamedQueryContext", sqlMethodRule{1, argSQL}},

	{gormPath, "DB", "Find First Take Last Create CreateInBatches Save Delete FirstOrInit FirstOrCreate FindInBatches Updates UpdateColumns",
		sqlMethodRule{0, argDestination}},
	{gormPath, "DB", "Count Pluck Scan Row Rows Update UpdateColumn", sqlMethodRule{0, argChained}},
	{gormPath, "DB", "Joins InnerJoins", sqlMethodRule{0, argJoin}},
	{gormPath, "DB", "Preload Association Preloads Related", sqlMethodRule{0, argUnread}},
	{gormPath, "DB", "CreateTable DropTable DropTableIfExists", sqlMethodRule{0, argModel}},
	{gormPath, "Migrator", "AutoMigrate CreateTable DropTable", sqlMethodRule{0, argModel}},
	{gormPath, "Migrator", "AddColumn DropColumn AlterColumn MigrateColumn RenameColumn CreateConstraint DropConstraint " +
		"CreateIndex DropIndex RenameIndex", sqlMethodRule{0, argDestination}},
	{gormPath, "Migrator", "RenameTable CreateView DropView", sqlMethodRule{0, argUnread}},
	{gormPath, "Interface", "Raw", sqlMethodRule{0, argSQL}},
	{gormPath, "Interface", "Exec", sqlMethodRule{1, argSQL}},
	{gormPath, "CreateInterface ChainInterface", "Table", sqlMethodRule{0, argRelationName}},
	{gormPath, "CreateInterface ChainInterface", "Joins Preload", sqlMethodRule{0, argUnread}},
	{gormPath, "CreateInterface ChainInterface ExecInterface SetUpdateOnlyInterface SetCreateOrUpdateInterface",
		"Create CreateInBatches Delete Update Updates Count Find First Take Last FindInBatches Scan Row Rows", sqlMethodRule{0, argChained}},

	{bunPath, "DB Tx Conn", "Query QueryRow Exec Prepare NewRaw", sqlMethodRule{0, argSQL}},
	{bunPath, "DB Tx Conn", "QueryContext QueryRowContext ExecContext PrepareContext", sqlMethodRule{1, argSQL}},
	{bunPath, "IDB", "NewRaw", sqlMethodRule{0, argSQL}},
	{bunPath, "DB", "ResetModel", sqlMethodRule{0, argUnread}},
	{bunPath, "SelectQuery InsertQuery UpdateQuery DeleteQuery MergeQuery CreateTableQuery DropTableQuery TruncateTableQuery " +
		"CreateIndexQuery DropIndexQuery AddColumnQuery DropColumnQuery", "Exec Scan Count Exists Rows ScanAndCount",
		sqlMethodRule{0, argUnread}},

	{entPath + "/dialect", "ExecQuerier DebugDriver DebugTx", "Exec Query", sqlMethodRule{1, argSQL}},
	{entPath + "/dialect", "DebugDriver DebugTx", "ExecContext QueryContext", sqlMethodRule{1, argSQL}},
	{entPath + "/dialect/sql", "Conn", "Exec Query", sqlMethodRule{1, argSQL}},
	{entPath + "/dialect/sql/sqlgraph", "", "CreateNode BatchCreate UpdateNode UpdateNodes DeleteNodes QueryNodes CountNodes QueryEdges",
		sqlMethodRule{0, argUnread}},
}

// 규칙 표가 쓰는 패키지 경로다(dbPackage가 정리한 꼴).
const (
	pgxPath  = "github.com/jackc/pgx"
	sqlxPath = "github.com/jmoiron/sqlx"
	gormPath = "gorm.io/gorm"
	bunPath  = "github.com/uptrace/bun"
	entPath  = "entgo.io/ent"
)

// dbRules는 dbMethods와 dbAPIs를 합친 규칙 표다.
var dbRules = func() map[string]sqlMethodRule {
	rules := map[string]sqlMethodRule{}
	for key, rule := range dbMethods {
		rules[key] = rule
	}
	for _, api := range dbAPIs {
		for _, owner := range strings.Split(api.owners, " ") {
			for _, name := range strings.Fields(api.names) {
				rules[api.pkg+"."+owner+"."+name] = api.rule
			}
		}
	}
	return rules
}()

// majorVersion은 import 경로의 주 버전 요소다.
var majorVersion = regexp.MustCompile(`/v\d+(/|$)`)

// dbPackage는 규칙 표에서 찾을 패키지 경로다. 주 버전은 떼고, 같은 API를 다른 경로로 낸 옛 모듈은 새 경로로 바꾼다.
func dbPackage(path string) string {
	path = majorVersion.ReplaceAllString(path, "$1")
	switch path {
	case "github.com/jinzhu/gorm":
		return gormPath
	case "github.com/jackc/pgconn":
		return pgxPath + "/pgconn"
	}
	return path
}

// declaredRule은 함수를 선언한 패키지와 타입으로 인자 규칙을 찾는다.
func declaredRule(fn *types.Func) (sqlMethodRule, bool) {
	if fn.Pkg() == nil {
		return sqlMethodRule{}, false
	}
	recv, owner := fn.Origin().Signature().Recv(), ""
	if named := methodOwner(fn); named != nil {
		owner = named.Name()
	} else if recv != nil {
		owner = "interface{}" // 이름 없는 인터페이스 — 패키지 함수의 규칙과 섞이지 않는다
	}
	rule, ok := dbRules[dbPackage(fn.Pkg().Path())+"."+owner+"."+fn.Name()]
	switch {
	case ok && rule.kind == argSQL && !takesString(fn.Signature(), rule.arg):
		return sqlMethodRule{kind: argUnread}, true // 인자 자리가 다른 옛 주 버전이다
	case ok:
		return rule, true
	case recv != nil && types.IsInterface(recv.Type()):
		return executorRule(fn)
	}
	return sqlMethodRule{}, false
}

// executorRule은 인터페이스 메서드가 DB 핸들의 실행 메서드와 모양이 같을 때 그 규칙을 돌려준다 — sqlc가 만드는 DBTX처럼
// *sql.DB·*sql.Tx나 pgx의 연결을 받는 자리다. 이름만 같은 메서드를 가리려고 결과 타입의 패키지까지 본다.
func executorRule(fn *types.Func) (sqlMethodRule, bool) {
	sig := fn.Signature()
	if sig.Results().Len() == 0 {
		return sqlMethodRule{}, false
	}
	result := elementTypeName(sig.Results().At(0).Type())
	if result == nil || result.Pkg() == nil {
		return sqlMethodRule{}, false
	}
	var handles []string
	switch dbPackage(result.Pkg().Path()) {
	case "database/sql":
		handles = []string{"database/sql.DB.", sqlxPath + ".DB."}
	case sqlxPath:
		handles = []string{sqlxPath + ".DB."}
	case pgxPath, pgxPath + "/pgconn":
		handles = []string{pgxPath + ".Conn."}
	}
	for _, handle := range handles {
		if rule, ok := dbRules[handle+fn.Name()]; ok && rule.kind == argSQL && takesString(sig, rule.arg) {
			return rule, true
		}
	}
	return sqlMethodRule{}, false
}

// takesString은 시그니처의 arg번째 파라미터가 문자열인지 본다.
func takesString(sig *types.Signature, arg int) bool {
	return sig.Params().Len() > arg && isStringType(sig.Params().At(arg).Type())
}

// relationChain은 gorm 호출의 사슬에서 관계를 정한 메서드다. 그 관계는 그 메서드에서 이미 읽는다.
var relationChain = map[string]bool{"Table": true, "Model": true, "Raw": true}

// chainNamesRelation은 메서드를 부른 식의 사슬(`db.Model(&User{}).Where(…).Count(&n)`)에 관계를 정한 호출이 보이는지 본다.
// 변수에 담아 둔 사슬은 따라가지 않는다.
func chainNamesRelation(info *types.Info, call *ast.CallExpr) bool {
	for {
		sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return false
		}
		inner, ok := unparen(sel.X).(*ast.CallExpr)
		if !ok {
			return false
		}
		if fn := calleeFunc(info, inner); fn != nil && fn.Pkg() != nil && dbPackage(fn.Pkg().Path()) == gormPath && relationChain[fn.Name()] {
			return true
		}
		call = inner
	}
}

// noteModel은 모델 인자 하나를 테이블 귀속을 기다리는 자리로 담는다. known이 거짓이면 모델 타입을 정적으로 알 수 없다.
// 끝내 테이블을 찾지 못하면 dynamic 사실이 된다(bindTables).
func (s *schemaScan) noteModel(p *packages.Package, arg ast.Expr, known bool) {
	site := modelSite{unbound: RelationFact{Kind: "relation-use", Channel: s.exprChannel(p, arg), Dynamic: true,
		Location: s.locate(p.Fset, arg.Pos()), owner: s.owner}}
	if known {
		site.model = elementTypeName(p.TypesInfo.TypeOf(arg))
	}
	s.models = append(s.models, site)
}

// scanJoin은 gorm Joins의 인자를 읽는다. 조인 절이면 그 관계를 내고, 연관 이름(`Joins("Company")`)이나 상수가 아닌 값처럼
// 관계를 읽지 못하면 dynamic으로 남긴다.
func (s *schemaScan) scanJoin(p *packages.Package, call *ast.CallExpr, arg ast.Expr) {
	text, ok := constantString(p.TypesInfo, arg)
	if !ok {
		s.pushDynamic(p, arg)
		return
	}
	operands, ambiguous := readSQL(text)
	if len(operands) == 0 {
		s.pushUnread(p, call)
		return
	}
	s.pushOperands(p, sqlSource{text: text, runs: []sqlRun{{text: text, pos: arg.Pos()}}}, operands, ambiguous, true)
}

// pushUnread는 관계를 읽지 못하는 DB 호출을 dynamic 사실로 남기고 센다. 사슬의 호출들은 시작 위치가 같으므로 메서드 이름의
// 위치를 쓴다.
func (s *schemaScan) pushUnread(p *packages.Package, call *ast.CallExpr) {
	pos := call.Pos()
	if sel, ok := calledExpr(call).(*ast.SelectorExpr); ok {
		pos = sel.Sel.Pos()
	}
	if s.push(RelationFact{Kind: "relation-use", Channel: s.exprChannel(p, call), Dynamic: true,
		Location: s.locate(p.Fset, pos), owner: s.owner}) {
		s.unread++
	}
}
