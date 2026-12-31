// reach·impact --format agent — 순회 문서를 에이전트 컨텍스트에 맞춘 1심볼 1줄 텍스트로 줄인다.
//
// 형식은 계열 공통이다(tsograph의 agent-format). 순회 의미론과 종료 코드는 language-traversal과 같고,
// 여기서는 이미 만든 문서를 줄이기만 한다 — 줄인 것은 개수로 밝힌다(생략한 심볼, 접은 limitation).
package cli

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/ictechgy/gartograph/analysis"
	"github.com/ictechgy/gartograph/graph"
)

// formatAgent는 압축 텍스트 형식 이름이다.
const formatAgent = "agent"

const (
	// agentMaxLines는 싣는 도달 심볼 줄 수의 상한이다. 도달 목록은 가까운 순이라 먼 쪽이 빠진다.
	agentMaxLines = 20
	// agentMaxRoots는 머리 줄과 not-found 줄이 이름을 적는 root 수의 상한이다.
	agentMaxRoots = 2
	// agentPreviewRunes는 소스 미리보기의 글자 수 상한이다.
	agentPreviewRunes = 72
	// agentSourceBytes는 미리보기를 위해 읽는 소스 파일의 크기 상한이다.
	agentSourceBytes = 16 << 20
)

// writeAgentTraversal은 순회 문서를 압축 텍스트로 쓴다. preview는 위치의 소스 한 줄을 돌려준다(읽을 수
// 없으면 빈 문자열, 그때는 미리보기 칸이 빠진다).
func writeAgentTraversal(w io.Writer, doc *traversalDocument, preview func(*traversalLocation) string) error {
	var b bytes.Buffer
	textLine(&b, "%s", agentHeader(doc))
	for _, r := range doc.Reached[:min(len(doc.Reached), agentMaxLines)] {
		textLine(&b, "%s", agentReachedLine(r, preview))
	}
	if omitted := len(doc.Reached) - agentMaxLines; omitted > 0 {
		textLine(&b, "  ... +%d more (re-run with --format json for full list)", omitted)
	}
	var missing []string
	for _, root := range doc.Roots {
		if root.Symbol == nil {
			missing = append(missing, root.ID)
		}
	}
	if len(missing) > 0 {
		textLine(&b, "not-found: %s", capList(missing))
	}
	if n := len(doc.Limitations); n > 0 {
		textLine(&b, "unknown: %d repo-wide limitation(s) (see --format json)", n)
	}
	return emitBytes(w, b.Bytes())
}

// agentHeader는 방향·root·도달 수·실제로 닿은 가장 깊은 단계를 적는 머리 줄이다. 순회가 잘렸을 때만
// 이유를 붙인다 — 잘린 도달 수를 전체로 읽으면 안 된다.
func agentHeader(doc *traversalDocument) string {
	label := "REACH"
	if doc.Direction == analysis.DirectionDependents {
		label = "IMPACT"
	}
	roots := make([]string, len(doc.Roots))
	for i, root := range doc.Roots {
		switch {
		case root.Symbol == nil:
			roots[i] = root.ID + " (not-found)"
		case root.Symbol.Location == nil:
			roots[i] = root.Symbol.QualifiedName
		default:
			roots[i] = fmt.Sprintf("%s (%s)", root.Symbol.QualifiedName, root.Symbol.Location)
		}
	}
	depth := 0
	for _, r := range doc.Reached {
		depth = max(depth, r.Depth)
	}
	line := fmt.Sprintf("[%s] %s | reached:%d | depth:%d", label, capList(roots), len(doc.Reached), depth)
	if doc.Truncated {
		line += " | truncated:" + strings.Join(doc.TruncationReasons, ",")
	}
	return line
}

// agentReachedLine은 도달 심볼 한 줄이다. 위치를 모르면 다시 물을 수 있게 정점 ID를 그 자리에 적고,
// 등급을 매기지 않은 옛 문서는 unassessed로 밝힌다.
func agentReachedLine(r traversalEntry, preview func(*traversalLocation) string) string {
	place, source := r.Symbol.Usr, ""
	if r.Symbol.Location != nil {
		place, source = r.Symbol.Location.String(), preview(r.Symbol.Location)
	}
	evidence := r.Evidence
	if evidence == "" {
		evidence = "unassessed"
	}
	line := fmt.Sprintf("  d%d %s %s [%s]", r.Depth, place, r.Symbol.QualifiedName, evidence)
	if source != "" {
		line += " | " + source
	}
	return line
}

// String은 path:line 표기다.
func (l *traversalLocation) String() string { return fmt.Sprintf("%s:%d", l.Path, l.Line) }

// capList는 앞의 agentMaxRoots개만 잇고 나머지는 개수로 적는다.
func capList(items []string) string {
	if len(items) <= agentMaxRoots {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s +%d", strings.Join(items[:agentMaxRoots], ", "), len(items)-agentMaxRoots)
}

// sourcePreview는 project 안 소스의 한 줄을 공백을 접어 돌려준다. 읽을 수 없으면 빈 문자열이다.
// 심링크를 푼 경로가 project 밖이면 읽지 않는다 — //line 지시문과 링크는 분석 대상이 고르므로, 그대로
// 따르면 소스가 아닌 파일의 내용이 출력에 섞인다.
func sourcePreview(project string) func(*traversalLocation) string {
	return func(loc *traversalLocation) string {
		path, err := filepath.EvalSymlinks(filepath.Join(project, filepath.FromSlash(loc.Path)))
		if err != nil {
			return ""
		}
		if rel, err := filepath.Rel(project, path); err != nil || !filepath.IsLocal(rel) {
			return ""
		}
		data, err := graph.ReadRegularFile(path, agentSourceBytes)
		if err != nil {
			return ""
		}
		lines := bytes.SplitN(data, []byte("\n"), loc.Line+1)
		if len(lines) < loc.Line {
			return ""
		}
		text := []rune(textSafe(strings.Join(strings.Fields(string(lines[loc.Line-1])), " ")))
		return strings.TrimSpace(string(text[:min(len(text), agentPreviewRunes)]))
	}
}

// noPreview는 저장 문서(--graph)의 미리보기다 — 지금 소스가 문서를 만든 소스인지 알 수 없어 엉뚱한 줄을
// 보일 수 있으므로 읽지 않는다.
func noPreview(*traversalLocation) string { return "" }
