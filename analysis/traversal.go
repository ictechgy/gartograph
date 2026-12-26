package analysis

import (
	"cmp"
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/ictechgy/gartograph/graph"
)

// isthmus language-traversal v1의 상한이다 — 넘는 문서는 소비자가 거부한다.
const (
	// MaxTraversalDepth는 depth 상한이다.
	MaxTraversalDepth = 128
	// MaxTraversalReached는 도달 정점 수 상한이다.
	MaxTraversalReached = 100_000
	// MaxTraversalRoots는 한 문서의 root 수 상한이다.
	MaxTraversalRoots = 10_000
	// MaxRootsPerReached는 정점 하나가 싣는 root 인덱스 상한이다(넘으면 rootsTruncated).
	MaxRootsPerReached = 64
	// decisiveRoots는 정점의 행을 정하는 더 작은 root 수다 — 싣는 64개와 rootsTruncated를 정하는
	// 65번째. 정점이 자기 아닌 더 작은 root를 이만큼 가졌으면 더 큰 root가 닿아도 그 행은 그대로다.
	decisiveRoots = MaxRootsPerReached + 1
	// dominatingRoots는 전파를 멈추게 하는 더 작은 root 수다. 하류 정점이 root면 자기 인덱스가
	// 빠지므로 decisiveRoots보다 하나 더 둔다 — 그래야 모든 정점이 자기 아닌 가장 작은 root
	// decisiveRoots개를 정확한 단계와 함께 가진다(hasDepthCut이 그 개수에 기댄다).
	dominatingRoots = decisiveRoots + 1
	// evidenceMemoryBytes는 정확한 등급 비교(root당 비트 하나)가 쓸 메모리 상한이다.
	evidenceMemoryBytes = 64 << 20
)

// 순회 방향이다. dependencies는 root가 기대는 쪽(호출·참조 대상), dependents는 root에
// 기대는 쪽(호출자·참조자)이다.
const (
	DirectionDependencies = "dependencies"
	DirectionDependents   = "dependents"
)

// 근거 등급이다. 등급의 간선 집합은 포개진다(direct ⊂ candidate).
const (
	EvidenceDirect    = "direct"
	EvidenceCandidate = "candidate"
)

// TraversalRequest는 다중 root 순회 요청이다. Roots의 순서가 결과 root 인덱스의
// 뜻이다 — 정점이 아닌 id도 자리를 지키며(아무것에도 닿지 않는다), 호출자가
// root-not-found로 신고한다.
type TraversalRequest struct {
	Roots      []string
	Direction  string
	MaxDepth   int
	MaxReached int
	// TypeEdges는 타입 간선 순회 모드다(TypeEdgesMembers·TypeEdgesAll, typeedges.go). 빈 값은 all(이전
	// 동작)이다 — 라이브러리 호출의 기본을 바꾸지 않고, CLI가 기본값(members)을 정한다.
	TypeEdges string
	// evidenceMemory는 등급 비교 메모리 상한이다(0이면 기본값) — 근사 경로 테스트용.
	evidenceMemory int
}

// TraversalReached는 도달 정점 하나다.
type TraversalReached struct {
	ID            string
	Via           string
	Depth         int
	Roots         []int
	Relationships []graph.EdgeKind
	// Evidence는 root별 하한 근거 등급이다. 문서가 팬아웃 간선을 표시하지 않았으면 비어 있다.
	Evidence string
}

// TraversalResult는 순회 결과다.
type TraversalResult struct {
	Reached           []TraversalReached
	TruncationReasons []string
	RootsTruncated    bool
	// EvidenceClassified는 근거 등급을 매겼는지다(문서의 DispatchEvidence).
	EvidenceClassified bool
	// EvidenceApproximated는 메모리 상한 때문에 등급을 보수적으로(약하게) 근사했는지다.
	EvidenceApproximated bool
	// TypeEdgesNarrowed는 members 모드 때문에 닿지 않은 정점 수다(같은 root·깊이로 all이 더 닿는 정점,
	// countNarrowed).
	TypeEdgesNarrowed int
	// FieldTypesInferred는 members 모드가 필드의 타입을 표기 문자열에서 짐작했는지다(InferredFieldTypes).
	FieldTypesInferred bool
}

// Traverse는 모든 root를 한 번에 출발시키는 단계 동기 너비 우선 순회다(isthmus
// language-traversal v1 의미). 행의 정의는 pythograph·tsograph와 같고, 전파 규칙은 다르다(아래).
//   - reached는 자기 자신이 아닌 root에서 간선 1개 이상으로(깊이 상한 안) 닿은 정점이다.
//     다른 root에서 닿은 root도 싣되 roots에는 그 다른 root만 넣는다.
//   - depth는 그 root 중 가장 가까운 것까지의 거리, via는 가장 가까운 root(같으면 작은
//     인덱스)에서 depth-1 거리인 선행 정점 중 UTF-16 순서로 가장 작은 것이다.
//   - 단계마다 이웃에 도착한 root를 인덱스 오름차순으로 받아들인다. 정점이 자기 아닌 더 작은 인덱스
//     root를 66개(dominatingRoots) 이상 가졌으면 더 큰 root는 그 정점에서 전파를 멈춘다 — 출력(작은
//     인덱스 64개·depth·via)도, depth 잘림 판정(decisiveRoots, 65개)도 바꿀 수 없다.
//   - rootsTruncated는 싣는 행의 roots를 64개로 잘랐을 때만 참이다. MaxReached(--max)로 빠진 행은
//     보지 않는다 — max-reached가 이미 문서가 부분이라고 알린다. 전파 중단 여부와 무관하므로 root
//     순서에도 흔들리지 않는다.
//
// pythograph·tsograph는 도착 순서대로 받아들이고 65개 하나로 전파와 잘림 판정을 함께 정한다. 행은
// 같지만 두 가지가 갈릴 수 있다. 최단 경로에서 막혔다가 더 긴 경로로 마지막 단계에 늦게 닿은 root를
// 그쪽은 depth 잘림으로 셀 수 있다(이쪽은 세지 않는다). 그쪽은 전파 중단이 있었으면 --max로 빠진
// 행 때문이어도 rootsTruncated를 단다.
//
// 간선은 impact와 같은 의존 간선 전부(contains 제외)다. TypeEdges가 members면 필드 선언에서 나온
// 타입 구조 간선을 필드 정점의 간선으로 옮긴다(typeedges.go).
func Traverse(d *graph.Document, req TraversalRequest) *TraversalResult {
	adj, moved := buildTraversalAdjacency(d, req.Direction, false, req.TypeEdges)
	prop := propagate(adj, req.Roots, req.MaxDepth)
	rows := reachedRows(adj, prop.levels, req.Roots)
	res := &TraversalResult{EvidenceClassified: d.DispatchEvidence,
		FieldTypesInferred: req.TypeEdges == TypeEdgesMembers && InferredFieldTypes(d)}
	if len(moved) > 0 {
		res.TypeEdgesNarrowed = countNarrowed(d, req.Direction, req.Roots, req.MaxDepth, rows)
	}
	if prop.depthCut {
		res.TruncationReasons = append(res.TruncationReasons, "depth")
	}
	if len(rows) > req.MaxReached {
		rows = rows[:req.MaxReached]
		res.TruncationReasons = append(res.TruncationReasons, "max-reached")
	}
	var evidenceOf func(string) string
	if res.EvidenceClassified {
		evidenceOf, res.EvidenceApproximated = evidenceTiers(d, req, adj, prop.levels)
	}
	// rootsTruncated는 싣는 행만 본다. 전파를 멈춘 정점은 자기 아닌 더 작은 root를 dominatingRoots개
	// 이상 가져 그 행이 언제나 64개를 넘는다 — 그 행이 실리면 여기서 잡히고, --max로 빠졌으면 문서의
	// 어느 목록도 잘리지 않았다.
	for i := range rows {
		if len(rows[i].Roots) > MaxRootsPerReached {
			rows[i].Roots = rows[i].Roots[:MaxRootsPerReached]
			res.RootsTruncated = true
		}
		if evidenceOf != nil {
			rows[i].Evidence = evidenceOf(rows[i].ID)
		}
	}
	res.Reached = rows
	return res
}

// pairKey는 순회 방향 기준의 (출발, 도착) 쌍이다.
type pairKey struct{ from, to string }

// traversalAdjacency는 방향에 맞춘 이웃·선행 목록과 쌍별 간선 종류다.
type traversalAdjacency struct {
	next  map[string][]string
	prev  map[string][]string // UTF-16 순
	kinds map[pairKey][]graph.EdgeKind
	// weak는 모든 관계가 팬아웃(Candidate)인 쌍이다 — 근거 등급 비교의 재료.
	weak []pairKey
}

// buildTraversalAdjacency는 의존 간선(contains 제외)을 순회 방향 쌍으로 모은다.
// directOnly면 확정 관계가 하나라도 있는 쌍만 남긴다(direct 등급 그래프). typeEdges가 members면
// 필드 구조 간선을 옮긴 재료 간선을 쓰고, 옮긴 (타입, 필드 타입) 쌍을 함께 돌려준다.
func buildTraversalAdjacency(d *graph.Document, direction string, directOnly bool,
	typeEdges string) (*traversalAdjacency, []pairKey) {
	adj := &traversalAdjacency{
		next: map[string][]string{}, prev: map[string][]string{}, kinds: map[pairKey][]graph.EdgeKind{},
	}
	edges, moved := traversalEdges(d, typeEdges)
	direct := map[pairKey]bool{}
	var order []pairKey
	for _, e := range edges {
		key := pairKey{e.from, e.to}
		if direction == DirectionDependents {
			key = pairKey{e.to, e.from}
		}
		if _, seen := adj.kinds[key]; !seen {
			order = append(order, key)
		}
		adj.kinds[key] = mergeKinds(adj.kinds[key], []graph.EdgeKind{e.kind})
		direct[key] = direct[key] || !e.candidate
	}
	for _, key := range order {
		if !direct[key] {
			adj.weak = append(adj.weak, key)
			if directOnly {
				continue
			}
		}
		adj.next[key.from] = append(adj.next[key.from], key.to)
		adj.prev[key.to] = append(adj.prev[key.to], key.from)
	}
	for _, preds := range adj.prev {
		sort.Slice(preds, func(i, j int) bool { return utf16Less(preds[i], preds[j]) })
	}
	return adj, moved
}

// propagation은 전파 결과다.
type propagation struct {
	levels   map[string]heldRoots // 정점 → 가진 root(인덱스 오름차순, 처음 닿은 단계)
	depthCut bool
}

// heldRoot는 정점이 가진 root 하나다: root 인덱스와 처음 닿은 단계.
type heldRoot struct{ index, level int }

// heldRoots는 정점 하나가 가진 root 목록이다(root 인덱스 오름차순). 정렬해 두면 보유 여부와
// "r보다 작은 인덱스 수"(dominated)를 이분 탐색으로 센다 — 맵이면 그 셈이 도착마다 보유 전체를
// 훑어, root가 많은 순회에서 전파 시간의 절반 가까이를 썼다.
type heldRoots []heldRoot

// search는 r보다 작은 인덱스 수(r이 들어갈 자리)와 r을 가졌는지다.
func (h heldRoots) search(r int) (int, bool) {
	return slices.BinarySearchFunc(h, r, func(e heldRoot, target int) int { return cmp.Compare(e.index, target) })
}

// level은 root r이 처음 닿은 단계다. 갖지 않았으면 false다.
func (h heldRoots) level(r int) (int, bool) {
	i, ok := h.search(r)
	if !ok {
		return 0, false
	}
	return h[i].level, true
}

// propagate는 모든 root에서 단계 동기로 전파한다. 단계마다 이웃에 도착하는 root를 먼저 모아
// 인덱스 오름차순으로 받아들인다 — 그래야 결과가 맵 순회 순서에 흔들리지 않고, 경계 정점의
// ID 순서와 root 인덱스 순서가 엇갈려도(큰 인덱스가 먼저 도착해도) 전파 중단(dominated)이 걸린다.
func propagate(adj *traversalAdjacency, roots []string, maxDepth int) propagation {
	p := propagation{levels: map[string]heldRoots{}}
	owners := rootOwners(roots)
	frontier := map[string][]int{}
	for i, r := range roots {
		p.levels[r] = heldRoots{{index: i, level: 0}}
		frontier[r] = []int{i}
	}
	for level := 1; level <= maxDepth && len(frontier) > 0; level++ {
		following := map[string][]int{}
		for nb, arrived := range arrivals(adj, frontier) {
			owner, isRoot := owners[nb]
			if !isRoot {
				owner = -1
			}
			spread(p.levels, owner, nb, arrived, level, following)
		}
		frontier = following
	}
	p.depthCut = hasDepthCut(adj, p.levels, owners, frontier)
	return p
}

// arrivals는 이번 단계에 이웃마다 도착하는 root 인덱스다(오름차순, 중복 없음). 한 단계 안에서
// 이웃끼리는 서로의 보유 상태를 읽지 않으므로 이웃을 어떤 순서로 처리해도 결과가 같다.
func arrivals(adj *traversalAdjacency, frontier map[string][]int) map[string][]int {
	out := map[string][]int{}
	for node, roots := range frontier {
		for _, nb := range adj.next[node] {
			out[nb] = append(out[nb], roots...)
		}
	}
	for nb, roots := range out {
		slices.Sort(roots)
		out[nb] = slices.Compact(roots)
	}
	return out
}

// rootOwners는 root id → 인덱스다(root id는 유일하다고 호출자가 보장한다).
func rootOwners(roots []string) map[string]int {
	owners := make(map[string]int, len(roots))
	for i, r := range roots {
		owners[r] = i
	}
	return owners
}

// spread는 한 단계에 이웃에 도착한 root 인덱스들(오름차순, 중복 없음)을 받아들인다. 오름차순이라
// 처음 막힌 root 뒤의 root는 모두 막힌다(더 작은 인덱스가 줄지 않는다) — 거기서 멈춘다. 그래서
// 정점은 단계마다 root를 dominatingRoots개까지만 더 받는다.
func spread(levels map[string]heldRoots, owner int, nb string, roots []int, level int,
	following map[string][]int) {
	held := levels[nb]
	for _, r := range roots {
		at, ok := held.search(r)
		if ok {
			continue
		}
		if dominated(held, owner, r, dominatingRoots) {
			break
		}
		held = slices.Insert(held, at, heldRoot{index: r, level: level})
		following[nb] = append(following[nb], r)
	}
	levels[nb] = held
}

// dominated는 정점이 자기 아닌 root 중 r보다 작은 인덱스를 이미 need개 이상 가졌는지 본다.
// 보유 목록이 인덱스 오름차순이라 r이 들어갈 자리가 곧 r보다 작은 인덱스 수다.
func dominated(held heldRoots, owner, r, need int) bool {
	smaller, _ := held.search(r)
	if smaller < need {
		return false
	}
	if _, ownerHeld := held.search(owner); ownerHeld && owner < r {
		smaller--
	}
	return smaller >= need
}

// hasDepthCut은 마지막 단계 경계에서 아직 그 root를 갖지 않은 이웃이 있으면 참이다 —
// 깊이 상한이 도달 집합을 잘랐다는 뜻이다. 이웃이 그 root보다 작은 자기 아닌 root를
// decisiveRoots개 이상 가졌으면 뺀다 — 한 걸음 더 가도 그 이웃의 행은 바뀌지 않는다. 전파가 그
// 개수를 정확히 지키므로(dominatingRoots) 최단 경로에서 막혔다가 더 긴 경로로 마지막 단계에 늦게
// 닿은 root를 잘림으로 오인하지 않는다.
func hasDepthCut(adj *traversalAdjacency, levels map[string]heldRoots, owners map[string]int,
	frontier map[string][]int) bool {
	for node, roots := range frontier {
		for _, nb := range adj.next[node] {
			owner, isRoot := owners[nb]
			if !isRoot {
				owner = -1
			}
			held := levels[nb]
			for _, r := range roots {
				if _, ok := held.search(r); !ok && !dominated(held, owner, r, decisiveRoots) {
					return true
				}
			}
		}
	}
	return false
}

// reachedRows는 단계 기록에서 도달 행을 만든다. (depth, UTF-16 id) 순이다.
func reachedRows(adj *traversalAdjacency, levels map[string]heldRoots, roots []string) []TraversalReached {
	owners := rootOwners(roots)
	var rows []TraversalReached
	for node, held := range levels {
		row, ok := reachedRow(adj, levels, node, held, owners)
		if ok {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Depth != rows[j].Depth {
			return rows[i].Depth < rows[j].Depth
		}
		return utf16Less(rows[i].ID, rows[j].ID)
	})
	return rows
}

// reachedRow는 정점 하나의 행이다. 자기 아닌 root가 없으면 false다. 보유 목록이 인덱스
// 오름차순이라 처음 만난 가장 짧은 단계의 root가 가장 가까운 root(같으면 작은 인덱스)다.
func reachedRow(adj *traversalAdjacency, levels map[string]heldRoots, node string,
	held heldRoots, owners map[string]int) (TraversalReached, bool) {
	owner, isRoot := owners[node]
	var idx []int
	depth, nearest := 0, -1
	for _, h := range held {
		if isRoot && h.index == owner {
			continue
		}
		idx = append(idx, h.index)
		if nearest < 0 || h.level < depth {
			depth, nearest = h.level, h.index
		}
	}
	if len(idx) == 0 {
		return TraversalReached{}, false
	}
	via := ""
	for _, pred := range adj.prev[node] {
		if lv, ok := levels[pred].level(nearest); ok && lv == depth-1 {
			via = pred
			break
		}
	}
	return TraversalReached{ID: node, Via: via, Depth: depth, Roots: idx,
		Relationships: adj.kinds[pairKey{via, node}]}, true
}

// evidenceTiers는 정점의 root별 하한 근거 등급 함수를 만든다: 깊이 상한 안에서 정점에
// 닿는 root 각각의 가장 강한 등급 중 가장 약한 것. 팬아웃 간선의 출발점에 닿지 못하는
// root는 두 등급에서 같게 닿으므로 비교에서 뺀다. 비트 집합이 메모리 상한을 넘으면
// 약하게 적을 수는 있어도 부풀리지 않는 근사로 바꾼다.
func evidenceTiers(d *graph.Document, req TraversalRequest, full *traversalAdjacency,
	levels map[string]heldRoots) (func(string) string, bool) {
	sources := map[string]bool{}
	for _, key := range full.weak {
		sources[key.from] = true
	}
	compared := weakTouchingRoots(full, req.Roots, sources, req.MaxDepth)
	if len(compared) == 0 {
		return func(string) string { return EvidenceDirect }, false
	}
	limit := req.evidenceMemory
	if limit == 0 {
		limit = evidenceMemoryBytes
	}
	words := (len(compared) + 63) / 64
	if estimate := len(d.Vertices) * (words*8 + 48) * 3; estimate > limit {
		return approximateEvidence(full, levels), true
	}
	fullBits := reachBits(full, compared, req.MaxDepth)
	directAdj, _ := buildTraversalAdjacency(d, req.Direction, true, req.TypeEdges)
	directBits := reachBits(directAdj, compared, req.MaxDepth)
	return func(node string) string {
		if slices.Equal(fullBits[node], directBits[node]) {
			return EvidenceDirect
		}
		return EvidenceCandidate
	}, false
}

// weakTouchingRoots는 깊이 상한 안에서 팬아웃 간선의 출발점에 닿을 수 있는 root다
// (입력 순서). 출발점에서 선행 정점을 따라 maxDepth-1 걸음 거슬러 올라간다.
func weakTouchingRoots(full *traversalAdjacency, roots []string, sources map[string]bool, maxDepth int) []string {
	seen := map[string]bool{}
	var frontier []string
	for s := range sources {
		seen[s] = true
		frontier = append(frontier, s)
	}
	for step := 1; step < maxDepth && len(frontier) > 0; step++ {
		var following []string
		for _, node := range frontier {
			for _, pred := range full.prev[node] {
				if !seen[pred] {
					seen[pred] = true
					following = append(following, pred)
				}
			}
		}
		frontier = following
	}
	var out []string
	for _, r := range roots {
		if seen[r] {
			out = append(out, r)
		}
	}
	return out
}

// reachBits는 root마다 비트 하나를 두고 단계 동기로 전파해, 깊이 상한 안에서 각 정점에
// 닿는 root 비트 집합을 구한다. 비트 위치는 roots 순번이다.
func reachBits(adj *traversalAdjacency, roots []string, maxDepth int) map[string][]uint64 {
	words := (len(roots) + 63) / 64
	seen := map[string][]uint64{}
	frontier := map[string][]uint64{}
	for i, r := range roots {
		orBit(seen, r, words, i)
		orBit(frontier, r, words, i)
	}
	for step := 0; step < maxDepth && len(frontier) > 0; step++ {
		following := map[string][]uint64{}
		for node, bits := range frontier {
			for _, nb := range adj.next[node] {
				have := ensureBits(seen, nb, words)
				var fresh []uint64
				for w := range bits {
					if add := bits[w] &^ have[w]; add != 0 {
						if fresh == nil {
							fresh = ensureBits(following, nb, words)
						}
						have[w] |= add
						fresh[w] |= add
					}
				}
			}
		}
		frontier = following
	}
	return seen
}

// orBit은 정점의 비트 집합에 비트 하나를 켠다.
func orBit(m map[string][]uint64, node string, words, bit int) {
	ensureBits(m, node, words)[bit/64] |= 1 << (bit % 64)
}

// ensureBits는 정점의 비트 집합을 (없으면 만들어) 돌려준다.
func ensureBits(m map[string][]uint64, node string, words int) []uint64 {
	bits, ok := m[node]
	if !ok {
		bits = make([]uint64, words)
		m[node] = bits
	}
	return bits
}

// approximateEvidence는 메모리 상한을 넘을 때의 보수적 등급이다. root에서 닿은 출발점을
// 가진 팬아웃 간선의 도착점에서 깊이 제한 없이 닿는 정점을 candidate로 표시한다. 어느
// 표시에도 들지 않는 정점은 모든 root에서 팬아웃 간선 없이 닿으므로 정확히 direct다.
func approximateEvidence(full *traversalAdjacency, levels map[string]heldRoots) func(string) string {
	marked := map[string]bool{}
	var stack []string
	for _, key := range full.weak {
		if _, reached := levels[key.from]; reached && !marked[key.to] {
			marked[key.to] = true
			stack = append(stack, key.to)
		}
	}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, nb := range full.next[node] {
			if !marked[nb] {
				marked[nb] = true
				stack = append(stack, nb)
			}
		}
	}
	return func(node string) string {
		if marked[node] {
			return EvidenceCandidate
		}
		return EvidenceDirect
	}
}

// utf16Less는 UTF-16 코드 단위 순서의 비교다(isthmus 계약의 정렬, locale 무관).
// Go 문자열 비교는 UTF-8 바이트 순서라 보조 평면 문자(서로게이트 쌍)와 U+E000~U+FFFF의
// 순서가 UTF-16과 반대가 된다.
func utf16Less(a, b string) bool {
	for a != "" && b != "" {
		ra, na := utf8.DecodeRuneInString(a)
		rb, nb := utf8.DecodeRuneInString(b)
		if ra != rb {
			return utf16Unit(ra) < utf16Unit(rb) ||
				(utf16Unit(ra) == utf16Unit(rb) && ra < rb)
		}
		a, b = a[na:], b[nb:]
	}
	return a == "" && b != ""
}

// utf16Unit은 룬의 첫 UTF-16 코드 단위다(보조 평면은 상위 서로게이트).
func utf16Unit(r rune) rune {
	if r >= 0x10000 {
		return 0xD800 + ((r - 0x10000) >> 10)
	}
	return r
}
