# gartograph

<img src="icon.png" alt="gartograph의 새 마스코트" width="112" height="112" align="right">

Go 의존성 그래프 도구 — Go 모듈을 읽어 의존성 그래프를 만들고, 그 위에서
순환·도달성·심볼 이웃·레이어 규칙을 질의합니다.

설계는 한 문장입니다. **그래프가 산출물이고, 나머지는 전부 그 위의 질의입니다.**

> 이 파일은 [README.md](README.md)의 한국어 참조입니다. 정본은 영어판입니다.

자매 프로젝트: [cartograph](https://github.com/ictechgy/cartograph)(Swift) ·
kartograph(Kotlin/Android) · dartograph(Dart/Flutter) ·
[schemagraph](https://github.com/ictechgy/schemagraph)(DB) ·
isthmus(언어 경계 조인).

## 빠른 시작

검사하려는 Go module에서 실행한다. 설치 예제는 v0.12.1을 대상으로 하며 GitHub Releases에서 태그를 확인한다. findings와 limitations는 검토 근거이다.

```sh
go install github.com/ictechgy/gartograph/cmd/gartograph@v0.12.1
gartograph --version
gartograph graph --level symbol
gartograph dead
```

[Contributing](https://github.com/ictechgy/gartograph/blob/main/CONTRIBUTING.md)

## 왜

Go에는 이미 `deadcode`, `goda`, `go-arch-lint`, `go-callvis`가 있지만 각자
한 종류의 질문에 제각각의 출력으로 답합니다. gartograph는 대신 네 레벨
(모듈/패키지/타입/심볼)의 **버전ed 그래프 하나**를 만들고 모든 분석을
그 위의 질의로 표현합니다 — 코딩 에이전트를 위한 결정적 JSON 계약으로,
삭제 판정 없이 사실과 근거만 담습니다.

## 패치 영향과 이전

`impact --base COMMIT [--head COMMIT]`은 `mode: "patch"`와 서로 분리된 `before`·`after` 후보 집합을
돌려줍니다. `--head`가 없으면 뒤쪽은 무시되지 않은 untracked 파일을 포함한 작업 트리를 캡처합니다.
커밋은 한 번만 해석하고, 각 소스 스냅숏을 임시 디렉터리에 복사해 따로 수확합니다. Git worktree·index·
hook·filter·소스 파일은 바꾸지 않습니다. rename은 옛 경로 삭제와 새 경로 추가로 다루므로 지운 선언은
before 쪽에 그대로 보입니다. 스냅숏 내용 해시는 토폴로지만이 아니라 함수 본문·설정·Git 파일 모드를
담습니다. 후보 seed는 캡처한 두 끝점을 비교합니다 — 그 사이 index에서 지웠다가 같은 내용으로 되살린
경우는 순변경이 아닙니다. 작업 트리 모드는 Git `core.filemode` 정책을 따릅니다(실행 비트를 믿지 않으면
추적 파일은 index 모드). 캡처 도중 동시 편집을 감지하면 요청이 실패하고, 결과는 캡처한 내용을 설명할 뿐
앞으로의 신선도를 약속하지 않습니다.

후보마다 이유·선언 위치와 같은 스냅숏의 `via` 선행 ID가 있습니다. 전파를 보려면 `via`를 깊이 0의 seed
쪽으로 따라가세요. `--tests`는 테스트 패키지를 포함하고 연결된 Go 테스트 진입점 후보를 표시합니다. 이것은
검토 후보입니다 — 테스트 실패를 예측하지도, 테스트 생략을 정당화하지도 않습니다. 파일 seed는 **그 파일의
모든 선언과 패키지**를 담고, 설정이나 매핑되지 않은 파일의 변경은 명시적으로 남습니다. 후보가 없다는
것은 안전하다는 결과가 아니며 `complete`는 false로 남습니다.

`depthLimited`와 `outputLimited`는 제한을 구분하고, patch의 `truncated`는 둘의 합집합입니다. `--max`는
보고하는 후보(seed 포함)의 상한이지 그래프 수확이나 순회 작업의 상한이 아닙니다. `preparationMillis`는 소스
획득을, `analysisMillis`는 실체화와 양쪽 수확·순회를 잽니다. 소스 캡처는 한쪽당 20,000개 파일·128 MiB로
제한되고 넘으면 오류입니다. 패키지 로드는 15분에 멈추고 메모리 예산은 없습니다. 심볼릭 링크, submodule, 외부 로컬 모듈
replace는 명시적인 소스 준비가 필요하고 오류가 됩니다. patch 로딩은 `GOENV=off`, 빈 `GOFLAGS`,
`GO111MODULE=on`, `GOPACKAGESDRIVER=off`로 고정하며, 상속되거나 저장된 overlay·modfile·기타 빌드 플래그는
무시합니다. 빌드 범위는 `--tags`·`--goos`·`--goarch`로 명시하세요. 각 쪽은 캡처 안에서 가장 가까운
`go.work`만 쓰거나 workspace 모드를 끕니다. `workspace`는 그 저장소 상대 경로나 `off`를, `scope.loaderEnvironment`는
고정한 설정을 기록합니다. 그 밖의 환경·툴체인 설정은 소스 해시 밖입니다. 무시되거나 생성되는 파일은
재구성하지 않고, Go 툴체인·환경·모듈 캐시 내용은 내용 해시 밖입니다. patch의 `--pattern`은 `--dir` 안의
`.`와 로컬 `./...` 패턴만 받습니다 — 절대 경로, `file=` 질의, 외부 패키지 패턴은 소스 선택을 각 캡처 안에
두려고 거부합니다. 저장소의 다른 곳에서 일어난 변경은 `--dir` 기준 상대 경로로 `files`/`unmappedFiles`에
남으므로(예: `../go.mod`) 하위 디렉터리를 분석할 때도 상위 모듈·workspace 변경이 보입니다. 선택한 `--dir`와
Git worktree 루트의 디렉터리 심볼릭 링크 별칭은 포함 관계를 확인하기 전에 풉니다 — macOS가 임시 경로를
`/private/var` 별칭으로 알려도 루트·하위 디렉터리 범위가 유지됩니다. 캡처한 소스 안의 심볼릭 링크를 허용하는
것은 아닙니다. Git 원시 경로의 구성 요소는 정규 UTF-8이어야 하고, 중복 항목이나 캡처 파일 시스템의
대소문자·유니코드 규칙에서 충돌하는 이름은 입력을 덮어쓰는 대신 실패합니다. 캡처 동안 디렉터리 계층이
안정적이어야 합니다 — 원자적 파일 시스템 스냅숏이 아닙니다. 런타임 콜백 연결, reflection, HTTP/DB
페이로드 호환성, 동적 설정은 평가하지 않거나 수확한 그래프만큼만 봅니다.

기존 `impact ID`, `--files`, `--since`, 저장 그래프, language-traversal 명령은 그대로입니다. `--since`는 여전히
파일을 **현재 그래프 하나**에 대응시킬 뿐 과거 분석이 되지 않습니다. 스냅숏 JSON은 `mode`, `freshness:
"unverified"`, `max`, `depthLimited`, `outputLimited`를 더하고, 기존 `truncated`는 계속 출력 상한을 뜻합니다.
과거 호출자를 보려면 `--base`로 옮기세요.

MCP `gartograph_impact`는 `{"base":"HEAD~1","head":"HEAD"}`나 `{"base":"HEAD"}`를 받아 같은 결과를 내고, 서버
시작 시의 범위 플래그를 씁니다. `id`와 `files`는 고정된 세션 그래프를 계속 질의합니다. patch 모드에는 `--graph`나
명시적 `--config` 없는 소스 기반 MCP 세션이 필요하고, 캡처한 각 쪽은 자기 `.gartograph.yml`을 읽습니다.
`base/head`는 `id/files`와 함께 쓸 수 없습니다.

## 설치

```bash
brew install ictechgy/tap/gartograph
# 또는
go install github.com/ictechgy/gartograph/cmd/gartograph@latest
```

`go install`과 소스 빌드에는 Go 1.27.1 이상(`go.mod`의 `go` 줄)이 필요합니다. Homebrew formula는 미리 빌드한
바이너리를 설치합니다.

## 사용

```bash
gartograph graph                              # 패키지 그래프(JSON, 결정적)
gartograph graph --level symbol               # call/implements/embeds/references
gartograph graph --level module               # 모듈(go.work 워크스페이스)
gartograph graph --level type --format mermaid    # Graphviz는 --format dot
gartograph graph --level symbol --out .gartograph/graph.json

gartograph cycles --level symbol --strict     # 순환 검사 — 패키지 순환은 Go가 금지하므로
                                              # 실전 검사는 type/symbol 레벨. 확정 의존만 셉니다:
                                              # 후보 간선(CHA 인터페이스 디스패치 팬아웃과
                                              # //go:linkname 묶음)은 도달성에는
                                              # 남지만 순환 근거가 아니어서, 인터페이스 호출로만 도는
                                              # 재귀는 --strict를 깨지 않고 제외한 관계 수가 limitation에 남습니다.
gartograph dead                               # main·init에서 도달 불가 심볼 보고
                                              # 심볼 레벨은 struct 필드까지 —
                                              # 참조 안 된 멤버는 kind "field"로 보고
gartograph dead --retain-public               # 라이브러리: 공개 API 보존
gartograph dead --root my/pkg.Setup           # 추가 보존 루트
gartograph dead --explain my/pkg.F            # 왜 살아 있나 — 도달 경로 출력
gartograph dead --algo rta                    # RTA 정밀도 — 소스 필요, --graph와 불가
# 소스 레벨 보존: 선언(struct 필드 포함) 위의
# //deadcode:keep 또는 //gartograph:keep이 보존 루트가 됩니다.
# cgo //export, //go:wasmexport, //go:linkname 함수도 루트입니다.

# isthmus bridge-facts 문서 생성(platform "go")
# Go는 cgo를 unscanned-ffi-interop limitation으로만 신고 — 채널 사실 없음.
# generatedAt은 추출 시각이다. --generated-at TS(RFC 3339, routes·reach와 같음)로
# 고정하면 같은 입력이 같은 바이트가 된다. 영 시각 0001-01-01T00:00:00Z는
# "주지 않음"이라 모든 명령에서 사용법 오류다.
gartograph bridges --out go-facts.json
gartograph bridges --generated-at 2026-09-30T00:00:00Z --out go-facts.json

# isthmus persistence 사실 생성 — 타입 확인된 database/sql·sqlx·pgx·gorm
# 호출, SQL 리터럴, TableName() 바인딩, db/sql/gorm 컬럼 태그에서
# SQL 관계 참조를 수확한다(platform "go", target "persistence").
# --generated-at TS로 generatedAt을 고정할 수 있다.
gartograph schema --out go-schema-facts.json

# isthmus http route 선언 생성 — net/http ServeMux·chi·gin·echo 라우트를
# (method, 정규 경로 템플릿)과 핸들러 정점 ID로(platform "go", target "http", roles ["server"])
gartograph routes --role server --out go-routes.json

# isthmus http route 호출 생성 — net/http·resty v2 요청과 isthmus http-wrappers v1로
# 선언한 래퍼 호출을 (method, 정규 경로 템플릿)과 감싸는 선언으로(roles ["client"])
gartograph routes --role client --wrappers http-wrappers.json --out go-calls.json

# isthmus trace용 language-traversal 문서 — root가 기대는 쪽(reach)과
# root에 기대는 쪽(impact)을 여러 root 한 번에. struct 필드 타입은 그 필드를 쓰는 선언에서만
# 따라간다(--type-edges members, 기본). --type-edges all은 이전의 넓은 도달이다.
gartograph reach --roots-from go-routes.json
gartograph impact --format language-traversal --roots-from go-schema-facts.json
gartograph impact --format language-traversal --roots-from go-calls.json
gartograph impact --format agent 'example.com/m/store.(Repo).List'  # 같은 순회를 1심볼 1줄 텍스트로
gartograph rules --strict                     # .gartograph.yml 레이어 규칙 검사

# query·impact·path·shared는 기본으로 symbol 레벨을 수확해 패키지·타입·
# 함수·메서드 ID를 모두 찾는다. --level package는 큰 저장소에서 빠르지만
# 그 문서에는 패키지 ID만 있다.
gartograph query <정점ID> --depth 2            # 이웃 되묻기(에이전트용 JSON)
gartograph query 'github.com/ictechgy/gartograph/graph.(Document).Sort'
gartograph impact <정점ID> --depth 2           # 역방향 전이 — 바꾸면 뭐가 깨지나
gartograph impact --since origin/main...HEAD   # 바뀐 파일 기준 영향 분석
                                              # (git 2.24 이상. --files cli/cli.go도 가능. '-'로 시작하거나
                                              #  제어 문자가 든 값은 사용법 오류. git은 저장소의 filter 드라이버·
                                              #  fsmonitor 훅·diff 드라이버·index 갱신·객체 받기 없이 돌고
                                              #  서브모듈 안으로 들어가지 않는다 — 보안 절. 시각이 바뀐 파일은
                                              #  바뀐 파일로 센다)
gartograph path <from-id> <to-id>              # 최단 의존 경로 — 왜 도달하나
gartograph shared <id1> <id2>                  # 공통 도달 집합 + 루트별 고유분
gartograph unused-deps --strict                # 어느 패키지도 안 쓰는 go.mod require
                                               # (tidy처럼 빌드 제약 제외 파일·로드 실패 import도 셈 —
                                               #  제외 파일은 모듈 패키지와 그 패키지가 import하는 의존
                                               #  패키지 것을 읽음. 의존 패키지의 테스트 파일은 tidy 규칙대로
                                               #  의존 모듈들로 만든 모듈 그래프(모든 의존 모듈의 go.mod require,
                                               #  go 1.17 미만 모듈은 모듈 캐시로 전이 require까지, 주 go.mod
                                               #  exclude 제외, go.mod는 tidy처럼 go.work 없이 주 go.mod의
                                               #  replace로만 고름)가 해당 모듈을 고른 버전 이상으로 제공하지
                                               #  못할 때만 셈 — 미사용이 남으면 이번에 로드하지 않은 패키지를
                                               #  import하는 그 테스트 파일 수와 vendor/로 로드한 의존 모듈
                                               #  수(go.mod·테스트 파일이 없다)를 limitations로 셈. go.work가
                                               #  적용되면 미사용 판정에 limitation이 붙음 — tidy는 go.work를
                                               #  보지 않는데 워크스페이스 모듈은 주 모듈로 로드되고(require한
                                               #  워크스페이스 모듈은 미사용 직접 require로 남아 --strict는
                                               #  여전히 실패) use·replace가 버전·파일을 바꿈. tidy와 맞추려면
                                               #  GOWORK=off로 다시 실행.
                                               #  //go:build ignore 제외 — limitations는 로드 오류와,
                                               #  이번에 로드하지 않은 패키지를 import하는 제외 파일을 셈.
                                               #  std만 쓰는 제외 파일은 조용하다.
                                               #  이 플랫폼·태그 파일이 하나도 없는 디렉터리(windows 전용
                                               #  패키지 등)는 패키지가 되지 않아 import를 읽지 못하고, 거기서만
                                               #  쓰는 require는 unused에 남는다 — limitations가 그런 디렉터리를
                                               #  센다. 범위는 /...로 끝나는 패턴(./..., ./x/..., 모듈 경로/...)과
                                               #  all·work이고, go list ./...·tidy가 건너뛰는 곳(testdata, _x, .x,
                                               #  하위 모듈, vendor 밑, go.mod ignore)과 //go:build ignore만 있는
                                               #  곳은 세지 않는다. --goos·--goarch·--tags로 확인. 와일드카드 없는
                                               #  패턴의 파일 없는 디렉터리는 로드 오류로 센다. 읽지 못한
                                               #  디렉터리는 그 패턴의 순회를 멈추고(go list도 같다) 센다)
gartograph diff old.json new.json --strict     # 문서 비교 — breaking 신호에 1
# (breaking: 공개 심볼 제거·비공개화·kind 변경·시그니처 참조 소실·
#  인터페이스 메서드 추가·서명 변경(직접·임베드 경유 — 두 문서에 메서드 집합이 있으면
#  io.Reader 같은 모듈 밖 임베드도)·struct 필드 계약 파괴·공개 상수 값 변경)
gartograph metrics                             # Ca/Ce/불안정성 + 추상성(A)·주 계열
                                               # 거리(D=|A+I-1|) + orphan 패키지
                                               # (A/D는 타입 레벨 수확이 필요)
gartograph mapping                             # 패키지→컴포넌트 매핑 보기
gartograph init                                # .gartograph.yml 스캐폴딩(수확 limitation은 stderr)
gartograph mcp --level symbol                  # MCP stdio로 에이전트에 서빙
gartograph dead --graph .gartograph/graph.json # 저장 문서로 분석
```

그래프·bridge/schema/route 사실·baseline 저장은 출력 디렉터리의 고유 임시 파일에 쓰고 닫은 뒤 교체합니다.
동시 실행끼리 임시 이름을 공유하지 않습니다. 새 파일은 소유자만 읽고 쓸 수 있고(0600), 기존 일반 파일은
권한 비트를 보존합니다. 출력 링크는 따라가지 않고 링크 자체를 교체하며, 쓰기 실패 시 기존 산출물을 보존합니다.

공통 플래그: `--dir`(모듈 루트), `--pattern`(반복 가능, go list가 오류를 낸 패턴은 limitations에 세고, 패턴 전체가 아무 패키지도 고르지 않은 수확도 셈), `--tests`(테스트
진입점이 보존 루트가 됨; 끄면 다른 패키지의 `_test.go`에서만 import되는 테스트 헬퍼
패키지 수를 limitations에 셈), `--deps`, `--tags`(빌드 태그; 제약으로 빠진 파일은
limitations에 셈), `--goos`/`--goarch`(다른 타깃 플랫폼으로 수확 — 선택 사실이
limitations에 남음), `--graph`(저장 문서 읽기).
종료 코드: `0` 정상 · `1` strict 위반 · `2` 사용법/분석 오류. 위치 인자를 받지 않는 명령에 위치 인자를 주면
(`rules . --strict`) 2입니다. 디렉터리는 `--dir`로 줍니다.

## 규칙 설정

`gartograph rules`는 모듈 루트의 `.gartograph.yml`을 읽습니다. `components`는
모듈 상대 패키지 경로를 매핑하고, `deps`는 **허용 목록**입니다 — 항목이 없는
컴포넌트는 자기 자신 외에 아무것도 의존할 수 없습니다. 어느 컴포넌트에도
속하지 않은 패키지는 `unmapped`로 보고됩니다 — 매핑 구멍은 "규칙 무관"이
아니라 "규칙이 모르는 영역"입니다.

규칙 파일은 16 MiB 이하의 일반 파일이거나 그런 파일을 가리키는 링크여야 합니다.
수확하는 명령은 모두 `exclude`를 읽으려고 `.gartograph.yml`을 열기 때문에, 장치·이름 있는
파이프·그보다 큰 파일은 끝없이 읽는 대신 오류(종료 코드 2)가 됩니다.
`rules`·`metrics`·`mapping`·`mcp`에 `--config FILE`을 주면 그 파일이 규칙과, 수확 범위를 정하는
`exclude`를 함께 맡고 `--dir`의 `.gartograph.yml`은 읽지 않습니다 — 규칙과 그 규칙이 검사하는
패키지가 한 파일에서 옵니다.

```yaml
components:
  cli:      ["cli"]
  analysis: ["analysis"]
  core:     ["graph"]
deps:
  cli:      ["analysis", "core"]
  analysis: ["core"]
  core:     []
```

선택 섹션 둘이 더 좁힙니다:

```yaml
deny:                     # 무조건 금지 — deps보다 우선
  analysis: ["cli"]
  web:                    # 항목에 사유를 달 수 있습니다 — 위반 보고에 실림
    - {to: db, reason: "internal/store를 거쳐라"}
signature:                # 공개 API 타입 누출 (심볼 레벨 필요)
  api:      ["core"]      # api의 공개 시그니처는 core 타입만 가리킬 수 있음
```

- `deny`는 `deps`를 이깁니다 — "보통 허용, 이 조합은 금지".
- `signature`는 **exported** 심볼의 `signature` 간선을 검사합니다 — 본문 의존은
  허용하면서 공개 API의 타입 누출만 막을 때 씁니다. 위반은 `rule` 필드로
  구분됩니다(`allow`/`deny`/`signature`/`visibleTo`/`forbidden`/`independence`).

선택 섹션이 계약 어휘를 더 넓힙니다:

```yaml
common: ["core"]          # 모든 컴포넌트가 deps에 적지 않아도 의존 가능
visibleTo:                # 공급자 측 규칙 — 누가 나를 의존할 수 있나
  db: ["store"]           # store만 db를 import 가능
forbidden:                # 전이 금지 — 직접이든 경유든 도달 자체가 위반
  - {from: api, to: db}   # api는 다른 컴포넌트를 경유해서도 db에 닿으면 안 됨
independent: [web, cli]   # web과 cli는 어느 방향으로도 서로 도달 불가
```

- `common`은 공통 부품을 매 deps에 반복 적는 boilerplate를 없앱니다.
- `visibleTo`는 `deps`의 거울입니다 — deps는 "내가 무엇을 쓸 수 있나",
  visibleTo는 "누가 나를 쓸 수 있나". 둘 다 허용 목록이라 visibleTo는
  좁힐 뿐 풀지 않습니다.
- `forbidden`은 직접 간선이 아니라 도달성을 봅니다 — deps는 직접 import만
  봅니다. 위반에는 목격 경로 `path`가 실립니다.
- `independent`는 목록 안 모든 쌍에 대한 양방향 `forbidden`입니다 —
  "둘은 독립"이라는 의도가 이름으로 남습니다. 위반은 `rule: "independence"`로
  보고됩니다.
- `stability: true`는 안정성 방향 계약입니다 — dependency-cruiser의
  `moreUnstable`입니다. 컴포넌트는 자기보다 불안정한(I = Ce/(Ca+Ce),
  `metrics`가 보고하는 같은 수치) 컴포넌트에 의존할 수 없습니다.
  위반은 `rule: "stability"`와 사유에 두 불안정도 값을 싣습니다.
- `limits`는 컴포넌트 덩치 상한입니다 — dependency-cruiser의
  `max-dependencies` 계약입니다. `maxOut`은 의존 가능한 다른 컴포넌트
  수(Ce), `maxIn`은 나를 의존할 수 있는 수(Ca)를 제한합니다. 상한 초과는
  간선 하나의 위반이 아니라 컴포넌트 수준의 사실입니다 — 위반은
  `rule: "limit"`, `name: "maxIn"|"maxOut"`, 실제 수치를 싣습니다.
- `exclude`는 규칙이 아니라 수확 필터입니다 — 패턴에 맞는 패키지
  (컴포넌트와 같은 글롭 의미론 — 주 모듈 패키지는 그 패키지가 속한 모듈 기준 상대 경로,
  외부는 전체 경로)는 정점이 되지 않고, 그쪽으로의 import는 `limitations`에 셉니다.
  생성 코드나 vendored 트리에 씁니다:
- `fileRules`는 import가 일어나는 **파일**로 금지 범위를 좁힙니다 —
  dependency-cruiser의 `not-to-dev-dep` 계약입니다. `from`은 `/`가 없으면
  파일명에, 있으면 그 파일이 속한 모듈 기준 상대 경로에 맞는 글롭이고, `!` 접두사는
  반전입니다.
  위반은 `rule: "fileScope"`, 규칙 `name`, 해당 지점을 싣습니다.
  지점이 없는 간선은 검사할 수 없어 `fileScopeUnchecked`로 셉니다.
- 규칙이 참조하는 모든 이름은 정의된 컴포넌트여야 합니다 — `Load`가
  죽은 참조를 거부해 오타가 규칙인 척하지 못하게 합니다.
- 모르는 키도 거부합니다(exit 2, 줄 번호와 알려진 키 목록을 함께): 최상위,
  `deny`·`forbidden`·`fileRules`·`limits` 항목, `<<`로 병합하거나 별칭으로
  가리킨 매핑 모두입니다(`*k : b` 같은 별칭 키는 yaml.v3처럼 대상 이름으로
  읽습니다). 예전에는 `forbiden:`·`exclud:` 같은 오타를 조용히 버려, 금지
  규칙이 꺼진 채 `rules --strict`가 통과하고 빼려던 패키지가 수확됐습니다.
  이 파일을 읽는 명령은 모두 여기서 멈춥니다 — `rules`·`metrics`·`mapping`·
  `mcp`와 `exclude`를 읽는 수확 명령입니다(`bridges`·`unused-deps`·`diff`·
  `init`은 읽지 않습니다). 앵커만 두는 키(`x-common: &c [...]`)도 모르는
  키입니다 — 앵커는 섹션 안 첫 사용 지점에 정의해 다시 쓰세요
  (`deps: {web: &core [db]}` 뒤의 `signature: {web: *core}`, 또는
  `fileRules: [&b {...}, {<<: *b, name: x}]`). 같은 이유로 `---` 뒤의 둘째
  YAML 문서도 그 `---` 줄에서 거부합니다(첫 문서만 읽혔습니다) — 문서를
  하나로 합치세요. 내용 없는 끝 문서는 받습니다. 새 판이 더한 키를 쓴 설정은
  그보다 오래된 gartograph에서 같은 식으로 실패합니다(`version`은 받지만
  읽지 않습니다).

```yaml
fileRules:
  - name: no-testdeps-in-prod       # 프로덕션 파일의 테스트 헬퍼 import 금지
    from: "!*_test.go"              # 글롭에 안 맞는 파일이 위반
    to: testhelpers                 # 컴포넌트
    reason: "테스트 헬퍼는 프로덕션에 새면 안 됨"

stability: true                     # 의존은 더 안정된 컴포넌트 방향으로만
limits:                             # 방향이 아니라 덩치 상한
  - {component: web, maxOut: 4}     # web은 최대 4개 컴포넌트까지만 의존
  - {component: db, maxIn: 2}       # db는 최대 2개 컴포넌트가 의존 가능
exclude: [gen/**, testdata/**]      # 이 패키지들은 수확하지 않음
```

**외부/vendor 규칙.** 컴포넌트 패턴은 `--deps`로 수확된 외부 패키지의 전체
import 경로에도 매칭됩니다 — `deps`/`deny`가 서드파티 모듈을 통제합니다:

```yaml
components:
  store: ["internal/store/**"]
  aws:   ["github.com/aws/**"]     # --deps 수확 시 외부 정점에 매칭
deps:
  store: ["core", "aws"]           # store 계층만 AWS를 import 가능
```

외부 정점이 있으려면 `rules --deps`로 검사하세요. 어느 패키지에도 매칭되지
않은 컴포넌트는 `unmatchedComponents`로 보고됩니다 — 외부 패턴을 쓰고
`--deps`를 빼먹었다는(또는 패턴이 stale하다는) 신호입니다. 컴포넌트에 매칭
되지 않은 외부 패키지는 `unmappedExternal`로 따로 보고됩니다.

**go.work 워크스페이스.** 수확에 둘 이상의 워크스페이스 모듈 패키지가 있으면(`use ./a`·`use ./b`를
`--dir a`로, 또는 워크스페이스 루트에서 `--pattern ./a/... --pattern ./b/...`로 수확) 컴포넌트·`exclude`·
`fileRules` 패턴은 패키지·파일마다 그것이 속한 모듈 기준 상대 경로입니다 — `util`은 `example.com/a/util`과
`example.com/b/util`에 함께 맞고, `impact --dir a --files ../b/util/util.go`는 `example.com/b/util`로
해석됩니다. 다른 워크스페이스 모듈의 패키지는 내부입니다 — `rules`는 그쪽 import를 검사하고, `mapping`·
`metrics`는 그 패키지를 `unmappedExternal`이 아니라 매핑·`unmapped`·`orphans`로 세며, `init`은 그 패키지의
컴포넌트를 만들고 두 모듈이 함께 쓰는 경로에는 컴포넌트 하나를 둡니다. 전체 import 경로로 맞는 것은 `--deps`
의존뿐이므로 형제 모듈 패키지는 `example.com/b/util`이 아니라 모듈 상대 경로(`util`)로 적으세요.

**Baseline.** 기존 레포에 규칙을 도입할 때: 오늘의 위반을 한 번 기록하고,
이후에는 새 위반만 `--strict`에서 실패합니다. 같은 플래그가 `cycles`와
`dead`에도 동작합니다 — 종류마다 다른 baseline 파일 kind를 쓰므로
파일이 조용히 엇갈려 적용되지 않습니다.

```bash
gartograph rules  --write-baseline .gartograph-baseline.json
gartograph rules  --baseline .gartograph-baseline.json --strict
gartograph cycles --level symbol --write-baseline .cycles-baseline.json
gartograph dead   --baseline .dead-baseline.json --strict
```

기록된 위반은 `baselined`로 보고되고, 더 이상 발생하지 않는 항목은
`staleBaseline`으로 돌아옵니다 — 쌓이면 재생성하세요. SARIF와 `--strict`는
새 위반만 봅니다.
항목은 가리키는 사실로 짝지어지고 줄 번호나 체크아웃 경로는 보지 않습니다
(`fileRules` 위반은 규칙·import 간선·파일 이름으로 맞춥니다) — 한 머신에서
커밋한 baseline이 CI에서도 그대로 맞습니다.
`--write-baseline`은 `position.file`을 모듈 루트(`go.mod`가 있는 디렉터리) 기준
`/` 구분 상대 경로로 씁니다. 그래서 커밋한 baseline에 그 파일을 쓴 머신의 경로가
남지 않습니다. 모듈 루트 밖 파일은 파일 이름만 남깁니다 — 표준 라이브러리
(`type T time.Time`의 필드는 거기 선언돼 있습니다), 의존 모듈, 다른 go.work 모듈의
파일이 그렇습니다. 예전 판이 절대 경로로 쓴 baseline도 그대로 맞고,
`staleBaseline`은 항목을 파일에 적힌 그대로 돌려줍니다.

패턴: 정확 일치, `x/**` 재귀 접두사, `*` 세그먼트 글롭.
규칙 파일을 읽을 때 components·`exclude`·`fileRules.from`의 그 밖의
문법은 거부합니다(exit 2) — `?`, `[...]`, `{...}`, `\`, 한 세그먼트의
`*` 두 개 이상, 끝의 `/**`가 아닌 `**`, 그 `/**` 앞의 `*`, 빈 세그먼트.
이런 패턴은 아무것도 맞지 않아 그 위의 규칙이 조용히 통과하기 때문입니다.
`rules`·`cycles`·`dead` 모두 `--format sarif`를 받습니다 — 순환은
`dependency-cycle` error, unreachable은 `unreachable-symbol` warning
(삭제 판정이 아니라 사실)으로 보고됩니다.
규칙 위반은 `layer-<규칙>` error이고, 결과가 가리킬 수 있는 모든 규칙
(`layer-stability`·`layer-limit` 포함)이 `tool.driver.rules`에 있습니다.
`limits` 위반은 정점 없는 컴포넌트 사실이라 메시지와 유일한 논리 위치가
컴포넌트를 가리키고(`kind` 없음 — 컴포넌트는 SARIF의 module도 namespace도
아닙니다), 텍스트 보고는 `violation[limit:maxOut]: component web`으로 찍습니다.
SARIF 로그에는 결과만 실립니다 — `limitations`(패턴 오류를 포함해 수확이 보지 못한 몫)는
텍스트·JSON 보고에 있으므로 SARIF를 올릴 때 그중 하나를 함께 보세요.
`artifactLocation.uri`는 모듈 루트 기준 상대 경로를 세그먼트마다 퍼센트
인코딩한 값(RFC 3986)이고 `"uriBaseId": "%SRCROOT%"`를 답니다.
`run.originalUriBaseIds`는 `%SRCROOT%`를 절대 경로 없이 설명만 하므로, 업로드한
로그에 로컬 경로가 남지 않습니다. 파일이 모듈 루트 밖에 있는 결과는
`physicalLocation` 없이 그 사실을 메시지에 적습니다. `startColumn`은 UTF-16 코드 단위로
셉니다(SARIF 기본값). 다른 기기에서 저장한 문서처럼 소스를 읽을 수 없으면 그래프
문서의 바이트 열을 그대로 씁니다. GitHub code scanning은 상대
URI를 저장소 루트 기준으로 읽습니다. 그래서 `go.mod`가 하위 디렉터리에 있으면
업로드 전에 URI 앞에 그 디렉터리를 붙이세요.

```bash
gartograph rules --dir svc --format sarif |
  jq '(.runs[].results[].locations[].physicalLocation | select(. != null)
       | .artifactLocation | select(.uriBaseId == "%SRCROOT%") | .uri) |= "svc/" + .' > rules.sarif
```

## 보안

gartograph가 실행하는 외부 프로그램은 둘입니다. `go` 명령은 수확마다 패키지를 읽으려고
`golang.org/x/tools/go/packages`를 거쳐 실행하고, `unused-deps`에서는 `go env`로도 실행합니다(분석 대상
디렉터리에서 `go env GOWORK`, 시스템 임시 디렉터리에서 `go env GOMODCACHE`). `git`은 다음에만 씁니다.

- `impact --since`: `git diff`, 그리고 부분 clone에서 실패한 이유를 알리려는 `git config`
- `impact --base/--head`(MCP의 `base`·`head` 인자 포함): `git rev-parse`, `git ls-tree`,
  `git cat-file --batch`, `git ls-files`, `git config`
- `--revision`·`--graph` 없는 순회 문서(`reach`, `impact --format language-traversal`)의 `revision`:
  `git ls-files`, `git status`, `git rev-parse`

`PATH`에서 처음 찾은 `git`을 실행합니다. 5분을 넘긴 git 명령, 1분을 넘긴 `go env`, 15분을 넘긴 패키지
로드는 멈추고(SIGTERM 뒤 강제 종료), `git`·`go env`·`go list`(128 MiB)의 출력에는 상한이 있습니다. 둘 다
오류이며 일부만 읽은 답을 내지 않습니다. `go/packages`가 `go list`를 직접 읽고 상한을 받지 않으므로, 같은
`go list` 질의들을 먼저 실행해 출력 크기만 잽니다. `go list` 상한과 패키지 로드 기한은 명령 하나가 아니라 적재
전체에 걸립니다. `GOPACKAGESDRIVER`는 늘 `off`입니다 — 환경 변수나 `PATH`의
드라이버를 실행하지 않습니다.

이 git 호출은 모두 분석 대상 저장소의 git 설정이 명령을 실행하지 못하게 합니다.

- 호출 바로 앞에서 git이 보는 filter 드라이버를 모읍니다
  (`git config -z --includes --get-regexp '^filter\..*\.(clean|smudge|process)$'` —
  저장소, 사용자, 시스템 설정을 모두 봅니다). 드라이버마다 `clean`·`smudge`·`process`를
  빈 명령으로, `required`를 `false`로 덮어 git이 하나도 실행하지 않게 합니다.
  `.gitattributes`와 `.git/info/attributes` 어느 쪽에서 건 드라이버든 같습니다.
- `core.fsmonitor`, untracked cache, `log.showSignature`, 선택 잠금
  (`GIT_OPTIONAL_LOCKS=0`)을 끕니다. `git diff`에는 `--no-ext-diff --no-textconv`와
  `diff.autoRefreshIndex=false`도 줍니다 — index를 갱신하면 index를 쓰면서
  `post-index-change` 훅이 실행됩니다.
- 서브모듈 안에서는 git을 띄우지 않습니다. `git diff`에는 `--ignore-submodules=dirty`를
  주고, index에 서브모듈이 있으면 `git status`를 아예 실행하지 않습니다(없으면
  `--ignore-submodules=all`).
- git이 아무것도 받아 오지 못하게 합니다(`GIT_NO_LAZY_FETCH=1`, 빈 `GIT_ALLOW_PROTOCOL`,
  `-c protocol.allow=never`).
  부분 clone에서 호출에 필요한 객체가 없으면 git은 그 객체를 받으려고 `git fetch`를 띄우고,
  그 fetch는 저장소 설정의 전송 명령(`remote.<이름>.uploadpack`, `core.sshCommand`, 자격 증명
  도우미)을 실행합니다. 빈 프로토콜 목록은 `GIT_NO_LAZY_FETCH`를 모르는 2.44 미만 git에서도
  모든 전송을 막습니다.
- 물려받은 `GIT_*` 환경 변수를 모두 지웁니다. git이 훅에 넘기는 `GIT_DIR`·`GIT_WORK_TREE`·
  `GIT_INDEX_FILE`은 `--dir`보다 우선해 다른 저장소나 다른 index로 답하게 합니다. `GIT_CONFIG_COUNT`·
  `GIT_CONFIG_PARAMETERS`·`GIT_CONFIG_GLOBAL`로 준 설정도 함께 지워지므로, 필요한 `safe.directory`는 자신의
  git 설정 파일에 둡니다.
- `impact --base/--head`는 `include`·`includeIf`가 표준 입력·장치·파이프를 가리키는 git 설정을 거부합니다.
  gartograph가 `git cat-file --batch`에 넘기는 객체 ID를 그 설정이 읽어 삼키기 때문입니다.
- 드라이버를 모으지 못하거나 이름에 `=`·제어 문자가 든 드라이버가 있으면(git의 `-c`는
  첫 `=`에서 나누므로 그 드라이버를 덮을 수 없습니다) 다른 git 명령을 실행하지 않습니다.
  `impact --since`는 원인과 `--files` 안내를 담아 종료 코드 2로, `impact --base/--head`도 2로 끝나고,
  순회 문서는 `revision`을 생략합니다(드라이버 이름 때문이면 `revision-unverified:` 한계로 알립니다).

그래서 달라지는 것:

- filter가 정규화하던 파일(git-lfs 등)은 원문으로 비교합니다. git의 stat 캐시가 낡으면
  바뀐 파일로 보입니다 — `impact --since`는 그 파일을 내고, 순회 문서는 확인하지 못한
  깨끗한 `HEAD`를 주장하지 않고 `revision`을 싣지 않습니다.
- `impact --since`는 내용이 같아도 시각이 바뀐 파일을 바뀐 파일로 냅니다. git이 다시
  읽어 확인하지 않기 때문입니다. 신뢰하는 checkout이면 먼저 `git status`로 git의 stat
  캐시를 새로 고칩니다.
- 서브모듈: `impact --since`는 기록된 커밋과 다른 커밋을 checkout한 서브모듈은 지금처럼
  내지만, 서브모듈 안의 커밋하지 않은 변경은 내지 않습니다. 서브모듈이 있는 작업 트리는
  `revision`을 자동으로 싣지 않고 `revision-unverified:` 한계로 알립니다 — 필요하면
  `--revision`으로 줍니다.
- 부분 clone: clone에 없는 객체가 필요한 호출은 객체를 받지 않고 실패합니다. `--since`
  revision의 트리가 로컬에 없으면(treeless clone, `--filter=tree:0`) `impact --since`는 git의
  오류와 부분 clone 안내를 담아 종료 코드 2로 끝나고, `HEAD`의 트리가 없으면 순회 문서는
  `revision`을 싣지 않습니다. blobless clone(`--filter=blob:none`)은 트리를 모두 가지고 있어
  예전처럼 동작합니다. 신뢰하는 checkout이면 같은 `git diff`를 한 번 직접 실행해 빠진 객체를
  받아 두거나 `--files`를 씁니다.

나머지 git 설정은 평소대로 적용됩니다. `--files`는 git을 쓰지 않습니다.

`go` 명령은 gartograph 자신의 환경에 `--goos`·`--goarch`의 `GOOS`·`GOARCH`를 더해 실행하고,
`GOTOOLCHAIN` 환경 변수가 없거나 비었으면 `GOTOOLCHAIN=local`로 실행합니다. 그래서 분석 대상
`go.mod`·`go.work`의 `go`·`toolchain` 줄이 다른 Go 툴체인을 내려받아 실행하게 하지 못합니다.

- 설치된 Go보다 새 Go가 필요한 저장소는 go 명령의 `requires go >= …` 문구와 해결 방향을 담아
  종료 코드 2로 끝납니다. 그 Go를 설치하거나, 신뢰하는 저장소라면 `GOTOOLCHAIN=auto`로 다시
  실행합니다.
- 설치된 Go보다 새 `toolchain` 줄은 더는 툴체인을 바꾸지 않습니다. 설치된 Go가 패키지를 읽습니다.
- 환경 변수로 준 `GOTOOLCHAIN`(`auto`, `local`, `go1.N.M` 등)은 그대로 넘깁니다.
  `go env -w GOTOOLCHAIN=…`로 저장한 값은 쓰이지 않습니다. gartograph가 넣는 환경 변수가 그 값보다
  우선하고, gartograph는 그 값을 읽으려고 `go env`를 실행하지 않습니다(`unused-deps`는 분석 대상 디렉터리에서
  `go env GOWORK`를 실행하며, 같은 `GOTOOLCHAIN=local` 기본값을 씁니다).

모듈 다운로드는 그대로입니다. go 명령은 분석 대상 `go.mod`가 require하는데 모듈 캐시에 없는 모듈을
여전히 `GOPROXY`에서 받아 `go.sum`으로 확인합니다. 수확을 오프라인으로 두려면 `GOPROXY=off`를
줍니다.

패키지 로드(15분)를 뺀 수확 전체에는 시간·메모리 예산이 없습니다. 앞 선언을 두 번씩 쓰는 선언 사슬 — 중첩 별칭
(`type A1 = struct{ a, b A0 }`, `type F1 = func(F0, F0)`)과 유니언 제약
(`type U1 interface{ U0 | U0 }`) — 은 더는 gartograph 자신의 표기 작업·메모리·출력을
지수적으로 키우지 않습니다. 타입마다 표기 길이를 메모하고, 표기 하나(타입 하나, 메서드
서명 하나, 유니언 원소 하나 전체, 이름 없는 인터페이스 이름 하나)를 64KiB로 묶고
([그래프 문서](#그래프-문서)), 유니언의 인터페이스 항을 한 번만 펼치고, 이름 없는
인터페이스를 거를 때 타입마다 한 번만 봅니다. 그래도 타입 검사(`go/types`) 자체는 이런
사슬 일부(유니언 사슬, struct 별칭 사슬, `type S1 struct{ a, b S0 }` 같은 명명 struct
사슬)에서 깊이에 지수적인 시간이 걸립니다. 문서는 선언·필드·메서드 수에 따라 늘어납니다.
항목 하나는 필드·메서드 이름 말고 64KiB까지 표기를 담고, 문서 전체를 묶는 것은 없습니다 —
그러려면 문서 단위 표기 예산이 필요한데 gartograph에는 없습니다. 신뢰하지 않는 저장소는
외부 제한(타임아웃, `ulimit`, 컨테이너) 아래에서 분석합니다.

인자나 분석 대상이 고르는 파일(`--graph`, `--baseline`, `--wrappers`, `--roots-from FILE`, `diff`의 두 문서,
`go.mod`)은 일반 파일이거나 그런 파일을 가리키는 링크여야 합니다. 장치, 이름 있는 파이프, 셸의 프로세스
치환(`--graph <(…)`)은 끝없이 읽지 않고 오류로 끝납니다. 임시 파일로 저장해 넘기거나, 표준 입력이면
`--roots-from -`를 씁니다. 그래프 문서는 512 MiB, 나머지는 16 MiB까지 읽습니다. `bridges`는 프로젝트 밖을
가리키는 `.go` 링크, 일반 파일이 아닌 것, 16 MiB를 넘는 파일을 읽지 않고 `unparsed-sources:`로 셉니다.

## 출력 계약(에이전트용)

- 결정적 JSON — 같은 입력, 같은 바이트.
- `query`는 `depth`·`truncated`와 이웃 간선 종류 전부를 싣습니다.
- `dead`는 finding마다 `state`+`reason`+`exported`를, 보고에 사용한
  `roots`를 항상 싣습니다. `exported`가 triage 축입니다 — 비공개
  unreachable은 저장소 안에 닫혀 있고, 공개 unreachable은 외부 호출자·
  reflection·플러그인이 쓸 수 있습니다. 도구는 확신도를 매기지 않고
  사실을 싣습니다.
- 공개 API 보존은 기본으로 꺼져 있고, 의도입니다. `dead`는 프로그램 진입점(`main`·`init`,
  패키지 초기화, keep 표지, 지시문 루트, `--tests`의 테스트 진입점)에서 출발하고,
  `--retain-public`(MCP `retainPublic: true`)이 공개 심볼 전부를 루트로 더합니다. Go에서
  패키지 사이 호출에는 공개 이름이 필요하므로, 응용 모듈의 공개 심볼 대부분은 모듈 밖
  호출자가 아니라 같은 모듈의 다른 패키지를 위해 있습니다 — 기본으로 보존하면 그중 안
  쓰는 것이 가려지고, 대신 `exported` 사실로 triage합니다. 또 Go에는 Dart 패키지의
  `lib/<package>.dart`처럼 모듈의 공개 API를 선언하는 파일이 없습니다(dartograph가 기본
  보존인 이유입니다). 다른 모듈이 import할 수 있는 모든 패키지의 공개 이름이 공개 표면입니다.
  - 다른 모듈이 여러분의 모듈을 import한다면 — 라이브러리, `main` 패키지를 함께 담은
    라이브러리도 — `dead --retain-public`으로 돌리세요. 그래도 남는 보고는 어느 공개
    심볼·진입점에서도 닿지 않는 코드입니다. `internal/`·`main`을 포함한 모든 패키지의
    공개 심볼을 루트로 삼으므로(중첩 모듈은 `internal/`을 import할 수 있고, 플러그인
    호스트는 `main`의 심볼을 이름으로 찾습니다) "살아 있다" 쪽으로 기웁니다.
  - `(use --retain-public)` limitation을 기다리지 마세요. 정점은 있는데 심볼 루트가 하나도 없거나
    `func main` 없는 `main` 패키지가 있을 때만 나옵니다. `init` 함수, 함수를 부르는 초기화식의
    패키지 변수, keep 표지, 지시문 루트가 있거나 `--tests`로 돌린 라이브러리는 안내 없이
    쓰이지 않는 공개 API 전체가 보고됩니다.
  - 공개 표면 전체가 아니라 진입점 몇 개만 살리려면 `--root ID`나 keep 표지를 쓰세요. 같은
    수확이 보는 코드(자기 모듈, 함께 분석한 `go.work` 워크스페이스)에서만 import되는
    패키지라면 `--retain-public`을 끄고 두세요 — 그 unreachable 공개 심볼은 정말 호출자가
    없습니다.
- `dead`는 struct 필드(`kind: "field"`)도 보고합니다 — 이름 있는 접근
  (`x.F`, `T{F: v}`, 위치 리터럴, 승격 경로, `==`)이 없는 필드는
  unreachable입니다. reflection·직렬화·통째 복사는 그래프에 안 보이므로
  필드 보고가 나오면 해당 limitation이 함께 실립니다. 필드 finding은 정점의
  `tagKeys`를 그대로 싣고, 보고는 struct tag가 붙은 unreachable 공개 필드 수를
  limitation으로 셉니다(`encoding/json` 같은 인코더는 비공개 필드를 건너뜁니다). 태그가 붙은 필드도 보고되고 `--strict`도 그대로
  실패합니다 — 키는 그 필드가 reflection으로 읽히는 와이어 형식(`json`·`yaml`·
  `db` 등)의 일부일 수 있다는 사실입니다.
  다른 struct 타입으로 정의한 타입(`type T2 T1`, 제네릭 인스턴스로 정의한 `type H G[int]`)은 그 struct의
  필드 선언을 공유합니다. 필드 정점은 타입마다 있고(같은 줄), 어느 타입으로 이름 있는 접근을 해도 두 정점을
  모두 참조합니다(`type H G[int]`은 `H`나 `H`와 같은 패키지 안의 `G[int]`로 접근할 때 — 다른 패키지의 `G[int]`나
  `G[string]` 같은 다른 인스턴스는 `G`의 정점만). 하나라도 읽히는 동안 그 줄은 지울 수 없기 때문입니다. 코드가
  거치지 않은 타입의 정점으로 가는 간선에는 `shared: true`가 붙고, 정점이 없는 함수 안 타입으로 읽은 간선도 모두
  그렇습니다. `dead`는 그 간선으로만 산 필드 수를 limitation(`N fields count as reachable only because another type
  that shares their declaration … uses them; no reachable code names them through their own type`)으로 세며,
  `dead --explain`은 그런 걸음을 `(shared declaration: …)`으로 표시합니다 — 그 걸음만의 사실이고, 다른 경로에서는
  자기 타입으로 읽힐 수 있습니다. 공유 선언에 붙인 keep 표지는 그 선언의 정점 모두를 루트로 삼습니다.
  struct가 인터페이스를 그 임베드 필드로 구현하면(그 필드에서 승격한 메서드가 구현인 경우 — 값으로
  임베드한 gRPC `Unimplemented…Server`, `transform.NopResetter`) struct 타입 자신이 그 필드를 참조해,
  struct가 도달하는 동안 필드도 살아 있습니다. 인터페이스 호출은 필드 이름을 적지 않지만 필드를
  지우면 구현이 깨지기 때문입니다. 대상 인터페이스는 모듈의 명명 인터페이스, `satisfies`가 아는
  것(import한 패키지의 명명 인터페이스, `error`, 의존 소스의 이름 없는 인터페이스), 그리고 패키지 스코프
  이름이 없는 모듈 인터페이스(단언 리터럴, 함수 안에서 선언한 인터페이스, 이름 없는 제약) 중 그
  인터페이스로 메서드를 부르는 지점이 있는 것입니다. 변환이나 comma-ok 단언에만 쓰인 이름 없는 모듈
  인터페이스는 세지 않습니다. 그 인터페이스로 한 번도 쓰이지 않는 struct라면 필드는
  쓰이지 않으므로, `dead`는 이 규칙으로만 산 필드 수를 limitation(`N embedded fields count as
  reachable only because …`)으로 세고, `dead --explain`은 struct → 필드 걸음을 `(interface promotion: …)`으로
  표시합니다.
- 생성 파일(`// Code generated ... DO NOT EDIT.`, 빌드 캐시에 있는 cgo의
  `_Cgo_*`·`_cgo_*` 인프라 포함)에 선언된 finding은 `generated: true`(텍스트는
  `(generated)`)를 싣고, 보고는 그런 finding 수(`--baseline`으로 거른 뒤 남은 것)를
  limitation으로 셉니다. 보고에서 빠지지 않고 `--strict`도 그대로 실패합니다 —
  숨기지 않고 표시만 합니다. 사실로 거르거나 baseline에 넣으세요.
- `//deadcode:keep`·`//gartograph:keep`을 선언(함수·메서드·var·const·
  타입·struct 필드)에 붙이면 문서의 `roots`에 보존 루트로 남습니다 —
  보존 의도가 CLI 플래그가 아니라 선언 옆에 삽니다. 표지는 주석 줄의
  첫 토큰이어야 합니다(`//deadcode:keep` 또는 `// deadcode:keep <사유>`).
  선언 위 doc 주석이나 struct 필드 줄에 두세요 — `func` 몸체 뒤의
  trailing 주석은 그 선언에 붙지 않습니다.
- 그래프 밖에서 코드를 부르는 컴파일러 지시문도 루트입니다: cgo `//export Name`
  함수와 `//go:wasmexport name` 함수(내보내는 이름은 함수 이름과 달라도 됩니다).
  `//go:linkname local importpath.name`의 양쪽이 모두 모듈의 패키지 수준 심볼이면
  본문 없는 선언에서 링커가 잇는 본문으로 가는 후보 `references` 간선 하나로 잇고(본문은 선언에
  의존하지 않습니다), 본문 있는 함수 쪽을 루트로 둡니다(RTA는
  본문 없는 선언에서 멈춥니다). 인자 하나짜리 `//go:linkname name`과 모듈 밖 이름으로
  밀어 넣는 함수 본문도 루트입니다. 모듈의 패키지 수준 심볼로 잇지 못한 지시문(메서드
  대상, 없는 이름)만 `limitations`에 셉니다.
- 수확한 패키지의 Go 어셈블리 파일(`.s`)이 이름 부른 모듈 함수·변수도 살아 있다고 봅니다 — Go 코드에는 그
  사용이 보이지 않습니다. 읽지 못한 어셈블리 파일과, 대상이 심볼 하나가 아닌 호출·분기(레지스터,
  메모리 `CALL (R0)`, 모르는 이름)는 `limitations`에 셉니다. 파일이나 패키지에서 include한 헤더(도구가 주는 이름이어도
  패키지 디렉터리를 먼저 봅니다)가 정의한 매크로는 쓰는 자리에서 펴서 읽으므로 쓰지 않는 매크로는 아무것도 살리지
  않습니다. 펴지 못한 매크로와, 읽지 못했거나 끝없이 자기를 되읽는 헤더도 같이 셉니다. 어셈블러처럼 위에서 아래로 읽어 매크로는
  `#define`부터 `#undef`까지만 살아 있고, 헤더는 include한 자리에서 읽으며, 파일만으로 정해지지 않는 `#ifdef`는 두
  갈래를 다 봅니다. 이름은 어셈블러의 규칙대로 읽고(`·`와 `∕`도 글자이고, 빈
  매크로 인자는 파라미터 이름을 그대로 둡니다) 문자열 리터럴 안의 글은 이름으로 보지 않습니다.
- `limitations`는 매 실행에서 실제로 세어 만듭니다(생략한 외부 참조 수,
  `reflect` 사용, 해석하지 못한 `//go:linkname`) — 없으면 키가 빠집니다. 생략한 참조는 출발 정점·간선
  종류·지점마다 한 번 셉니다: 호출은 `call`과 `references` 두 사실이고, `var a, b = …`는 초기화식 전체를
  이름마다 출발 정점으로 삼아 이름마다 셉니다. 문서에 정점이 없는 모듈 심볼(type 레벨의 함수·메서드·변수·
  상수·필드, `--pattern` 밖이거나 `exclude`에 걸린 패키지)로의 참조는 모듈 밖 심볼 참조와 따로 셉니다.
- 패턴 오류는 버리지 않고 셉니다. `--pattern` 오타(`./interal/...`), 없는 디렉터리, 어느 모듈도
  제공하지 않는 import 경로, 모듈 밖 `--dir`, 없는 `replace` 대상, 읽을 수 없는 하위 디렉터리면
  go list가 그 패턴의 오류 항목을 돌려줍니다 — 그 패턴이 고른 패키지가 있으면 그것도 함께 옵니다.
  수확하는 모든 명령의 그래프 문서와 텍스트·JSON 보고가 `N package patterns reported errors from
  go list (first: …)`를 싣고, 다른 패키지가 하나도 적재되지 않았으면 `no packages were loaded, so
  nothing was harvested — check --pattern and --dir`를, 적재됐으면 `packages they could not
  resolve were not analyzed`를 덧붙입니다. 패턴이 고른 패키지가 하나도 없는 수확(Go 파일이 없는
  디렉터리)은 `no packages matched the patterns (…)`를 싣습니다. 종료 코드는 그대로입니다 —
  limitation은 `--strict`에 들어가지 않으므로 `cycles --strict`·`dead --strict`는 빈 그래프에서도
  통과하되 이제 이유가 `limitations`에 남고, 정점이 없으면 `dead`의 `(use --retain-public)` 안내는
  나오지 않습니다. 원래 빈 수확을 거부하던 명령은 추측 대신 패턴 오류를 밝힙니다:
  `unused-deps`(종료 2 — 모듈의 go.mod와 import가 둘 다 필요), `dead --algo rta`(종료 2 — 출발할
  함수가 없음), `init`(종료 2, limitation 함께. 성공하면 파일을 쓴 뒤 stderr에 limitation을 냄),
  `query`·`impact`·`path`·`shared`(`vertex not found`, 종료 2, limitation 함께. MCP 도구도 같은
  안내를 붙임). isthmus 문서는 기존 접두사를 지킵니다: `schema`는 `unparsed-sources:`, `routes`는
  `route-coverage:`·`route-call-coverage:`에 세고(주 모듈 패키지를 하나도 스캔하지 못한 `routes`도
  같은 접두사로 알림), `reach`·`impact --format language-traversal`은 그래프 limitation을
  싣습니다. `--deps`에서 그 오류가 이름 없는 정점이 되지도 않습니다.
- 삭제 판정은 없습니다. `unreachable`은 그래프 사실이지 "지워도 됨"이 아닙니다.
- 모듈 밖에서 선언된 인터페이스(`error`, `fmt.Stringer`, `flag.Value`,
  `encoding.TextUnmarshaler` 등)를 구현하는 메서드는 심볼 그래프에
  `satisfies`·`receiver`를 싣습니다. 호출자가 표준 라이브러리·의존 안에
  있으므로 `dead`는 리시버 타입이 도달하면 그 메서드도 도달한 것으로 셉니다.
  보고된 메서드는 `satisfies` 목록을 triage 사실로 유지하고, `dead --explain`은
  리시버→메서드 걸음에 그래프 간선이 없으므로 `(external dispatch: …)`로 표시합니다.
  이 규칙은 `dead` 전용이며 `shared`·`path`·`impact`는 의존 간선만 따릅니다.
  의존 소스의 이름 없는 인터페이스(`errors.Is/As/Unwrap`의 `interface{ Unwrap() error }`,
  함수 안 인터페이스 타입, 인자 타입 리터럴, 패키지 스코프 별칭)도 파라미터
  이름 없는 메서드 집합 이름(`interface{Unwrap() error}`)으로 셉니다. 이렇게
  수확한 문서는 `anonymousDispatch: true`를 싣고, 표시 없는 옛 저장 문서에는
  재수확 권고가 붙습니다. reflection·제네릭 인터페이스 경유 디스패치는 여전히
  안 보이고 보고가 그 사실을 밝힙니다.
- 텍스트 출력(`--format text` 리포트, `diff`·`metrics`·`mapping`·`unused-deps`·
  `dead --explain`)은 ID·경로·reason·limitation의 제어 문자(C0·C1, DEL,
  U+2028/U+2029)와 잘못된 UTF-8을 `\xNN`·`\uNNNN`으로 이스케이프합니다 — 조작된
  파일 이름·규칙 `reason`·저장 문서가 새 출력 줄(GitHub Actions `::` 워크플로 명령)을
  열거나 터미널 제어 시퀀스를 보내지 못합니다. Actions 러너가 한 줄 안에서 읽는 두
  명령 형식도 같은 표기로 바꿉니다 — 공백류(NBSP 포함) 뒤 줄 첫머리의 `::`는 `\x3a:`,
  모든 `##[`는 `\x23#[`가 됩니다. 그 밖의 문자열은 그대로 찍고, JSON·SARIF는 원래
  문자열을 JSON 이스케이프로 싣습니다.
- stderr 오류 문구도 줄마다 같은 규칙입니다. 첫 줄은 `error: …`이고, 문구의 나머지 줄(YAML 오류
  목록, go 명령의 `errors parsing go.mod:` 아래 줄, 인자 속 개행)은 두 칸 들여 씁니다. 줄마다 텍스트
  출력처럼 이스케이프하고 들여쓰기가 `::` 무력화를 피하지 못하므로, 경로·ID·플래그 이름과 저장
  문서·go 명령에서 온 값이 워크플로 명령이나 `error:` 줄을 위장하지 못합니다(`error: reading nope`
  다음 줄 `  \x3a:error::x: …`). 플래그 파싱 오류(`flag provided but not defined: -…`)도 같은
  규칙이고, 그 뒤에 찍는 플래그 목록은 그대로입니다.

## 그래프 문서

`roots`는 수확한 보존 루트입니다. 다음이 들어갑니다.
- `main` 함수와 `main` 패키지 정점, `init`, 패키지 초기화 루트 `pkg/path._`
- `//deadcode:keep`·`//gartograph:keep` 표지를 단 선언
- cgo `//export`·`//go:wasmexport` 함수
- 링커가 밖에서 부르거나 본문 없는 선언에 묶는 `//go:linkname` 본문
- `--tests`일 때 `Test*`/`Benchmark*`/`Example*`/`Fuzz*` 진입점

`moduleLocalDispatch: true`(symbol 레벨 수확)는 패키지 스코프에 이름이 없는 모듈 인터페이스를 거친 호출이
구현자로 퍼졌다는 표시입니다. 이런 호출에는 `x.(interface{ M() })` 같은 단언, type switch의 case, 함수 안에
선언한 인터페이스, 이름 없는 제네릭 제약이 있습니다. 표시 없는 옛 문서에 `dead`는 재수확을 권합니다.

정점 ID: 패키지는 `pkg/path`, 패키지 수준 심볼은 `pkg/path.Name`,
메서드는 `pkg/path.(Recv).Name`. 패키지마다 초기화 루트 정점 `pkg/path._`가 최대
하나 있습니다(`init`과 같은 방식, kind `var`). 기여하는 선언이 모듈 심볼을 참조할 때만
만들어지고(열거형의 `const ( _ = iota )`는 만들지 않음), 위치는 손으로 쓴 기여 선언이
있으면 그쪽이라 기여가 전부 생성 파일일 때만 `generated`입니다. 문서는
`initializerRoots: true`를 싣고, 표시 없는 옛 저장 문서에 `dead`(CLI·MCP)는 재수확을
권합니다. 초기화 루트는 빈 식별자 `var _`·`const _` 선언이 쓰는 것
(`var _ I = (*T)(nil)`은 `T`·`I`를 씀)과 호출을 실행하는 이름 있는 변수 초기화식이
쓰는 것(`var registered = register()`는 `registered`를 아무도 읽지 않아도 초기화 때
`register`를 실행)을 참조합니다. 호출이 없는 초기화식(함수 값 표·형 변환·builtin·함수
리터럴 본문)은 변수를 거쳐서만 닿고, 호출을 실행하는 초기화 식은 그 식 전체(같은 식 안의
함수 값·리터럴 본문 포함)가 붙습니다 — "살아 있다" 쪽 과대 근사입니다. `dead --algo rta`도
같은 이유로 로드한 모든 패키지의 합성 초기화 함수를 루트로 삼습니다.
점이 든 패키지 경로(`example.com/m/x.y`, `--tests`의 테스트 main 패키지 `x.test`)는
심볼 ID(`example.com/m/x`의 `y`·`test`)와 같아질 수 있습니다 — 그렇게 겹치는 심볼
ID에만 `#symbol` 접미사가 붙습니다(`example.com/m/x.y#symbol`). `#`는 import 경로에
쓸 수 없어 패키지는 경로 그대로이고 다른 ID는 바뀌지 않습니다. 접미사는 수확된 패키지
집합(형제 `x.y/` 디렉터리, `--tests`·`--deps`·`exclude`)에 따라 붙으므로 `diff`와
baseline은 `ID`와 `ID#symbol`을 같은 심볼로 짝짓습니다.
`dead --algo rta --explain`은 합성 패키지 초기화 함수 `pkgpath#init`(그래프 정점 아님)을
거칠 수 있습니다. `// Code generated ... DO NOT EDIT.`
마커 파일 출신 정점은 `generated: true`를 답니다 — 숨기지 않고 표시합니다.
type 정점은 `interface: true` 또는 `fields`(선언 순서의 `"name:Type"` 목록)를
답니다 — `diff`가 인터페이스 메서드 추가와 struct 필드 계약 파괴를
breaking으로 분류하는 재료입니다.
struct tag가 붙은 field 정점은 `tagKeys`를 답니다 — `reflect.StructTag.Lookup`이 찾는
키를 정렬한 목록입니다(`json:"a" yaml:"b"` → `["json", "yaml"]`, 값이 정확히 `-`인 키는 뺍니다).
태그는 reflection으로만 읽히므로 이 키는 그래프가 보지 못하는 접근 경로(인코더·ORM·검증기)의
기록입니다.
모듈 밖 인터페이스를 구현하는 method 정점은 `satisfies`(정렬된 인터페이스 이름)와
`receiver`(리시버 타입 정점 ID)를 답니다. 모듈 코드가 이름으로 쓸 수 없는 명명
인터페이스(비공개 `context.stringer`, `internal/` 경로 등)는 다른 인터페이스(공개 명명·
`error`·이름 없는 표기)가 그 메서드를 설명하지 못할 때만 싣습니다 — 목록이 비지
않으므로 도달성은 같습니다. 문서는 이름 없는 인터페이스까지 수확했으면
`anonymousDispatch: true`를 싣습니다(심볼 레벨 수확, 옛 문서엔 없음). 인터페이스 타입
정점은 `methods`(임베드 포함 전체 메서드 집합, 정렬된 `Name(params) results`)를 담고,
문서는 `interfaceMethodSets: true`를 싣습니다 — 이 표시가 없으면 목록 부재는 "몰랐다",
있으면 "메서드 없음"입니다. `fields`·`methods`의 타입은 정규 표기입니다(별칭을 풀고
`byte`→`uint8`, 타입 파라미터는 선언 위치 `P0`…) — 표기만 바뀐 리팩터가 거짓 breaking이 되지
않게. 제약 인터페이스는 `typeSet`(실효 타입 원소의 교집합 — 임베드한 제약(비공개 포함)과
유니언의 인터페이스 항을 펼치고, 항을 정렬하고, `comparable`은 항목으로 남김 — 표시
`interfaceTypeSets: true`)도 담고, `diff`는 공개 제약의 타입 집합이 바뀌면 breaking으로
봅니다(좁히면 인스턴스화가, 넓히면 허용 연산에 기댄 제네릭 코드가 깨질 수 있음).
정규 표기 하나(타입 하나, 메서드 서명 하나, 항 전부를 이은 유니언 원소 하나, 이름 없는
인터페이스 이름 하나)는 64KiB(65536바이트)가 상한입니다. 실제 코드는 이보다 훨씬
짧지만(실측한 x/tools·pgx·Kubernetes 모듈·이 저장소의 가장 긴 표기도 400바이트 미만), 앞
선언을 두 번씩 쓰는 선언은 깊이마다 표기를 두 배로 키웁니다
(`type A1 = struct{ a, b A0 }`, `type A2 = struct{ a, b A1 }`, …). 상한을 넘으면
`fields`·`methods`·`typeSet`·`promoted`·`methodSet`·`pointeeMethods`·`satisfies`·`signature` 항목은 그 표기를 처음 256바이트, `…sha256:`, 구조의
SHA-256(hex)으로 적습니다 — 같은 타입은 같은 항목, 다른 타입은 다른 항목이라 `diff`는
지금처럼 비교합니다. 필드 이름(`name:`)과 메서드 이름은 앞에 남습니다. 유니언 원소와 이름 없는
인터페이스 이름은 항·메서드 하나하나가 상한 아래여도 이은 전체가 상한을 넘으면 통째로
축약합니다. 축약이 든 항목 수는 `limitations`에 실리고, `--type-edges members`는 축약된 필드
타입이 앞부분 밖의 어떤 타입이든 담을 수 있다고 봅니다.
간선 종류: `import`/`contains`/`embeds`/`implements`/`references`/`call`/
`signature`(선언 시그니처 안의 타입 참조 — `contains`와 달리 의존 관계). `shared: true`인 `references`는 같은
필드 선언을 다른 타입(`type T2 T1`, `type H G[int]`)으로 읽은 코드에서만 나온 간선이고, 그 필드의 자기 타입으로
읽은 지점이 하나라도 있으면 표시가 빠집니다.
심볼 레벨에서는 임베드 필드에서 승격한 메서드가 struct 타입의 인터페이스 메서드 구현이면 struct
타입이 자기 임베드 필드를 위치 없이 `references`합니다(여러 단계 승격은 경로의 struct마다 자기
임베드 필드를). 필드는 나가는 간선이 없어 이 간선은 순환을 만들지 않습니다.
인터페이스 호출은 CHA 팬아웃으로 인터페이스 메서드와 모든 구현 메서드에
간선을 긋습니다 — 과대 근사는 "살아 있다" 쪽으로만 기울어 `dead`가
도달 가능 코드를 오판하지 않습니다.

문서 버전은 `2`입니다. 간선은 그 관계가 성립하는 모든 사용 지점을
`positions`에 담습니다(`import`는 import 선언, `call`은 호출 식). 선택자(`x.Name`, 한정 이름
`pkg.Type`)는 그 시작 위치 한 지점입니다.
`contains`·`implements`·모듈 간선처럼 단일 지점이 없는 관계는 생략합니다.
`dead --algo rta`는 수확한 CHA 간선 대신 SSA 기반 RTA를 씁니다 —
더 좁지만 소스가 필요하고 과소 근사이므로 그 사실이 `limitations`에 실립니다.

문서 표시 다섯은 "수확했는데 없다"와 "기록하지 않은 옛 문서다"를 가릅니다.

- `apiShapes: true`: type 정점이 `struct`(빈 struct는 `fields`로 알 수 없습니다)와 `embedded`(`fields` 중 임베드
  필드), `promoted`(임베드 필드에서 승격한 공개 필드·메서드, `*T`에만 있는 메서드에는 `(*) `)를, 인터페이스가 아닌
  type 정점이 `methodSet`(선언했든 승격했든 가리지 않은 공개 메서드 집합, 같은 표기)을, 메서드가
  `pointerReceiver`를, 선언이 `signature`(파라미터 이름을 뺀 정규 타입)를 답니다. `diff`는 이것으로 `func F(int)` →
  `func F(string)`, 임베드 해제(`struct{ Base }` → `struct{ Base Base }`), 타입이 잃은 공개 메서드와 승격
  필드(`struct{ error }` → `struct{}`, 임베드한 메서드를 `*T`의 선언이 가린 경우. 같은 메서드를 직접 선언으로 바꾸면 타입
  레벨에서도 호환입니다), 값 리시버가 포인터 리시버로 바뀐 메서드, 빈 struct의 변경을 breaking으로 봅니다.
  타입 표기 안에서 이름 없는 struct의 임베드 필드에는 `(embedded) `를, 비공개 필드에는 `(package m/p) x int`처럼 패키지를
  붙입니다. 같은 이름이라도 패키지가 다르면 다른 필드이기 때문입니다.
  두 문서 중 하나에만 표시가 있으면 비교하지 못한 것을 안내로 적습니다.
- `aliasShapes: true`: 별칭 정점이 `alias: true`와 가리키는 타입의 형태(`struct`와 `fields`, `interface`와 `methods`·`typeSet`,
  또는 `[]int` 같은 `underlying`)를 답니다. 이름 있는 struct의 포인터(`type T = *inner`)는 `underlying: "*struct"`와 그
  값에서 고를 수 있는 공개 필드(`promoted`)를 답니다. `type T = inner`에서 비공개 `inner`가 공개 필드를 잃거나 struct에서
  인터페이스로 바뀌면 `T`를 쓰는 코드가 깨지므로 `diff`가 breaking으로 봅니다. 두 문서 중 하나에만 표시가 있으면
  양쪽이 다 형태를 적은 정점만 견주고(표시가 없는 문서도 인터페이스의 별칭은 적었을 수 있습니다) 나머지는 빼고 안내로
  적습니다.
- `pointeeShapes: true`: 포인터 타입의 정점이 표기만으로 드러나지 않는 가리키는 타입을 `pointee`로 답니다. 별칭 뒤의
  포인터(`type T = inner`, `type inner *struct{ X int }`)의 표기와, 이름 있는 인터페이스를 가리킬 때 그 메서드·타입
  원소입니다. 옛 문서에 없으면 `diff`가 모르는 것으로 봅니다. 정의한 포인터 타입(`type T *elem`과 그 별칭)은
  `(*t).M()`으로 부를 수 있는 메서드도 `methodSet`과 같은 표기의 `pointeeMethods`로 답니다. 메서드가 없으면 `[]`이므로,
  이 필드가 없으면 적지 않던 문서입니다.
- `comparability: true`: 값을 `==`로 비교할 수 없는 공개 type 정점(비공개 필드까지 어딘가에 슬라이스·맵·함수가 있음)이
  `notComparable: true`를 답니다. 제네릭 타입이면 제약이 허용하는 어떤 타입 인자로도 비교할 수 없다는 뜻입니다. 인자에
  달렸으면 비교할 수 있는 인자를 넣어야 하는 타입 파라미터의 번호(0부터)를 `comparableArgs`로 답니다 — `struct{ x T }`는
  `T`를 싣고 `struct{ x *T }`는 싣지 않습니다. `diff`는 비교할 수 없게 되거나 조건이 는 타입을 breaking으로 보고, 한 문서에만
  표시가 있거나 타입 파라미터 자체가 바뀌었으면 안내로 적습니다.
- `fieldTypeRefs: true`: field 정점이 선언에서 이름 부른 모듈 타입을 `typeRefs`로 답니다(배열 길이
  `[len(Row{})]byte`가 쓰는 심볼 포함). `--type-edges members`가
  이것을 따라가고, 옛 문서에서는 `fields`의 표기로 짐작하며 `field-types-inferred:` 한계로 알립니다.
- `packageOwnership: true`: `external`이 빠짐없는 사실입니다. 그래서 규칙은 외부 중첩 모듈의 경로가 문서
  `module`로 시작해도 전체 import 경로로 맞춥니다.

`moduleDir`는 `module`의 `go.mod`가 있는 디렉터리이고, 주 모듈 밖의 패키지 정점(`--deps` 의존, 중첩 모듈)은
`external: true`를 답니다. 둘 이상의 워크스페이스 모듈 패키지를 수확한 go.work 문서는 `workspaceModules`(모듈마다
`path`·`dir`, 경로순)를 싣고, 문서 `module`이 아닌 워크스페이스 모듈의 패키지 정점에 `module`을 답니다 — rules·
`mapping`·`metrics`·`init`·`impact --files`는 이 사실로 패턴과 파일을 패키지마다 그 모듈 기준으로 읽습니다.
`workspaceModules`가 없는 문서(단일 모듈 수확, 이전 판이 저장한 워크스페이스 문서)는 `module` 하나를 기준으로
읽으므로, 옛 워크스페이스 문서는 다시 수확하세요.

## isthmus 교환 — `schema` usr와 순회 문서

`schema`의 relation-use 사실은 `symbol: {qualifiedName, usr}`를 싣습니다. `usr`는 사실을
감싸는 선언의 정점 ID로, `query`·`impact`·`reach`와 같은 ID입니다(`pkg.Func`,
포인터·타입 파라미터를 뗀 `pkg.(Type).Method`, `pkg.init`, `pkg.var`, 초기화 때 실행되는
빈 패키지 선언은 `pkg._`, 패키지 경로와 겹치면 `#symbol` 접미사). 귀속은 심볼 수확이 그
자리의 간선을 긋는 정점과 같습니다 — 함수·메서드(클로저 포함), 타입 선언(struct 컬럼
태그는 타입에 귀속 — 핸들러가 행 타입에 닿으면 그 컬럼들에 기댄다고 봅니다), 패키지
변수(`var a, b = x, y`의 i번째 값은 i번째 이름). `qualifiedName`은 import 경로 마지막
요소부터의 ID입니다. usr는 같은 `.gartograph.yml` exclude로 `impact`가 수확할 그래프의
심볼 정점일 때만 싣고, 없으면(빈 함수, 모듈 심볼을 쓰지 않는 빈 선언, exclude 패키지, 타입
정보 없는 패키지) `symbol`을 빼고 체인 전용 `missing-relation-usrs:`로 셉니다.

SQL 텍스트는 파서가 아니라 토큰 스캐너로 읽습니다. `FROM`·`JOIN`·`INTO`·`UPDATE`·`TABLE`·
`TRUNCATE` 뒤의 이름이 relation-use이고, isthmus 계약의 SQL 텍스트 생산자 공통 규칙
([GRAPH-EXCHANGE](https://github.com/ictechgy/isthmus/blob/main/docs/GRAPH-EXCHANGE.md))이
관계가 아니라고 정한 경우는 내지 않습니다 — 함수 인자 안의 `FROM`(`EXTRACT(YEAR FROM
created_at)`·`TRIM`·`SUBSTRING`. 그 안의 하위 질의는 그대로 셉니다), `;`로 나뉜 같은 문장의 CTE
이름인 한정자 없는 이름(비인용 이름은 대소문자 없이, 인용 이름은 쓴 그대로 비교합니다. 규칙이
문장 단위라 `WITH users AS (SELECT * FROM users …)`는 본문이 읽는 실제 `users`도 내지 않습니다),
`IS [NOT] DISTINCT FROM`의 피연산자. 관계 자리의 절 키워드(`DO UPDATE SET`, `FROM the …`)는
목록을 끝내고, `GRANT`·`REVOKE`의 `FROM`은 관계가 아니라 권한 주체입니다. 관계 이름 자리의
자리표시자(`%s`·`{}`·`?`·`$1`·`:name`·`@name`)도, 일부만 상수인 이름(`log_%s`·`"%s"`·`"… FROM events_" + year`. 뒤의 값이 이름을 이을 수 있어
`"… FROM users" + where`도 같습니다)도 관계가 아닙니다 — 그 리터럴은 `dynamic` 사실
하나가 되고, 수는 테이블 값 함수 피연산자와 따로 `unjoined-dynamic-relations:` limitation으로
셉니다. 이어 붙인 식은 상수가 아닌 값의 자리를 비운 한 문장으로 읽습니다(`"SELECT " + cols + " FROM users"`는 `users`,
`"DELETE FROM " + t`는 `dynamic`). 다른 곳에서 선언한 상수를 이름으로 이어 붙인 것과 `+=`는 조각끼리 잇지 않습니다. 역슬래시가 따옴표를 이스케이프하는지는 데이터베이스마다 다릅니다 —
두 해석이 갈리는 리터럴은 공통 관계만 내고 그 수를 한계로 셉니다.

SQL 동사는 흔한 영어 낱말이라, 문자열은 알려진 DB 호출의 인자이거나(함수 값을 거친 `f := db.Query; f(q)`와 이름으로 넘긴 상수 `db.Exec(purge)` 포함)
문장 모양일 때만(`SELECT … FROM t`, `UPDATE t SET`, `INSERT INTO t (`. 대소문자 무관) SQL로 읽습니다. SQL 동사가 있는
다른 문자열(`"failed to update profile"`)은 사실을 내지 않고 `skipped-sql-literals:`로 셉니다. SQL 문법에 맞는
산문(`"select a profile from settings"`)은 여전히 읽히고, DB 호출 밖의 소문자 `truncate t`는 세기만 합니다. 값으로
넘긴 DB 메서드(`run(db.Query)`)는 `dynamic` 사실 하나이고 `unjoined-dynamic-relations:`로 셉니다.

알려진 DB 호출은 `database/sql`, sqlx(패키지 함수 포함), pgx(`Conn`·`Tx`·`Batch`·`pgxpool`·`pgconn`), gorm, bun, ent
드라이버의 것과, 그 핸들과 모양이 같은 사용자 인터페이스(sqlc의 `DBTX`)의 메서드입니다. 인자의 타입에서 테이블을 정하는
gorm 메서드(`Find(&users)`, `Create(&Order{})`)는 `TableName()`으로 풉니다. 인자에서 테이블을 읽을 수 없는
호출(`TableName()`이 없는 모델, 쿼리 빌더, `Preload`, pgx `CopyFrom`, sqlx `LoadFile`)은 `dynamic` 사실 하나로 남겨, 소비자가 목록에 없는
테이블을 미사용으로 단정하지 않게 합니다. 변수에 담은 gorm 사슬은 따라가지 않고(`q := db.Model(&User{}); q.Count(&n)`은
`dynamic` 사실을 더합니다), 그 밖의 DB 패키지는 알아보지 못합니다.

`schema`도 수확 명령처럼 `--tags`·`--goos`·`--goarch`를 받고, 빌드 제약으로 빠진 파일을 `unparsed-sources:`로
셉니다.

`reach`(`dependencies`)와 `impact --format language-traversal`(`dependents`)은
`impact`와 같은 의존 간선 위에서 isthmus
[`language-traversal` v1](https://github.com/ictechgy/isthmus/blob/main/docs/LANGUAGE-TRAVERSAL.md)
문서를 냅니다.

- root는 위치 인자 + `--roots-from FILE|-`(JSON 문자열 배열 또는 bridge-facts 문서의
  `facts[].symbol.usr`)이고 처음 나온 순서로 중복을 지웁니다 — 그 순서가
  `reached[].roots`의 뜻입니다.
- 다중 root 한 번 순회: 자기 아닌 root에서 닿은 모든 심볼, 닿는 root 인덱스(오름차순
  최대 64개, 넘으면 `rootsTruncated`), 가장 가까운 root의 `depth`와 최단 경로 목격
  `via`, via 간선 종류. 무작위 그래프에서 root별 BFS 오라클과 대조합니다.
- 모든 도달 심볼의 `evidence`는 root별 하한입니다 — 닿는 root 모두가 컴파일러가 확정한
  간선만으로 닿으면 `direct`, 어느 root가 인터페이스 디스패치 팬아웃 간선을 거쳐야 하면
  `candidate`. 함수 값·리플렉션 호출은 세지 않아 `dispatch`·`unresolvedCalls`는 싣지
  않습니다(완전성 주장 없음).
- `--depth`(1–128, 기본 128)·`--max`(도달 1–100000, 기본 100000)로 자르면
  `truncationReasons`에 `depth`·`max-reached`가 실립니다. `rootsTruncated`는 실린
  심볼만 봅니다 — `--max`로 빠진 심볼은 세지 않습니다.
- `project`는 `schema`와 같은 realpath, `revision`은 `--revision` 또는 작업 트리가
  깨끗할 때의 git `HEAD`(`--graph`면 생략. 저장소의 git 설정을 실행하지 않고는 깨끗한지
  확인할 수 없는 작업 트리 — 서브모듈이 있는 트리, [보안](#보안) 절 — 도 생략하고
  `revision-unverified:` 한계로 알립니다), `graphRevision`은 그래프 JSON의 SHA-256,
  `--generated-at`은 시각을 고정합니다.
- 정점이 아닌 id는 `symbol` 없이 `roots`에 싣고 `root-not-found:` 한계·잘림 이유와 함께
  문서를 쓴 뒤 64로 끝납니다. 사용법 오류(root 없음, 제어 문자, 범위 밖 숫자, 잘못된
  `--revision`·`--generated-at`(영 시각 포함), 순회 형식과 `--since`·`--files`·symbol 아닌 `--level`
  조합)는 표준 출력을 비우고 64입니다.

`reach`·`impact`의 `--format agent`는 같은 순회를 압축 텍스트로 냅니다. 머리 줄(root, 도달 수, 가장 깊은
단계) 다음에 가까운 심볼부터 `path:line`·짧은 이름·`evidence`·소스 한 줄을 한 줄씩 적습니다(`--graph`면 소스가
바뀌었을 수 있어 소스 줄은 생략). 심볼은 최대 20개이고 나머지는 개수로, 정점이 아닌 root는 이름으로,
`limitations`는 개수로 밝힙니다. 종료 코드는 순회 문서와 같습니다. `reach --format json`은 기본 문서의 다른
이름입니다. `impact --format json`은 root 하나짜리 기존 `impact` 리포트이므로, root가 여럿이거나
`--type-edges`를 쓸 때의 전체 목록은 `--format language-traversal`로 봅니다.

그래프 문서의 `dispatchEvidence: true`(symbol 레벨 수확)는 간선의 `candidate: true`
(컴파일러가 확정한 지점이 없는 관계 — 모든 지점이 CHA 팬아웃이거나, 본문 없는 선언에서 링커가 잇는
본문으로 가는 `//go:linkname` 묶음이거나, 타입 인자에 따라 구현 여부가 갈리는 제네릭 타입처럼 구현일 수만 있는
관계. 묶음은 한 방향뿐이고 본문은 선언에 의존하지 않습니다)를 수확했다는
표시입니다. 표시 없는 옛 저장 문서로 순회하면
등급을 싣지 않고 `evidence-unassessed:` 한계를 답니다.

`--type-edges members|all`(기본 `members`)은 struct 필드 타입을 따라가는 방식입니다. 심볼 수확은
struct의 필드 타입 참조를 타입 정점에서 긋기 때문에, `all`에서는 공유 `Handler` struct의 모든 메서드가
리시버를 거쳐 모든 필드 뒤의 행 타입에 닿았고(`/api/health` → `users` 컬럼), 역방향에서는 필드 타입이
컨테이너의 모든 메서드로 퍼졌습니다. `members`는 필드 선언에서 나온 간선 `T → X`(타입 파라미터 머리가 아닌 references·signature)를 타입의 필드
목록에서 `X`를 이름 부른 필드들(`typeRefs`: `a, b *X`, `m map[K]X`, `Box[X]`, `struct{ x X }`; `fieldTypeRefs`가
없는 문서는 `fields`의 표기로 찾고, 상한을 넘어 축약된 타입은 어떤 `X`든 담는다고 봅니다)의 정점으로 옮깁니다(`T.f → X`).
`T`에 닿아도 `X`에는 닿지 않고, `f`를 읽는 코드는 여전히 닿습니다. 닿지 않은 struct의
필드를 읽는 코드는 이제 그 필드 타입에 닿습니다(`all`은 놓쳤습니다). 두 방향 모두 평범한 그래프 하나라 계약의 `depth = via depth + 1`과
roots 포함 규칙이 그대로 성립합니다. `members`가 포기하는 것: 필드 이름 없이 struct 값 전체를
리플렉션에 넘기는 경로(`json.Marshal(h)`, ORM `Save(&u)`)는 임베드가 아닌 필드 타입에 닿지 않습니다
(임베드는 `embeds` 간선이라 그대로이고, 타입 자신과 그 태그에는 닿습니다). 실제로 잘라낸 곳이 있으면
같은 root·깊이에서 `all`이 더 닿는 심볼 수와 함께 `type-edges-members:` 한계를 싣습니다 — 이전 과대 근사가 필요하면 `--type-edges all`로
다시 돌립니다. 필드 목록이 없는 옛 그래프 문서는 옮길 간선이 없어 `all`과 같습니다. `impact`의 json
형식은 바뀌지 않습니다(거기에 `--type-edges`를 주면 사용법 오류 2).

`isthmus trace`는 route 선언(`routes`)을 핸들러 도달에, 핸들러 도달을 relation-use에 usr 정확 일치로
잇습니다 — route → 핸들러 → relation-use → 테이블, 그리고 그 역방향.

## isthmus 교환 — 서버 라우트(`routes`)

`gartograph routes --role server`는 isthmus bridge-facts http 문서(`platform: "go"`, `target: "http"`,
`roles: ["server"]`, `dispatch: "specificity"`, `sourceSets.tests: "excluded"`)를 냅니다. 등록이 받는
(method, 정규 템플릿)마다 `route-decl` 하나입니다. 호출은 이름이 아니라 타입(패키지 경로, 리시버 타입,
이름)으로 알아봅니다.

| 라우터 | 등록 | 접두사 합성 |
|---|---|---|
| net/http `ServeMux`, `http.Handle`·`HandleFunc`(DefaultServeMux) | `Handle`, `HandleFunc` | `mux.Handle("/api/", http.StripPrefix("/api", inner))`는 `inner`를 `/api` 아래에 붙입니다 |
| chi v5(`Mux`, `Router`) | `Get`…`Trace`, `Handle`·`HandleFunc`(`"POST /x"` 포함), `Method`·`MethodFunc` | `Route`, `Mount`(chi 라우터; 불투명 핸들러는 `P`·`P/`·`P/*`), `Group`, `With` |
| gin v1(`RouterGroup`, `IRoutes`, `IRouter`) | `GET`…`OPTIONS`, `Handle`, `Any`, `Match`, `Static*` | `Group`(`joinPaths`: 상대 경로의 끝 슬래시를 보존하는 `path.Join`) |
| echo v4(`Echo`, `Group`) | `GET`…`CONNECT`, `Add`, `Any`, `Match`, `Static*`, `File*` | `Group`(문자열 연결), `Host`(`narrowed`) |

라우터 값은 변수·struct 필드·함수 파라미터·결과·chi `Route`·`Group` 콜백을 흐름에 둔감하게 따라갑니다.
다시 담은 지역 변수(`h = http.StripPrefix("/api", h)`)는 쓰는 자리마다 닿는 대입으로 읽습니다. `StripPrefix` 없이 붙인
`ServeMux`는 전체 경로를 그대로 보므로, 바깥 패턴과 겹치는 패턴만 그 범위로 좁혀 냅니다(`/v1/` 아래의 `/{**}` → `/v1/{**}`, `/{v}/list` → `/v1/list`).
좁힌 뒤 두 핸들러가 한 경로에 놓이면 원래 패턴으로 라우터가 고르는 쪽만 냅니다.
생성 호출까지 추적하지 못한 라우터의 등록(모듈 밖에서만 불리는 `Register(g *gin.RouterGroup)`)은
`pathAnchor: "base"`와 `templateSuffixes` 스코프의 `unresolved-route-prefix:`로 냅니다. 상수가 아닌
경로는 `dynamic` 사실과 `route-coverage:`, 상수가 아닌 동사(chi `Method`, gin·echo `Match`)는 사실 없이
그 템플릿 스코프의 `route-coverage:`입니다. 계약 밖 동사(`CONNECT`·`PROPFIND`)는 아무것도 내지 않습니다
— 모델링된 호출이 보낼 수 없습니다.

패턴 의미론은 공식 소스(Go 1.27.1 `net/http` `pattern.go`·`routing_tree.go`, chi v5.2.5 `tree.go`·
`mux.go`, gin v1.10.1 `tree.go`·`routergroup.go`·`utils.go`, echo v4.16.0 `router.go`·`group.go`)로 읽고
실제 라우터로 확인했습니다(아래 오라클).

- ServeMux(Go 1.22+): `[METHOD ][HOST]/PATH`. 리터럴은 `url.PathUnescape` 뒤에 비교합니다. `{x}`는
  비어 있지 않은 세그먼트 하나(끝 슬래시와는 맞지 않음), `{x...}`와 끝 `/`는 빈 나머지까지 받으므로
  `/a/` → `/a/{**}`와 `/a/`, 루트 `/` → `/{**}`와 `catchAllPrefix` `/`, `{$}`는 끝 슬래시만입니다.
  패닉하거나 절대 맞지 않는(method 있는 정리되지 않은 경로) 패턴은 내지 않습니다. host 패턴은
  `narrowed`입니다. go.mod의 `go`가 1.22 미만이거나 go.mod `godebug httpmuxgo121=1`·
  `//go:debug httpmuxgo121=1`이면 옛 리터럴·하위 트리 패턴입니다.
- chi: `{name}`·`{name:regexp}`는 다음 tail 바이트까지라 `/{name}.json`은 부분 세그먼트입니다. 정규식은
  고정(`^…$`)되고 `paramConstraints`가 됩니다(`[0-9]+`·`\d+`는 `int`, 그 밖은 패턴을 담은 `regex`).
  `*`는 패턴 끝에만 오고 빈 나머지도 받습니다. 뒤에 리터럴이 붙은 부분 파라미터는 빈 값을 받아
  `/f/{name}.json`은 `/f/.json`도 냅니다(계약의 빈 값 변형). 한 세그먼트의 파라미터 둘은 정규 템플릿이
  아닙니다(`route-coverage:`).
- gin: `:name`은 `/`까지입니다(`/:file.json`은 이름이 `file.json`인 세그먼트 전체 파라미터). 리터럴
  접두사 뒤에 올 수 있습니다(`/avatar_:n` → `/avatar_{}`). `*name`은 `/` 뒤 경로 끝에만 오고 `/x/`도
  받습니다.
- echo: `:name`은 `/`까지(`\:`는 리터럴 콜론), `*`는 빈 값까지 나머지 전부입니다. 자식 없는 파라미터
  노드는 `/`를 넘어 나머지 전부를 받습니다(`Find`의 `isLeaf`) — 그런 라우트는 `trailingSlash:
  "optional"`과 템플릿·동사 스코프의 `route-coverage:`를 답니다. `e.Static("/static", …)`은
  `/static*`를 등록합니다: `/static`·`/static/`·`/static/{**}`와 `/staticX` 경로를 위한
  `route-coverage:`(부모 접두사 스코프).
- 경로 중간의 세그먼트 전체 파라미터의 빈 값 변형(chi·gin은 `/users//posts`를 받음)은 내지 않습니다 —
  정리되지 않은 경로에서만 생기고 라우트마다 `route-decl-without-call` 경고를 늘립니다. 같은 라우터에
  같은 템플릿의 명시적 선언이 있으면 변형은 뺍니다.

`trailingSlash`: ServeMux는 `strict`(`/`로 끝나는 템플릿은 슬래시 없는 요청을 301로 보내 생략), chi·echo는
`strict`(모듈이 `middleware.StripSlashes`·`RedirectSlashes`나 echo `Add/RemoveTrailingSlash`를 쓰면 생략),
gin은 `optional`(`RedirectTrailingSlash` 기본 true가 다른 형태에 301/307로 답함), 엔진이 상수 `false`로
두면 `strict`. `{**}` 템플릿은 생략합니다.

디스패치는 넷 모두 `specificity`입니다. ServeMux는 어느 쪽도 더 구체적이지 않은 두 패턴을 등록 때
거부하므로, 실행되는 프로그램에서는 트리 순서(리터럴 → 단일 와일드카드 → 다중 와일드카드, 왼쪽부터,
역추적)가 곧 가장 구체적인 매치입니다. chi·gin·echo 기수 트리도 왼쪽부터 정적 → 파라미터 → catch-all
순서로 역추적합니다. 소비자와의 알려진 차이(최악이 거짓 match, 거짓 error는 없음): chi는 정규식을 부분
세그먼트보다 먼저 봅니다. chi·gin·echo의 GET 라우트는 HEAD에 답하지 않지만(405/404, 요청으로 확인)
소비자는 HEAD 호출을 GET 선언에 잇습니다. OPTIONS는 echo만 아는 경로에 204로 답합니다.

`symbol.usr`는 핸들러 정점 ID입니다: 메서드 값(`s.handleX`)·함수, 핸들러 인자가 없는 핸들러 생성 함수
호출(`handleX(db)` — 반환 클로저의 간선이 그 함수에서 나감), 핸들러 인자가 하나인 래퍼의 안쪽
핸들러(`auth(h)`, `http.TimeoutHandler`), `http.HandlerFunc(f)`, 모듈 타입의 `ServeHTTP`. 함수 리터럴(이나
그것을 담은 지역 변수)은 감싸는 선언으로 귀속하고 `anonymous-route-handlers:`로 셉니다. 모듈 밖
핸들러(정적 파일 서버, `promhttp.Handler()`)와 exclude 패키지는 symbol 없이 `missing-route-usrs:`로
셉니다. 수확하지 않는 라우터 import(gorilla/mux, httprouter, fiber, chi v1–v4 경로, echo v3/v5,
grpc-gateway 등)는 스코프 없는 `route-coverage:`를 더해, 사실 0건 문서가 "스캔했으나 없음"으로 읽히지
않게 합니다. 로드 오류 없이 주 모듈 패키지를 하나도 스캔하지 못한 실행(Go 파일 없는 디렉터리의
`--pattern ./docs/...`)도 같습니다. 문서는 쓰기 전에 계약 자기 검증(템플릿·동사·catch-all 접두사 원본)을 거치고, 소비자가
거부할 `limitationScopes` 항목은 버립니다(그 한계는 문서 전체 효과로 남아 넓은 쪽입니다).
`conformance/`에 isthmus `http-template`·`http-dispatch`·`http-limitation-scope`·`url-compose`·`sql-relations`
벡터를 벤더링했고(`conformance.lock`) 생산자 사례 155건(route 선언 51, limitation 스코프 27, route 호출 63,
SQL 관계 이름 14)을 모두 통과합니다. gartograph는 `dynamicScope`를 내지 않아 그 사례는 건너뜁니다.

`experiments/routes-oracle`(별도 모듈, `run.sh`가 proxy.golang.org에서 chi·gin·echo를 받음)은 합성
ServeMux·chi·gin·echo 서버를 만들어 문서를 각 라우터 자신의 표(`chi.Walk`, `Engine.Routes()`, echo
`Routes()`·`Routers()`, reflect로 읽은 ServeMux 등록 색인)와 표본 요청 실행으로 대조합니다: 네 라우터
모두 정밀도·재현율 100%입니다(사실/항목 19/16, 28/34, 20/24, 19/23).

서버가 여럿인 모듈(`main` 패키지가 여럿)은 `--pattern ./cmd/api/...`와 `--service NAME`으로 서버마다
문서를 따로 내야 합니다. 아니면 라우트가 한 scope를 공유해 `route-decl-conflict`로 부딪힙니다.

## isthmus 교환 — 클라이언트 route 호출(`routes --role client`)

`gartograph routes --role client [--wrappers http-wrappers.json]`는 isthmus bridge-facts http 문서
(`platform: "go"`, `target: "http"`, `roles: ["client"]`, `sourceSets.tests: "excluded"`)를 쓰고, 호출 지점이
만드는 요청마다 `route-call` 하나를 냅니다. 호출은 이름이 아니라 타입으로 확인합니다:

| 라이브러리 | 호출 | base URL |
|---|---|---|
| net/http | `http.Get`·`Head`·`Post`·`PostForm`, `(*http.Client)`의 같은 메서드, `http.NewRequest(WithContext)` — `client.Do`가 보내는 URL은 만든 요청의 URL이라 사실은 요청을 만든 자리입니다 | 없음: 쓴 URL 문자열 그대로 |
| resty v2 | `R()`·`NewRequest()` 체인의 `Get`…`Patch`·`Execute`. 클라이언트는 변수·필드·파라미터·결과로 따라갑니다 | `SetBaseURL`·`SetHostURL`(끝 `/`를 뗌) 또는 `BaseURL`·`HostURL` 직접 대입(떼지 않음) |
| 선언한 래퍼 | `"language": "go"`인 `http-wrappers` v1 항목 | 선언의 `pathAnchor` |

URL 식은 문자열 상수(패키지를 건너 접힌 값), `+`, `fmt.Sprintf`(`%s`·`%v`는 인자를 펼치고 상수 `%d`는
값을 씀), 한 번만 대입된 지역 변수와 비공개 패키지 변수, 모든 대입이 비었거나 `?`로 시작하는 지역
변수(query 꼬리), `url.URL{Scheme, Host, Path}`(`Path`는 디코드된 경로라 `EscapedPath`처럼 인코딩하고,
상수가 아닌 `Host`는 `String()`이 `/`를 이스케이프해 경로를 담을 수 없으므로 경로는 `authority` 없는
root), `url.Parse`·`ParseRequestURI`, `(*url.URL).String`·`JoinPath`·`ResolveReference`·`Parse`,
`url.JoinPath`, `path.Join`, `strings.TrimSuffix`·`TrimRight(x, "/")`를 풉니다. 그 밖(필드, 파라미터,
함수 결과, 다른 모듈이 바꿀 수 있는 공개 패키지 변수, 주소를 꺼낸 변수)은 값입니다. 세그먼트 전체를
채우는 값은 `{}`, 세그먼트 안의 값은 호출을 dynamic과 `channelPrefix`로 만듭니다.

base 결합은 isthmus `http-wrappers`의 결합 방식
([HTTP-WRAPPERS "Go, Rust, Python 클라이언트"](https://github.com/ictechgy/isthmus/blob/main/docs/HTTP-WRAPPERS.md))을
따르고, Go 1.27.1 `net/url`(`resolvePath`·`joinPath`)·`path`와 resty v2.17.2 `client.go`·`middleware.go`
(`parseRequestURL`)에서 읽었습니다. 테스트가 원문 입력마다 실제 `url.JoinPath`·`ResolveReference`·
`path.Join` 결과와 대조합니다:

| 결합 방식 | API | 미상 base 뒤 `/x` | 미상 base 뒤 `x` | 리터럴 base |
|---|---|---|---|---|
| `rfc3986` | `ResolveReference`, `(*URL).Parse` | `root`(authority 없음) | `base`. base로 오르는 `..`나 빈 참조는 dynamic + `ambiguous-base-join:` | RFC 3986 병합과 점 세그먼트 제거. `//host/p`는 그 host |
| `go-join-path` | `url.JoinPath`, `(*URL).JoinPath` | `base` | `base`. base로 오르는 `..`는 dynamic + `ambiguous-base-join:` | `path.Join` 정리(`//` 축약, `..`는 base 경로 밖으로도 나감), 마지막 원소의 끝 `/` 보존 |
| `resty-base-url` | resty base URL | `base` | `base` | base(`SetBaseURL`이 뗀 값) + `/`로 시작하게 한 경로. `//`·점 세그먼트를 그대로 보냄. 절대 URL은 base를 쓰지 않음 |

문자열 연결(`+`, `fmt.Sprintf`)은 결합이 아니라 쓴 그대로의 URL 조립입니다(`//`·점 세그먼트를 그대로
보냄). 값 뒤에 `/`로 시작하는 리터럴이 오면 `base` 꼬리, 그 밖이면 dynamic + `ambiguous-base-join:`입니다
(벡터 없는 결합에 대한 계약 규칙). `path.Join`도 같은 방식으로 인자를 정리하고, 앞이 값이면 `base`
꼬리입니다. host가 동적인 문자열 URL(`"https://" + host + "/v1"`)은 그 값이 경로를 담을 수 있어 `base`이고,
net/http의 경로만 있는 URL도 `base`지만 base 식을 잇지 않았으므로 unresolved base로 세지 않습니다. resty
path param은 수신 클라이언트마다 따로 풉니다: 그 클라이언트나 그 요청의 `SetPathParam(s)`가 설정한
`{name}`은 `{}`(resty가 값을 path escape해 한 세그먼트),
raw param(`SetRawPathParam(s)`)은 `/`를 담을 수 있어 dynamic(같은 키에 escape 설정이 함께 있어도 같습니다 —
호출 순서를 보지 않으므로 덜 단정하는 쪽을 따릅니다), path param이 하나도 없는 클라이언트는
`{name}`을 그대로 보내고(`%7Bname%7D`), 추적하지 못한 클라이언트는 `{}`로 둡니다(원문으로 두면 거짓
`route-call-without-decl` error가 될 수 있음). 한 클라이언트의 base URL이 여럿이면 base마다 사실 하나입니다.
동사는 API마다 고정이고, `NewRequest`·`Execute`는 계약 동사로 풀리는 문자열이어야 합니다(`""`은
`http.NewRequest`처럼 GET). 아니면 `methodDynamic`입니다. 메서드 식(`(*http.Client).Get(c, u)`)은 리시버를
인자 목록에서 뺍니다.

Go 래퍼 선언: 패키지 함수는 `owner` = import 경로, 메서드는 `owner` = `import경로.타입`(선언한 타입,
인터페이스 포함), `kind: "constructor"`는 struct 리터럴 `T{…}`·`&T{…}`이고 `owner` = `import경로.T`,
`name` = `T`입니다. 두 해석이 다 되는 `owner`(마지막 경로 원소에 점이 있는 `example.com/api.v2`)는 패키지
함수가 있으면 패키지 함수입니다. `index`는 호출 인자 위치(리시버 제외), `label`은 선언의 파라미터(생성자는
필드) 이름이고, `methodEnum`의 키는 상수 이름입니다(`api.Get` → `Get`). 선언한 래퍼 본문의 dynamic 요청은
내지 않고, `pathArg`를 바인딩하지 못한 호출은 `http-wrapper-unresolved:`로 셉니다. 모르는 필드나 잘못된
항목, 항목의 `service`와 다른 `--service`는 종료 코드 2입니다.

`symbol.usr`는 감싸는 선언의 정점 ID(`schema` relation-use와 같은 귀속)라 `impact --format
language-traversal --roots-from go-calls.json`이 호출 지점에서 호출자로 걸어갑니다. `location`은
호출식이 시작하는 자리입니다. dynamic 사실은 `channel: null`입니다(원문 식에 자격 증명이 있을 수
있음). userinfo·query·fragment는 떼고 고엔트로피·웹훅 세그먼트는 가립니다(`maskedSegments`).
`baseRef`는 풀지 못한 base를 담은 필드·패키지 변수의 정점 ID입니다(workspace `match.baseRefs`용).
호출 측 한계는 세어서만 냅니다: `route-call-coverage:`(로드 오류, 스캔한 주 모듈 패키지 없음, 모델링하지 않은 클라이언트 import —
resty v1/v3, fasthttp, req, retryablehttp 등 — 와 URL 인자 없이 만든 요청: `http.Request` 리터럴, resty
`Send`), `unresolved-base-url:`, `ambiguous-base-join:`, `url-rewrite-interceptors:`(만든 요청의
`URL`·`Method` 대입), `http-wrapper-unresolved:`, `http-wrapper-undeclared:`(파라미터를 URL 머리나
동사로 넘기는 함수), `missing-route-usrs:`. `limitationScopes`는 내지 않습니다.

공유 `url-compose` 벡터(isthmus c76e105, `conformance.lock`)에서 이 생산자 대상 63건(그중 `producer:gartograph` Go 결합 22건)을
모두 통과합니다(`dio-concat`은 단순 연결로 실행 — 그 사례들은 dio의 `//`·점 세그먼트 처리를 쓰지 않음.
Spring·Rust·Python 사례는 다른 생산자 전용). `experiments/client-oracle`
(별도 모듈, `run.sh`가 proxy.golang.org에서 resty v2.17.2를 받음)은 합성 호출 32개를 127.0.0.1의
`httptest` 서버(`HTTP_PROXY`)로 보내 요청마다 동사·host·경로를 기록하고 사실과 대조합니다: 일치 30,
dynamic 2, 불일치 0. `source/clientoracle_test.go`가 그 기록을 resty 스텁으로 오프라인에서 다시 대조합니다.

isthmus는 3a45450(#133)부터 go `route-call`을 받습니다. 그 빌드로 `check`가 오라클 사실 32건을 모두
받아들이고, workspace `trace`가 `GET /users/{}`를 Go 서버 핸들러에서 Go 클라이언트 호출 지점과 그 호출자까지
잇습니다.

## MCP 서버

`gartograph mcp`는 수확한 문서를 MCP stdio(개행 구분 JSON-RPC)로 서빙합니다:
`gartograph_summary`, `gartograph_query`, `gartograph_impact`,
`gartograph_path`, `gartograph_shared`, `gartograph_cycles`, `gartograph_dead`,
`gartograph_rules`, `gartograph_metrics`, `gartograph_mapping`.
문서는 기동 시 한 번 수확해 모든 호출이 같은 스냅샷 위에서 답합니다.

보고 도구는 CLI와 같은 코드로 답을 만들어 `--format json`과 같은 JSON을 돌려줍니다.
`gartograph_cycles`는 `cycles`의 봉투 `{cycles, limitations}`를, `gartograph_dead`는 `dead` 보고
(`algorithm: "cha"`, 루트, 같은 루트·디스패치·필드 limitation)를, `gartograph_rules`·`gartograph_metrics`·
`gartograph_mapping`은 같은 문서의 `rules`·`metrics`·`mapping` 보고를 돌려줍니다 — `--level package`에서
`gartograph_rules`는 패키지 레벨 문서에 `rules --graph`를 돌릴 때와 같은 `signature checks skipped`
limitation을 답니다. 서버에는 baseline이 없어 `baselined`·`staleBaseline`은 나오지 않습니다. 형식이 틀린
인자(`{"retainPublic": "true"}`)는 기본값으로 답하지 않고, 그 인자를 밝힌 `isError` 결과가 됩니다.

8 MiB를 넘은 요청 줄에는 `-32600` 오류로 답하고 다음 줄을 계속 읽습니다. stdout에 더 쓸 수 없으면 2로
끝납니다. `initialize`는 규격 버전 2025-11-25·2025-06-18·2025-03-26·2024-11-05를 받고, 그 밖의 버전에는 그중
가장 새 버전으로 답합니다.

`--config FILE`은 `gartograph_rules`·`gartograph_metrics`·`gartograph_mapping`이 쓰는 규칙 파일이고, 그 파일의
`exclude`가 수확 범위를 정합니다(규칙 설정 절). 수확할 때는 기동하며 그 파일을 읽으므로, 없거나 깨진 파일은
서버를 오류(종료 코드 2)로 멈춥니다. `--graph`로 저장 문서를 읽으면 도구를 부를 때 읽습니다.

```json
{"mcpServers": {"gartograph": {
  "command": "gartograph",
  "args": ["mcp", "--dir", "/path/to/repo", "--level", "symbol"]}}}
```

## 구조

```
go/packages ──> source ──> graph.Document ──> analysis ──> export ──> cli
                (수확)      (순수 도메인)        (질의)        (json/mermaid)
```

- `graph` — 외부 의존이 없는 순수 도메인. 산출물입니다.
- `source` — `golang.org/x/tools`를 import하는 유일한 패키지. 수확만 하고 판정하지 않습니다.
- `analysis` — 문서 위의 질의(SCC 순환, 이웃, 도달성, 규칙).
- `config` — `.gartograph.yml` 파싱(yaml.v3를 import하는 유일한 패키지).
- `export` — 결정적 JSON, Mermaid, 그래프 파일 입출력.
- `cli` — 명령과 종료 코드 계약.

## 개발

```bash
go test ./...                    # 테스트
Scripts/coverage.sh              # 테스트 + 커버리지 게이트 90%
Scripts/verify-cli-contract.sh   # fixture 모듈에서 종료 코드 계약 검증
```

## 로드맵

- ~~심볼·타입 레벨 수확~~ — `go/packages` + `go/types` + AST로 완료
- ~~`dead`, `rules`, 저장 `graph.json`~~ — 완료
- ~~모듈 레벨 그래프~~ — 완료(go.work 워크스페이스, `--deps`가 의존 모듈을 더함)
- ~~검증 스크립트 + CI~~ — `Scripts/coverage.sh`, `Scripts/verify-cli-contract.sh`
- ~~Homebrew tap~~ — `brew install ictechgy/tap/gartograph`
- ~~`impact`, `deny`/`signature` 규칙, SARIF, MCP, `--tags`, 생성 파일 표시~~ — 완료
- ~~`path`, `diff`, `impact --since/--files`, 규칙 baseline, 외부(vendor) 규칙, `--format dot`~~ — 완료
- ~~`visibleTo`, `common`, 전이 `forbidden`, deny 사유, `metrics`, `mapping`, `init`~~ — 완료
- ~~isthmus bridge-facts 생산자~~ — `bridges`가 platform `go` 문서를 냅니다. cgo 관찰은 v1 계약대로
  `unscanned-ffi-interop` limitation입니다
- ~~RTA~~ — `dead --algo rta`(opt-in, Andersen 포인터 분석은 보류)
- ~~간선 위치(스키마 v2)~~, ~~테스트 변형 중복 제거~~ — 완료
- ~~`fileRules`, cycles/dead SARIF + baseline, 더 깊은 `diff` breaking 분류~~ — 완료
- ~~`schema` usr, `reach` / `impact --format language-traversal`~~ — 완료
- ~~`routes --role server`(ServeMux·chi·gin·echo), `--type-edges members`~~ — 완료
- ~~`routes --role client`(net/http·resty v2·선언한 래퍼)~~ — 완료

## 라이선스

MIT — [LICENSE](LICENSE).
