// Package cli는 gartograph의 명령 진입점이다.
// 종료 코드 계약: 0 정상, 1 --strict에서 위반 발견, 2 사용법·분석 오류.
// 출력은 사람이 아니라 코딩 에이전트가 읽는다는 전제로 설계한다.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ictechgy/gartograph/analysis"
	"github.com/ictechgy/gartograph/config"
	"github.com/ictechgy/gartograph/export"
	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/source"
)

// Version은 CLI가 스스로를 보고하는 버전 문자열이다. 릴리스는
// -ldflags "-X .../cli.Version=<태그>"로 이 값을 덮어쓴다.
var Version = "0.12.1"

// Run은 인자를 해석해 명령을 실행하고 종료 코드를 돌려준다.
// os.Exit 대신 반환값을 쓰는 것은 종료 코드 계약을 테스트하기 위함이다.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "graph":
		return cmdGraph(args[1:], stdout, stderr)
	case "cycles":
		return cmdCycles(args[1:], stdout, stderr)
	case "dead":
		return cmdDead(args[1:], stdout, stderr)
	case "rules":
		return cmdRules(args[1:], stdout, stderr)
	case "query":
		return cmdQuery(args[1:], stdout, stderr)
	case "impact":
		return cmdImpact(args[1:], stdout, stderr)
	case "reach":
		return cmdReach(args[1:], stdout, stderr)
	case "path":
		return cmdPath(args[1:], stdout, stderr)
	case "shared":
		return cmdShared(args[1:], stdout, stderr)
	case "diff":
		return cmdDiff(args[1:], stdout, stderr)
	case "metrics":
		return cmdMetrics(args[1:], stdout, stderr)
	case "mapping":
		return cmdMapping(args[1:], stdout, stderr)
	case "init":
		return cmdInit(args[1:], stdout, stderr)
	case "bridges":
		return cmdBridges(args[1:], stdout, stderr)
	case "schema":
		return cmdSchema(args[1:], stdout, stderr)
	case "routes":
		return cmdRoutes(args[1:], stdout, stderr)
	case "unused-deps":
		return cmdUnusedDeps(args[1:], stdout, stderr)
	case "mcp":
		return cmdMcp(args[1:], stdout, stderr)
	// --version은 isthmus verify-installed-compatibility.mjs가 `<tool> --version`의
	// 마지막 semver를 읽기 때문에 둔다 — version 하위 명령과 같은 한 줄을 낸다.
	case "version", "--version":
		fmt.Fprintln(stdout, "gartograph "+Version)
		return 0
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
}

// usage는 명령 목록을 출력한다.
// 새 명령을 추가하면 여기와 README를 같이 고친다.
func usage(w io.Writer) {
	fmt.Fprintln(w, `gartograph — Go dependency graph tool

Usage:
  gartograph graph  [--level package|type|symbol] [--format json|mermaid|dot] [--out FILE] [flags]
  gartograph cycles [--level package|type|symbol] [--strict] [--format text|json|sarif]
                    [--baseline FILE | --write-baseline FILE] [flags]
  gartograph dead   [--retain-public] [--root ID]... [--explain ID] [--algo cha|rta] [--strict]
                    [--format text|json|sarif]
                    [--baseline FILE | --write-baseline FILE] [flags]
  gartograph rules  [--config FILE] [--strict] [--format text|json|sarif]
                    [--baseline FILE | --write-baseline FILE] [flags]
  gartograph query  <id> [--depth N] [--max N] [--level L] [flags]
  gartograph impact <id> [--depth N] [--max N] [--level L] [flags]
  gartograph impact --since <git-rev>|--files F... [--depth N] [flags]
  gartograph impact --base <git-rev> [--head <git-rev>] [--tests] [--depth N] [--max N]
  gartograph impact --format language-traversal|agent <id>... [--roots-from FILE|-] [--depth N] [--max N]
                    [--type-edges members|all] [--revision REV] [--generated-at TS] [flags]
                    isthmus dependents traversal (agent: compact text, 20 symbols at most)
  gartograph reach  <id>... [--roots-from FILE|-] [--depth N] [--max N] [--type-edges members|all]
                    [--revision REV] [--generated-at TS] [--format language-traversal|json|agent] [flags]
                    isthmus dependencies traversal (json: same document; agent: compact text)
  gartograph path   <from-id> <to-id> [--level L] [flags]
  gartograph shared <id> <id> [more ids...] [--level L] [flags]
  gartograph diff   <old.json> <new.json> [--strict] [--format text|json]
  gartograph metrics [--config FILE] [--format text|json] [flags]
  gartograph mapping [--config FILE] [--format text|json] [flags]
  gartograph init   [--dir PATH] [flags]  scaffold .gartograph.yml from observed imports
  gartograph bridges [--dir PATH] [--generated-at TS] [--out FILE]  isthmus bridge-facts (platform "go")
  gartograph schema  [--dir PATH] [--tags T] [--goos OS] [--goarch ARCH] [--generated-at TS] [--out FILE]
                     isthmus persistence relation-uses (platform "go")
  gartograph routes  [--role server|client] [--dir PATH] [--pattern P]... [--tags T] [--service NAME]
                     [--wrappers FILE] [--generated-at TS] [--out FILE]
                     isthmus http route declarations or route calls (platform "go")
  gartograph unused-deps [--strict] [--format text|json] [flags]
  gartograph mcp    [--level package|type|symbol] [--config FILE] [flags]
                    serve the graph over MCP stdio
  gartograph version | --version

Harvest flags (commands marked [flags]):
  --dir PATH    module root to analyze (default ".")
  --pattern P   package pattern, repeatable (default "./...")
  --tests       include test variant packages
  --deps        include dependencies outside the main module
  --tags T      build tags for the loader (comma-separated)
  --goos/--goarch  harvest for a different target platform (conditional files)
  --graph FILE  read a saved graph document instead of harvesting

ID commands (query, impact, path, shared) harvest at --level symbol by
default so type, function, and method IDs resolve; --level package is faster.`)
}

// flagSet는 공통 수확 플래그를 등록한다.
// 명령마다 같은 수확 옵션을 쓰므로 한 곳에서 만든다.
func flagSet(name string, stderr io.Writer) (*flag.FlagSet, *source.Options, *string) {
	var opts source.Options
	var graphPath string
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	setFlagOutput(fs, stderr)
	fs.StringVar(&opts.Dir, "dir", ".", "module root to analyze")
	fs.Var((*patterns)(&opts.Patterns), "pattern", "package pattern (repeatable)")
	fs.BoolVar(&opts.Tests, "tests", false, "include test variant packages")
	fs.BoolVar(&opts.IncludeDeps, "deps", false, "include dependencies outside the main module")
	fs.StringVar(&opts.Tags, "tags", "", "build tags to pass to the loader (comma-separated)")
	fs.StringVar(&opts.GOOS, "goos", "", "target GOOS for conditional files (default: host)")
	fs.StringVar(&opts.GOARCH, "goarch", "", "target GOARCH for conditional files (default: host)")
	fs.StringVar(&graphPath, "graph", "", "read a saved graph document instead of harvesting")
	return fs, &opts, &graphPath
}

// patterns는 --pattern 반복 플래그용 flag.Value다.
type patterns []string

// String은 flag.Value 계약이다.
func (p *patterns) String() string { return fmt.Sprint([]string(*p)) }

// Set은 값을 누적한다.
func (p *patterns) Set(v string) error {
	*p = append(*p, v)
	return nil
}

// stringsFlag는 --root 같은 반복 문자열 플래그다.
type stringsFlag []string

// String은 flag.Value 계약이다.
func (s *stringsFlag) String() string { return fmt.Sprint([]string(*s)) }

// Set은 값을 누적한다.
func (s *stringsFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// parseInterspersed는 positional 인자 사이에 낀 플래그도 파싱한다.
// Go의 flag는 첫 비플래그 인자에서 파싱을 멈추므로, `query <id> --dir .`
// 같은 호출이 동작하려면 positional을 수집하며 재파싱해야 한다.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
	return positional, nil
}

// parseFlagsOnly는 위치 인자를 받지 않는 명령의 플래그를 파싱하고, 위치 인자가 있으면 거부한다.
// flag는 첫 비플래그 인자에서 멈추므로 그대로 두면 `rules . --strict`의 --strict가 버려져 위반이 있어도
// 종료 코드가 0이다. 오류 문구는 여기서 stderr에 쓴다 — 부른 쪽은 2로 끝내기만 한다.
func parseFlagsOnly(fs *flag.FlagSet, args []string, stderr io.Writer) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return nil
	}
	hint := "use --dir to choose the module"
	if fs.Lookup("pattern") != nil {
		hint = "use --dir or --pattern to choose what to analyze"
	}
	err := fmt.Errorf("unexpected argument %q: %s takes no positional arguments; %s", fs.Arg(0), fs.Name(), hint)
	fmt.Fprintln(stderr, err)
	return err
}

// loadDoc는 --graph가 있으면 파일에서, 없으면 수확해서 Document를 얻는다.
// 저장 문서를 읽을 때 수확 플래그는 무시된다 — 두 입력 경로가 섞이면
// 어느 쪽이 쓰였는지 불분명해진다.
// 수확 경로에서는 .gartograph.yml의 exclude도 함께 적용한다 — 수확 범위를
// 좁히는 설정이 명령마다 다르게 동작하면 같은 저장소가 다른 그래프가 된다.
// --config로 규칙 파일을 받는 명령은 loadDocWithRules로 그 파일의 exclude를 쓴다.
func loadDoc(opts *source.Options, graphPath string) (*graph.Document, error) {
	if graphPath != "" {
		return export.LoadFile(graphPath)
	}
	if err := applyConfigExclude(opts); err != nil {
		return nil, err
	}
	return source.Load(*opts)
}

// loadDeadDoc은 dead의 loadDoc이다. --algo rta면 문서와 함께 RTA 세션을 한 번의 적재로 얻는다 — 문서를 수확한
// 적재 결과로 SSA를 만들어야 같은 프로그램을 두 번 파싱·타입체크하지 않는다. 수확 범위(.gartograph.yml exclude)는
// loadDoc의 수확 경로와 같다. rta는 저장 문서(--graph)로 돌 수 없어 cmdDead가 먼저 거부한다. cha면 세션은 nil이다.
func loadDeadDoc(opts *source.Options, graphPath, algo string) (*graph.Document, *source.Session, error) {
	if algo != "rta" {
		doc, err := loadDoc(opts, graphPath)
		return doc, nil, err
	}
	if err := applyConfigExclude(opts); err != nil {
		return nil, nil, err
	}
	return source.LoadSession(*opts)
}

// loadDocWithRules는 규칙 파일을 쓰는 명령(rules·metrics·mapping·mcp)의 loadDoc이다. 수확 exclude는 그 명령이
// 쓰는 규칙 파일 cfg에서만 온다 — --config FILE을 줬으면 그 파일, 아니면 --dir의 .gartograph.yml이다.
// --config를 줘도 .gartograph.yml에서 exclude를 읽던 때는 한 실행이 두 설정을 섞었다. .gartograph.yml이 뺀
// 패키지가 --config 규칙의 검사에서 조용히 빠져(rules --strict가 위반을 두고 0으로 통과했다), --config 파일의
// exclude는 읽히고도 효과가 없었다. cfg가 nil이면(설정이 선택인 metrics에서 파일이 없을 때) 제외 없이 수확한다.
// 저장 문서(--graph)에는 loadDoc처럼 exclude가 듣지 않는다.
func loadDocWithRules(opts *source.Options, graphPath string, cfg *config.File) (*graph.Document, error) {
	if graphPath != "" {
		return export.LoadFile(graphPath)
	}
	if cfg != nil {
		opts.Exclude = append(opts.Exclude, cfg.Exclude...)
	}
	return source.Load(*opts)
}

// applyConfigExclude는 .gartograph.yml이 있으면 그 exclude 패턴을 수확
// 옵션에 싣는다. 파일이 없으면 아무것도 하지 않는다 — exclude는 선택
// 설정이지 필수가 아니다. 있는데 깨진 파일은 에러다 — 제외 범위를 모른 채
// 수확하면 소비자가 "없다"를 "뺐다"와 구분할 수 없다.
func applyConfigExclude(opts *source.Options) error {
	path, ok := config.Find(opts.Dir)
	if !ok {
		return nil
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	opts.Exclude = append(opts.Exclude, cfg.Exclude...)
	return nil
}

// requireLevel은 문서가 want 레벨 이상을 담았는지 확인한다.
// 부족하면 어떻게 다시 수확할지를 메시지에 담는다.
// module은 Rank가 가장 낮지만 더 세밀한 문서에 들어 있지 않다 — module 정점은
// --level module 수확만 만든다. Rank만 비교하면 package·type·symbol 문서의 module
// 투영이 빈 결과로 성공해, 모듈 순환이 있어도 "순환 없음"으로 읽힌다.
// CLI cycles와 MCP gartograph_cycles가 이 함수를 같이 쓴다.
func requireLevel(doc *graph.Document, want graph.Level) error {
	if want == graph.LevelModule && doc.Level != graph.LevelModule {
		return fmt.Errorf("document level is %q; module projection needs a module-level document: "+
			"re-harvest with --level module", doc.Level)
	}
	if doc.Level.Rank() < want.Rank() {
		return fmt.Errorf("document level is %q; re-harvest with --level %s",
			doc.Level, want)
	}
	return nil
}

// idLevelFlag는 정점 ID를 받는 명령(query·impact·path·shared)의 --level을 등록한다.
// 기본이 symbol인 이유: ID가 타입·함수·메서드를 가리킬 수 있는데 package
// 레벨로 수확하면 그 정점이 문서에 없어 "vertex not found"가 된다.
// 패키지 ID의 이웃·경로·집합은 symbol 문서에서도 같다 — Adjacency·Incoming이
// contains를 빼서 패키지 정점에는 import 간선만 닿는다. 다만 limitations에는
// symbol 수확이 실제로 못 본 영역(모듈 밖 심볼 참조 수 등)이 더해진다 —
// 그 문서의 사실이라 거르지 않는다. package는 큰 저장소에서 수확을 빠르게
// 하려는 선택지로 남긴다. --graph와 함께면 다른 수확 플래그처럼 무시된다.
func idLevelFlag(fs *flag.FlagSet) *string {
	return fs.String("level", string(graph.LevelSymbol),
		"harvest level: module|package|type|symbol (ignored with --graph)")
}

// loadIDDoc는 ID 명령의 --level을 해석해 문서를 얻는다.
// 레벨 오류는 수확 전에 드러나야 한다 — 잘못된 값이 기본 레벨로 새면
// 사용자는 자기가 고른 레벨의 답이라고 오독한다.
func loadIDDoc(opts *source.Options, graphPath, level string) (*graph.Document, error) {
	lvl, err := graph.ParseLevel(level)
	if err != nil {
		return nil, err
	}
	opts.Level = lvl
	return loadDoc(opts, graphPath)
}

// levelHint는 symbol보다 거친 문서에서 정점을 못 찾은 오류에 레벨 사실과
// 효과 있는 해결책을 덧붙인다. 그 문서에 ID가 없는 것은 "코드에 없다"가
// 아니라 "그 레벨이라 못 봤다"일 수 있다 — 둘을 구분하지 않으면 소비자가
// 존재하는 코드를 없다고 믿는다. 저장 문서(--graph)에는 --level이 듣지 않으므로
// 다시 저장하는 길을 알린다 — 무시되는 플래그를 권하면 같은 오류가 되풀이된다.
func levelHint(doc *graph.Document, graphPath string, err error) error {
	if !errors.Is(err, analysis.ErrNotFound) {
		return err
	}
	if len(doc.Vertices) == 0 {
		return emptyGraphHint(doc, err)
	}
	if doc.Level.Rank() >= graph.LevelSymbol.Rank() {
		return err
	}
	remedy := "re-run with --level symbol"
	if graphPath != "" {
		remedy = "save the document with 'gartograph graph --level symbol --out FILE' or drop --graph"
	}
	return fmt.Errorf("%w (document is %s level; finer-grained IDs are absent: %s)",
		err, doc.Level, remedy)
}

// emptyGraphHint는 정점이 하나도 없는 문서에서 정점을 못 찾은 오류에 그 문서의 limitation을 덧붙인다 — 레벨이
// 아니라 수확 범위(패턴 오류·패턴 불일치)가 원인이다. CLI의 ID 명령(levelHint)과 MCP 도구가 같은 문구를 쓴다.
// 다른 오류나 정점이 있는 문서면 err를 그대로 돌려준다.
func emptyGraphHint(doc *graph.Document, err error) error {
	if doc == nil || !errors.Is(err, analysis.ErrNotFound) || len(doc.Vertices) > 0 {
		return err
	}
	if len(doc.Limitations) == 0 {
		return fmt.Errorf("%w (the graph has no vertices)", err)
	}
	return fmt.Errorf("%w (the graph has no vertices: %s)", err, strings.Join(doc.Limitations, "; "))
}

// fail은 에러를 출력하고 종료 코드 2를 돌려준다.
func fail(stderr io.Writer, err error) int {
	writeErrorLines(stderr, "error: ", err.Error())
	return 2
}

// writeErrorLines는 오류 문구를 줄 단위로 쓴다 — 첫 줄에 prefix를 붙이고 이어지는 줄은 두 칸 들여 쓴다. yaml
// unmarshal 오류·go.mod 파싱 오류처럼 원래 여러 줄인 오류가 한 줄의 `\x0a`로 뭉개지지 않고 읽히는 모양으로 남는다.
// 줄마다 textLine으로 거른다(제어 문자 이스케이프, 앞 공백류 뒤 `::`와 모든 `##[` 무력화) — 인자 속 개행 뒤의
// `::error::`는 들여쓴 이어지는 줄이 되고, neutralizeWorkflowCommand가 앞 공백류를 지우고 보므로 워크플로 명령이
// 되지 않으며, 들여쓰기 때문에 오류의 첫 줄(`error: …`)로 위장하지도 못한다. 끝 개행은 지운다.
func writeErrorLines(w io.Writer, prefix, msg string) {
	lines := strings.Split(strings.TrimRight(msg, "\n"), "\n")
	textLine(w, "%s%s", prefix, lines[0])
	for _, line := range lines[1:] {
		textLine(w, "  %s", line)
	}
}

// setFlagOutput은 flag 패키지의 출력을 정한다. flag는 사용법 오류를 출력에 `fmt.Fprintln(Output(), err)`로 쓰는데,
// 그 문구는 정의되지 않은 플래그 이름(`flag provided but not defined: -<인자>`)과 문법이 틀린 인자를 그대로 담는다 —
// 인자 속 개행·ESC가 stderr에 워크플로 명령 줄·터미널 시퀀스를 만든다. 그래서 출력은 오류 줄을 textLine처럼 거르는
// flagErrorWriter이고, 사용법(-h와 오류 뒤의 플래그 목록)은 이 도구가 쓴 설명이라 Usage가 원래 stderr에 그대로
// 쓴다(flag의 기본 사용법과 같은 바이트 — 설명의 탭이 \x09가 되지 않는다).
func setFlagOutput(fs *flag.FlagSet, stderr io.Writer) {
	errOut := flagErrorWriter{stderr}
	fs.SetOutput(errOut)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage of %s:\n", fs.Name())
		fs.SetOutput(stderr)
		fs.PrintDefaults()
		fs.SetOutput(errOut)
	}
}

// flagErrorWriter는 flag가 쓰는 오류 한 줄(Fprintln 한 번 = Write 한 번)을 fail과 같은 줄 규칙으로 거른다.
type flagErrorWriter struct{ w io.Writer }

// Write는 io.Writer 계약이다. 끝 개행을 떼고 줄마다 거른 뒤(writeErrorLines) textLine이 다시 붙인다 — 인자 속
// 개행은 들여쓴 이어지는 줄이 된다.
func (f flagErrorWriter) Write(p []byte) (int, error) {
	writeErrorLines(f.w, "", string(p))
	return len(p), nil
}

// checkFormat은 --format 값이 allowed 중 하나인지 본다. 아니면 사용법 오류를 알리고 false다.
// 플래그 파싱 직후, 수확·--write-baseline·--out 저장 같은 부수 효과보다 먼저 부른다 —
// 거부될 호출이 커밋된 baseline이나 저장 문서를 덮어쓰면, 형식 오타 한 번이 다음 --baseline
// 실행의 알려진 항목을 전부 새 항목으로 만든다.
func checkFormat(stderr io.Writer, format string, allowed ...string) bool {
	if slices.Contains(allowed, format) {
		return true
	}
	fmt.Fprintf(stderr, "unknown format %q\n", format)
	return false
}

// emitBytes는 산출물 바이트를 그대로 쓴다. 쓰기 실패는 분석 성공과 다른 사실이라 오류로
// 돌려준다 — 디스크가 가득 차 잘린 문서가 성공(0)으로 끝나면 소비자가 잘린 JSON을 완전한
// 산출물로 읽는다. 표준 출력에 산출물(graph·JSON 리포트·SARIF·bridges·schema·routes·순회
// 문서)을 쓰는 길은 모두 이 함수를 지나고, 호출자는 오류를 fail로 2에 옮긴다.
func emitBytes(w io.Writer, data []byte) error {
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("writing output: %w (the output is incomplete; check free space and file size limits at the destination)", err)
	}
	return nil
}

// textSafe는 텍스트 형식에 찍는 문자열의 제어 문자(C0·C1, DEL, U+2028/2029 — forbiddenChars와
// 같은 집합)와 잘못된 UTF-8 바이트를 \xNN(0x80 미만·잘못된 바이트)·\uNNNN(그 밖)으로 바꾼다.
// 파일 이름·설정의 reason·저장 문서(--graph)의 ID와 limitation은 분석 대상이 고를 수 있다 —
// 개행 뒤 "::error …" 줄은 GitHub Actions가 워크플로 명령으로 읽고, ESC 시퀀스는 터미널 화면을
// 지우거나 가짜 줄을 그린다. 그런 문자가 없으면 원문을 그대로 돌려줘 일반 출력은 바이트 단위로
// 같다(백슬래시도 그대로 — windows 경로). JSON·SARIF는 encoding/json이 이미 이스케이프한다.
func textSafe(s string) string {
	if isPrintableASCII(s) || (utf8.ValidString(s) && !forbiddenChars.MatchString(s)) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case !forbiddenChars.MatchString(s[i : i+size]):
			b.WriteString(s[i : i+size])
		case r < utf8.RuneSelf:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
		i += size
	}
	return b.String()
}

// isPrintableASCII는 s가 출력 가능한 ASCII(0x20~0x7e)로만 이뤄졌는지 본다. 텍스트 출력의
// 거의 모든 줄(ID·경로·개수)이 여기서 끝나 줄마다 정규식을 돌리지 않는다.
func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// textLine은 텍스트 형식 한 줄을 쓴다. 형식을 채운 줄 전체를 textSafe와
// neutralizeWorkflowCommand로 거른 뒤 개행 하나를 붙인다 — 인자마다 거르면 문자열 인자 하나만
// 빠뜨려도 주입 통로가 남는다. format에는 끝 개행을 넣지 않는다(제어 문자도 워크플로 명령 표지도
// 없는 줄은 fmt.Fprintf(w, format+"\n", …)와 같은 바이트다).
// 텍스트 형식은 사람이 읽는 출력이라 쓰기 결과를 기존 텍스트 출력처럼 따로 보지 않는다 —
// 산출물(JSON·SARIF·문서)의 쓰기 오류는 emitBytes가 2로 낸다.
func textLine(w io.Writer, format string, args ...any) {
	fmt.Fprintln(w, neutralizeWorkflowCommand(textSafe(fmt.Sprintf(format, args...))))
}

// neutralizeWorkflowCommand는 줄이 GitHub Actions 러너의 워크플로 명령으로 읽히지 않게 한다. 설정의
// 컴포넌트 이름·reason, 저장 문서의 ID처럼 분석 대상이 고른 문자열은 제어 문자가 없어도 명령 형식을
// 담을 수 있다. 러너(actions/runner의 ActionCommand)는 두 형식을 읽는다.
//   - 앞 공백류를 지운 줄이 `::`로 시작하는 형식. 러너는 .NET TrimStart로 ASCII 공백만이 아니라 유니코드
//     공백 전부(NBSP·U+3000 등)를 지운다 — unicode.IsSpace가 같은 집합이다. 그런 줄은 첫 `:`를 바꾼다.
//   - 줄 어디에든 있는 옛 형식 `##[명령]`. 줄 중간의 reason·ID에서도 읽히므로 모든 `##[`의 첫 `#`를 바꾼다.
//
// 바꾼 문자는 textSafe와 같은 `\xNN` 표기다(`\x3a`, `\x23`). 그 밖의 줄은 바이트 그대로다.
func neutralizeWorkflowCommand(line string) string {
	if trimmed := strings.TrimLeftFunc(line, unicode.IsSpace); strings.HasPrefix(trimmed, "::") {
		indent := len(line) - len(trimmed)
		line = line[:indent] + `\x3a` + trimmed[1:]
	}
	return strings.ReplaceAll(line, "##[", `\x23#[`)
}

// cmdGraph는 그래프 산출물 자체를보낸다.
func cmdGraph(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("graph", stderr)
	format := fs.String("format", "json", "output format: json|mermaid|dot")
	level := fs.String("level", string(graph.LevelPackage), "harvest level: package|type|symbol")
	out := fs.String("out", "", "also write the document to FILE")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	// 형식 검증은 수확과 --out 저장보다 먼저다(checkFormat).
	if !checkFormat(stderr, *format, "json", "mermaid", "dot") {
		return 2
	}
	if *graphPath != "" {
		fmt.Fprintln(stderr, "--graph is meaningless for the graph command; it produces the document")
		return 2
	}
	lvl, err := graph.ParseLevel(*level)
	if err != nil {
		return fail(stderr, err)
	}
	opts.Level = lvl
	// 수확 경로는 loadDoc 하나다 — exclude 같은 설정 적용이 명령마다
	// 다르면 같은 저장소가 다른 그래프를 낸다.
	doc, err := loadDoc(opts, "")
	if err != nil {
		return fail(stderr, err)
	}
	if *out != "" {
		if err := export.SaveFile(doc, *out); err != nil {
			return fail(stderr, err)
		}
	}
	return emit(doc, *format, stdout, stderr)
}

// emit는 형식별 직렬화를 고른다.
// 지원하지 않는 형식은 사용법 오류(2)로 돌린다.
func emit(doc *graph.Document, format string, stdout, stderr io.Writer) int {
	var out []byte
	var err error
	switch format {
	case "json":
		out, err = export.JSON(doc)
	case "mermaid":
		out, err = export.Mermaid(doc)
	case "dot":
		out, err = export.DOT(doc)
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", format)
		return 2
	}
	if err != nil {
		return fail(stderr, err)
	}
	if err := emitBytes(stdout, out); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// cyclesReport는 cycles 명령과 MCP gartograph_cycles의 JSON 출력 형식이다.
// Baselined는 baseline에 이미 있어 넘어간 순환, StaleBaseline은
// 더 이상 발생하지 않아 baseline 재생성이 필요한 항목이다(MCP에는 baseline이 없어 둘 다 빠진다).
type cyclesReport struct {
	Cycles        []analysis.Cycle `json:"cycles"`
	Baselined     []analysis.Cycle `json:"baselined,omitempty"`
	StaleBaseline []analysis.Cycle `json:"staleBaseline,omitempty"`
	Limitations   []string         `json:"limitations,omitempty"`
}

// cyclesLimitations는 cycles 보고의 limitation을 정렬해 돌려준다 — CLI cycles와 MCP gartograph_cycles가
// 같이 쓴다. MCP가 순환 목록만 돌려주던 때는 문서 limitation이 빠져, 순환 0개가 "다 봤다"인지 "못 본 곳이
// 있다"인지 소비자가 가를 수 없었다. stale은 더 이상 나오지 않는 baseline 순환 수다(MCP는 0).
func cyclesLimitations(doc *graph.Document, stale int) []string {
	limitations := append([]string(nil), doc.Limitations...)
	candidates := 0
	for _, edge := range doc.Edges {
		if edge.Candidate && edge.Kind != graph.EdgeContains {
			candidates++
		}
	}
	if candidates > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d candidate dependency relations (CHA interface-dispatch fan-out or //go:linkname bindings) "+
				"in the input are excluded from definite cycle analysis", candidates))
	}
	if stale > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d baseline cycles no longer occur; regenerate the baseline", stale))
	}
	sort.Strings(limitations)
	return limitations
}

// cmdCycles는 순환 의존성을 찾는다.
// --level은 문서를 어느 레벨로 투영할지 고른다 — 패키지 순환은 컴파일러가
// 막으므로 실전 검사는 type·symbol 레벨이다.
// --strict가 켜지면 순환이 있을 때 1을 돌려준다.
// --baseline은 알려진 순환을 걸러 새 순환만 남기고,
// --write-baseline은 현재 순환 전부를 새 baseline으로 저장한다.
func cmdCycles(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("cycles", stderr)
	strict := fs.Bool("strict", false, "exit 1 when cycles are found")
	format := fs.String("format", "text", "output format: text|json|sarif")
	level := fs.String("level", string(graph.LevelPackage), "view level: package|type|symbol")
	baselinePath := fs.String("baseline", "", "baseline file of known cycles")
	writeBaseline := fs.String("write-baseline", "", "write all current cycles to FILE")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	// 형식 검증은 수확과 --write-baseline 쓰기보다 먼저다(checkFormat).
	if !checkFormat(stderr, *format, "text", "json", "sarif") {
		return 2
	}
	lvl, err := graph.ParseLevel(*level)
	if err != nil {
		return fail(stderr, err)
	}
	// 질의 레벨을 담을 수 있게 수확 레벨을 맞춘다 — 저장 문서를 읽을 때는 무시된다.
	opts.Level = lvl
	doc, err := loadDoc(opts, *graphPath)
	if err != nil {
		return fail(stderr, err)
	}
	if err := requireLevel(doc, lvl); err != nil {
		return fail(stderr, err)
	}
	view, err := doc.View(lvl)
	if err != nil {
		return fail(stderr, err)
	}
	cycles := analysis.Cycles(view)

	// baseline과의 비교는 보고 전에 — baselined는 strict·SARIF 어느 쪽으로도
	// 새어 나가면 안 된다.
	all := cycles
	var baselined, stale []analysis.Cycle
	if *baselinePath != "" {
		base, err := loadCyclesBaseline(*baselinePath)
		if err != nil {
			return fail(stderr, err)
		}
		cycles, baselined, stale = analysis.SplitBaseline(
			cycles, base.Cycles, analysis.CycleBaselineKey)
	}
	if *writeBaseline != "" {
		if err := saveCyclesBaseline(*writeBaseline, all); err != nil {
			return fail(stderr, err)
		}
	}
	limitations := cyclesLimitations(doc, len(stale))

	switch *format {
	case "json":
		if err := emitJSON(stdout, cyclesReport{
			Cycles: cycles, Baselined: baselined,
			StaleBaseline: stale, Limitations: limitations,
		}); err != nil {
			return fail(stderr, err)
		}
	case "sarif":
		out, err := cyclesSARIF(moduleRoot(doc), cycles)
		if err != nil {
			return fail(stderr, err)
		}
		if err := emitBytes(stdout, append(out, '\n')); err != nil {
			return fail(stderr, err)
		}
	case "text":
		for _, c := range cycles {
			textLine(stdout, "cycle: %v", c.Members)
		}
		fmt.Fprintf(stdout, "%d cycles (%d baselined)\n", len(cycles), len(baselined))
		if len(limitations) > 0 {
			fmt.Fprintln(stdout, "limitations:")
			for _, l := range limitations {
				textLine(stdout, "  - %s", l)
			}
		}
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	if *strict && len(cycles) > 0 {
		return 1
	}
	return 0
}

// deadReport는 dead 명령과 MCP gartograph_dead의 JSON 출력 형식이다.
// 루트 목록을 함께 실어 "무엇에서 도달하지 못했나"를 소비자가 스스로 판단하게 한다.
// MCP에는 baseline이 없어 Baselined·StaleBaseline이 빠진다.
type deadReport struct {
	Algorithm     string             `json:"algorithm"`
	Roots         []string           `json:"roots"`
	UnknownRoots  []string           `json:"unknownRoots,omitempty"`
	Unreachable   []analysis.Finding `json:"unreachable"`
	Baselined     []analysis.Finding `json:"baselined,omitempty"`
	StaleBaseline []analysis.Finding `json:"staleBaseline,omitempty"`
	Limitations   []string           `json:"limitations,omitempty"`
}

// cmdDead는 보존 루트에서 도달 불가능한 심볼을 보고한다.
// 도달성은 그래프 사실이고 삭제 판정은 어디에도 없다.
// --baseline은 알려진 보고를 걸러 새 보고만 남기고,
// --write-baseline은 현재 보고 전부를 새 baseline으로 저장한다.
func cmdDead(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("dead", stderr)
	retainPublic := fs.Bool("retain-public", false,
		"retain all exported symbols — use for libraries without main")
	var extraRoots stringsFlag
	fs.Var(&extraRoots, "root", "additional retention root vertex ID (repeatable)")
	explain := fs.String("explain", "",
		"show a reachability path for vertex ID (on the RTA call graph when --algo rta)")
	format := fs.String("format", "text", "output format: text|json|sarif")
	strict := fs.Bool("strict", false, "exit 1 when unreachable symbols exist")
	algo := fs.String("algo", "cha",
		"reachability algorithm: cha (harvested graph) | rta (SSA-based, source only)")
	baselinePath := fs.String("baseline", "", "baseline file of known unreachable findings")
	writeBaseline := fs.String("write-baseline", "", "write all current findings to FILE")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	// 형식 검증은 수확과 --write-baseline 쓰기보다 먼저다(checkFormat).
	if !checkFormat(stderr, *format, "text", "json", "sarif") {
		return 2
	}
	if *algo != "cha" && *algo != "rta" {
		fmt.Fprintf(stderr, "unknown algo %q: want cha|rta\n", *algo)
		return 2
	}
	// RTA는 SSA로 다시 분석한다 — 저장 문서에는 호출 정밀도의 재료가 없다.
	if *algo == "rta" && *graphPath != "" {
		fmt.Fprintln(stderr,
			"dead --algo rta requires source harvesting — it cannot run on a saved graph (--graph)")
		return 2
	}
	opts.Level = graph.LevelSymbol
	doc, session, err := loadDeadDoc(opts, *graphPath, *algo)
	if err != nil {
		return fail(stderr, err)
	}
	if err := requireLevel(doc, graph.LevelSymbol); err != nil {
		return fail(stderr, err)
	}
	roots, unknown := analysis.RetentionRoots(doc, *retainPublic, extraRoots)

	if *explain != "" {
		return explainDead(doc, *explain, roots, *algo, session, stdout, stderr)
	}

	reachable := analysis.Reachable(doc, roots)
	findings := analysis.Dead(doc, reachable)
	if *algo == "rta" {
		rootSet := make(map[string]bool, len(roots))
		for _, r := range roots {
			rootSet[r] = true
		}
		rtaSet, err := session.RTAReachable(doc, rootSet)
		if err != nil {
			return fail(stderr, err)
		}
		findings = analysis.DeadRTA(doc, reachable, rtaSet)
	}

	// baseline과의 비교는 보고 전에 — baselined는 strict·SARIF 어느 쪽으로도
	// 새어 나가면 안 된다.
	all := findings
	var baselined, stale []analysis.Finding
	if *baselinePath != "" {
		base, err := loadDeadBaseline(*baselinePath)
		if err != nil {
			return fail(stderr, err)
		}
		findings, baselined, stale = analysis.SplitBaseline(
			findings, base.Findings, analysis.FindingBaselineKey)
	}
	if *writeBaseline != "" {
		if err := saveDeadBaseline(*writeBaseline, moduleRoot(doc), all); err != nil {
			return fail(stderr, err)
		}
	}
	limitations := deadLimitations(doc, *algo, *retainPublic, unknown, all, findings, len(stale),
		analysis.InferredFieldRetention(doc, reachable, roots))

	switch *format {
	case "json":
		if err := emitJSON(stdout, deadReport{
			Algorithm: *algo,
			Roots:     roots, UnknownRoots: unknown,
			Unreachable: findings, Baselined: baselined,
			StaleBaseline: stale, Limitations: limitations,
		}); err != nil {
			return fail(stderr, err)
		}
	case "sarif":
		out, err := deadSARIF(moduleRoot(doc), findings)
		if err != nil {
			return fail(stderr, err)
		}
		if err := emitBytes(stdout, append(out, '\n')); err != nil {
			return fail(stderr, err)
		}
	case "text":
		for _, f := range findings {
			marks := ""
			if f.Exported {
				marks = " (exported)"
			}
			if f.Generated {
				marks += " (generated)"
			}
			textLine(stdout, "unreachable %s: %s%s", f.Kind, f.ID, marks)
		}
		fmt.Fprintf(stdout, "%d unreachable symbols (%d baselined, %d retention roots)\n",
			len(findings), len(baselined), len(roots))
		if len(limitations) > 0 {
			fmt.Fprintln(stdout, "limitations:")
			for _, l := range limitations {
				textLine(stdout, "  - %s", l)
			}
		}
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	if *strict && len(findings) > 0 {
		return 1
	}
	return 0
}

// deadLimitations는 dead 보고의 limitation을 조립해 정렬한다 — CLI dead와 MCP gartograph_dead가 같이 쓴다.
// 두 통로가 따로 조립하던 때 MCP는 알 수 없는 루트·main 없음·외부 디스패치·필드 limitation을 빠뜨려, main 없는
// 라이브러리의 공개 API 전부가 unreachable인 보고가 "--retain-public을 쓰라"는 말도, reflection 디스패치를 못
// 본다는 말도 없이 나갔다. findings는 baseline으로 거르기 전의 보고 전부다 — 메서드·필드 보고가 있는지가
// limitation을 정하고, baselined 보고도 같은 사각지대에 있다. reported는 baseline으로 거른 뒤 실제로 내는
// 보고다 — 수를 말하는 limitation(생성 파일·태그 필드 보고 수)은 그 목록과 맞아야, baseline이 전부 흡수한
// 빈 unreachable 옆에 "N unreachable findings"가 남지 않는다(MCP는 baseline이 없어 findings와 같다).
// stale은 더 이상 나오지 않는 baseline 보고 수다(MCP는 baseline이 없어 0). retained는 이름 있는 접근 없이 승격
// 간선이나 공유 선언 간선으로만 도달해 보고에서 빠진 필드 수다(analysis.InferredFieldRetention) — 보고가 아니라
// 도달 집합에서 센다.
func deadLimitations(doc *graph.Document, algo string, retainPublic bool, unknown []string,
	findings, reported []analysis.Finding, stale int, retained analysis.FieldRetention) []string {
	limitations := append([]string(nil), doc.Limitations...)
	for _, u := range unknown {
		limitations = append(limitations,
			fmt.Sprintf("retention root %q is not in the graph", u))
	}
	if !retainPublic {
		limitations = append(limitations, missingRootLimitations(doc)...)
	}
	if algo == "rta" {
		limitations = append(limitations,
			"rta under-approximates: methods reachable only via reflection or uninstantiated types may appear unreachable")
	} else {
		// RTA는 SSA 전체 프로그램으로 외부 호출까지 보고, 모든 합성 init을 루트로 삼아 아래 둘과 무관하다.
		if hasMethodFinding(findings) {
			limitations = append(limitations, externalDispatchLimitation(doc))
			limitations = append(limitations, moduleLocalDispatchLimitation(doc)...)
		}
		limitations = append(limitations, initializerRootsLimitation(doc, findings)...)
	}
	if hasFieldFinding(findings) {
		limitations = append(limitations,
			"field reachability counts named accesses (x.F, T{F: v}, positional literals); "+
				"reflection, serialization (encoding/json, gob), and whole-struct copies are invisible to this graph")
	}
	if retained.Promotion > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d embedded fields count as reachable only because a reachable struct type that embeds them "+
				"(directly or through other embedded fields) implements an interface through methods promoted "+
				"from them (interface calls name no field); they are unused if that struct is never used as such "+
				"an interface", retained.Promotion))
	}
	if retained.Shared > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d fields count as reachable only because another type that shares their declaration "+
				"(type T2 T1, type H G[int]) uses them; no reachable code names them through their own type", retained.Shared))
	}
	if n := taggedFieldFindings(reported); n > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d unreachable exported fields carry struct tags (tagKeys); tags are read only through reflection "+
				"(encoders such as encoding/json or yaml, ORMs, validators), so these fields may be accessed "+
				"where this graph cannot see", n))
	}
	if n := generatedFindings(reported); n > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d unreachable findings are declared in generated files (generated: true), such as cgo output "+
				"in the build cache; their generator, not hand-written source, decides whether they exist", n))
	}
	if stale > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d baseline findings no longer occur; regenerate the baseline", stale))
	}
	sort.Strings(limitations)
	return limitations
}

// hasMethodFinding은 unreachable 보고에 메서드가 있는지 확인한다.
// 메서드가 하나라도 있으면 외부 인터페이스 디스패치의 blind spot을 밝힐 가치가 있다.
func hasMethodFinding(findings []analysis.Finding) bool {
	for _, f := range findings {
		if f.Kind == graph.KindMethod {
			return true
		}
	}
	return false
}

// hasFieldFinding은 unreachable 보고에 필드가 있는지 확인한다.
// 필드는 이름으로 고른 접근만 그래프에 남으므로, 보고가 나오면
// reflection·직렬화 같은 보이지 않는 접근 경로를 밝혀야 한다.
func hasFieldFinding(findings []analysis.Finding) bool {
	for _, f := range findings {
		if f.Kind == graph.KindField {
			return true
		}
	}
	return false
}

// taggedFieldFindings는 struct tag 키가 있는 공개 필드 보고의 수다. 태그를 읽는 인코더·ORM은 reflection으로
// 필드에 닿아 이름 접근이 없어도 와이어 형식의 일부일 수 있다. encoding/json·yaml·xml·toml·gorm은 비공개 필드를
// 건너뛰므로 비공개 필드는 키를 실어도 세지 않는다. 보존할지(기본 범위 변경)는 메인테이너 결정이라 보고는
// 그대로 두고, 그 몫을 세어 일반 필드 limitation보다 구체적으로 알린다.
func taggedFieldFindings(findings []analysis.Finding) int {
	n := 0
	for _, f := range findings {
		if f.Kind == graph.KindField && f.Exported && len(f.TagKeys) > 0 {
			n++
		}
	}
	return n
}

// generatedFindings는 생성 파일 출신 보고의 수다. cgo 패키지는 사용자 코드에 없는 _Cgo_*·_cgo_* 인프라를
// 빌드 캐시의 생성 파일로 들여오고, 그 대부분은 저장소 안 호출자가 없다. 보고에서 빼면 사실이 사라지고
// 기본 보고 범위가 바뀌므로 그대로 두되, 그 몫을 세어 소비자가 손으로 쓴 보고와 가르게 한다.
func generatedFindings(findings []analysis.Finding) int {
	n := 0
	for _, f := range findings {
		if f.Generated {
			n++
		}
	}
	return n
}

// missingRootLimitations는 프로그램 진입점이 없는 dead 보고의 --retain-public 안내다. main 패키지는
// 패키지 레벨에서도 루트 목록에 오르므로 목록 길이가 아니라 심볼 루트로 판정한다 — 그렇지 않으면 func
// main 없는 package main(plugin·c-shared 빌드)에서 안내가 사라진다. 다른 패키지에 진입점이 있으면
// func main 없는 main 패키지 수를 따로 센다(그 패키지의 공개 API는 호스트가 부른다). 정점이 하나도 없는 문서
// (패턴 오류·패턴이 고른 패키지 없음 — 수확이 그 사실을 limitation으로 센다)에는 공개 API도 없어 안내하지 않는다.
func missingRootLimitations(doc *graph.Document) []string {
	if len(doc.Vertices) == 0 {
		return nil
	}
	if !hasSymbolRoot(doc) {
		return []string{"no main or init roots found; exported API may appear unreachable (use --retain-public)"}
	}
	if n := mainPackagesWithoutMain(doc); n > 0 {
		return []string{fmt.Sprintf("%d main packages declare no func main (a plugin or c-shared build); "+
			"their exported API is called by the host and may appear unreachable (use --retain-public)", n)}
	}
	return nil
}

// hasSymbolRoot는 루트 목록에 패키지 정점이 아닌 루트(main·init·pkg._·keep·지시문)가 있는지 본다.
// 문서에 없는 루트 ID도 심볼 루트로 센다 — 패키지 정점이 아니라는 것만 알면 된다.
func hasSymbolRoot(doc *graph.Document) bool {
	byID := graph.VertexIndex(doc)
	for _, r := range doc.Roots {
		if v := byID[r]; v == nil || v.Kind != graph.KindPackage {
			return true
		}
	}
	return false
}

// mainPackagesWithoutMain은 모듈 안 main 패키지 중 func main 정점이 없는 수다.
func mainPackagesWithoutMain(doc *graph.Document) int {
	byID := graph.VertexIndex(doc)
	n := 0
	for _, v := range doc.Vertices {
		if v.Kind != graph.KindPackage || v.Name != "main" || v.External {
			continue
		}
		if m := byID[v.ID+".main"]; m == nil || m.Kind != graph.KindFunc {
			n++
		}
	}
	return n
}

// moduleLocalDispatchLimitation은 모듈 안 이름 없는 인터페이스 팬아웃 표시(moduleLocalDispatch)가
// 없는 문서의 CHA dead 메서드 보고에 붙는 재수확 권고다. 표시가 없다는 사실만 말한다 — 메서드
// 보고가 없으면 호출부(deadLimitations)가 부르지 않아 조용하다.
func moduleLocalDispatchLimitation(doc *graph.Document) []string {
	if doc.ModuleLocalDispatch {
		return nil
	}
	return []string{"this document lacks the moduleLocalDispatch marker (harvested before calls through " +
		"module interfaces without a package-scope name were fanned out): methods called only through " +
		"x.(interface{ M() }), a type switch case, a function-local interface, or an unnamed type " +
		"constraint may appear unreachable — re-harvest"}
}

// initializerRootsLimitation은 초기화 루트 표시(initializerRoots)가 없는 문서의 CHA dead
// 보고에 붙는 재수확 권고다. "이전 문서"라고 단정하지 않고 표시가 없다는 사실만 말한다 —
// 표시 도입 전 개발 빌드가 만든 문서에는 pkg._가 일부 있을 수 있다. 보고가 없으면 조용하다.
func initializerRootsLimitation(doc *graph.Document, findings []analysis.Finding) []string {
	if len(findings) == 0 || doc.InitializerRoots {
		return nil
	}
	return []string{"this document lacks the initializerRoots marker (harvested before package-initialization " +
		"roots were complete): symbols used only by blank declarations or calling variable initializers may " +
		"appear unreachable — re-harvest"}
}

// externalDispatchLimitation은 CHA dead의 메서드 보고에 붙는 외부 디스패치
// 한계 문구를 고른다. 문구는 문서가 실제로 수확한 사실만큼만 말한다 —
// 이름 없는 인터페이스 수확 표시(AnonymousDispatch)가 없는 옛 문서에도 명명
// 인터페이스의 satisfies는 있어서, 그 존재만으로 "이름 없는 것도 셌다"고 하면 거짓이다.
// RTA는 SSA 전체 프로그램으로 외부 호출까지 보므로 이 문구가 없다.
func externalDispatchLimitation(doc *graph.Document) string {
	const invisible = "dispatch via reflection or generic interfaces is invisible to this graph"
	if doc.AnonymousDispatch {
		return "methods implementing interfaces declared outside the module (named, or anonymous " +
			"literals in dependency source such as errors' interface{ Unwrap() error }) count as " +
			"reachable while their receiver type is reachable; " + invisible
	}
	if hasSatisfies(doc) {
		return "methods implementing named interfaces declared outside the module count as reachable " +
			"while their receiver type is reachable; this document predates anonymous-interface facts " +
			"(e.g. errors' interface{ Unwrap() error }), so methods called only through them may appear " +
			"unreachable — re-harvest; " + invisible
	}
	return "no vertex carries external-dispatch facts (satisfies); methods called only through " +
		"interfaces declared outside the module may appear unreachable — re-harvest if this document predates them"
}

// hasSatisfies는 문서에 외부 디스패치 사실을 실은 정점이 하나라도 있는지 본다.
func hasSatisfies(doc *graph.Document) bool {
	for _, v := range doc.Vertices {
		if len(v.Satisfies) > 0 {
			return true
		}
	}
	return false
}

// explainDead는 한 정점이 왜 살아 있는지(또는 왜 못 찾았는지) 보여준다.
// --algo rta면 RTA 호출 그래프 위에서 설명한다 — CHA 수확 그래프의 경로를
// 보여주면 "RTA가 왜 죽였다/살렸다"의 답이 아니라 다른 알고리즘의 말이 된다.
// session은 rta일 때 문서를 수확한 적재 결과다(loadDeadDoc). cha면 nil이다.
func explainDead(doc *graph.Document, id string, roots []string, algo string,
	session *source.Session, stdout, stderr io.Writer) int {
	if algo == "rta" {
		rootSet := make(map[string]bool, len(roots))
		for _, r := range roots {
			rootSet[r] = true
		}
		adj, rtaReach, err := session.RTAAdjacency(doc, rootSet)
		if err != nil {
			return fail(stderr, err)
		}
		if !doc.HasVertex(id) {
			return fail(stderr, fmt.Errorf("%w: %s", analysis.ErrNotFound, id))
		}
		adj = analysis.WithAbstractCalls(doc, adj, analysis.Reachable(doc, roots), rtaReach)
		path, found := analysis.ExplainAdjacency(adj, id, source.ExplainRoots(doc, roots))
		if !found && rtaReach[id] {
			// 판정은 살렸다 — 리플렉션으로 불릴 수 있는 메서드처럼 호출 간선 없이 도달로 잡힌 것이다.
			textLine(stdout, "%s is reachable in the rta call graph, but no call path through named functions "+
				"explains it (for example, a method kept because its type is converted to an interface)", id)
			return 0
		}
		if !found {
			textLine(stdout, "no path from %d retention roots to %s (rta call graph)", len(roots), id)
			return 0
		}
		for i, p := range path {
			switch {
			case i == 0 && strings.HasSuffix(p, source.PackageInitSuffix):
				textLine(stdout, "root: %s (package initializer; not a graph vertex)", p)
			case i == 0:
				textLine(stdout, "root: %s", p)
			case strings.HasSuffix(p, source.PackageInitSuffix):
				// 문서 정점이 아니다 — 표시하지 않으면 소비자가 없는 정점을 찾는다.
				textLine(stdout, "  -> %s (package initializer; not a graph vertex)", p)
			default:
				textLine(stdout, "  -> %s", p)
			}
		}
		return 0
	}
	path, found, err := analysis.Explain(doc, id, roots)
	if err != nil {
		return fail(stderr, err)
	}
	if !found {
		textLine(stdout, "no path from %d retention roots to %s", len(roots), id)
		return 0
	}
	for i, p := range path {
		if i == 0 {
			textLine(stdout, "root: %s", p)
			continue
		}
		// 합성 걸음은 문서 간선이 없다 — 표시하지 않으면 소비자가 간선을 찾다 실패한다.
		if ifaces, ok := analysis.IsExternalDispatch(doc, path[i-1], p); ok {
			textLine(stdout, "  -> %s (external dispatch: %s)", p, strings.Join(ifaces, " | "))
		} else if analysis.IsSharedStep(doc, path[i-1], p) {
			// 이 걸음의 간선만 본 사실이다 — 다른 경로에서 자기 타입으로 읽힐 수 있어 필드 전체를 말하지 않는다.
			textLine(stdout, "  -> %s (shared declaration: this step names it through another type that shares "+
				"its declaration)", p)
		} else if analysis.IsPromotionStep(doc, path[i-1], p) {
			// 문서 간선은 있지만 필드 이름을 적은 코드는 없다 — 승격 규칙에서 온 걸음임을 밝힌다.
			textLine(stdout, "  -> %s (interface promotion: a struct embedding this field implements an "+
				"interface through it)", p)
		} else {
			textLine(stdout, "  -> %s", p)
		}
	}
	return 0
}

// rulesReport는 rules 명령과 MCP gartograph_rules의 JSON 출력 형식이다.
// Baselined는 baseline에 이미 있어 넘어간 위반, StaleBaseline은
// 더 이상 발생하지 않아 baseline 재생성이 필요한 항목이다(MCP에는 baseline이 없어 둘 다 빠진다).
// UnmappedExternal은 --deps로 들어온 외부 패키지 중 컴포넌트 미매핑,
// UnmatchedComponents는 어느 패키지에도 매칭되지 않은 컴포넌트다.
type rulesReport struct {
	Violations          []analysis.Violation `json:"violations"`
	Baselined           []analysis.Violation `json:"baselined,omitempty"`
	StaleBaseline       []analysis.Violation `json:"staleBaseline,omitempty"`
	Unmapped            []string             `json:"unmapped,omitempty"`
	UnmappedExternal    []string             `json:"unmappedExternal,omitempty"`
	UnmatchedComponents []string             `json:"unmatchedComponents,omitempty"`
	Limitations         []string             `json:"limitations,omitempty"`
}

// rulesLimitations는 rules 보고의 limitation을 조립해 정렬한다 — CLI rules와 MCP gartograph_rules가 같이 쓴다.
// MCP가 문서 limitation만 싣던 때는 `mcp --level package`에서 signature 규칙을 검사하지 못했는데도 위반 0을
// 아무 말 없이 돌려줬고, 위치 없는 import 간선의 fileScope 미검사 수도 사라졌다. stale은 더 이상 나오지 않는
// baseline 위반 수다(MCP는 baseline이 없어 0).
func rulesLimitations(doc *graph.Document, cfg *config.File, rep *analysis.RuleReport, stale int) []string {
	limitations := append([]string(nil), doc.Limitations...)
	if len(cfg.Signature) > 0 && doc.Level.Rank() < graph.LevelSymbol.Rank() {
		limitations = append(limitations,
			"signature rules configured but document is below symbol level; signature checks skipped")
	}
	if len(rep.Unmapped) > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d packages match no component; rules did not check them", len(rep.Unmapped)))
	}
	if len(rep.UnmappedExternal) > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d external packages match no component; component patterns can cover them",
			len(rep.UnmappedExternal)))
	}
	if len(rep.UnmatchedComponents) > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"components %v matched no packages — typo, stale, or external pattern without --deps",
			rep.UnmatchedComponents))
	}
	if rep.FileScopeUnchecked > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d import edges to fileRules targets carry no positions; file scope could not be checked (re-harvest for positions)",
			rep.FileScopeUnchecked))
	}
	if stale > 0 {
		limitations = append(limitations, fmt.Sprintf(
			"%d baseline violations no longer occur; regenerate the baseline", stale))
	}
	sort.Strings(limitations)
	return limitations
}

// cmdRules는 .gartograph.yml의 컴포넌트 의존 규칙을 검사한다.
// --baseline은 알려진 위반을 걸러 새 위반만 남기고,
// --write-baseline은 현재 위반 전부를 새 baseline으로 저장한다.
func cmdRules(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("rules", stderr)
	configPath := fs.String("config", "", "rules file; its exclude sets the harvest scope (default: .gartograph.yml in --dir)")
	format := fs.String("format", "text", "output format: text|json|sarif")
	strict := fs.Bool("strict", false, "exit 1 when violations exist")
	baselinePath := fs.String("baseline", "", "baseline file of known violations")
	writeBaseline := fs.String("write-baseline", "", "write all current violations to FILE")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	// 형식 검증은 부수 효과(--write-baseline 쓰기)보다 먼저다 —
	// 거부될 호출이 기존 baseline을 덮어쓰면 안 된다.
	if !checkFormat(stderr, *format, "text", "json", "sarif") {
		return 2
	}
	cfgPath := *configPath
	if cfgPath == "" {
		found, ok := config.Find(opts.Dir)
		if !ok {
			return fail(stderr, fmt.Errorf("no .gartograph.yml found in %s", opts.Dir))
		}
		cfgPath = found
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	// signature 규칙은 signature 간선이 있어야 검사된다 — 패키지 레벨로
	// 수확하면 규칙이 조용히 통과하므로 수확 레벨을 올린다.
	if len(cfg.Signature) > 0 && *graphPath == "" {
		opts.Level = graph.LevelSymbol
	}
	doc, err := loadDocWithRules(opts, *graphPath, cfg)
	if err != nil {
		return fail(stderr, err)
	}
	rep := analysis.CheckRules(doc, cfg)
	violations := rep.Violations
	unmapped := rep.Unmapped

	// baseline과의 비교는 보고 전에 한다 — baselined는 "알려진 위반"이라
	// strict·SARIF 어느 쪽으로도 새어 나가면 안 된다.
	all := violations
	var baselined, stale []analysis.Violation
	if *baselinePath != "" {
		base, err := loadBaseline(*baselinePath)
		if err != nil {
			return fail(stderr, err)
		}
		violations, baselined, stale = analysis.SplitBaseline(
			violations, base.Violations, analysis.ViolationBaselineKey)
	}
	if *writeBaseline != "" {
		// 새 baseline은 분할 전의 현재 위반 전부를 담는다.
		if err := saveBaseline(*writeBaseline, moduleRoot(doc), all); err != nil {
			return fail(stderr, err)
		}
	}

	limitations := rulesLimitations(doc, cfg, rep, len(stale))

	switch *format {
	case "json":
		if err := emitJSON(stdout, rulesReport{
			Violations: violations, Baselined: baselined, StaleBaseline: stale,
			Unmapped: unmapped, UnmappedExternal: rep.UnmappedExternal,
			UnmatchedComponents: rep.UnmatchedComponents, Limitations: limitations,
		}); err != nil {
			return fail(stderr, err)
		}
	case "sarif":
		out, err := rulesSARIF(moduleRoot(doc), violations)
		if err != nil {
			return fail(stderr, err)
		}
		if err := emitBytes(stdout, append(out, '\n')); err != nil {
			return fail(stderr, err)
		}
	case "text":
		for _, v := range violations {
			label := v.Rule
			if v.Name != "" {
				label = v.Rule + ":" + v.Name
			}
			if componentViolation(v) {
				// limit 위반은 정점 없는 컴포넌트 사실이다 — 간선 모양으로 찍으면 "  (b) ->  ()"가 된다.
				textLine(stdout, "violation[%s]: component %s", label, violationComponent(v))
			} else {
				textLine(stdout, "violation[%s]: %s (%s) -> %s (%s)",
					label, v.From, v.FromComponent, v.To, v.ToComponent)
			}
			if v.Position != nil {
				textLine(stdout, "  at: %s:%d:%d",
					v.Position.File, v.Position.Line, v.Position.Column)
			}
			if v.Reason != "" {
				textLine(stdout, "  reason: %s", v.Reason)
			}
			if len(v.Path) > 0 {
				textLine(stdout, "  path: %s", strings.Join(v.Path, " -> "))
			}
		}
		fmt.Fprintf(stdout, "%d violations (%d baselined, %d packages unmapped, %d external unmapped)\n",
			len(violations), len(baselined), len(unmapped), len(rep.UnmappedExternal))
		if len(limitations) > 0 {
			fmt.Fprintln(stdout, "limitations:")
			for _, l := range limitations {
				textLine(stdout, "  - %s", l)
			}
		}
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	if *strict && len(violations) > 0 {
		return 1
	}
	return 0
}

// componentViolation은 정점 없이 컴포넌트에만 걸린 위반(limits의 maxIn·maxOut)인지 본다. 그런 위반은
// 간선이 아니라 컴포넌트 덩치의 사실이라 From·To가 비어 있다 — 텍스트·SARIF가 간선 모양으로 찍으면 안 된다.
func componentViolation(v analysis.Violation) bool {
	return v.From == "" && v.To == ""
}

// violationComponent는 컴포넌트 위반이 걸린 컴포넌트다 — maxOut은 FromComponent, maxIn은 ToComponent에 있다.
func violationComponent(v analysis.Violation) string {
	if v.FromComponent != "" {
		return v.FromComponent
	}
	return v.ToComponent
}

// cmdQuery는 정점 하나에 대해 이웃을 되묻는다.
// JSON은 에이전트 소비용이다 — 잘렸으면 truncated, 깊이는 depth를 싣는다.
func cmdQuery(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("query", stderr)
	depth := fs.Int("depth", 1, "neighbor depth")
	maxN := fs.Int("max", 0, "max neighbors per direction (0 = unlimited)")
	level := idLevelFlag(fs)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: gartograph query <vertex-id> [--depth N]")
		return 2
	}
	doc, err := loadIDDoc(opts, *graphPath, *level)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := analysis.Query(doc, positional[0], *depth, *maxN)
	if err != nil {
		return fail(stderr, levelHint(doc, *graphPath, err))
	}
	sortNeighborsJSON(res)
	if err := emitJSON(stdout, res); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// cmdImpact는 정점의 역방향 전이 클로저를 본다 — 이걸 바꾸면 무엇이 깨지는가.
// query가 양방향 1~N홉 이웃을 보는 것과 달리 의존자 방향만, 거리를 싣고 모은다.
// --since/--files가 있으면 파일 집합 모드다 — 바뀐 파일에 선언된 정점들이
// 루트가 되고, positional 정점 ID도 함께 줄 수 있다.
func cmdImpact(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("impact", stderr)
	depth := fs.Int("depth", 0, "max reverse-dependency depth (0 = full transitive closure)")
	maxN := fs.Int("max", 0, "max dependers to report (0 = unlimited)")
	since := fs.String("since", "", "git revision to diff for changed files (e.g. HEAD~1, origin/main...HEAD)")
	base := fs.String("base", "", "capture and analyze this Git commit before the patch (separate from --since current-snapshot mode)")
	head := fs.String("head", "", "capture this Git commit after the patch (default with --base: working tree including untracked files)")
	var files stringsFlag
	fs.Var(&files, "files", "changed file path relative to --dir (repeatable)")
	level := idLevelFlag(fs)
	format := fs.String("format", "json", "output format: json|language-traversal|agent (agent is compact text)")
	tf := registerTraversalFlags(fs)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		// 순회 형식을 요청한 호출의 플래그 오류는 reach와 같은 64다 — 같은 잘못된
		// 호출이 명령에 따라 2와 64로 갈리면 소비자가 원인을 다르게 읽는다.
		if requestsTraversalFormat(args) {
			return exitUsage
		}
		return 2
	}
	switch *format {
	case "json":
		if tf.typeEdgesSet {
			fmt.Fprintln(stderr, "error: --type-edges applies only to --format language-traversal or agent")
			return 2
		}
	case formatTraversal, formatAgent:
		if *base != "" || *head != "" {
			return fail(stderr, fmt.Errorf("--base/--head need --format json"))
		}
		return impactTraversal(fs, traversalRun{direction: analysis.DirectionDependents, positional: positional,
			opts: opts, graphPath: *graphPath, depth: *depth, maxReached: *maxN, flags: tf, format: *format}, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown --format %q: want json|language-traversal|agent\n", *format)
		return 2
	}
	if *base != "" || *head != "" {
		if *since != "" || len(files) > 0 || len(positional) > 0 || *graphPath != "" || tf.revisionSet || tf.rootsFrom != "" || tf.generatedAt != "" {
			return fail(stderr, fmt.Errorf("--base/--head cannot be combined with --since, --files, IDs, --graph or traversal metadata"))
		}
		if _, err := graph.ParseLevel(*level); err != nil {
			return fail(stderr, err)
		}
		res, err := runChangeImpact(*opts, *base, *head, *depth, *maxN)
		if err != nil {
			return fail(stderr, err)
		}
		if err := emitJSON(stdout, res); err != nil {
			return fail(stderr, err)
		}
		return 0
	}
	if len(positional) > 1 {
		fmt.Fprintln(stderr,
			"usage: gartograph impact [<vertex-id>] [--since REV | --files F...] [--depth N]")
		return 2
	}
	fileMode := *since != "" || len(files) > 0
	if len(positional) == 0 && !fileMode {
		fmt.Fprintln(stderr,
			"usage: gartograph impact [<vertex-id>] [--since REV | --files F...] [--depth N]")
		return 2
	}
	// 파일→정점 해석은 심볼 위치가 있어야 정확하다 — 새로 수확할 때는
	// --level과 상관없이 가장 세밀한 레벨을 고른다. 저장 문서(--graph)는
	// 있는 레벨 그대로 쓴다.
	if fileMode {
		// 덮어쓰기 전에 검증한다 — 오타가 파일 모드에서만 조용히 통과하면
		// ID 모드와 같은 플래그의 계약이 갈린다.
		if _, err := graph.ParseLevel(*level); err != nil {
			return fail(stderr, err)
		}
		*level = string(graph.LevelSymbol)
	}
	// --since는 수확 전에 검증한다 — 옵션처럼 읽히는 값은 git에 닿기 전에 사용법 오류다.
	if *since != "" {
		if err := checkSinceRevision(*since); err != nil {
			return fail(stderr, err)
		}
	}
	doc, err := loadIDDoc(opts, *graphPath, *level)
	if err != nil {
		return fail(stderr, err)
	}
	if fileMode {
		changed := append([]string(nil), files...)
		if *since != "" {
			gitFiles, err := changedFilesSince(opts.Dir, *since)
			if err != nil {
				return fail(stderr, err)
			}
			changed = append(changed, gitFiles...)
		}
		res, err := analysis.AffectedByFiles(doc, changed, positional, *depth, *maxN)
		if err != nil {
			return fail(stderr, levelHint(doc, *graphPath, err))
		}
		if err := emitJSON(stdout, res); err != nil {
			return fail(stderr, err)
		}
		return 0
	}
	res, err := analysis.FindImpact(doc, positional[0], *depth, *maxN)
	if err != nil {
		return fail(stderr, levelHint(doc, *graphPath, err))
	}
	if err := emitJSON(stdout, res); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// impactTraversal은 impact --format language-traversal·agent다 — root에 기대는 심볼
// (dependents)을 여러 root 한 번에 낸다. 파일 모드(--since·--files)와 package 레벨은
// 순회 문서의 root가 될 수 없어 사용법 오류(64)다.
func impactTraversal(fs *flag.FlagSet, in traversalRun, stdout, stderr io.Writer) int {
	var conflict string
	fs.Visit(func(f *flag.Flag) {
		switch {
		case f.Name == "since" || f.Name == "files":
			conflict = "--" + f.Name + " cannot be combined with --format " + in.format
		case f.Name == "level" && f.Value.String() != string(graph.LevelSymbol):
			conflict = "--format " + in.format + " needs symbol ids; drop --level or use --level symbol"
		}
	})
	if conflict != "" {
		textLine(stderr, "error: %v", conflict)
		return exitUsage
	}
	return runTraversal(in, stdout, stderr)
}

// cmdPath는 두 정점 사이의 최단 의존 경로를 찾는다.
// "왜 A가 B를 아는가"에 답하는 명령 — 경로가 없으면 found:false가
// 그래프 사실로 돌아가고, 정점이 없으면 사용법이 아닌 분석 오류(2)다.
func cmdPath(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("path", stderr)
	level := idLevelFlag(fs)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 2 {
		fmt.Fprintln(stderr, "usage: gartograph path <from-id> <to-id>")
		return 2
	}
	doc, err := loadIDDoc(opts, *graphPath, *level)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := analysis.Path(doc, positional[0], positional[1])
	if err != nil {
		return fail(stderr, levelHint(doc, *graphPath, err))
	}
	if err := emitJSON(stdout, res); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// cmdShared는 여러 루트의 공통 도달 집합을 보고한다.
// "이 두 진입점이 같이 끌어오는 것" — 공유 부품의 경계를 보는 질의다.
// 출력은 JSON만이다 — 집합 목록은 에이전트 소비가 상정이다.
func cmdShared(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("shared", stderr)
	level := idLevelFlag(fs)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) < 2 {
		fmt.Fprintln(stderr, "usage: gartograph shared <id> <id> [more ids...]")
		return 2
	}
	doc, err := loadIDDoc(opts, *graphPath, *level)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := analysis.Shared(doc, positional)
	if err != nil {
		return fail(stderr, levelHint(doc, *graphPath, err))
	}
	if err := emitJSON(stdout, res); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// cmdDiff는 두 저장 문서의 구조 차이를 보고한다.
// 수확 없이 파일만 비교하므로 수확 플래그를 받지 않는다.
// --strict는 호환성 위험 신호(Breaking — exported 정점 제거,
// 공개 시그니처의 타입 참조 제거)가 있을 때 1을 돌려준다.
func cmdDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	setFlagOutput(fs, stderr)
	format := fs.String("format", "text", "output format: text|json")
	strict := fs.Bool("strict", false, "exit 1 on breaking changes")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 2 {
		fmt.Fprintln(stderr, "usage: gartograph diff <old.json> <new.json> [--strict]")
		return 2
	}
	oldDoc, err := export.LoadFile(positional[0])
	if err != nil {
		return fail(stderr, err)
	}
	newDoc, err := export.LoadFile(positional[1])
	if err != nil {
		return fail(stderr, err)
	}
	diff := analysis.DiffDocuments(oldDoc, newDoc)
	switch *format {
	case "json":
		if err := emitJSON(stdout, diff); err != nil {
			return fail(stderr, err)
		}
	case "text":
		if err := printDiffText(diff, stdout); err != nil {
			return fail(stderr, err)
		}
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	if *strict && len(diff.Breaking) > 0 {
		return 1
	}
	return 0
}

// printDiffText는 diff를 유니파이드 스타일의 한 줄 레코드로 출력한다.
// 두 문서의 문자열은 저장 문서에서 오므로 textLine으로 제어 문자를 거른다.
func printDiffText(d *analysis.Diff, w io.Writer) error {
	for _, v := range d.AddedVertices {
		textLine(w, "+ vertex %s", v)
	}
	for _, v := range d.RemovedVertices {
		textLine(w, "- vertex %s", v)
	}
	for _, e := range d.AddedEdges {
		textLine(w, "+ edge %s -> %s (%s)", e.From, e.To, e.Kind)
	}
	for _, e := range d.RemovedEdges {
		textLine(w, "- edge %s -> %s (%s)", e.From, e.To, e.Kind)
	}
	for _, c := range d.ChangedVertices {
		textLine(w, "~ vertex %s: %s %s -> %s", c.ID, c.Field, c.From, c.To)
	}
	for _, s := range d.SignatureChanges {
		textLine(w, "~ signature %s: +%v -%v", s.ID, s.Added, s.Removed)
	}
	for _, b := range d.Breaking {
		textLine(w, "breaking: %s", b)
	}
	for _, n := range d.Notes {
		textLine(w, "note: %s", n)
	}
	for _, l := range d.OldLimitations {
		textLine(w, "limitation(old): %s", l)
	}
	for _, l := range d.NewLimitations {
		textLine(w, "limitation(new): %s", l)
	}
	_, err := fmt.Fprintf(w,
		"diff: +%d/-%d vertices, +%d/-%d edges, %d signature changes, %d breaking\n",
		len(d.AddedVertices), len(d.RemovedVertices),
		len(d.AddedEdges), len(d.RemovedEdges),
		len(d.SignatureChanges), len(d.Breaking))
	return err
}

// emitJSON은 분석 결과를 JSON으로 쓴다. 출력 실패는 분석 성공과 다른
// 사실이므로 에러를 돌려준다 — 잘린 리포트가 성공(0)으로 끝나면 안 된다.
func emitJSON(w io.Writer, v any) error {
	out, err := marshalReport(v)
	if err != nil {
		return err
	}
	return emitBytes(w, append(out, '\n'))
}

// sortNeighborsJSON은 질의 결과를 결정적으로 정렬한다.
// BFS 방문 순서는 발견 순서라, 파일로 남길 결과는 ID 순이어야 한다.
func sortNeighborsJSON(res *analysis.Neighbors) {
	sort.Slice(res.DependsOn, func(i, j int) bool {
		return res.DependsOn[i].ID < res.DependsOn[j].ID
	})
	sort.Slice(res.DependedBy, func(i, j int) bool {
		return res.DependedBy[i].ID < res.DependedBy[j].ID
	})
}

// cmdMetrics는 컴포넌트(설정 없으면 패키지) 단위의 결합도를 보고한다.
// --strict는 없다 — Ca/Ce/A/D는 판정이 아니라 사실이기 때문이다.
// 타입 레벨로 수확해야 abstractness의 분모(인터페이스 비율)가 있다 —
// 저장 문서(--graph)가 패키지 레벨이면 A/D는 빠지고 limitation으로 남는다.
func cmdMetrics(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("metrics", stderr)
	configPath := fs.String("config", "", "rules file; its exclude sets the harvest scope (default: .gartograph.yml in --dir)")
	format := fs.String("format", "text", "output format: text|json")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	// 규칙 파일은 수확 전에 읽는다 — 그 파일의 exclude가 수확 범위다(loadDocWithRules).
	cfg, configNotes, err := optionalConfig(opts.Dir, *configPath)
	if err != nil {
		return fail(stderr, err)
	}
	opts.Level = graph.LevelType
	doc, err := loadDocWithRules(opts, *graphPath, cfg)
	if err != nil {
		return fail(stderr, err)
	}
	if doc.Level.Rank() < graph.LevelPackage.Rank() {
		return fail(stderr, fmt.Errorf("metrics needs package-level data; document is %s level", doc.Level))
	}
	rep := analysis.Metrics(doc, cfg)
	limitations := metricsLimitations(doc, configNotes)
	switch *format {
	case "json":
		type metricsJSON struct {
			*analysis.MetricsReport
			Limitations []string `json:"limitations,omitempty"`
		}
		if err := emitJSON(stdout, metricsJSON{rep, limitations}); err != nil {
			return fail(stderr, err)
		}
	case "text":
		for _, m := range rep.Components {
			inst := "n/a"
			if m.Instability != nil {
				inst = fmt.Sprintf("%.3g", *m.Instability)
			}
			abs, dist := "n/a", "n/a"
			if m.Abstractness != nil {
				abs = fmt.Sprintf("%.3g", *m.Abstractness)
			}
			if m.Distance != nil {
				dist = fmt.Sprintf("%.3g", *m.Distance)
			}
			textLine(stdout, "%s: %d pkgs, Ca=%d Ce=%d I=%s A=%s D=%s",
				m.Name, len(m.Packages), m.Afferent, m.Efferent, inst, abs, dist)
		}
		for _, o := range rep.Orphans {
			textLine(stdout, "orphan: %s", o)
		}
		for _, u := range rep.Unmapped {
			textLine(stdout, "unmapped: %s", u)
		}
		for _, l := range limitations {
			textLine(stdout, "limitation: %s", l)
		}
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	return 0
}

// metricsLimitations는 metrics 보고의 limitation을 조립해 정렬한다 — CLI metrics와 MCP gartograph_metrics가
// 같이 쓴다. MCP가 따로 조립하던 때는 패키지 레벨 문서에서 abstractness/distance가 빠진 이유를 싣지 않았고
// limitation을 정렬하지도 않았다. configNotes는 규칙 파일 해석이 남긴 문구다(파일이 없어 패키지 단위로 셌다).
func metricsLimitations(doc *graph.Document, configNotes []string) []string {
	limitations := append(append([]string(nil), configNotes...), doc.Limitations...)
	if doc.Level.Rank() < graph.LevelType.Rank() {
		limitations = append(limitations,
			"abstractness/distance omitted: document has no type vertices (harvest with --level type or finer)")
	}
	sort.Strings(limitations)
	return limitations
}

// noRulesFileNote는 규칙 파일 없이 metrics를 패키지 단위로 셌다는 limitation이다(CLI·MCP 공통).
const noRulesFileNote = "no .gartograph.yml found; metrics computed per package"

// optionalConfig는 규칙 파일을 있으면 읽고 없으면 nil을 돌려준다.
// metrics처럼 설정이 선택인 명령 전용 — rules는 설정이 없으면 오류다.
// 파일이 존재하는데 깨졌으면 에러다 — 고장난 설정을 무시하고 패키지 단위로
// 조용히 내려가면 소비자가 컴포넌트 메트릭인 줄 알고 잘못 읽는다.
func optionalConfig(dir, explicit string) (*config.File, []string, error) {
	path := explicit
	if path == "" {
		found, ok := config.Find(dir)
		if !ok {
			return nil, []string{noRulesFileNote}, nil
		}
		path = found
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, nil, err
	}
	return cfg, nil, nil
}

// cmdMapping은 규칙 파일이 각 패키지를 어느 컴포넌트로 해석하는지 보여준다.
// "규칙이 왜 이 의존을 못 잡지"의 첫 진단 도구다.
func cmdMapping(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("mapping", stderr)
	configPath := fs.String("config", "", "rules file; its exclude sets the harvest scope (default: .gartograph.yml in --dir)")
	format := fs.String("format", "text", "output format: text|json")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	cfgPath := *configPath
	if cfgPath == "" {
		found, ok := config.Find(opts.Dir)
		if !ok {
			return fail(stderr, fmt.Errorf("no .gartograph.yml found in %s", opts.Dir))
		}
		cfgPath = found
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	opts.Level = graph.LevelPackage
	doc, err := loadDocWithRules(opts, *graphPath, cfg)
	if err != nil {
		return fail(stderr, err)
	}
	if doc.Level.Rank() < graph.LevelPackage.Rank() {
		return fail(stderr, fmt.Errorf("mapping needs package-level data; document is %s level", doc.Level))
	}
	m := analysis.MapComponents(doc, cfg)
	switch *format {
	case "json":
		type mappingJSON struct {
			*analysis.Mapping
			Limitations []string `json:"limitations,omitempty"`
		}
		if err := emitJSON(stdout, mappingJSON{m, doc.Limitations}); err != nil {
			return fail(stderr, err)
		}
	case "text":
		names := make([]string, 0, len(m.Components))
		for n := range m.Components {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			textLine(stdout, "%s:", n)
			for _, p := range m.Components[n] {
				textLine(stdout, "  %s", p)
			}
		}
		for _, u := range m.Unmapped {
			textLine(stdout, "unmapped: %s", u)
		}
		for _, u := range m.UnmappedExternal {
			textLine(stdout, "unmapped external: %s", u)
		}
		for _, u := range m.UnmatchedComponents {
			textLine(stdout, "unmatched component: %s", u)
		}
		for _, l := range doc.Limitations {
			textLine(stdout, "limitation: %s", l)
		}
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	return 0
}

// cmdInit은 관찰된 import를 그대로 허용 목록으로 삼는 초기 규칙 파일을 만든다.
// 첫 검사부터 통과하는 설정이어야 기존 레포 도입이 성립한다 — 조이는 것은
// 사용자가 점진적으로 한다. 이미 파일이 있으면 덮어쓰지 않는다.
func cmdInit(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("init", stderr)
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	if _, ok := config.Find(opts.Dir); ok {
		return fail(stderr, fmt.Errorf(".gartograph.yml already exists in %s — remove it to regenerate", opts.Dir))
	}
	opts.Level = graph.LevelPackage
	doc, err := loadDoc(opts, *graphPath)
	if err != nil {
		return fail(stderr, err)
	}
	cfg := analysis.ScaffoldConfig(doc)
	if len(cfg.Components) == 0 {
		code := fail(stderr, fmt.Errorf("no internal packages found in %s — nothing to scaffold", opts.Dir))
		// 패턴 오류처럼 수확이 센 이유를 함께 낸다 — 디렉터리만 말하면 --pattern 오타가 "패키지 없음"으로 보인다.
		writeLimitationLines(stderr, doc.Limitations)
		return code
	}
	data, err := config.Render(cfg)
	if err != nil {
		return fail(stderr, err)
	}
	path := filepath.Join(opts.Dir, ".gartograph.yml")
	// O_EXCL로 만든다 — 존재 확인과 쓰기 사이에 다른 프로세스가 파일을
	// 만들어도 덮어쓰지 않는다.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fail(stderr, fmt.Errorf("writing %s: %w", path, err))
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fail(stderr, fmt.Errorf("writing %s: %w", path, err))
	}
	if err := f.Close(); err != nil {
		return fail(stderr, fmt.Errorf("closing %s: %w", path, err))
	}
	fmt.Fprintf(stdout, "wrote %s (%d components)\n", path, len(cfg.Components))
	// 성공해도 수확이 센 공백을 알린다 — init은 문서를 내지 않아, --pattern 하나가 틀리면 나머지 패턴의 컴포넌트만
	// 담긴 설정이 아무 표시 없이 생겼다. 표준 출력과 종료 코드는 그대로다.
	writeLimitationLines(stderr, doc.Limitations)
	return 0
}

// writeLimitationLines는 수확 limitation을 `limitation: …` 한 줄씩 쓴다(textLine 규칙). 문서를 내지 않는 init이
// 수확이 보지 못한 몫을 알리는 통로다.
func writeLimitationLines(w io.Writer, limitations []string) {
	for _, l := range limitations {
		textLine(w, "limitation: %s", l)
	}
}

// cmdUnusedDeps는 go.mod의 require 중 어느 패키지도 import하지 않는
// 모듈을 보고한다 — `go mod tidy`가 지울 대상을 읽기 전용으로 미리 본다.
// --graph는 없다 — require 목록은 그래프가 아니라 go.mod에서 온다.
// --strict는 미사용 require가 있을 때 1을 돌려준다.
func cmdUnusedDeps(args []string, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("unused-deps", stderr)
	format := fs.String("format", "text", "output format: text|json")
	strict := fs.Bool("strict", false, "exit 1 when unused requires exist")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	if *graphPath != "" {
		fmt.Fprintln(stderr,
			"--graph is meaningless for unused-deps; requires live in go.mod, not the graph")
		return 2
	}
	rep, err := source.UnusedRequires(*opts)
	if err != nil {
		return fail(stderr, err)
	}
	switch *format {
	case "json":
		if err := emitJSON(stdout, rep); err != nil {
			return fail(stderr, err)
		}
	case "text":
		for _, m := range rep.Unused {
			textLine(stdout, "unused require: %s", m)
		}
		for _, m := range rep.UnusedIndirect {
			textLine(stdout, "unused indirect require: %s", m)
		}
		fmt.Fprintf(stdout, "%d unused requires (%d indirect, %d used)\n",
			len(rep.Unused), len(rep.UnusedIndirect), rep.UsedRequires)
		for _, l := range rep.Limitations {
			textLine(stdout, "limitation: %s", l)
		}
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	if *strict && len(rep.Unused) > 0 {
		return 1
	}
	return 0
}

// cmdBridges는 isthmus bridge-facts v1 문서를 낸다.
// go 문서는 v1에서 사실을 담지 않는다 — cgo 관측은 unscanned-ffi-interop
// limitation으로만 신고하는 게 계약이다(isthmus docs/GRAPH-EXCHANGE.md).
// 수확 파이프라인을 타지 않고 소스 파일을 직접 스캔하므로 수확 플래그는
// 받지 않는다.
func cmdBridges(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bridges", flag.ContinueOnError)
	setFlagOutput(fs, stderr)
	dir := fs.String("dir", ".", "module root to scan")
	out := fs.String("out", "", "write the document to FILE instead of stdout")
	generatedAt := fs.String("generated-at", "", "fixed generatedAt timestamp (RFC 3339, UTC)")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	// 시각 검증은 스캔과 --out 쓰기보다 먼저다(routes와 같다).
	generated, err := parseFactsGeneratedAt(*generatedAt)
	if err != nil {
		return fail(stderr, err)
	}
	doc, err := source.BridgeFacts(*dir, generated, Version)
	if err != nil {
		return fail(stderr, err)
	}
	data, err := marshalReport(doc)
	if err != nil {
		return fail(stderr, err)
	}
	if *out != "" {
		if err := export.WriteFile(*out, append(data, '\n')); err != nil {
			return fail(stderr, fmt.Errorf("writing %s: %w", *out, err))
		}
		return 0
	}
	if err := emitBytes(stdout, append(data, '\n')); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// cmdSchema는 isthmus persistence 도메인의 go 문서를 낸다 —
// 코드가 SQL 관계를 이름으로 참조하는 경계를 relation-use 사실로 수확한다.
func cmdSchema(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("schema", flag.ContinueOnError)
	setFlagOutput(fs, stderr)
	var opts source.Options
	fs.StringVar(&opts.Dir, "dir", ".", "module root to scan")
	fs.StringVar(&opts.Tags, "tags", "", "build tags to pass to the loader (comma-separated)")
	fs.StringVar(&opts.GOOS, "goos", "", "target GOOS for conditional files (default: host)")
	fs.StringVar(&opts.GOARCH, "goarch", "", "target GOARCH for conditional files (default: host)")
	out := fs.String("out", "", "write the document to FILE instead of stdout")
	generatedAt := fs.String("generated-at", "", "fixed generatedAt timestamp (RFC 3339, UTC)")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	generated, err := parseFactsGeneratedAt(*generatedAt)
	if err != nil {
		return fail(stderr, err)
	}
	// usr 확인용 그래프는 impact와 같은 exclude로 만든다 — 기본 impact 그래프에
	// 없는 정점 ID를 usr로 실으면 trace가 순회에서 찾지 못하는 유령 신원이 된다.
	if err := applyConfigExclude(&opts); err != nil {
		return fail(stderr, err)
	}
	doc, err := source.SchemaFacts(opts, generated, Version)
	if err != nil {
		return fail(stderr, err)
	}
	data, err := marshalReport(doc)
	if err != nil {
		return fail(stderr, err)
	}
	if *out != "" {
		if err := export.WriteFile(*out, append(data, '\n')); err != nil {
			return fail(stderr, fmt.Errorf("writing %s: %w", *out, err))
		}
		return 0
	}
	if err := emitBytes(stdout, append(data, '\n')); err != nil {
		return fail(stderr, err)
	}
	return 0
}
