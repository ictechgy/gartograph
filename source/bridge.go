// isthmus bridge-facts 생산자 — Go는 언어 경계의 한쪽 증거를 낸다.
//
// 계약은 ../isthmus의 docs/GRAPH-EXCHANGE.md가 정본이다. Go의 브리지는
// cgo(`import "C"`·`//export`)·gomobile 같은 심볼 이름 interop이라
// 채널·이름 리터럴 fact로 귀속할 수 없다 — 그래서 v1에서 go 문서는
// facts를 비우고 관측한 interop 파일 수를 unscanned-ffi-interop
// limitation으로만 신고한다. gomobile bind 경계는 소스 표식이 없어
// 관측되지 않는다 — 추측해 신고하지 않는다.
package source

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/ictechgy/gartograph/graph"
)

// BridgeFactsDocument는 isthmus bridge-facts v1 문서다.
// 키 순서는 계약 문서의 나열 순서를 따라 diff 가능하게 유지한다.
type BridgeFactsDocument struct {
	Format           string          `json:"format"`
	Version          int             `json:"version"`
	Tool             BridgeFactsTool `json:"tool"`
	GeneratedAt      string          `json:"generatedAt"`
	SourceModifiedAt string          `json:"sourceModifiedAt,omitempty"`
	Platform         string          `json:"platform"`
	Target           any             `json:"target"`
	Project          string          `json:"project"`
	Facts            []any           `json:"facts"`
	// 계약상 항상 배열이다 — 비어 있어도 생략하면 isthmus 파서가 거부한다.
	Limitations []string `json:"limitations"`
}

// BridgeFactsTool은 문서를 생산한 도구 식별자다.
type BridgeFactsTool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// BridgeFacts는 dir 아래 Go 소스를 스캔해 bridge-facts v1 문서를 만든다.
// go 플랫폼 문서는 사실을 담지 않는다 — cgo 사용 파일 수를
// unscanned-ffi-interop limitation으로 신고하는 것이 v1의 계약이다.
// generatedAt이 영(零)이면 지금 시각이다(factsTimestamp).
func BridgeFacts(dir string, generatedAt time.Time, toolVersion string) (*BridgeFactsDocument, error) {
	root, err := realPath(dir)
	if err != nil {
		return nil, err
	}
	scan, err := scanCgo(root)
	if err != nil {
		return nil, err
	}
	doc := &BridgeFactsDocument{
		Format:      "bridge-facts",
		Version:     1,
		Tool:        BridgeFactsTool{Name: "gartograph", Version: toolVersion},
		GeneratedAt: factsTimestamp(generatedAt),
		Platform:    "go",
		Target:      nil,
		Project:     root,
		Facts:       []any{},
		Limitations: []string{},
	}
	if !scan.latest.IsZero() {
		doc.SourceModifiedAt = bridgeTimestamp(scan.latest)
	}
	if scan.files > 0 {
		doc.Limitations = append(doc.Limitations, fmt.Sprintf(
			"unscanned-ffi-interop: %d Go source files use cgo interop (%d //export symbols)",
			scan.files, scan.exports))
	}
	if scan.unparsed > 0 {
		doc.Limitations = append(doc.Limitations, fmt.Sprintf(
			"unparsed-sources: %d Go files could not be parsed; cgo use there is uncounted",
			scan.unparsed))
	}
	return doc, nil
}

// cgoScan은 스캔의 관측 결과다.
type cgoScan struct {
	files    int       // import "C"를 쓰는 파일 수
	exports  int       // 그 파일 안의 //export 지시자 수
	unparsed int       // 파싱 실패한 파일 수
	latest   time.Time // 읽은 소스의 최신 mtime
}

// scanCgo는 root 아래의 .go 파일을 걸어 cgo 사용 파일을 센다.
// import "C"가 있는 파일만 //export 지시자를 추가로 센다 — //export는
// cgo 선두부 밖에서 의미가 없으므로 두 번 훑을 필요가 없다.
func scanCgo(root string) (cgoScan, error) {
	var scan cgoScan
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == "vendor" || strings.HasPrefix(name, ".") ||
				strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		return scanGoFile(root, path, &scan)
	})
	if err != nil {
		return scan, fmt.Errorf("scanning %s: %w", root, err)
	}
	return scan, nil
}

// scanGoFile은 파일 하나의 import "C"와 //export 지시자를 관측한다.
// 정규 파일만 상한까지 읽는다 — 분석 대상이 .go 이름으로 FIFO나 /dev/zero 링크를 두면 파서가 open에서
// 영원히 막히거나 끝없이 읽는다. root 밖을 가리키는 링크도 읽지 않는다(프로젝트의 소스가 아니다). 읽지 않은
// 파일은 unparsed로 세어 limitation에 남기고(조용히 빼면 그 파일의 cgo 사용이 "없음"으로 읽힌다), 읽은
// 소스가 아니므로 latest에도 넣지 않는다. 한 번 연 파일의 mtime과 내용만 쓴다 — 경로를 다시 열면 그 사이 대상이
// 바뀔 수 있다.
func scanGoFile(root, path string, scan *cgoScan) error {
	resolved, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		scan.unparsed++ // 끊어진 링크
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolving symlinks in %s: %w", path, err)
	}
	if rel, err := filepath.Rel(root, resolved); err != nil || !filepath.IsLocal(rel) {
		scan.unparsed++
		return nil
	}
	src, modified, err := readBridgeSource(resolved)
	if errors.Is(err, graph.ErrNotRegular) || errors.Is(err, graph.ErrTooLarge) {
		scan.unparsed++
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	if modified.After(scan.latest) {
		scan.latest = modified
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ImportsOnly)
	if err != nil {
		scan.unparsed++
		return nil
	}
	if !importsC(f) {
		return nil
	}
	scan.files++
	scan.exports += countExports(fset, path, src)
	return nil
}

// maxBridgeSource는 bridges가 Go 파일 하나에서 읽는 상한이다.
const maxBridgeSource = 16 << 20

// readBridgeSource는 정규 파일을 한 번 열어 내용과 mtime을 함께 읽는다.
func readBridgeSource(path string) ([]byte, time.Time, error) {
	f, info, err := graph.OpenRegular(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	src, err := io.ReadAll(io.LimitReader(f, maxBridgeSource+1))
	if err == nil && len(src) > maxBridgeSource {
		err = graph.ErrTooLarge
	}
	return src, info.ModTime(), err
}

// importsC는 파일이 C pseudo-package를 import하는지 본다.
func importsC(f *ast.File) bool {
	for _, imp := range f.Imports {
		if imp.Path.Value == `"C"` {
			return true
		}
	}
	return false
}

// countExports는 파일 안의 //export 지시자 수를 센다.
// ImportsOnly 파싱은 선두부 이후를 버리므로 주석까지 다시 읽는다.
func countExports(fset *token.FileSet, path string, src []byte) int {
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return 0
	}
	n := 0
	for _, declaration := range f.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && cgoExported(function) {
			n++
		}
	}
	return n
}

// cgoExported는 함수 이름과 일치하는 실제 cgo export 지시자만 인정한다.
func cgoExported(function *ast.FuncDecl) bool {
	if function.Recv != nil || function.Doc == nil {
		return false
	}
	for _, comment := range function.Doc.List {
		if name, ok := strings.CutPrefix(comment.Text, "//export "); ok && strings.TrimSpace(name) == function.Name.Name {
			return true
		}
	}
	return false
}

// realPath는 계약이 요구하는 POSIX realpath 정규화를 한다.
// 심볼릭 링크·`..`·중복 슬래시가 접힌 절대 경로를 돌려준다 —
// 다른 생산자와 같은 디렉터리를 같은 문자열로 맞추는 것이 조인의 전제다.
func realPath(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", dir, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolving symlinks in %s: %w", dir, err)
	}
	return filepath.Clean(resolved), nil
}

// ProjectPath는 isthmus 문서의 project 문자열이다(realPath와 같다). schema 사실과
// language-traversal 문서의 project가 바이트 단위로 같아야 trace가 둘을 한 project로
// 받으므로, 두 생산 경로가 이 함수 하나를 쓴다.
func ProjectPath(dir string) (string, error) {
	return realPath(dir)
}

// bridgeTimestamp는 계약의 UTC 밀리초 형식으로 정규화한다.
func bridgeTimestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// factsTimestamp는 bridge-facts 문서(bridges·schema·routes)의 generatedAt이다. 계약상 추출 시각이라 기본은 지금이고,
// --generated-at으로 받은 시각(영이 아닌 값)이 있으면 그 시각이다 — 같은 입력을 같은 바이트로 다시 내야 하는 비교·
// 캐시용이다.
func factsTimestamp(generatedAt time.Time) string {
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	return bridgeTimestamp(generatedAt)
}
