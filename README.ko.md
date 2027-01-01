# gartograph

<img src="icon.png" alt="gartograph" width="80" height="80" align="right">

**Go 함수를 바꾸기 전에 다른 패키지의 호출자와 관련 테스트까지 추적하세요.** [English](README.md)

## 30초 빠른 시작

Go 1.27.1 이상이 필요합니다. Go의 실행 파일 설치 폴더를 `PATH`에 추가한 뒤, 설치 과정에서 받은 소스로 `cli.Run`의 호출자를 찾아보세요.

```sh
go install github.com/ictechgy/gartograph/cmd/gartograph@v0.13.0
src="$(go env GOMODCACHE)/github.com/ictechgy/gartograph@v0.13.0"
gartograph impact --format agent --dir "$src" github.com/ictechgy/gartograph/cli.Run
```

출력에서 발췌한 이 한 줄은 `main`이 `cli.Run`을 직접 호출한다는 뜻입니다(`d1`은 한 단계).

```text
  d1 cmd/gartograph/main.go:12 gartograph.main [direct] | func main() {
```

| 궁금한 점 | 추천 도구 | 선택 기준 |
| --- | --- | --- |
| 이 문자열은 어디에 있나요? | `grep` | 주석과 문자열까지 찾지만 이름이 같은 다른 심볼도 섞입니다. |
| 이 심볼을 참조하는 곳은 어디인가요? | LSP (`gopls`) | 편집기에서 타입을 구분해 작업 공간의 참조 위치로 이동합니다. |
| 간접적으로 의존하는 코드도 있나요? | `gartograph` | 패키지를 불러와 경로를 추적합니다. 동적 호출은 놓칠 수 있습니다. |

**여러 언어를 함께 분석하려면 [isthmus](https://github.com/ictechgy/isthmus)에서 시작하세요.** gartograph는 HTTP 요청과 핸들러, DB 테이블의 관계를 분석하는 isthmus의 **Go 엔진**입니다.

## 내 모듈에서 변경 영향 추적하기

`go.mod`가 있는 디렉터리에서 실행하세요. `example.com/shop/store.Load`를 실제 함수 ID로 바꾸면 됩니다. 메서드는 `'example.com/shop/store.(Repo).Load'`처럼 괄호가 있는 ID 전체를 따옴표로 감싸세요.

```sh
id=example.com/shop/store.Load
gartograph impact --format agent --tests "$id"
gartograph reach --format agent "$id"
gartograph query "$id" --depth 2
```

- **`impact`**는 이 심볼에 의존하는 코드를 거슬러 올라갑니다. `--tests`를 붙이면 테스트 패키지도 포함합니다.
- **`reach`**는 반대 방향으로 이 심볼이 사용하는 코드를 따라갑니다.
- **`query`**는 양방향 결과를 JSON으로 반환합니다. 최단 경로는 `path FROM TO`, 공통 의존성과 각 심볼만의 의존성은 `shared ID1 ID2`로 확인하세요.

### `--format agent` 읽는 법

첫 줄에는 시작 심볼, 도달한 심볼 수, 최대 탐색 깊이가 나옵니다. 이어서 가까운 순으로 **최대 20개**의 심볼을 한 줄씩 표시합니다. 각 줄에는 거리, 위치, 이름, 근거와 소스 미리보기가 나옵니다. 저장한 그래프(`--graph`)에서는 미리보기를 생략합니다.

| 표시 | 의미 |
| --- | --- |
| `[direct]` | 컴파일러가 확인한 관계만으로 경로가 이어집니다. 거리는 `d1`, `d2` 등으로 표시합니다. |
| `[candidate]` / `[unassessed]` | 추정한 관계가 필요한 경로이거나, 이전 그래프에 판단 근거가 없습니다. |
| `... +N more` / `truncated` | 각각 화면에서 생략한 심볼 수와 탐색 자체가 제한된 이유를 나타냅니다. |
| `not-found` / `unknown` | 각각 그래프에 없는 시작 ID와 저장소 전체에서 확인된 분석 한계의 수를 나타냅니다. |

전체 탐색 결과는 `reach --format json` 또는 `impact --format language-traversal`로 받으세요. `impact --format json`에 ID를 주면 단일 심볼 보고서가 나옵니다. 시작점이 여러 개이거나 `--type-edges`를 쓸 때는 `language-traversal`을 선택하세요.

## 패치 검토하기

| 명령 | 분석 대상 |
| --- | --- |
| `gartograph impact --base HEAD --tests` | HEAD와 현재 작업 트리. Git이 무시하지 않은 새 파일도 포함합니다. |
| `gartograph impact --base origin/main --head HEAD` | 두 커밋에서 각각 만든 그래프 |
| `gartograph impact --since origin/main...HEAD` | 변경된 파일 경로를 현재 그래프에만 대입한 결과 |
| `gartograph impact --files cli/cli.go` | Git 없이 현재 그래프에서 지정한 파일을 분석한 결과 |

삭제한 함수의 호출자를 찾으려면 `--base`를 쓰세요. `before`와 `after`에서 각 후보의 `via`를 따라가면 변경된 선언까지 거슬러 갈 수 있습니다. 파일 안의 모든 선언과 소속 패키지가 시작점입니다. `unmappedFiles`도 확인하세요. 후보가 없어도 테스트를 생략할 근거는 되지 않습니다.

<details>
<summary>스냅샷 제약과 패치 결과 필드</summary>

- 패치 모드(`mode: "patch"`)는 변경 전후의 소스를 각각 임시 디렉터리에 복사합니다. 이름 변경은 삭제와 추가로 처리합니다. 실행 시 동작까지 확인할 수 없어 `complete`는 항상 거짓입니다.
- 패치 모드에서 `truncated`는 `depthLimited`와 `outputLimited` 중 하나라도 참이면 참입니다. `--max`는 시작점을 포함한 출력 개수만 제한합니다. 현재 그래프만 분석할 때는 `truncated`가 출력 제한만 나타내며 `freshness`는 `"unverified"`입니다.
- 한쪽당 최대 20,000개 파일과 128 MiB를 지원합니다. 복사 대상에 심볼릭 링크, 서브모듈, 저장소 외부의 로컬 대체 모듈이 있으면 오류가 납니다. `--dir` 아래의 `.` 또는 `./pkg/...` 같은 로컬 패턴을 쓰고 복사 중에는 파일을 변경하지 마세요.
- 각 소스에서 가장 가까운 `go.work`를 사용하며 없으면 워크스페이스 모드를 끕니다. 패치 분석 시 `GOENV=off`, `GO111MODULE=on`, `GOPACKAGESDRIVER=off`를 설정하고 `GOFLAGS`를 비웁니다. 빌드 조건은 `--tags`, `--goos`, `--goarch`로 지정하세요.

</details>

## CI에서 모듈 검사하기

```sh
gartograph cycles --level type --strict
gartograph cycles --level symbol --strict
gartograph dead --retain-public
gartograph rules --strict
gartograph unused-deps --strict
```

- Go 컴파일러는 패키지 간 순환 import를 차단합니다. **순환 의존성**은 타입과 심볼 단위로도 검사하세요. 호출 대상이나 링커 연결이 추정에 그치는 관계는 순환 판정에서 제외합니다.
- **`dead`**는 선택한 시작점에서 도달하지 못한 심볼을 보여 줍니다. 라이브러리는 `--retain-public`으로 외부에서 호출할 수 있는 공개 API를 보존하세요. 앱에서는 이 옵션을 빼면 쓰이지 않는 공개 심볼도 검토할 수 있습니다. 삭제 전에는 리플렉션, 직렬화, 콜백 사용 여부를 확인하세요.
- **계층 규칙**을 설정하려면 `gartograph init`을 한 번 실행해 현재 import 관계를 바탕으로 `.gartograph.yml`을 만드세요. 허용 범위를 조정한 뒤 규칙을 적용하세요. `mapping`은 패키지별 소속을, `metrics`는 결합도와 불안정성을 보여 줍니다.
- **`unused-deps`**는 `go.mod`의 `require` 항목을 검사합니다. 모듈을 제거하기 전에 다른 플랫폼과 빌드 태그에서도 확인하세요. 워크스페이스에서 `go mod tidy`와 비교할 때는 `GOWORK=off`로 다시 실행하세요.

### 규칙 설정

<details>
<summary>계층 규칙, 기준선과 SARIF</summary>

모듈 루트에 `.gartograph.yml` 또는 `.gartograph.yaml`을 두세요. 아래 예에서 `cli`는 `analysis`와 `core`에 의존할 수 있고, `core`는 다른 컴포넌트에 의존할 수 없습니다. [이 저장소의 설정](.gartograph.yml)도 참고하세요.

```yaml
components:
  cli: ["cli"]
  analysis: ["analysis"]
  core: ["graph"]
deps:
  cli: ["analysis", "core"]
  analysis: ["core"]
  core: []
```

- 모듈별 상대 경로에 정확한 이름, 경로 한 구간 안의 `*`, 끝의 `/**`를 사용합니다. 외부 패키지는 `--deps`를 켜고 전체 import 경로로 지정하세요. 누락된 매핑은 `unmapped`와 `unmatchedComponents`에서 확인하세요.
- `deps`는 허용할 대상을 나열합니다. `common`은 공통 대상을 추가하고 `deny`는 허용보다 우선하며 `visibleTo`는 해당 컴포넌트에 의존할 수 있는 대상을 제한합니다. `forbidden`은 간접 경로까지 금지하고 `independent`는 양방향을 차단합니다. `signature`는 공개 선언에 노출되는 타입을 검사합니다.
- `fileRules`는 파일별 import를, `stability`는 의존 방향을 검사합니다. `limits`의 `maxIn`과 `maxOut`은 연결할 수 있는 컴포넌트 수를 제한합니다. `exclude`는 분석 전에 패키지를 제외합니다. `rules`, `mapping`, `metrics`, `mcp`에 `--config FILE`을 주면 그 파일에서 `exclude`도 읽습니다.

```sh
gartograph rules --write-baseline rules-baseline.json
gartograph rules --baseline rules-baseline.json --strict
gartograph rules --baseline rules-baseline.json --format sarif > rules.sarif
```

`rules`, `cycles`, `dead`는 각각 별도의 기준선을 사용합니다. `--strict`와 SARIF는 새로 발견한 항목만 반영합니다. JSON에서는 `baselined`와 `staleBaseline`도 볼 수 있습니다. 분석에서 빠진 범위는 텍스트나 JSON에서 확인하세요. SARIF 경로는 모듈 루트 기준이므로 하위 디렉터리에서 업로드할 때 그 경로를 앞에 붙이세요.

</details>

## 출력 계약(에이전트용)

**종료 코드가 0이어도 `limitations`를 확인하세요.** 이번 실행에서 생략한 import나 패키지 로드 오류 등을 기록합니다. 빈 그래프도 `--strict`를 통과할 수 있습니다. 값이 없는 선택 필드는 생략합니다.

| 종료 코드 | 의미 |
| --- | --- |
| `0` | 실행 완료. 보고서에 검토할 항목이 남아 있을 수 있습니다. |
| `1` | `--strict` 검사에서 위반을 발견했습니다. |
| `2` | 일반 명령의 사용법 또는 분석 오류입니다. |
| `64` | 탐색 인자가 잘못됐거나 시작 ID가 없습니다. 시작 ID가 없는 경우에도 결과를 출력합니다. |

<details>
<summary>JSON 필드, 보존할 시작점과 탐색 범위</summary>

- `query`는 `id`, `kind`, `depth`, `dependsOn`, `dependedBy`를 반환합니다. 각 이웃은 `{id, edges}` 형태이며 연결 관계의 종류를 모두 담습니다. `truncated`와 `limitations`가 있으면 함께 확인하세요.
- `dead`는 `roots`와 각 항목의 `state`, `reason`, `exported`를 반환합니다. `main`, `init`, 패키지 초기화 코드, 보존 표시가 있는 선언, 컴파일러 지시문으로 노출한 진입점에서 시작합니다. `--tests`는 테스트 진입점을 추가합니다. 공개 심볼은 기본적으로 시작점에서 제외하며, `--retain-public`을 켜면 `internal/`과 `main`의 공개 심볼까지 포함합니다.
- `--root ID`로 시작점을 추가하거나 선언이나 필드 위에 `//deadcode:keep` 또는 `//gartograph:keep`을 적으세요. 도달 경로는 `dead --explain ID`로 확인합니다. 기본 CHA 분석은 가능한 인터페이스 구현을 포함합니다. `dead --algo rta`는 소스가 필요하며 일부 호출을 놓칠 수 있습니다.
- `dead`는 리시버 타입에 도달하면 외부 인터페이스를 구현한 메서드도 보존합니다. `path`, `shared`, `impact`는 의존 관계만 따라갑니다. `kind: "field"`는 `tagKeys`를 보고 인코더나 ORM이 사용하는지 확인하세요.
- 탐색 시작점은 ID나 `--roots-from FILE|-`로 전달합니다. 파일은 ID의 JSON 배열이나 `facts[].symbol.usr`가 담긴 브리지 문서입니다. `--depth`는 1–128, `--max`는 1–100000 범위이며 기본값은 각각 최댓값입니다. `via`로 최단 경로를 확인할 수 있습니다. 시작점 인덱스를 64개까지만 표시하면 `rootsTruncated`가 설정됩니다.
- 기본값인 `--type-edges members`는 필드를 통해 해당 필드의 타입을 추적합니다. 구조체 전체를 리플렉션에 넘긴다면 `--type-edges all`로도 확인하세요. 이때 관련 없는 필드까지 포함될 수 있습니다.

</details>

## 그래프 문서

처음 보는 코드를 분석하기 전에 [보안 안내](#보안)를 읽어 보세요. 심볼 그래프를 한 번 저장하면 같은 시점의 코드를 여러 번 조회할 수 있습니다. `--out`을 써도 그래프는 표준 출력에 표시됩니다. 다이어그램에는 `--format mermaid`나 `--format dot`을 쓰세요.

```sh
gartograph graph --level symbol --out graph.json > /dev/null
gartograph dead --graph graph.json --retain-public
gartograph cycles --graph graph.json --level type
gartograph graph --level package --format mermaid
```

`graph`의 기본 단위는 패키지(`package`)입니다. `go.work` 안의 모듈 관계는 `module`, 타입 관계는 `type`, 개별 선언과 호출은 `symbol`로 확인하세요. `gartograph diff old.json new.json --strict`로 두 그래프를 비교하면 API 호환성을 깨는 변경을 찾을 수 있습니다.

<details>
<summary>분석 범위 옵션과 JSON 스키마 v2</summary>

| 옵션 | 기본값 | 의미 |
| --- | --- | --- |
| `--dir` | `.` | 모듈 디렉터리 |
| `--pattern` | `./...` | 패키지 선택 패턴. 여러 번 지정할 수 있습니다. |
| `--tests` | 꺼짐 | 테스트 패키지와 진입점 포함 |
| `--deps` | 꺼짐 | 주 모듈 밖의 의존성 포함 |
| `--tags` | — | 쉼표로 구분한 빌드 태그 |
| `--goos`/`--goarch` | 현재 환경 | 대상 운영체제와 아키텍처 |
| `--graph` | — | 지원하는 명령에서 저장된 그래프 읽기 |

정렬된 JSON 문서는 `version: 2`, `tool: "gartograph"`, `level`, `root`, `module`, `moduleDir`, `roots`, `vertices`, `edges`와 해당하는 `limitations`를 담습니다. 워크스페이스에 여러 모듈이 있으면 `workspaceModules`로 구분합니다. Go 타입은 [graph](graph)에서 확인하세요.

- 패키지 **ID**는 `pkg/path`, 선언은 `pkg/path.Name`, 메서드는 `pkg/path.(Recv).Name`, 패키지 초기화 코드는 `pkg/path._`로 나타냅니다. 리시버의 포인터 기호와 타입 매개변수는 뺍니다. 패키지 경로와 충돌해 그래프에 `#symbol`이 붙었다면 그대로 쓰세요.
- `import`, `embeds`, `implements`, `references`, `call`, `signature`는 의존 관계입니다. `contains`는 소속을 나타냅니다. 소스 위치가 있으면 `positions`에 기록합니다. `candidate: true`는 해당 관계를 컴파일러가 확정한 곳이 없다는 뜻입니다.
- 이전 그래프에 아래 표시가 없으면 해당 정보를 수집하지 않았을 수 있습니다. 시그니처, 인터페이스 메서드, 필드 구성, 제약 조건, 상수, 비교 가능 여부를 비교하기 전에 그래프를 다시 만드세요. 표준화한 타입 표기가 64 KiB를 넘으면 앞부분과 SHA-256 해시를 기록합니다.

| 그래프 표시 | 기록하는 정보 |
| --- | --- |
| `initializerRoots`, `packageOwnership` | 패키지 초기화와 외부 모듈 소속 |
| `anonymousDispatch`, `moduleLocalDispatch`, `dispatchEvidence` | 익명 인터페이스, 모듈 내부 인터페이스와 추정 관계 |
| `interfaceMethodSets`, `interfaceTypeSets` | 인터페이스 메서드와 제약 조건의 타입 집합 |
| `apiShapes`, `aliasShapes`, `pointeeShapes` | 공개 선언, 별칭과 포인터 대상 |
| `fieldTypeRefs`, `comparability` | 필드의 `typeRefs`, 타입의 `notComparable`과 `comparableArgs` |

</details>

## isthmus에 Go 연결하기

`gartograph`가 `PATH`에 있으면 [isthmus](https://github.com/ictechgy/isthmus)가 `go.mod`를 보고 Go 프로젝트를 인식합니다. 서버와 클라이언트용 엔진을 모두 설치한 뒤 `npx isthmus-cli try ./server ./web`을 실행하면 언어가 달라도 HTTP 요청과 라우트가 맞는지 확인할 수 있습니다.

`isthmus trace`에 넘길 자료를 만들려면 라우트와 DB 참조를 내보내세요. 핸들러에서 의존성을 따라가거나 DB 호출에서 거슬러 올라갈 수 있습니다.

```sh
gartograph routes --role server --out go-routes.json
gartograph schema --out go-schema.json
gartograph reach --roots-from go-routes.json > go-reach.json
gartograph impact --format language-traversal --roots-from go-schema.json > go-impact.json
```

<details>
<summary>교환 형식과 SQL 및 HTTP 지원 범위</summary>

`bridge-facts` 형식은 [GRAPH-EXCHANGE](https://github.com/ictechgy/isthmus/blob/main/docs/GRAPH-EXCHANGE.md)에 정의돼 있습니다. 라우트나 DB 참조가 속한 선언의 ID(`symbol.usr`)로 [language-traversal v1](https://github.com/ictechgy/isthmus/blob/main/docs/LANGUAGE-TRAVERSAL.md) 문서와 연결합니다. `bridges`는 cgo를 `unscanned-ffi-interop`로 보고하며 채널 정보는 만들지 않습니다. 생성 시각을 고정하려면 `--generated-at`에 영 시각이 아닌 RFC 3339 값을 주세요.

**`schema`**는 `database/sql`, sqlx, pgx, gorm, bun, ent 드라이버와 sqlc의 `DBTX`처럼 호환되는 인터페이스를 인식합니다. SQL 토큰, `TableName()`, `db`/`sql`/`gorm` 태그를 읽습니다. 테이블이나 소속 선언을 확인하지 못한 경우에는 `dynamic`, `unjoined-dynamic-relations:`, `skipped-sql-literals:`, `missing-relation-usrs:`를 확인하세요.

**`routes --role server`**는 `route-decl` 항목을 만듭니다. 서버가 여러 개라면 `--pattern`과 `--service`로 구분하세요. 라우트가 없다고 판단하기 전에 `route-coverage:`와 `unresolved-route-prefix:`를 확인하세요. 아래 표는 Go 1.27.1, chi v5.2.5, gin v1.10.1, echo v4.16.0 기준입니다.

| 라우터 | 등록 | 접두사 합성 |
|---|---|---|
| net/http `ServeMux`, `http.Handle`·`HandleFunc`(DefaultServeMux) | `Handle`, `HandleFunc` | `mux.Handle("/api/", http.StripPrefix("/api", inner))`는 `inner`를 `/api` 아래에 붙입니다 |
| chi v5(`Mux`, `Router`) | `Get`…`Trace`, `Handle`·`HandleFunc`(`"POST /x"` 포함), `Method`·`MethodFunc` | `Route`, `Mount`(chi 라우터; 불투명 핸들러는 `P`·`P/`·`P/*`), `Group`, `With` |
| gin v1(`RouterGroup`, `IRoutes`, `IRouter`) | `GET`…`OPTIONS`, `Handle`, `Any`, `Match`, `Static*` | `Group`(`joinPaths`: 상대 경로의 끝 슬래시를 보존하는 `path.Join`) |
| echo v4(`Echo`, `Group`) | `GET`…`CONNECT`, `Add`, `Any`, `Match`, `Static*`, `File*` | `Group`(문자열 연결), `Host`(`narrowed`) |

**클라이언트 호출**을 분석하는 `gartograph routes --role client --out go-calls.json`은 요청을 만드는 위치에 `route-call`을 기록합니다. 자체 클라이언트는 `--wrappers http-wrappers.json`으로 등록하세요([HTTP-WRAPPERS](https://github.com/ictechgy/isthmus/blob/main/docs/HTTP-WRAPPERS.md)). `route-call-coverage:`, `unresolved-base-url:`, `ambiguous-base-join:`을 확인하세요. 동적 호출은 원본 URL을 생략합니다.

| 라이브러리 | 호출 | base URL |
|---|---|---|
| net/http | `http.Get`·`Head`·`Post`·`PostForm`, `(*http.Client)`의 같은 메서드, `http.NewRequest(WithContext)`. `client.Do`로 보내는 요청은 생성 위치에 기록합니다 | 입력한 URL 그대로 |
| resty v2 | `R()`·`NewRequest()` 체인의 `Get`…`Patch`·`Execute`. 변수·필드·매개변수·반환값을 통해 클라이언트를 추적합니다 | `SetBaseURL`·`SetHostURL`(끝 `/`를 뗌) 또는 `BaseURL`·`HostURL` 직접 대입(떼지 않음) |
| 선언한 래퍼 | `"language": "go"`인 `http-wrappers` v1 항목 | 선언의 `pathAnchor` |

**URL 결합 방식**은 Go 1.27.1과 resty v2.17.2를 따릅니다. [클라이언트 검증 예제](experiments/client-oracle)도 resty v2.17.2를 사용합니다.

| 결합 방식 | API | 기본 URL이 불명확할 때 `/x` | 기본 URL이 불명확할 때 `x` | 고정된 기본 URL |
|---|---|---|---|---|
| `rfc3986` | `ResolveReference`, `(*URL).Parse` | `root`(authority 없음) | `base`. 기본 경로를 거슬러 올라가는 `..`나 빈 참조는 dynamic + `ambiguous-base-join:` | RFC 3986 병합과 점 세그먼트 제거. `//host/p`는 그 host |
| `go-join-path` | `url.JoinPath`, `(*URL).JoinPath` | `base` | `base`. 기본 경로를 거슬러 올라가는 `..`는 dynamic + `ambiguous-base-join:` | `path.Join` 정리(`//` 축약, `..`는 base 경로 밖으로도 나감), 마지막 원소의 끝 `/` 보존 |
| `resty-base-url` | resty base URL | `base` | `base` | base(`SetBaseURL`이 뗀 값) + `/`로 시작하게 한 경로. `//`·점 세그먼트를 그대로 보냄. 절대 URL은 base를 쓰지 않음 |

</details>

## MCP 서버

표준 입출력으로 여러 번 조회하려면 `gartograph mcp --level symbol`을 실행하세요. 서버는 시작할 때 그래프를 한 번만 읽습니다. 수정한 코드를 반영하려면 서버를 다시 시작하세요.

<details>
<summary>클라이언트 설정과 패치 요청</summary>

```json
{
  "mcpServers": {
    "gartograph": {
      "command": "gartograph",
      "args": ["mcp", "--dir", "/path/to/repo", "--level", "symbol"]
    }
  }
}
```

사용할 수 있는 도구는 `gartograph_summary`, `gartograph_query`, `gartograph_impact`, `gartograph_path`, `gartograph_shared`, `gartograph_cycles`, `gartograph_dead`, `gartograph_rules`, `gartograph_metrics`, `gartograph_mapping`입니다. 라이브러리에는 `retainPublic: true`를 쓰세요. 보고서는 기준선을 적용하지 않은 CLI JSON 형식입니다.

`gartograph_impact`에 `{"base":"HEAD"}` 또는 `{"base":"HEAD^","head":"HEAD"}`를 주면 소스를 새로 읽어 비교합니다. 서버를 시작할 때 `--graph`와 `--config`를 빼세요. 각 시점의 규칙을 따로 적용합니다. `base`/`head`와 `id`/`files`는 함께 쓸 수 없습니다.

서버는 줄 단위로 JSON-RPC 요청을 받습니다. 한 줄당 최대 8 MiB이며 지원하는 프로토콜 버전은 2025-11-25, 2025-06-18, 2025-03-26, 2024-11-05입니다.

</details>

## 보안

신뢰하지 않는 저장소는 시간과 메모리를 제한한 격리 환경에서 분석하세요. gartograph는 패키지를 읽을 때 `go`를, 패치 분석과 리비전 확인에는 `git`을 실행합니다. Go는 누락된 의존성을 내려받을 수 있습니다. 모듈 다운로드를 막으려면 `GOPROXY=off`를 설정하세요.

<details>
<summary>도구 체인, Git과 파일 처리</summary>

- 환경 변수에 직접 지정하지 않으면 `GOTOOLCHAIN`은 `local`입니다. 프로젝트가 더 최신 Go를 요구하면 먼저 설치하세요. `GOPACKAGESDRIVER`는 항상 꺼져 있습니다.
- `impact --since`에는 Git 2.24 이상이 필요합니다. Git을 호출할 때 상속된 `GIT_*` 환경 변수를 제거하고 필터 드라이버, fsmonitor, 객체 다운로드를 끕니다. 수정 시각만 바뀐 파일도 변경으로 표시될 수 있습니다. 부분 복제에는 필요한 객체가 없을 수 있습니다. Git 없이 경로를 지정하려면 `--files`를 쓰세요.
- 패키지 로드는 15분, Git은 5분, `go env`는 1분으로 제한합니다. `go list`, Git, `go env`의 출력 상한은 128 MiB입니다. 전체 메모리 사용량에는 상한이 없습니다.
- 일반 파일이나 일반 파일을 가리키는 심볼릭 링크를 사용하세요. [그래프 문서](#그래프-문서) 입력은 최대 512 MiB, 설정과 기준선 파일은 최대 16 MiB입니다. 표준 입력은 `--roots-from -`로 받습니다. 그래프, 연동 데이터, 기준선은 쓰기에 성공한 뒤 대상 파일을 교체합니다. 새 파일의 권한은 `0600`이며 출력 경로가 심볼릭 링크이면 링크 자체를 교체합니다.

</details>

## 설치와 개발

Homebrew에서는 `brew install ictechgy/tap/gartograph`로 빌드된 실행 파일을 설치합니다. 설치한 버전은 `gartograph --version`으로 확인하세요. 소스에서 빌드하려면 Go 1.27.1 이상을 설치하고 복제한 저장소에서 아래 명령을 실행하세요.

```sh
go build -o gartograph ./cmd/gartograph
go test ./...
go vet ./...
Scripts/verify-cli-contract.sh
Scripts/coverage.sh
```

`source`가 Go 패키지를 읽어 `graph.Document`를 만듭니다. `analysis`는 그래프를 조회하고 `config`는 규칙을 읽습니다. `export`는 결과를 출력하고 `cli`는 명령을 제공합니다. 버전별 변경 내용은 [변경 이력](CHANGELOG.md)을 참고하세요.

[기여 안내](https://github.com/ictechgy/gartograph/blob/main/CONTRIBUTING.md) · [MIT 라이선스](LICENSE) · [cartograph (Swift)](https://github.com/ictechgy/cartograph) · [schemagraph (SQL)](https://github.com/ictechgy/schemagraph)
