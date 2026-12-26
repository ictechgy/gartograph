// 파일→정점 매핑과 다중 루트 영향 질의 — "이 파일들이 바뀌면 무엇이 깨지는가".
// git diff 같은 VCS 사실은 cli가 수집하고, 여기서는 문서 위의 순수 해석만 한다.
package analysis

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ictechgy/gartograph/graph"
)

// Affected는 파일 집합에서 해석된 정점들의 역방향 전이 클로저다.
// UnmappedFiles는 어떤 정점으로도 해석되지 않은 파일이다 — .go가 아니거나,
// 삭제됐거나, 수확 범위 밖이다. 조용히 버리면 "변경 없음"으로 오독된다.
type Affected struct {
	Mode          string        `json:"mode"`
	Freshness     string        `json:"freshness"`
	Max           int           `json:"max"`
	DepthLimited  bool          `json:"depthLimited"`
	OutputLimited bool          `json:"outputLimited"`
	Files         []string      `json:"files"`
	Roots         []string      `json:"roots"`
	UnmappedFiles []string      `json:"unmappedFiles,omitempty"`
	Depth         int           `json:"depth"`
	Dependers     []ImpactEntry `json:"dependers"`
	Truncated     bool          `json:"truncated,omitempty"`
	// Limitations은 수확이 보지 못한 영역이다 — 영향 분석은 닫힌 세계를
	// 가정하므로 부분 수확 위의 결과임을 소비자에게 남긴다.
	Limitations []string `json:"limitations,omitempty"`
}

// AffectedByFiles는 files에 선언된 정점과 extraRoots를 합쳐 역방향 BFS를 돌린다.
// extraRoots에 문서에 없는 정점이 있으면 ErrNotFound다 — 없는 루트를 조용히
// 버리면 소비자가 "영향 없음"으로 오독한다.
// 파일의 패키지 정점, 추가 루트, 의존자의 정점 종류는 한 번 만든 ID 색인 하나로 찾는다.
func AffectedByFiles(d *graph.Document, files, extraRoots []string,
	depth, maxEntries int) (*Affected, error) {
	byID := graph.VertexIndex(d)
	roots, unmapped := verticesForFiles(d, byID, files)
	var missing []string
	for _, r := range extraRoots {
		if byID[r] != nil {
			roots = append(roots, r)
		} else {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, strings.Join(missing, ", "))
	}
	roots = dedupeSorted(roots)
	dep, trunc, depthLimited := impactFrom(graph.KindedIncoming(d), byID, roots, depth, maxEntries)
	return &Affected{
		Mode: "snapshot-files", Freshness: "unverified", Max: maxEntries, DepthLimited: depthLimited, OutputLimited: trunc,
		Files: dedupeSorted(append([]string(nil), files...)),
		Roots: roots, UnmappedFiles: unmapped,
		Depth: depth, Dependers: dep, Truncated: trunc,
		Limitations: d.Limitations,
	}, nil
}

// VerticesForFiles는 파일 경로를 정점 ID로 해석한다.
// 심볼·타입 정점은 position.file로, 패키지 정점은 파일의 디렉터리로 맞춘다 —
// 패키지 정점까지 루트에 넣어야 파일 수준 변경이 import 의존자에게도 전이된다.
// 상대 경로는 문서의 Root 기준으로 절대화한다 — Position.File은 절대 경로다.
func VerticesForFiles(d *graph.Document, files []string) (roots, unmapped []string) {
	return verticesForFiles(d, graph.VertexIndex(d), files)
}

// verticesForFiles는 VerticesForFiles의 본체로, 패키지 정점의 존재를 미리 만든 ID 색인(byID)으로 본다 —
// 파일마다 정점 목록을 훑으면 변경 파일이 수천 개인 diff에서 비용이 파일 수 × 정점 수가 된다.
// AffectedByFiles는 추가 루트 확인과 영향 BFS에도 같은 색인을 쓴다.
func verticesForFiles(d *graph.Document, byID map[string]*graph.Vertex,
	files []string) (roots, unmapped []string) {
	real := realPaths{}
	byFile := map[string][]string{}
	for _, v := range d.Vertices {
		if v.Position != nil {
			abs := real.file(v.Position.File)
			byFile[abs] = append(byFile[abs], v.ID)
		}
	}
	seen := map[string]bool{}
	for _, f := range files {
		// .go가 아닌 파일은 정점을 선언하지 않는다 — README를 패키지
		// 정점에 매핑하면 문서 변경이 코드 영향으로 둔갑한다.
		if !strings.HasSuffix(f, ".go") {
			unmapped = append(unmapped, f)
			continue
		}
		abs := f
		if !filepath.IsAbs(abs) {
			// 상대 경로는 문서 루트 기준이다 — 수확 당시의 --dir과 같은 기준.
			abs = filepath.Join(d.Root, f)
		}
		abs = real.file(abs)
		matched := false
		for _, id := range byFile[abs] {
			if !seen[id] {
				seen[id] = true
				roots = append(roots, id)
			}
			matched = true
		}
		// 경로로 만든 ID가 같은 이름의 심볼(pkg.F)이나 외부 패키지와 겹칠 수 있다 — 모듈 안 패키지 정점만 받는다.
		if pkg := packageForFile(d, abs, real); byID[pkg] != nil && byID[pkg].Kind == graph.KindPackage &&
			!byID[pkg].External {
			if !seen[pkg] {
				seen[pkg] = true
				roots = append(roots, pkg)
			}
			matched = true
		}
		if !matched {
			unmapped = append(unmapped, f)
		}
	}
	sort.Strings(roots)
	sort.Strings(unmapped)
	return roots, unmapped
}

// packageForFile은 파일이 속한 디렉터리의 패키지 정점 ID를 만든다.
// 루트 디렉터리의 파일은 모듈 경로 자체가 패키지 ID다.
// 기준은 파일이 속한 모듈의 go.mod 위치다(fileModule) — go.work 워크스페이스면 파일을 담는 워크스페이스
// 모듈, 아니면 ModuleDir이다. --dir이 모듈 하위를 가리키면 Root 기준 상대 경로는 패키지 경로와 어긋난다.
// ModuleDir이 없는 옛 문서는 Root로 폴백한다.
// 모듈 밖의 파일(외부 의존)은 모듈 상대 경로가 성립하지 않아 ""를 돌려준다.
func packageForFile(d *graph.Document, absFile string, real realPaths) string {
	modulePath, base := fileModule(d, absFile, real.dir)
	if modulePath == "" || base == "" {
		return ""
	}
	rel, err := filepath.Rel(real.dir(base), filepath.Dir(absFile))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	if rel == "." {
		return modulePath
	}
	return modulePath + "/" + filepath.ToSlash(rel)
}

// realPaths는 디렉터리의 실제 경로 캐시다. git은 저장소 경로를 심볼릭 링크를 푼 형태로 내고 수확은 --dir에 적힌
// 형태를 남기므로(macOS의 /tmp와 /private/tmp) 글자로 견주면 같은 파일이 다른 파일이 되어 영향 목록이 조용히
// 빈다. 저장 문서의 경로는 이 머신에 없을 수 있어 풀지 못하면 어휘적으로 정리한 경로를 쓴다.
type realPaths map[string]string

// dir은 디렉터리의 실제 절대 경로다. 없는 디렉터리는 존재하는 가장 가까운 조상만 푼다 — 삭제된 파일의 경로도 같은
// 기준으로 맞아야 한다.
func (r realPaths) dir(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	if resolved, ok := r[abs]; ok {
		return resolved
	}
	resolved := abs
	for cur, rest := abs, ""; ; cur, rest = filepath.Dir(cur), filepath.Join(filepath.Base(cur), rest) {
		if found, err := filepath.EvalSymlinks(cur); err == nil {
			resolved = filepath.Join(found, rest)
			break
		}
		if filepath.Dir(cur) == cur {
			break
		}
	}
	r[abs] = resolved
	return resolved
}

// file은 파일이 놓인 디렉터리만 푼 경로다 — 파일 자체가 링크이면 go와 git 모두 링크의 이름을 쓴다.
func (r realPaths) file(path string) string {
	return filepath.Join(r.dir(filepath.Dir(path)), filepath.Base(path))
}

// dedupeSorted는 정렬하고 중복을 제거한다 — 출력 계약의 결정성을 위해.
func dedupeSorted(ids []string) []string {
	sort.Strings(ids)
	out := ids[:0]
	for i, id := range ids {
		if i > 0 && id == ids[i-1] {
			continue
		}
		out = append(out, id)
	}
	return out
}
