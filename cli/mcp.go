// MCP stdio 서버 — 코딩 에이전트가 프로세스를 띄워 그래프를 되묻는 통로다.
// 전송은 개행 구분 JSON-RPC 2.0(MCP stdio 전송 규약)이고, 문서는 기동 시
// 한 번 수확해 모든 도구 호출이 같은 스냅샷 위에서 답한다 — 호출마다
// 재수확하면 같은 세션 안에서 그래프가 흔들린다.
package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/ictechgy/gartograph/analysis"
	"github.com/ictechgy/gartograph/config"
	"github.com/ictechgy/gartograph/graph"
	"github.com/ictechgy/gartograph/source"
)

// rpcRequest는 들어오는 JSON-RPC 메시지다. ID가 비어 있으면 알림이다 —
// 알림에는 응답을 돌려보내지 않는다.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// rpcResponse는 JSON-RPC 응답이다. Result와 Error는 상호 배타적이다.
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError는 JSON-RPC 오류 객체다.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// toolCallParams는 tools/call의 params 형식이다.
type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// mcpServer는 수확된 문서 하나를 서빙한다.
type mcpServer struct {
	// captureOptions는 시작 때 선택한 범위다. patch 호출은 현재 세션 그래프와 섞지 않고 새 캡처를 만든다.
	captureOptions *source.Options
	doc            *graph.Document
	dir            string
	cfgPath        string
	protocol       string
	// index는 doc 위의 질의 색인(ID 색인·인접 목록)이다. 문서는 기동 때 한 번 수확하고 바꾸지
	// 않으므로, 처음 쓰는 도구 호출이 만든 색인을 다음 호출이 그대로 쓴다 — 호출마다 다시 만들면
	// 답이 몇 줄이어도 호출마다 문서 크기만큼 기다린다. serve가 요청을 한 줄씩 차례로 처리하므로
	// 잠금이 필요 없고, 문서가 바뀌지 않으니 무효화도 없다.
	index *analysis.Index
}

// queries는 질의 색인을 돌려준다. 처음 부를 때 doc으로 만든다 — 서버를 만든 뒤 doc을 채우는
// 테스트도 첫 도구 호출에서 그 doc의 색인을 얻는다.
func (s *mcpServer) queries() *analysis.Index {
	if s.index == nil {
		s.index = analysis.NewIndex(s.doc)
	}
	return s.index
}

// cmdMcp는 MCP stdio 서버를 띄운다. EOF까지 stdin을 읽는다.
func cmdMcp(args []string, stdout, stderr io.Writer) int {
	return mcpRun(args, os.Stdin, stdout, stderr)
}

// mcpRun은 stdin을 파라미터로 받아 테스트에서 파이프 없이 서버를 구동한다.
func mcpRun(args []string, in io.Reader, stdout, stderr io.Writer) int {
	fs, opts, graphPath := flagSet("mcp", stderr)
	level := fs.String("level", string(graph.LevelSymbol), "harvest level: package|type|symbol")
	configPath := fs.String("config", "",
		"rules file for the rules, metrics, and mapping tools; its exclude sets the harvest scope (default: .gartograph.yml in --dir)")
	if parseFlagsOnly(fs, args, stderr) != nil {
		return 2
	}
	lvl, err := graph.ParseLevel(*level)
	if err != nil {
		return fail(stderr, err)
	}
	opts.Level = lvl
	cfgPath := *configPath
	if cfgPath == "" {
		if found, ok := config.Find(opts.Dir); ok {
			cfgPath = found
		}
	}
	rules, err := harvestRules(cfgPath, *graphPath)
	if err != nil {
		return fail(stderr, err)
	}
	captureOptions := *opts
	doc, err := loadDocWithRules(opts, *graphPath, rules)
	if err != nil {
		return fail(stderr, err)
	}
	srv := &mcpServer{doc: doc, dir: opts.Dir, cfgPath: cfgPath, protocol: "2024-11-05"}
	if *graphPath == "" && *configPath == "" {
		srv.captureOptions = &captureOptions
	}
	return srv.serve(in, stdout, stderr)
}

// harvestRules는 mcp가 수확 범위(exclude)를 정하려고 기동 때 읽는 규칙 파일이다. 수확할 때만 읽는다 — 그 파일을
// 읽지 못한 채 수확하면 범위가 틀린 문서를 세션 내내 서빙하므로, 없거나 깨진 파일은 기동 오류(종료 2)다.
// 저장 문서(--graph)는 수확하지 않아 읽지 않는다(rules·metrics·mapping 도구가 호출 때 읽는다). 규칙 파일이
// 없으면(cfgPath "") nil이다.
func harvestRules(cfgPath, graphPath string) (*config.File, error) {
	if cfgPath == "" || graphPath != "" {
		return nil, nil
	}
	return config.Load(cfgPath)
}

// serve는 EOF까지 한 줄씩 JSON-RPC를 처리한다.
// 상한(maxRPCLine)을 넘은 줄은 끝까지 읽어 버리고 -32600으로 답한 뒤 계속한다 — 잘못된 요청 하나로 수확한
// 스냅샷과 세션을 잃지 않는다. 응답을 쓸 수 없으면(클라이언트가 stdout을 닫음) 끝낸다.
func (s *mcpServer) serve(in io.Reader, out, errOut io.Writer) int {
	r := bufio.NewReaderSize(in, 64*1024)
	w := bufio.NewWriter(out)
	for {
		line, tooLong, readErr := readRPCLine(r)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			textLine(errOut, "mcp: reading stdin: %v", readErr)
			return 2
		}
		var resp *rpcResponse
		switch {
		case tooLong:
			resp = &rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700,
				Message: fmt.Sprintf("parse error: a message line may be at most %d bytes", maxRPCLine)}}
		case len(line) > 0:
			resp = s.handle(line)
		}
		if resp != nil {
			if err := writeRPC(w, resp, errOut); err != nil {
				textLine(errOut, "mcp: writing stdout: %v", err)
				return 2
			}
		}
		if readErr != nil {
			return 0
		}
	}
}

// maxRPCLine은 JSON-RPC 메시지 한 줄의 상한(바이트, 공통 MCP v1 규격 1 MiB)이다.
const maxRPCLine = 1 << 20

// readRPCLine은 개행 앞까지 한 줄을 읽는다(끝의 \r도 뗀다). 상한을 넘은 줄은 간직하지 않고 끝까지 읽어 버린다.
// 마지막 줄은 개행 없이 io.EOF와 함께 올 수 있다.
func readRPCLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong && len(line)+len(bytes.TrimRight(chunk, "\r\n")) > maxRPCLine {
			line, tooLong = nil, true
		}
		if !tooLong {
			line = append(line, chunk...)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r")), tooLong, err
		}
	}
}

// writeRPC는 응답 한 줄을 쓰고 비운다. 인코딩 실패는 그 응답만 잃는다 — 기록하고 계속한다.
func writeRPC(w *bufio.Writer, resp *rpcResponse, errOut io.Writer) error {
	data, err := json.Marshal(resp)
	if err != nil {
		textLine(errOut, "mcp: encoding response: %v", err)
		return nil
	}
	if _, err := w.Write(append(data, '\n')); err != nil {
		return err
	}
	return w.Flush()
}

// mcpProtocols는 이 서버가 지키는 MCP 규격 버전이다(최신 먼저). tools만 쓰는 stdio 서버라 버전 사이에 다른 점이 없다.
var mcpProtocols = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// handle은 메시지 하나를 디스패치한다. 알림은 nil을 돌려 응답을 생략한다.
func (s *mcpServer) handle(line []byte) *rpcResponse {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var batch []json.RawMessage
		if json.Unmarshal(trimmed, &batch) == nil {
			return &rpcResponse{JSONRPC: "2.0", Error: &rpcError{
				Code: -32600, Message: "invalid request: batch requests are not supported"}}
		}
	}
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return &rpcResponse{JSONRPC: "2.0", Error: &rpcError{
			Code: -32700, Message: "parse error: " + err.Error()}}
	}
	notify := len(req.ID) == 0
	reply := func(result any, rpcErr *rpcError) *rpcResponse {
		if notify {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
	}
	switch req.Method {
	case "initialize":
		var rawParams map[string]json.RawMessage
		if err := json.Unmarshal(req.Params, &rawParams); err != nil || rawParams == nil {
			return reply(nil, &rpcError{Code: -32602, Message: "initialize params must be an object"})
		}
		var proto string
		if rawProto, ok := rawParams["protocolVersion"]; !ok || json.Unmarshal(rawProto, &proto) != nil || proto == "" {
			return reply(nil, &rpcError{Code: -32602, Message: "initialize.params.protocolVersion must be a non-empty string"})
		}
		if rawCaps, ok := rawParams["capabilities"]; ok {
			var caps map[string]any
			if json.Unmarshal(rawCaps, &caps) != nil || caps == nil {
				return reply(nil, &rpcError{Code: -32602, Message: "initialize.params.capabilities must be an object"})
			}
		}
		if rawInfo, ok := rawParams["clientInfo"]; ok {
			var info map[string]any
			if json.Unmarshal(rawInfo, &info) != nil || info == nil {
				return reply(nil, &rpcError{Code: -32602, Message: "initialize.params.clientInfo must be an object"})
			}
		}
		// 모르는 버전을 따라 부르면 지키지 못할 규약을 약속한다 — 규격대로 지원하는 최신 버전으로 답한다.
		s.protocol = mcpProtocols[0]
		if slices.Contains(mcpProtocols, proto) {
			s.protocol = proto
		}
		return reply(map[string]any{
			"protocolVersion": s.protocol,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "gartograph", "version": Version},
		}, nil)
	case "ping":
		return reply(map[string]any{}, nil)
	case "tools/list":
		return reply(map[string]any{"tools": mcpTools()}, nil)
	case "tools/call":
		var p toolCallParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return reply(nil, &rpcError{Code: -32602, Message: "invalid params"})
		}
		return reply(s.callTool(p), nil)
	default:
		if notify {
			return nil
		}
		return reply(nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
	}
}

// callTool은 도구 하나를 실행해 MCP 도구 결과를 만든다.
// 도구 안의 실패는 프로토콜 오류가 아니라 isError 콘텐츠다 — 호출 자체는
// 성립했으므로 클라이언트에게 결과물로 돌려준다.
func (s *mcpServer) callTool(p toolCallParams) map[string]any {
	text, err := s.runTool(p.Name, p.Arguments)
	// 빈 그래프의 vertex not found에는 CLI와 같은 이유(그 문서의 limitation)를 붙인다.
	err = emptyGraphHint(s.doc, err)
	result := map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
	}
	if err != nil {
		result["isError"] = true
		result["content"] = []map[string]any{{"type": "text", "text": err.Error()}}
		return result
	}
	result["isError"] = false
	var structured map[string]any
	if json.Unmarshal([]byte(text), &structured) == nil && structured != nil {
		result["structuredContent"] = structured
	}
	return result
}

// runTool은 도구별로 분석을 실행하고 JSON 문자열을 돌려준다.
// 반환 형식은 CLI의 JSON 출력과 같다 — 같은 계약을 두 통로가 공유한다. 보고 도구(cycles·dead·rules·
// metrics)는 CLI 명령과 같은 limitation 조립 함수를 쓴다. 서버에는 baseline이 없어 baselined·staleBaseline
// 키만 빠진다.
func (s *mcpServer) runTool(name string, args json.RawMessage) (string, error) {
	marshal := func(v any) (string, error) {
		b, err := marshalReport(v)
		return string(b), err
	}
	canonical := strings.TrimPrefix(name, "gartograph_")
	switch canonical {
	case "summary":
		return marshal(map[string]any{
			"version": s.doc.Version, "level": s.doc.Level, "module": s.doc.Module,
			"root": s.doc.Root, "roots": s.doc.Roots,
			"vertices": len(s.doc.Vertices), "edges": len(s.doc.Edges),
			"limitations": s.doc.Limitations,
		})
	case "query":
		var a struct {
			ID    string `json:"id"`
			Depth int    `json:"depth"`
			Max   int    `json:"max"`
		}
		if err := json.Unmarshal(args, &a); err != nil || a.ID == "" {
			return "", fmt.Errorf("query needs an \"id\" argument")
		}
		res, err := s.queries().Query(a.ID, a.Depth, a.Max)
		if err != nil {
			return "", err
		}
		return marshal(res)
	case "impact":
		var a struct {
			ID    string   `json:"id"`
			Depth int      `json:"depth"`
			Max   int      `json:"max"`
			Base  string   `json:"base"`
			Head  string   `json:"head"`
			Files []string `json:"files"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "", err
		}
		if a.Base != "" || a.Head != "" {
			if a.ID != "" || len(a.Files) > 0 {
				return "", fmt.Errorf("patch impact base/head cannot be combined with id/files")
			}
			if s.captureOptions == nil {
				return "", fmt.Errorf("patch impact needs a source-backed MCP session without --graph or an external --config; use CLI impact --base with the same scope")
			}
			res, err := runChangeImpact(*s.captureOptions, a.Base, a.Head, a.Depth, a.Max)
			if err != nil {
				return "", err
			}
			return marshal(res)
		}
		if len(a.Files) > 0 {
			var roots []string
			if a.ID != "" {
				roots = []string{a.ID}
			}
			res, err := analysis.AffectedByFiles(s.doc, a.Files, roots, a.Depth, a.Max)
			if err != nil {
				return "", err
			}
			return marshal(res)
		}
		if a.ID == "" {
			return "", fmt.Errorf("impact needs id, files or base (with optional head)")
		}
		res, err := s.queries().FindImpact(a.ID, a.Depth, a.Max)
		if err != nil {
			return "", err
		}
		return marshal(res)
	case "path":
		var a struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := json.Unmarshal(args, &a); err != nil || a.From == "" || a.To == "" {
			return "", fmt.Errorf("path needs \"from\" and \"to\" arguments")
		}
		res, err := s.queries().Path(a.From, a.To)
		if err != nil {
			return "", err
		}
		return marshal(res)
	case "shared":
		var a struct {
			Roots []string `json:"roots"`
		}
		if err := json.Unmarshal(args, &a); err != nil || len(a.Roots) < 2 {
			return "", fmt.Errorf("shared needs at least two \"roots\" vertex IDs")
		}
		res, err := s.queries().Shared(a.Roots)
		if err != nil {
			return "", err
		}
		return marshal(res)
	case "cycles":
		var a struct {
			Level string `json:"level"`
		}
		if err := decodeArguments(args, &a); err != nil {
			return "", err
		}
		lvl := s.doc.Level
		if a.Level != "" {
			parsed, err := graph.ParseLevel(a.Level)
			if err != nil {
				return "", err
			}
			lvl = parsed
		}
		if err := requireLevel(s.doc, lvl); err != nil {
			return "", err
		}
		view, err := s.doc.View(lvl)
		if err != nil {
			return "", err
		}
		return marshal(cyclesReport{
			Cycles: analysis.Cycles(view), Limitations: cyclesLimitations(s.doc, 0),
		})
	case "dead":
		if err := requireLevel(s.doc, graph.LevelSymbol); err != nil {
			return "", err
		}
		var a struct {
			RetainPublic bool     `json:"retainPublic"`
			Roots        []string `json:"roots"`
		}
		if err := decodeArguments(args, &a); err != nil {
			return "", err
		}
		// 루트·도달 집합은 서버의 질의 색인으로 구한다 — 호출마다 도달성 인접 맵을 다시 만들지 않는다.
		roots, unknown := s.queries().RetentionRoots(a.RetainPublic, a.Roots)
		reachable := s.queries().Reachable(roots)
		findings := analysis.Dead(s.doc, reachable)
		return marshal(deadReport{
			Algorithm: "cha", Roots: roots, UnknownRoots: unknown, Unreachable: findings,
			Limitations: deadLimitations(s.doc, "cha", a.RetainPublic, unknown, findings, findings, 0,
				analysis.InferredFieldRetention(s.doc, reachable, roots)),
		})
	case "rules":
		if s.cfgPath == "" {
			return "", fmt.Errorf("no .gartograph.yml found in %s", s.dir)
		}
		cfg, err := config.Load(s.cfgPath)
		if err != nil {
			return "", err
		}
		rep := analysis.CheckRules(s.doc, cfg)
		return marshal(rulesReport{
			Violations: rep.Violations, Unmapped: rep.Unmapped,
			UnmappedExternal:    rep.UnmappedExternal,
			UnmatchedComponents: rep.UnmatchedComponents,
			Limitations:         rulesLimitations(s.doc, cfg, rep, 0),
		})
	case "metrics":
		if s.doc.Level.Rank() < graph.LevelPackage.Rank() {
			return "", fmt.Errorf(
				"metrics needs package-level data; document is %s level", s.doc.Level)
		}
		// metrics는 설정이 선택이다 — 없으면 패키지 단위로 계산한다.
		var cfg *config.File
		var configNotes []string
		if s.cfgPath != "" {
			loaded, err := config.Load(s.cfgPath)
			if err != nil {
				return "", err
			}
			cfg = loaded
		} else {
			configNotes = []string{noRulesFileNote}
		}
		rep := analysis.Metrics(s.doc, cfg)
		return marshal(struct {
			*analysis.MetricsReport
			Limitations []string `json:"limitations,omitempty"`
		}{rep, metricsLimitations(s.doc, configNotes)})
	case "mapping":
		if s.doc.Level.Rank() < graph.LevelPackage.Rank() {
			return "", fmt.Errorf(
				"mapping needs package-level data; document is %s level", s.doc.Level)
		}
		if s.cfgPath == "" {
			return "", fmt.Errorf("no .gartograph.yml found in %s", s.dir)
		}
		cfg, err := config.Load(s.cfgPath)
		if err != nil {
			return "", err
		}
		return marshal(struct {
			*analysis.Mapping
			Limitations []string `json:"limitations,omitempty"`
		}{analysis.MapComponents(s.doc, cfg), s.doc.Limitations})
	default:
		return "", fmt.Errorf("unknown tool %q — see tools/list", name)
	}
}

// decodeArguments는 도구 인자 JSON을 v에 읽는다. arguments가 없으면(tools/call에서 선택 필드다) v는 기본값
// 그대로다. 형식이 틀린 인자는 오류다 — 버리고 기본값으로 답하면 {"retainPublic":"true"}가 공개 API를
// 루트로 삼지 않은 보고를 오류 없이 돌려줘, 소비자가 자기가 고른 옵션의 답이라고 읽는다.
func decodeArguments(args json.RawMessage, v any) error {
	if len(args) == 0 {
		return nil
	}
	if err := json.Unmarshal(args, v); err != nil {
		return fmt.Errorf("invalid arguments: %v (pass the types in the tool's inputSchema from tools/list)", err)
	}
	return nil
}

// mcpTools는 서빙하는 도구 목록과 입력 스키마다.
func mcpTools() []map[string]any {
	obj := func(props map[string]any, required []string) map[string]any {
		schema := map[string]any{"type": "object", "properties": props}
		// JSON Schema의 required는 배열이어야 한다 — nil을 그대로 실으면 "required": null이 되어 스키마를 검증하는
		// 클라이언트(ajv 등)가 도구 정의 자체를 거부한다. 필수 인자가 없으면 키를 뺀다(빈 배열은 draft-04에서
		// 무효라 빼는 쪽이 모든 판에서 유효하다). cartograph MCP도 같은 규칙이다.
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	str := func(desc string) map[string]any {
		return map[string]any{"type": "string", "description": desc}
	}
	num := func(desc string) map[string]any {
		return map[string]any{"type": "integer", "description": desc}
	}
	idProp := map[string]any{"id": str("vertex ID, e.g. example.com/mod/pkg.(T).Method")}
	depthProp := map[string]any{"depth": num("max depth; 0 = full transitive closure")}
	return []map[string]any{
		{"name": "summary",
			"description": "Document metadata: level, module, vertex/edge counts, limitations",
			"inputSchema": obj(map[string]any{}, nil)},
		{"name": "query",
			"description": "Bidirectional neighbors of a vertex: what it depends on and what depends on it",
			"inputSchema": obj(map[string]any{
				"id": idProp["id"], "depth": num("neighbor depth (default 1)"), "max": num("max neighbors per direction"),
			}, []string{"id"})},
		{"name": "impact",
			"description": "Static review candidates: id/files query the session snapshot; base with optional head captures and analyzes separate Git revisions (head omitted: working tree). Never a safety or test-failure prediction.",
			"inputSchema": obj(map[string]any{
				"id": idProp["id"], "depth": depthProp["depth"], "max": num("max dependers"),
				"base": str("base Git commit for patch mode"), "head": str("head Git commit; omit for working tree"),
				"files": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "changed paths in the current session snapshot (no historical caller reconstruction)"},
			}, nil)},
		{"name": "path",
			"description": "Shortest dependency path between two vertices — why does 'from' reach 'to'",
			"inputSchema": obj(map[string]any{
				"from": str("source vertex ID"), "to": str("target vertex ID"),
			}, []string{"from", "to"})},
		{"name": "shared",
			"description": "Reachable-set intersection of two or more roots — what they pull in together and what each pulls alone",
			"inputSchema": obj(map[string]any{
				"roots": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
					"description": "two or more vertex IDs (packages or symbols)"},
			}, []string{"roots"})},
		{"name": "cycles",
			"description": "Dependency cycles at a level (default: the document's level); " +
				"same JSON as `cycles --format json`: {cycles, limitations}",
			"inputSchema": obj(map[string]any{
				"level": str("module|package|type|symbol"),
			}, nil)},
		{"name": "dead",
			"description": "Symbols unreachable from retention roots — graph facts, not delete verdicts; " +
				"same JSON as `dead --format json` (algorithm cha), limitations included",
			"inputSchema": obj(map[string]any{
				"retainPublic": map[string]any{"type": "boolean",
					"description": "retain all exported symbols (use for libraries)"},
				"roots": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
					"description": "extra retention root vertex IDs"},
			}, nil)},
		{"name": "rules",
			"description": "Check layer rules from the rules file (--config, default .gartograph.yml); " +
				"same JSON as `rules --format json`: violations, unmapped packages, limitations",
			"inputSchema": obj(map[string]any{}, nil)},
		{"name": "metrics",
			"description": "Coupling metrics per component (or per package without config): Ca, Ce, instability, orphans; " +
				"same JSON as `metrics --format json`",
			"inputSchema": obj(map[string]any{}, nil)},
		{"name": "mapping",
			"description": "Show how packages resolve to components: mapping, unmapped, unmatched components; " +
				"same JSON as `mapping --format json`",
			"inputSchema": obj(map[string]any{}, nil)},
	}
}
