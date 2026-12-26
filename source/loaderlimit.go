// go list 출력의 상한. go/packages는 go list의 표준 출력을 스스로 끝까지 메모리에 모으고, 그 버퍼를 바꿔 끼울 자리를
// 주지 않는다. 그래서 같은 인자의 go list를 우리 실행기로 먼저 돌려 출력 크기만 재고, 상한 안에서 끝난 질의만
// go/packages에 넘긴다. 메타데이터를 한 번 더 읽는 비용이 들지만(빌드·모듈 캐시는 데워진다) 상한을 넘은 출력을
// 모으거나 일부만 읽은 문서를 내지 않는다.
package source

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"
)

// loaderMaxOutput은 go list 한 번의 표준 출력 상한이다. x/tools 전체(의존·테스트 포함)가 1 MiB에 못 미치므로 정상
// 저장소는 닿지 않는다. 테스트가 줄인다.
var loaderMaxOutput int64 = 128 << 20

// checkLoaderOutput은 go/packages가 cfg·patterns로 띄울 go list의 출력이 상한 안인지 먼저 확인한다. 상한이나 기한을
// 넘은 것만 오류다. go list 자체의 실패는 이어지는 packages.Load가 해결 방향을 담아 보고하므로 여기서는 넘긴다.
func checkLoaderOutput(cfg *packages.Config, patterns []string, deadline time.Duration) error {
	for _, words := range loaderQueries(cfg.Dir, patterns) {
		env := cfg.Env
		if cfg.Dir != "" {
			env = append(slices.Clip(env), "PWD="+cfg.Dir) // go/packages와 같다 — 링크를 거친 경로를 그대로 쓰게 한다
		}
		_, err := Process{Args: append([]string{"go", "list"}, goListArgs(cfg, words)...), Dir: cfg.Dir, Env: env,
			Deadline: deadline, MaxStdout: loaderMaxOutput, Discard: true}.Run()
		if errors.Is(err, ErrProcessOutput) || errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("go list: %w", err)
		}
	}
	return nil
}

// loaderQueries는 go/packages가 패턴마다 띄우는 go list의 낱말 목록들이다. 일반 패턴은 한 번에 묶고, file= 질의는
// 파일의 디렉터리를 따로 묻는다.
func loaderQueries(dir string, patterns []string) [][]string {
	var words []string
	var out [][]string
	for _, pattern := range patterns {
		if file, ok := strings.CutPrefix(pattern, "file="); ok {
			target := filepath.Dir(file)
			if !filepath.IsAbs(target) {
				if abs, err := filepath.Abs(filepath.Join(dir, target)); err == nil {
					target = abs
				}
			}
			out = append(out, []string{target})
			continue
		}
		words = append(words, strings.TrimPrefix(pattern, "pattern="))
	}
	if len(words) > 0 || len(patterns) == 0 {
		out = append(out, words)
	}
	return out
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
