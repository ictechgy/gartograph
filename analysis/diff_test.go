package analysis

import (
	"slices"
	"strings"
	"testing"

	"github.com/ictechgy/gartograph/graph"
)

// diffDocs는 정점·간선이 주어진 두 문서를 만든다.
func diffDocs() (old, new *graph.Document) {
	old = &graph.Document{
		Level:  graph.LevelSymbol,
		Module: "example.com/m",
		Vertices: []graph.Vertex{
			{ID: "m/a", Kind: graph.KindPackage},
			{ID: "m/a.F", Kind: graph.KindFunc, Package: "m/a", Exported: true},
			{ID: "m/a.gone", Kind: graph.KindFunc, Package: "m/a", Exported: true},
			{ID: "m/a.T", Kind: graph.KindType, Package: "m/a", Exported: true},
			{ID: "m/a.U", Kind: graph.KindType, Package: "m/a", Exported: true},
		},
		Edges: []graph.Edge{
			{From: "m/a.F", To: "m/a.T", Kind: graph.EdgeSignature},
			{From: "m/a.gone", To: "m/a.U", Kind: graph.EdgeSignature},
		},
	}
	new = &graph.Document{
		Level:  graph.LevelSymbol,
		Module: "example.com/m",
		Vertices: []graph.Vertex{
			{ID: "m/a", Kind: graph.KindPackage},
			{ID: "m/a.F", Kind: graph.KindFunc, Package: "m/a", Exported: true},
			{ID: "m/a.T", Kind: graph.KindType, Package: "m/a", Exported: true},
			{ID: "m/a.U", Kind: graph.KindType, Package: "m/a", Exported: true},
			{ID: "m/a.NEW", Kind: graph.KindFunc, Package: "m/a", Exported: true},
		},
		Edges: []graph.Edge{
			{From: "m/a.F", To: "m/a.U", Kind: graph.EdgeSignature},
			{From: "m/a.F", To: "m/a.T", Kind: graph.EdgeSignature},
		},
	}
	return old, new
}

// TestDiff는 정점·간선·시그니처 차이와 breaking 신호를 확인한다.
func TestDiff(t *testing.T) {
	old, new := diffDocs()
	d := DiffDocuments(old, new)

	if len(d.AddedVertices) != 1 || d.AddedVertices[0] != "m/a.NEW" {
		t.Fatalf("added vertices: %+v", d.AddedVertices)
	}
	if len(d.RemovedVertices) != 1 || d.RemovedVertices[0] != "m/a.gone" {
		t.Fatalf("removed vertices: %+v", d.RemovedVertices)
	}
	// 공개 심볼 제거는 breaking이다.
	var removedBreaking bool
	for _, b := range d.Breaking {
		if strings.Contains(b, "m/a.gone") {
			removedBreaking = true
		}
	}
	if !removedBreaking {
		t.Fatalf("removed exported vertex must be breaking: %+v", d.Breaking)
	}
	// m/a.F의 signature 목표에 m/a.U가 추가됐다.
	if len(d.SignatureChanges) != 1 || d.SignatureChanges[0].ID != "m/a.F" ||
		len(d.SignatureChanges[0].Added) != 1 ||
		d.SignatureChanges[0].Added[0] != "m/a.U" {
		t.Fatalf("signature change on m/a.F: %+v", d.SignatureChanges)
	}
	// 간선 diff: F→T는 유지, F→U 추가, gone→U 제거.
	if len(d.AddedEdges) != 1 || len(d.RemovedEdges) != 1 {
		t.Fatalf("edges: %+v %+v", d.AddedEdges, d.RemovedEdges)
	}
}

// TestDiffLevelMismatch는 레벨이 다른 문서 비교가 notes로 보고되는지 확인한다.
// 비교 불가를 에러가 아닌 메모로 남기는 것이 소비자의 판단 재료다.
func TestDiffLevelMismatch(t *testing.T) {
	old := &graph.Document{Level: graph.LevelPackage}
	new := &graph.Document{Level: graph.LevelSymbol}
	d := DiffDocuments(old, new)
	if len(d.Notes) == 0 || !strings.Contains(d.Notes[0], "level mismatch") {
		t.Fatalf("expected level mismatch note: %+v", d.Notes)
	}
}

// TestDiffLimitations는 양쪽 문서의 수확 limitation이 출처와 함께
// diff에 실리는지 확인한다 — 부분 수확 위의 diff는 신호가 아니라
// 수확 구멍일 수 있음을 소비자가 알아야 한다.
func TestDiffLimitations(t *testing.T) {
	old := &graph.Document{Limitations: []string{"2 packages had errors"}}
	new := &graph.Document{Limitations: []string{"1 import omitted"}}
	d := DiffDocuments(old, new)
	if len(d.OldLimitations) != 1 || len(d.NewLimitations) != 1 {
		t.Fatalf("limitations must carry provenance: %+v", d)
	}
}

// TestDiffBreakingOnlyOnRemoval은 추가만 있는 diff가 breaking이 아닌지 확인한다.
func TestDiffBreakingOnlyOnRemoval(t *testing.T) {
	old := &graph.Document{
		Level: graph.LevelSymbol,
		Vertices: []graph.Vertex{
			{ID: "m/a.F", Kind: graph.KindFunc, Exported: true},
		},
	}
	new := &graph.Document{
		Level: graph.LevelSymbol,
		Vertices: []graph.Vertex{
			{ID: "m/a.F", Kind: graph.KindFunc, Exported: true},
			{ID: "m/a.G", Kind: graph.KindFunc, Exported: true},
		},
	}
	d := DiffDocuments(old, new)
	if len(d.Breaking) != 0 || len(d.AddedVertices) != 1 {
		t.Fatalf("pure additions must not be breaking: %+v", d)
	}
}

// hasBreaking은 breaking 목록에 substr을 포함하는 항목이 있는지 본다.
func hasBreaking(d *Diff, substr string) bool {
	for _, b := range d.Breaking {
		if strings.Contains(b, substr) {
			return true
		}
	}
	return false
}

// TestDiffKindChangeBreaking은 공개 심볼의 kind 변경이 breaking인지 확인한다 —
// `func F`가 `var F`로 바뀌면 이름은 같아도 호출부가 깨진다.
func TestDiffKindChangeBreaking(t *testing.T) {
	old := &graph.Document{Vertices: []graph.Vertex{
		{ID: "m/a.F", Kind: graph.KindFunc, Exported: true},
	}}
	new := &graph.Document{Vertices: []graph.Vertex{
		{ID: "m/a.F", Kind: graph.KindVar, Exported: true},
	}}
	d := DiffDocuments(old, new)
	if !hasBreaking(d, "changed kind") {
		t.Fatalf("kind change on exported symbol must be breaking: %+v", d.Breaking)
	}
}

// TestDiffUnexportBreaking은 공개→비공개 전환이 breaking인지 확인한다.
func TestDiffUnexportBreaking(t *testing.T) {
	old := &graph.Document{Vertices: []graph.Vertex{
		{ID: "m/a.F", Kind: graph.KindFunc, Exported: true},
	}}
	new := &graph.Document{Vertices: []graph.Vertex{
		{ID: "m/a.F", Kind: graph.KindFunc},
	}}
	d := DiffDocuments(old, new)
	if !hasBreaking(d, "became unexported") {
		t.Fatalf("exported->unexported must be breaking: %+v", d.Breaking)
	}
	// 반대 방향(비공개→공개)은 새 API일 뿐 breaking이 아니다.
	d2 := DiffDocuments(new, old)
	if hasBreaking(d2, "became unexported") {
		t.Fatalf("unexported->exported must not be breaking: %+v", d2.Breaking)
	}
}

// TestDiffInterfaceGainedMethod는 인터페이스의 메서드 추가가 breaking인지
// 확인한다 — 모듈 안에 구현체가 없어도 소비자의 구현체가 깨진다.
// 새 인터페이스의 메서드는 신규 API이지 breaking이 아니어야 한다.
func TestDiffInterfaceGainedMethod(t *testing.T) {
	old := &graph.Document{
		Vertices: []graph.Vertex{
			{ID: "m/a.I", Kind: graph.KindType, Exported: true, Interface: true},
			{ID: "m/a.(I).Do", Kind: graph.KindMethod, Package: "m/a", Exported: true},
		},
		// 수확기는 메서드 contains를 패키지에서 긋는다 — 판정은 이 모양에서 돌아야 한다.
		Edges: []graph.Edge{
			{From: "m/a", To: "m/a.(I).Do", Kind: graph.EdgeContains},
		},
	}
	new := &graph.Document{
		Vertices: []graph.Vertex{
			{ID: "m/a.I", Kind: graph.KindType, Exported: true, Interface: true},
			{ID: "m/a.(I).Do", Kind: graph.KindMethod, Package: "m/a", Exported: true},
			{ID: "m/a.(I).Run", Kind: graph.KindMethod, Package: "m/a", Exported: true},
			// 새 인터페이스 — 이것의 메서드는 breaking이 아니다.
			{ID: "m/a.J", Kind: graph.KindType, Exported: true, Interface: true},
			{ID: "m/a.(J).New", Kind: graph.KindMethod, Package: "m/a", Exported: true},
		},
		Edges: []graph.Edge{
			{From: "m/a", To: "m/a.(I).Do", Kind: graph.EdgeContains},
			{From: "m/a", To: "m/a.(I).Run", Kind: graph.EdgeContains},
			{From: "m/a", To: "m/a.(J).New", Kind: graph.EdgeContains},
		},
	}
	d := DiffDocuments(old, new)
	if !hasBreaking(d, "gained method") {
		t.Fatalf("interface method addition must be breaking: %+v", d.Breaking)
	}
	if hasBreaking(d, "m/a.J") {
		t.Fatalf("a brand-new interface is new API, not breaking: %+v", d.Breaking)
	}
}

// TestDiffStructFields는 struct 필드 계약의 breaking 분류를 확인한다 —
// apidiff 규칙: 공개 필드 제거·재형은 항상 breaking, 모든 필드가 공개인
// struct의 추가·순서 변경은 unkeyed literal을 깨므로 breaking,
// 비공개 필드가 섞인 struct의 추가는 호환이다.
func TestDiffStructFields(t *testing.T) {
	mk := func(fields ...string) graph.Vertex {
		return graph.Vertex{ID: "m/a.S", Kind: graph.KindType,
			Exported: true, Fields: fields}
	}
	// 순수 추가, 모든 필드 공개 — unkeyed literal이 깨진다.
	d := DiffDocuments(
		&graph.Document{Vertices: []graph.Vertex{mk("A:int", "B:string")}},
		&graph.Document{Vertices: []graph.Vertex{mk("A:int", "B:string", "C:bool")}})
	if !hasBreaking(d, "unkeyed composite literals") || len(d.FieldChanges) != 1 {
		t.Fatalf("all-exported field addition must be breaking: %+v", d)
	}
	// 비공개 필드가 있으면 unkeyed literal이 원래 불가 — 추가는 호환.
	d = DiffDocuments(
		&graph.Document{Vertices: []graph.Vertex{mk("A:int", "x:string")}},
		&graph.Document{Vertices: []graph.Vertex{mk("A:int", "x:string", "C:bool")}})
	if len(d.Breaking) != 0 || len(d.FieldChanges) != 1 {
		t.Fatalf("addition to mixed struct must be compatible: %+v", d)
	}
	// 공개 필드 제거·재형은 비공개 필드가 있어도 breaking.
	d = DiffDocuments(
		&graph.Document{Vertices: []graph.Vertex{mk("A:int", "B:string", "x:bool")}},
		&graph.Document{Vertices: []graph.Vertex{mk("A:int64", "x:bool")}})
	if !hasBreaking(d, "changed type") || !hasBreaking(d, "was removed") {
		t.Fatalf("retyped and removed exported fields must be breaking: %+v", d.Breaking)
	}
	// 옛 문서에 필드가 없으면(옛 형식 수확) "몰랐다"다 — 변경으로 울리지 않는다.
	old := mk()
	old.Fields = nil
	d = DiffDocuments(
		&graph.Document{Vertices: []graph.Vertex{old}},
		&graph.Document{Vertices: []graph.Vertex{mk("A:int")}})
	if len(d.FieldChanges) != 0 || len(d.Breaking) != 0 {
		t.Fatalf("missing old fields must not be read as a change: %+v", d)
	}
}

// TestDiffUnexportedFieldRetype는 공개 struct의 비공개 필드 재형이 breaking이 아닌지
// 확인한다 — 비공개 필드는 패키지 밖 코드가 이름으로 쓸 수 없어, 내부 필드 교체
// (sync.Mutex → sync.RWMutex)가 `diff --strict` API 게이트를 막으면 안 된다.
// 변경 자체는 FieldChanges.Retyped에 남고, 같은 struct의 공개 필드 재형은 계속 breaking이다.
func TestDiffUnexportedFieldRetype(t *testing.T) {
	mk := func(fields ...string) *graph.Document {
		return &graph.Document{Vertices: []graph.Vertex{{ID: "m/a.S", Kind: graph.KindType,
			Exported: true, Fields: fields}}}
	}
	d := DiffDocuments(mk("Name:string", "mu:sync.Mutex"), mk("Name:string", "mu:sync.RWMutex"))
	if len(d.Breaking) != 0 {
		t.Fatalf("retyping an unexported field must not be breaking: %+v", d.Breaking)
	}
	if len(d.FieldChanges) != 1 || !slices.Equal(d.FieldChanges[0].Retyped, []string{"mu"}) {
		t.Fatalf("the unexported retype must still be recorded: %+v", d.FieldChanges)
	}
	d = DiffDocuments(mk("Name:string", "mu:sync.Mutex"), mk("Name:[]byte", "mu:sync.RWMutex"))
	if !slices.Equal(d.Breaking, []string{"exported field m/a.S.Name changed type: string -> []byte"}) {
		t.Fatalf("only the exported field retype is breaking: %+v", d.Breaking)
	}
	if len(d.FieldChanges) != 1 || !slices.Equal(d.FieldChanges[0].Retyped, []string{"Name", "mu"}) {
		t.Fatalf("both retypes must be recorded: %+v", d.FieldChanges)
	}
}

// structDoc은 공개 struct 정점 id(필드 fields)와 그 struct가 임베드한 타입으로 가는 embeds 간선을
// 담은 문서다. 임베드 대상 정점은 간선 끝이 문서에 있도록 함께 넣는다.
func structDoc(id string, fields []string, embeds ...string) *graph.Document {
	d := &graph.Document{Vertices: []graph.Vertex{{ID: id, Kind: graph.KindType, Exported: true, Fields: fields}}}
	for _, to := range embeds {
		d.Vertices = append(d.Vertices, graph.Vertex{ID: to, Kind: graph.KindType})
		d.Edges = append(d.Edges, graph.Edge{From: id, To: to, Kind: graph.EdgeEmbeds})
	}
	return d
}

// TestDiffEmbeddedFieldRetype는 공개 struct가 임베드한 비공개 타입의 재형이 breaking인지 확인한다 —
// 임베드 필드의 이름은 타입 이름이라 비공개지만, 승격 필드·메서드는 공개 struct의 API다(*inner →
// inner면 값 T가 포인터 리시버 메서드를 잃고, inner[int] → inner[string]이면 승격 메서드의 서명이
// 바뀐다). 임베드 여부는 embeds 간선과 필드 이름으로 가린다 — 타입과 이름이 같은 명명 필드, 임베드한
// 타입과 같은 타입의 명명 필드, 비공개 명명 필드(mu)는 계속 breaking이 아니다.
func TestDiffEmbeddedFieldRetype(t *testing.T) {
	for _, tc := range []struct {
		name     string
		old, new *graph.Document
		want     []string
	}{
		{"pointer embed becomes value embed",
			structDoc("m/a.T", []string{"inner:*m/a.inner", "Name:string"}, "m/a.inner"),
			structDoc("m/a.T", []string{"inner:m/a.inner", "Name:string"}, "m/a.inner"),
			[]string{"embedded field m/a.T.inner changed type: *m/a.inner -> m/a.inner — " +
				"the promoted fields and methods may change"}},
		{"type argument of a generic embed",
			structDoc("m/a.T", []string{"inner:m/a.inner[int]"}, "m/a.inner"),
			structDoc("m/a.T", []string{"inner:m/a.inner[map[string]m/b.V[int]]"}, "m/a.inner"),
			[]string{"embedded field m/a.T.inner changed type: m/a.inner[int] -> " +
				"m/a.inner[map[string]m/b.V[int]] — the promoted fields and methods may change"}},
		// 명명 필드가 같은 이름의 임베드가 되면 새 문서 기준으로 승격이 생긴다.
		{"named field becomes an embed",
			structDoc("m/a.T", []string{"inner:m/a.other"}),
			structDoc("m/a.T", []string{"inner:*m/a.inner"}, "m/a.inner"),
			[]string{"embedded field m/a.T.inner changed type: m/a.other -> *m/a.inner — " +
				"the promoted fields and methods may change"}},
		// 충돌 접미사(#symbol)는 수확 패키지 집합에 따라 붙는다 — 짝짓기와 같이 떼고 본다.
		{"collision suffix on both ends",
			structDoc("m/a.T", []string{"inner:*m/a.inner"}, "m/a.inner"),
			structDoc("m/a.T#symbol", []string{"inner:m/a.inner"}, "m/a.inner#symbol"),
			[]string{"embedded field m/a.T#symbol.inner changed type: *m/a.inner -> m/a.inner — " +
				"the promoted fields and methods may change"}},
		{"unexported named field",
			structDoc("m/a.T", []string{"Name:string", "mu:sync.Mutex"}),
			structDoc("m/a.T", []string{"Name:string", "mu:sync.RWMutex"}), nil},
		{"named field typed like its name",
			structDoc("m/a.T", []string{"config:*m/a.config"}),
			structDoc("m/a.T", []string{"config:m/a.config"}), nil},
		{"named field of an embedded type",
			structDoc("m/a.T", []string{"node:*m/a.node", "parent:*m/a.node"}, "m/a.node"),
			structDoc("m/a.T", []string{"node:*m/a.node", "parent:m/a.node"}, "m/a.node"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := DiffDocuments(tc.old, tc.new)
			if !slices.Equal(d.Breaking, tc.want) {
				t.Fatalf("breaking = %q, want %q", d.Breaking, tc.want)
			}
			if len(d.FieldChanges) != 1 || len(d.FieldChanges[0].Retyped) != 1 {
				t.Fatalf("the retype must be recorded either way: %+v", d.FieldChanges)
			}
		})
	}
}

// TestConstValueBreaking은 공개 상수의 값 변경이 breaking인지 확인한다 —
// 상수는 소비자 코드에 인라인되므로 재컴파일 없이 이미 빌드된 바이너리가
// 다른 상수를 담는다. 값을 모르는 옛 문서와의 비교는 "몰랐다"다.
func TestConstValueBreaking(t *testing.T) {
	mk := func(exported bool, value string) graph.Vertex {
		return graph.Vertex{ID: "m/lib.K", Kind: graph.KindConst,
			Exported: exported, Value: value}
	}
	// 공개 상수 값 변경은 breaking.
	d := DiffDocuments(
		&graph.Document{Vertices: []graph.Vertex{mk(true, `"1.0"`)}},
		&graph.Document{Vertices: []graph.Vertex{mk(true, `"2.0"`)}})
	if !hasBreaking(d, "changed value") {
		t.Fatalf("exported const value change must be breaking: %+v", d)
	}
	// 비공개 상수의 값 변경은 API 계약이 아니다 — 변경 기록은 남지만
	// breaking은 아니다.
	d = DiffDocuments(
		&graph.Document{Vertices: []graph.Vertex{mk(false, `"1.0"`)}},
		&graph.Document{Vertices: []graph.Vertex{mk(false, `"2.0"`)}})
	if len(d.Breaking) != 0 {
		t.Fatalf("unexported const value change is not breaking: %+v", d)
	}
	// 값을 수확하기 전 형식의 문서와 비교하면 "몰랐다" — 모든 상수가
	// 변경으로 울리면 안 된다.
	d = DiffDocuments(
		&graph.Document{Vertices: []graph.Vertex{mk(true, "")}},
		&graph.Document{Vertices: []graph.Vertex{mk(true, `"2.0"`)}})
	if len(d.Breaking) != 0 {
		t.Fatalf("old doc without values must not flag every const: %+v", d)
	}
}

// TestDiffPairsCollisionSuffix는 형제 디렉터리(x.V2/)가 생겨 심볼 x.V2의 ID가
// x.V2#symbol로 바뀌어도 diff가 같은 심볼로 짝짓는지 확인한다 — 공개 API는 그대로인데
// "제거·kind 변경" breaking을 내면 --strict가 거짓으로 실패한다. 새 패키지 x.V2는
// 추가로 보고된다.
func TestDiffPairsCollisionSuffix(t *testing.T) {
	sym := graph.Vertex{ID: "m/x.V2", Kind: graph.KindFunc, Package: "m/x", Name: "V2", Exported: true}
	old := &graph.Document{Level: graph.LevelSymbol, Vertices: []graph.Vertex{
		{ID: "m/x", Kind: graph.KindPackage}, sym,
	}, Edges: []graph.Edge{{From: "m/x", To: "m/x.V2", Kind: graph.EdgeContains}}}
	moved := sym
	moved.ID = "m/x.V2" + graph.CollisionSuffix
	new := &graph.Document{Level: graph.LevelSymbol, Vertices: []graph.Vertex{
		{ID: "m/x", Kind: graph.KindPackage}, {ID: "m/x.V2", Kind: graph.KindPackage}, moved,
	}, Edges: []graph.Edge{{From: "m/x", To: moved.ID, Kind: graph.EdgeContains}}}
	d := DiffDocuments(old, new)
	if len(d.Breaking) != 0 || len(d.RemovedVertices) != 0 || len(d.ChangedVertices) != 0 {
		t.Fatalf("suffix-only ID change must not look like a removal: %+v", d)
	}
	if len(d.AddedVertices) != 1 || d.AddedVertices[0] != "m/x.V2" {
		t.Fatalf("only the new package is added: %v", d.AddedVertices)
	}
	if len(d.AddedEdges) != 0 || len(d.RemovedEdges) != 0 {
		t.Fatalf("the same contains edge must pair across the suffix: +%v -%v", d.AddedEdges, d.RemovedEdges)
	}
}

// TestDiffSignatureTargetsUseActualIDs는 signature 목표가 접미사를 사이에 두고 짝지어지되
// 각 문서의 실제 ID로 보고되는지 확인한다 — 정규 ID로 보고하면 형제 x.U/가 있을 때 그
// 이름이 패키지 정점을 가리켜 소비자가 엉뚱한 정점을 따라간다.
func TestDiffSignatureTargetsUseActualIDs(t *testing.T) {
	f := graph.Vertex{ID: "m/x.F", Kind: graph.KindFunc, Package: "m/x", Exported: true}
	tt := graph.Vertex{ID: "m/x.T", Kind: graph.KindType, Package: "m/x", Exported: true}
	u := graph.Vertex{ID: "m/x.U" + graph.CollisionSuffix, Kind: graph.KindType, Package: "m/x", Exported: true}
	old := &graph.Document{Level: graph.LevelSymbol, Vertices: []graph.Vertex{f, tt},
		Edges: []graph.Edge{{From: f.ID, To: tt.ID, Kind: graph.EdgeSignature}}}
	new := &graph.Document{Level: graph.LevelSymbol,
		Vertices: []graph.Vertex{f, tt, u, {ID: "m/x.U", Kind: graph.KindPackage}},
		Edges: []graph.Edge{{From: f.ID, To: tt.ID, Kind: graph.EdgeSignature},
			{From: f.ID, To: u.ID, Kind: graph.EdgeSignature}}}
	d := DiffDocuments(old, new)
	if len(d.SignatureChanges) != 1 || !slices.Equal(d.SignatureChanges[0].Added, []string{u.ID}) {
		t.Fatalf("added target must be reported by the new document's ID: %+v", d.SignatureChanges)
	}
	d = DiffDocuments(new, old)
	if !slices.ContainsFunc(d.Breaking, func(b string) bool {
		return strings.HasSuffix(b, "no longer references "+u.ID)
	}) {
		t.Fatalf("removed target must be reported by the old document's ID: %v", d.Breaking)
	}
}

// ifaceDoc는 인터페이스 판정 테스트용 문서다 — 수확 모양대로 메서드 contains는
// 패키지에서 나간다.
func ifaceDoc(vs []graph.Vertex, es ...graph.Edge) *graph.Document {
	doc := &graph.Document{Level: graph.LevelSymbol, Vertices: vs, Edges: es}
	for _, v := range vs {
		if v.Kind == graph.KindMethod {
			doc.Edges = append(doc.Edges, graph.Edge{From: v.Package, To: v.ID, Kind: graph.EdgeContains})
		}
	}
	return doc
}

// TestDiffInterfaceBreakingExact는 인터페이스 판정의 조건을 하나씩 고정한다 — 부분
// 문자열만 보면 조건을 지워도 테스트가 통과한다(변이 테스트로 확인된 공백).
func TestDiffInterfaceBreakingExact(t *testing.T) {
	iface := func(id string, exported bool) graph.Vertex {
		return graph.Vertex{ID: id, Kind: graph.KindType, Package: "m/a", Interface: true, Exported: exported}
	}
	method := func(id, name string) graph.Vertex {
		return graph.Vertex{ID: id, Kind: graph.KindMethod, Package: "m/a", Name: name, Exported: true}
	}
	concrete := graph.Vertex{ID: "m/a.S", Kind: graph.KindType, Package: "m/a", Exported: true}
	base := []graph.Vertex{iface("m/a.I", true), method("m/a.(I).Do", "Do"),
		iface("m/a.p", false), method("m/a.(p).Do", "Do"), concrete,
		iface("m/a.B"+graph.CollisionSuffix, true), {ID: "m/a.B", Kind: graph.KindPackage}}
	old := ifaceDoc(base)
	if d := DiffDocuments(old, ifaceDoc(base)); len(d.Breaking) != 0 {
		t.Fatalf("unchanged documents: existing methods are not gained: %v", d.Breaking)
	}
	grown := append(append([]graph.Vertex(nil), base...),
		method("m/a.(I).Run", "Run"), method("m/a.(p).Run", "Run"),
		method("m/a.(S).Run", "Run"), method("m/a.(B).Run", "Run"))
	want := []string{
		"exported interface m/a.B#symbol gained method Run — implementers no longer satisfy it",
		"exported interface m/a.I gained method Run — implementers no longer satisfy it",
	}
	if d := DiffDocuments(old, ifaceDoc(grown)); !slices.Equal(d.Breaking, want) {
		t.Fatalf("only exported interfaces present before may break:\n got %q\nwant %q", d.Breaking, want)
	}
}

// TestDiffInterfaceBreakingViaEmbedding은 임베드로 늘어난 메서드 집합도 breaking으로
// 잡는지 확인한다 — 비공개 임베드 인터페이스가 메서드를 얻거나, 기존 공개 인터페이스가
// 새로 인터페이스를 임베드하면 공개 인터페이스의 구현자가 깨진다.
func TestDiffInterfaceBreakingViaEmbedding(t *testing.T) {
	iface := func(id string, exported bool) graph.Vertex {
		return graph.Vertex{ID: id, Kind: graph.KindType, Package: "m/a", Interface: true, Exported: exported}
	}
	m := func(id, name string) graph.Vertex {
		return graph.Vertex{ID: id, Kind: graph.KindMethod, Package: "m/a", Name: name}
	}
	embedsJ := graph.Edge{From: "m/a.I", To: "m/a.j", Kind: graph.EdgeEmbeds}
	vs := []graph.Vertex{iface("m/a.I", true), iface("m/a.j", false), m("m/a.(j).M", "M"),
		iface("m/a.K", true), m("m/a.(K).Z", "Z")}
	old := ifaceDoc(vs, embedsJ)
	grown := ifaceDoc(append(append([]graph.Vertex(nil), vs...), m("m/a.(j).N", "N")), embedsJ)
	d := DiffDocuments(old, grown)
	if !slices.Contains(d.Breaking,
		"exported interface m/a.I gained method N via embedded m/a.j — implementers no longer satisfy it") {
		t.Fatalf("a method gained by an embedded interface breaks the embedder: %v", d.Breaking)
	}
	embedsK := graph.Edge{From: "m/a.I", To: "m/a.K", Kind: graph.EdgeEmbeds}
	// 비공개 인터페이스(j)와 새 인터페이스(L)가 K를 임베드하는 것은 공개 계약 변경이 아니다.
	jEmbedsK := graph.Edge{From: "m/a.j", To: "m/a.K", Kind: graph.EdgeEmbeds}
	lEmbedsK := graph.Edge{From: "m/a.L", To: "m/a.K", Kind: graph.EdgeEmbeds}
	withL := append(append([]graph.Vertex(nil), vs...), iface("m/a.L", true))
	d = DiffDocuments(old, ifaceDoc(withL, embedsJ, embedsK, jEmbedsK, lEmbedsK))
	if !slices.Equal(d.Breaking, []string{
		"exported interface m/a.I now embeds m/a.K — implementers no longer satisfy it"}) {
		t.Fatalf("only an existing exported interface newly embedding breaks implementers: %v", d.Breaking)
	}
}

// TestDiffInterfaceMethodSetFacts는 두 문서가 인터페이스 메서드 집합 사실을 가지면 그
// 사실로 판정하는지 확인한다 — 모듈 밖 인터페이스 임베드(io.Reader)는 간선이 없어
// 정점만으로는 안 보인다. 선언하지 않은 메서드는 "via embedding"으로, 같은 이름의
// 서명 변경도 breaking으로 적는다. 빈 인터페이스(사실 목록이 비어 omitempty로 빠짐)도
// 문서 표시가 있으면 "몰랐다"가 아니라 "메서드 없음"이다.
func TestDiffInterfaceMethodSetFacts(t *testing.T) {
	mk := func(methods []string, extra ...graph.Vertex) *graph.Document {
		vs := append([]graph.Vertex{
			{ID: "m/a.I", Kind: graph.KindType, Package: "m/a", Interface: true, Exported: true, Methods: methods},
			{ID: "m/a.(I).Do", Kind: graph.KindMethod, Package: "m/a", Name: "Do", Exported: true},
			{ID: "m/a.Any", Kind: graph.KindType, Package: "m/a", Interface: true, Exported: true},
			// 비공개 인터페이스의 메서드 집합 변화는 공개 계약이 아니다.
			{ID: "m/a.p", Kind: graph.KindType, Package: "m/a", Interface: true, Methods: methods},
		}, extra...)
		return &graph.Document{Level: graph.LevelSymbol, InterfaceMethodSets: true, Vertices: vs}
	}
	old := mk([]string{"Do()"})
	grownAny := graph.Vertex{ID: "m/a.Any", Kind: graph.KindType, Package: "m/a", Interface: true,
		Exported: true, Methods: []string{"String() string"}}
	new := mk([]string{"Do() error", "Read([]byte) (int, error)"})
	new.Vertices[2] = grownAny
	want := []string{
		"exported interface m/a.Any gained method String via embedding — implementers no longer satisfy it",
		"exported interface m/a.I changed method Do signature — implementers no longer satisfy it",
		"exported interface m/a.I gained method Read via embedding — implementers no longer satisfy it",
	}
	if d := DiffDocuments(old, new); !slices.Equal(d.Breaking, want) {
		t.Fatalf("method-set facts must drive the interface verdict:\n got %q\nwant %q", d.Breaking, want)
	}
	if d := DiffDocuments(old, mk([]string{"Do()"})); len(d.Breaking) != 0 {
		t.Fatalf("unchanged method sets are not breaking: %v", d.Breaking)
	}
}

// TestDiffInterfaceMethodSetEdges는 메서드 집합 사실 경로의 나머지 판정을 고정한다 —
// 임베드로 빠진 메서드(호출자 파괴), 선언 메서드를 임베드로 옮긴 리팩터(메서드 집합
// 그대로 → 정점 제거로도 breaking 아님), 인터페이스가 struct가 된 변경, 모듈 안 임베드의
// 출처 표시, 같은 패키지 비공개 메서드의 짧은 이름, type 레벨의 구분 없는 문구.
func TestDiffInterfaceMethodSetEdges(t *testing.T) {
	iface := func(id string, methods ...string) graph.Vertex {
		return graph.Vertex{ID: id, Name: id[strings.LastIndex(id, ".")+1:], Kind: graph.KindType,
			Package: "m/a", Interface: true, Exported: true, Methods: methods}
	}
	method := func(id, name string) graph.Vertex {
		return graph.Vertex{ID: id, Kind: graph.KindMethod, Package: "m/a", Name: name, Exported: true}
	}
	doc := func(level graph.Level, vs []graph.Vertex, es ...graph.Edge) *graph.Document {
		return &graph.Document{Level: level, InterfaceMethodSets: true, Vertices: vs, Edges: es}
	}
	sym := graph.LevelSymbol
	// 선언 Do를 임베드 D로 옮김 + Write를 잃음 + 비공개 seal 선언 추가.
	old := doc(sym, []graph.Vertex{iface("m/a.I", "Do()", "Write([]uint8) (int, error)"),
		method("m/a.(I).Do", "Do"), iface("m/a.D", "Do()"), method("m/a.(D).Do", "Do")})
	new := doc(sym, []graph.Vertex{iface("m/a.I", "Do()", "m/a.seal()"), method("m/a.(I).seal", "seal"),
		iface("m/a.D", "Do()"), method("m/a.(D).Do", "Do")},
		graph.Edge{From: "m/a.I", To: "m/a.D", Kind: graph.EdgeEmbeds})
	want := []string{
		"exported interface m/a.I gained method seal — implementers no longer satisfy it",
		"exported interface m/a.I lost method Write via embedding — callers no longer compile",
	}
	if d := DiffDocuments(old, new); !slices.Equal(d.Breaking, want) {
		t.Fatalf("method-set edge cases:\n got %q\nwant %q", d.Breaking, want)
	}
	// 모듈 안 임베드로 들어온 메서드는 출처를 적는다.
	grown := doc(sym, []graph.Vertex{iface("m/a.I", "Do()", "Z()"), method("m/a.(I).Do", "Do"),
		iface("m/a.K", "Z()"), method("m/a.(K).Z", "Z")},
		graph.Edge{From: "m/a.I", To: "m/a.K", Kind: graph.EdgeEmbeds})
	base := doc(sym, []graph.Vertex{iface("m/a.I", "Do()"), method("m/a.(I).Do", "Do"),
		iface("m/a.K", "Z()"), method("m/a.(K).Z", "Z")})
	if d := DiffDocuments(base, grown); !slices.Equal(d.Breaking, []string{
		"exported interface m/a.I gained method Z via embedded m/a.K — implementers no longer satisfy it"}) {
		t.Fatalf("module embedding must name its source: %q", d.Breaking)
	}
	// type 레벨(메서드 정점 없음)은 선언·임베드를 가를 수 없다.
	if d := DiffDocuments(doc(graph.LevelType, []graph.Vertex{iface("m/a.I", "Do()")}),
		doc(graph.LevelType, []graph.Vertex{iface("m/a.I", "Do()", "More()")})); !slices.Equal(d.Breaking,
		[]string{"exported interface m/a.I gained method More — implementers no longer satisfy it"}) {
		t.Fatalf("type-level documents cannot tell declaration from embedding: %q", d.Breaking)
	}
	// 선언 메서드를 지우면 정점 제거 하나로만 보고한다(임베드 제거와 중복 없이).
	if d := DiffDocuments(doc(sym, []graph.Vertex{iface("m/a.I", "Do()", "Gone()"), method("m/a.(I).Do", "Do"),
		method("m/a.(I).Gone", "Gone")}), doc(sym, []graph.Vertex{iface("m/a.I", "Do()"),
		method("m/a.(I).Do", "Do")})); !slices.Equal(d.Breaking, []string{"exported vertex removed: m/a.(I).Gone"}) {
		t.Fatalf("a removed declared method is reported once, as a vertex removal: %q", d.Breaking)
	}
	// 인터페이스가 struct가 됨.
	st := graph.Vertex{ID: "m/a.I", Name: "I", Kind: graph.KindType, Package: "m/a", Exported: true,
		Fields: []string{"X:int"}}
	if d := DiffDocuments(doc(sym, []graph.Vertex{iface("m/a.I", "Do()")}), doc(sym, []graph.Vertex{st})); !slices.Contains(d.Breaking, "exported type m/a.I is no longer an interface") {
		t.Fatalf("an interface turned struct must be breaking: %q", d.Breaking)
	}
}

// TestDiffInterfaceFallsBackWithoutBothMarkers는 한쪽 문서라도 메서드 집합 표시가 없으면
// 정점 기반 판정을 쓰는지 확인한다 — 옛 문서의 Methods 부재는 "메서드 없음"이 아니라
// "몰랐다"라서, 사실로 비교하면 모든 메서드가 새로 생긴 것처럼 보인다.
func TestDiffInterfaceFallsBackWithoutBothMarkers(t *testing.T) {
	i := graph.Vertex{ID: "m/a.I", Name: "I", Kind: graph.KindType, Package: "m/a", Interface: true, Exported: true}
	do := graph.Vertex{ID: "m/a.(I).Do", Kind: graph.KindMethod, Package: "m/a", Name: "Do", Exported: true}
	old := &graph.Document{Level: graph.LevelSymbol, Vertices: []graph.Vertex{i, do}}
	withFacts := i
	withFacts.Methods = []string{"Do()"}
	new := &graph.Document{Level: graph.LevelSymbol, InterfaceMethodSets: true,
		Vertices: []graph.Vertex{withFacts, do}}
	if d := DiffDocuments(old, new); len(d.Breaking) != 0 {
		t.Fatalf("an old document without method sets must not make existing methods look gained: %q", d.Breaking)
	}
}

// TestDiffConstraintTypeSet은 공개 제약 인터페이스의 타입 집합 변경을 breaking으로 잡는지
// 확인한다 — 좁히면 인스턴스화가, 넓히면 그 제약을 쓰는 제네릭 본문이 깨질 수 있다.
// 두 문서 모두 표시가 있어야 비교한다(옛 문서의 typeSet 부재는 "몰랐다").
func TestDiffConstraintTypeSet(t *testing.T) {
	mk := func(marker bool, set ...string) *graph.Document {
		return &graph.Document{Level: graph.LevelSymbol, InterfaceTypeSets: marker, Vertices: []graph.Vertex{
			{ID: "m/a.Number", Name: "Number", Kind: graph.KindType, Package: "m/a", Interface: true,
				Exported: true, TypeSet: set},
			{ID: "m/a.num", Name: "num", Kind: graph.KindType, Package: "m/a", Interface: true, TypeSet: set},
		}}
	}
	d := DiffDocuments(mk(true, "~int | ~int64"), mk(true, "~int"))
	if !slices.Equal(d.Breaking, []string{
		`exported constraint m/a.Number changed type set: "~int | ~int64" -> "~int" — instantiations or generic code may no longer compile`}) {
		t.Fatalf("a narrowed exported constraint must be breaking: %q", d.Breaking)
	}
	if d := DiffDocuments(mk(true, "~int"), mk(true, "~int")); len(d.Breaking) != 0 {
		t.Fatalf("an unchanged type set is not breaking: %q", d.Breaking)
	}
	if d := DiffDocuments(mk(false), mk(true, "~int")); len(d.Breaking) != 0 ||
		!slices.ContainsFunc(d.Notes, func(n string) bool { return strings.Contains(n, "were not compared") }) {
		t.Fatalf("without the marker on both documents type sets are not compared, and the diff says so: %q %q",
			d.Breaking, d.Notes)
	}
	if d := DiffDocuments(mk(true, "~int"), mk(true)); !slices.ContainsFunc(d.Breaking, func(b string) bool {
		return strings.Contains(b, `"~int" -> any (no type elements)`)
	}) {
		t.Fatalf("an emptied type set renders as unconstrained, not as an empty set: %q", d.Breaking)
	}
}

// TestDiffPromotedMembers는 타입의 메서드 집합과 승격 필드에서 사라진 공개 멤버만 breaking으로 보는지 본다. 메서드를 선언했는지
// 승격했는지는 가리지 않고, 메서드 정점이 있어 다른 규칙이 적은 메서드는 거듭 적지 않는다.
func TestDiffPromotedMembers(t *testing.T) {
	doc := func(v graph.Vertex, methods ...graph.Vertex) *graph.Document {
		v.ID, v.Kind, v.Name, v.Exported, v.Struct = "m.T", graph.KindType, "T", true, true
		return &graph.Document{Level: graph.LevelSymbol, APIShapes: true, Vertices: append([]graph.Vertex{v}, methods...)}
	}
	do := func(pointer bool) graph.Vertex {
		return graph.Vertex{ID: "m.(T).Do", Kind: graph.KindMethod, Name: "Do", Exported: true, Signature: "()", PointerReceiver: pointer}
	}
	old := func(promoted ...string) *graph.Document {
		v := graph.Vertex{Fields: []string{"base:m.base"}, Embedded: []string{"base"}, Promoted: promoted}
		for _, member := range promoted {
			if strings.Contains(member, "(") {
				v.MethodSet = append(v.MethodSet, member)
			}
		}
		return doc(v)
	}
	value, pointer := graph.Vertex{MethodSet: []string{"Do()"}}, graph.Vertex{MethodSet: []string{"(*) Do()"}}
	for name, tc := range map[string]struct {
		old, new *graph.Document
		want     string
	}{
		"lost":                        {old("(*) Do()", "X:int"), doc(graph.Vertex{}), "promoted fields: (*) Do(), X:int"},
		"nothing promoted":            {old(), doc(graph.Vertex{}), ""},
		"declared field":              {old("X:int"), doc(graph.Vertex{Fields: []string{"X:int"}}), ""},
		"field of another type":       {old("X:int"), doc(graph.Vertex{Fields: []string{"X:string"}}), "promoted fields: X:int"},
		"declared method":             {old("Do()"), doc(value, do(false)), ""},
		"value method for a pointer":  {old("(*) Do()"), doc(value, do(false)), ""},
		"pointer method for a value":  {old("Do()"), doc(pointer, do(true)), "promoted fields: Do() (now only on the pointer type)"},
		"promoted from another embed": {old("Do()"), doc(graph.Vertex{Fields: []string{"next:m.next"}, Embedded: []string{"next"}, Promoted: []string{"Do()"}, MethodSet: []string{"Do()"}}), ""},
		"declared then promoted":      {doc(value, do(false)), doc(value), ""},
		"declared then lost":          {doc(value, do(false)), doc(graph.Vertex{}), "exported vertex removed: m.(T).Do"},
		"declared then on a pointer":  {doc(value, do(false)), doc(pointer), "exported vertex removed: m.(T).Do"},
		"retyped embed":               {old("Do()"), doc(graph.Vertex{Fields: []string{"base:m.other"}, Embedded: []string{"base"}}), "may change"},
	} {
		t.Run(name, func(t *testing.T) {
			got := DiffDocuments(tc.old, tc.new).Breaking
			if tc.want == "" && len(got) != 0 {
				t.Fatalf("compatible change reported: %q", got)
			}
			if tc.want != "" && (len(got) != 1 || !strings.HasSuffix(got[0], tc.want)) {
				t.Fatalf("want %q, got %q", tc.want, got)
			}
		})
	}
}
