// go list 출력의 상한. go/packages는 go list의 표준 출력을 스스로 끝까지 메모리에 모으고, 그 버퍼를 바꿔 끼울 자리를
// 주지 않는다(go 명령도 부모의 PATH에서 찾아 환경으로 바꿀 수 없다). 그래서 go/packages가 띄울 go list를 우리 실행기로
// 먼저 돌려 출력 크기를 재고, 모두 합쳐 상한 안에서 끝난 적재만 go/packages에 넘긴다. 메타데이터를 한 번 더 읽는 비용이
// 들지만(빌드·모듈 캐시는 데워진다) 상한을 넘은 출력을 모으거나 일부만 읽은 문서를 내지 않는다.
//
// go/packages는 이 밖에 `go list -f`로 Go 버전과 크기 규칙을, `go env`로 GOMOD·GOPATH를 묻는다. 저장소가 아니라 설치된
// Go가 정하는 한 줄짜리 출력이라 재지 않는다. 기한은 이 질의들에도 걸린다(loadPackages).
package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"
)

// loaderMaxOutput은 적재 한 번에 띄우는 go list들의 표준 출력을 합친 상한이다. x/tools 전체(의존·테스트 포함)가 1 MiB에 못
// 미치므로 정상 저장소는 닿지 않는다. 테스트가 줄인다.
var loaderMaxOutput int64 = 128 << 20

// loaderBudget은 적재 한 번이 함께 쓰는 남은 출력 바이트와 기한이다.
type loaderBudget struct {
	cfg  *packages.Config
	ctx  context.Context
	left int64
}

// checkLoaderOutput은 go/packages가 cfg·patterns로 띄울 go list들의 출력이 합쳐서 상한 안인지 먼저 확인한다. 상한이나
// 기한을 넘은 것만 오류다. go list 자체의 실패는 이어지는 packages.Load가 해결 방향을 담아 보고하므로 여기서는 넘긴다.
//
// 질의의 순서와 모양은 golist.go의 goListDriver·runContainsQueries를 따른다: 일반 패턴은 한 번에 묶고, file= 질의는
// 파일의 디렉터리를 묻고, 거기서 Go 파일이 있는 패키지를 얻지 못하면 파일 자체를 임시 패키지로 다시 묻는다.
func checkLoaderOutput(ctx context.Context, cfg *packages.Config, patterns []string) error {
	budget := &loaderBudget{cfg: cfg, ctx: ctx, left: loaderMaxOutput}
	words, files := loaderQueries(patterns)
	if len(words) > 0 || len(patterns) == 0 {
		if _, err := budget.measure(words, true); loaderStopped(err) {
			return err
		}
	}
	for _, file := range files {
		dir := filepath.Dir(file)
		if !filepath.IsAbs(dir) {
			abs, err := filepath.Abs(filepath.Join(cfg.Dir, dir))
			if err != nil {
				return fmt.Errorf("resolving the directory of %s: %w", file, err)
			}
			dir = abs
		}
		out, err := budget.measure([]string{dir}, false)
		if loaderStopped(err) {
			return err
		}
		if err == nil && listsGoFiles(out) {
			continue
		}
		if _, err := budget.measure([]string{file}, true); loaderStopped(err) {
			return err
		}
	}
	return nil
}

// loaderStopped는 질의가 상한이나 기한 때문에 끝났는지 본다.
func loaderStopped(err error) bool {
	return errors.Is(err, ErrProcessOutput) || errors.Is(err, context.DeadlineExceeded)
}

// measure는 go list 하나를 남은 기한과 출력 안에서 돌리고 쓴 만큼 뺀다. discard면 출력을 간직하지 않는다.
func (b *loaderBudget) measure(words []string, discard bool) ([]byte, error) {
	deadline, _ := b.ctx.Deadline()
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return nil, fmt.Errorf("go list: %w", context.DeadlineExceeded)
	}
	env := b.cfg.Env
	if b.cfg.Dir != "" {
		env = append(slices.Clip(env), "PWD="+b.cfg.Dir) // go/packages와 같다 — 링크를 거친 경로를 그대로 쓰게 한다
	}
	out, size, err := Process{Args: append([]string{"go", "list"}, goListArgs(b.cfg, words)...), Dir: b.cfg.Dir, Env: env,
		Deadline: remaining, MaxStdout: b.left, Discard: discard}.run()
	b.left -= size
	if errors.Is(err, ErrProcessOutput) {
		return nil, fmt.Errorf("go list: %w: loading these packages needs more than %d bytes of metadata", ErrProcessOutput, loaderMaxOutput)
	}
	return out, err
}

// loaderQueries는 패턴을 go list에 한 번에 넘길 낱말과 file= 질의의 파일로 가른다.
func loaderQueries(patterns []string) (words, files []string) {
	for _, pattern := range patterns {
		if file, ok := strings.CutPrefix(pattern, "file="); ok {
			files = append(files, file)
		} else {
			words = append(words, strings.TrimPrefix(pattern, "pattern="))
		}
	}
	return words, files
}

// listsGoFiles는 go list 출력에 질의가 직접 고른(의존이 아닌) 패키지 중 Go 파일이 있는 것이 있는지 본다. 없으면
// go/packages가 파일을 임시 패키지로 다시 물을 수 있다. 읽지 못한 출력은 없다고 본다 — 확인을 한 번 더 할 뿐이다.
func listsGoFiles(out []byte) bool {
	for dec := json.NewDecoder(bytes.NewReader(out)); dec.More(); {
		var p struct {
			GoFiles, CgoFiles []string
			DepOnly           bool
		}
		if err := dec.Decode(&p); err != nil {
			return false
		}
		if !p.DepOnly && len(p.GoFiles)+len(p.CgoFiles) > 0 {
			return true
		}
	}
	return false
}

// goListArgs는 go/packages(golist.go의 golistargs·jsonFlag)가 이 적재 모드로 넘기는 인자다. 우리가 쓰는 모드 비트만
// 옮긴다. 필드 목록이 같아야 잰 크기가 실제 출력의 크기다.
func goListArgs(cfg *packages.Config, words []string) []string {
	const typed = packages.NeedTypes | packages.NeedTypesInfo
	fields := []string{"Name", "ImportPath", "Error"}
	if cfg.Mode&(packages.NeedFiles|typed) != 0 {
		fields = append(fields, "Dir", "GoFiles", "IgnoredGoFiles", "IgnoredOtherFiles", "CFiles", "CgoFiles", "CXXFiles",
			"MFiles", "HFiles", "FFiles", "SFiles", "SwigFiles", "SwigCXXFiles", "SysoFiles")
		if cfg.Tests {
			fields = append(fields, "TestGoFiles", "XTestGoFiles")
		}
	}
	if cfg.Mode&typed != 0 {
		fields = append(fields, "CompiledGoFiles")
	}
	if cfg.Mode&packages.NeedImports != 0 {
		fields = append(fields, "DepOnly", "Imports", "ImportMap")
		if cfg.Tests {
			fields = append(fields, "TestImports", "XTestImports")
		}
	}
	if cfg.Mode&packages.NeedModule != 0 {
		fields = append(fields, "Module")
	}
	args := []string{"-e", "-json=" + strings.Join(fields, ","),
		fmt.Sprintf("-compiled=%t", cfg.Mode&(typed|packages.NeedSyntax) != 0),
		fmt.Sprintf("-test=%t", cfg.Tests), "-export=false",
		fmt.Sprintf("-deps=%t", cfg.Mode&packages.NeedImports != 0),
		fmt.Sprintf("-find=%t", !cfg.Tests && cfg.Mode&(packages.NeedImports|typed|packages.NeedSyntax) == 0),
		"-buildvcs=false", "-pgo=off"}
	return append(append(append(args, cfg.BuildFlags...), "--"), words...)
}
