# AGENTS.md

이 저장소에서 작업하는 코딩 에이전트를 위한 안내입니다.
도구 사용법은 [README.md](README.md)를 보세요.

> This file is written in Korean because it is the maintainer's working language.
> For the project overview in English, see [README.md](README.md).

**지금 어디까지 왔고 다음이 무엇인지는 [HANDOFF.md](HANDOFF.md)에 있습니다.**
세션을 이어받을 때 먼저 읽으세요.

자매 프로젝트가 바탕화면에 있습니다: [cartograph](../cartograph)(Swift) ·
[kartograph](../kartograph)(Kotlin/Android) · [dartograph](../dartograph)(Dart/Flutter) ·
[rustograph](../rustograph)(Rust) · [pythograph](../pythograph)(Python) ·
[tsograph](../tsograph)(TypeScript/JavaScript) · [schemagraph](../schemagraph)(DB) ·
[isthmus](../isthmus)(언어 경계 조인).
`query` 출력 스키마는 이 저장소 고유의 공개 계약이며 cartograph·kartograph·dartograph와 맞추지 않습니다.
최상위는 `id`·`kind`·`depth`·`dependsOn`·`dependedBy`(`truncated`·`limitations`는 값이 없으면 생략)이고
이웃은 `{id, edges}`입니다. 계열의 `usedBy`/`members`/`declaredIn`/`reachability` 구성으로 바꾸면 소비자가
깨지므로, 키 이름·구조를 바꿀 때는 CHANGELOG Breaking 항목과 마이그레이션 안내가 필요합니다.
계열과 같게 유지하는 것은 출력 철학입니다: `state`는 삭제 판정이 아니라 그래프 사실이고, 이웃에 닿는
간선 종류는 전부 싣고(`edges`), `limitations`는 그 실행에서 실제로 센 값이며, 잘렸으면 `truncated`로
밝힙니다. 새 필드를 더할 때 계열에 같은 의미의 이름이 있으면 그 이름을 씁니다.
브리지 교환이 생기면 `../isthmus/docs/GRAPH-EXCHANGE.md`가 정본입니다.

---

## 이 프로젝트가 하는 일

Go 저장소를 읽어 의존성 그래프를 만들고, 그 위에서 순환(cycles)·미사용(dead)·
레이어 규칙(rules)·심볼 되묻기(query)를 질의합니다.

핵심 설계는 한 문장입니다. **그래프가 산출물이고, 나머지는 전부 그 위의 질의입니다.**
새 기능을 넣을 때 "이것도 그래프 질의로 표현되는가"를 먼저 물어보세요.

Go에는 Swift의 index store 같은 컴파일러 산출 영속 인덱스가 없습니다.
그래서 우리의 `graph.Document` 자체가 그 산출물 역할을 합니다 — 결정성과
버전ed 형식이 계약인 이유입니다.

## 명령

```bash
go build ./...            # 빌드
go test ./...             # 전체 테스트
go test ./analysis -run TestCycles   # 특정 테스트만
go vet ./...              # 정적 검사

go run ./cmd/gartograph graph --level symbol --out /tmp/g.json  # 심볼 그래프
go run ./cmd/gartograph cycles --level symbol --strict          # 심볼 순환 검사
go run ./cmd/gartograph dead                                    # 도달 불가 심볼
go run ./cmd/gartograph rules --strict                          # .gartograph.yml 검사
go run ./cmd/gartograph query <정점ID> --depth 2                # 이웃 되묻기(JSON)
```

완료를 보고할 때는 빌드·vet·테스트 통과와 **자기 분석**(이 도구로 이 저장소를
돌려보는 것)의 출력 근거가 있어야 합니다. 자기 분석은 위 네 질의를 전부 돌립니다
— `.gartograph.yml`이 이 저장소의 실제 계층 규칙입니다.

**순환 검사는 패키지 레벨만으로 끝내지 않습니다.** Go 컴파일러가 패키지 순환
import를 막으므로, 패키지 레벨 "순환 없음"은 빈 결과가 정상입니다. 실전 검사는
`cycles --level type`과 `--level symbol`입니다.

**`dead`의 기본 루트는 프로그램 진입점입니다** — `main`·`init`, 패키지 초기화
정점(`pkg._`), keep 표지(`//deadcode:keep`·`//gartograph:keep`), 그래프 밖이 부르는
지시문(cgo `//export`·`//go:wasmexport`·`//go:linkname`의 본문 쪽), `--tests`의
테스트 진입점. 라이브러리에서는 저장소 안에 호출자가 없는 공개 API 전체가
unreachable로 나옵니다 — `--retain-public`이 그때의 스위치입니다. 기본값이 꺼져 있는 것은
의도입니다(근거는 [HANDOFF.md](HANDOFF.md)의 결정 기록, 사용자 안내는 README "Output contract").
기본값을 바꾸면 모든 사용자의 보고가 바뀌므로 CONTRIBUTING의 증거 요건을 따릅니다. 모듈 밖 인터페이스(error, flag.Value 같은)를 만족하는
메서드는 수확이 정점에 `satisfies`·`receiver` 사실로 남기고, `analysis`가
"리시버 타입이 도달하면 그 메서드도 도달"로 계산합니다(`ReachAdjacency`).
문서 간선으로 긋지 마세요 — 메서드→리시버 references와 맞물려 cycles에
가짜 2-순환이 생깁니다. 이 규칙은 `dead`·`explain` 전용입니다 —
`shared`·`path`·`impact`는 의존 간선만 따릅니다(`graph.Adjacency`; `analysis.DependencyReachable`은
같은 규칙의 공개 도우미입니다).
이름 없는 인터페이스(`errors.Is/As/Unwrap`의 `interface{ Unwrap() error }`)는
패키지 스코프 명명 목록에 없어서 의존 패키지 AST의 인터페이스 표기를 그 패키지의
`TypesInfo`로 읽습니다(`source/anoniface.go`) — 심볼 레벨 로드가 의존도 소스에서
타입체크하므로 다시 파싱·해석하지 마세요. 합성 해석은 가려진 이름을 다른 타입으로,
봉인(승격된 비공개) 메서드를 다른 패키지 소속으로 풀어 거짓·누락 사실을 만듭니다.
이 수확을 한 문서는 `anonymousDispatch: true`를 싣고, 표시 없는 옛 문서에는
dead가 재수확을 권합니다. **모듈 안**의 이름 없는 인터페이스(단언·type switch의
리터럴, 함수 안 선언, 이름 없는 제약)는 호출 지점이 보이므로 satisfies가 아니라
CHA 팬아웃으로 다룹니다(`unnamedModuleMethod` → `instanceImplementers`, 문서 표시
`moduleLocalDispatch: true`). reflection·제네릭 인터페이스 경유 디스패치는 여전히
안 보이고, 메서드 보고에 그 limitation이 실립니다.

## 절대 하지 말 것

- **`graph` 패키지에 외부 의존성을 추가하지 마세요.** 도메인이 순수해야
  분석·출력 계층 전체를 go/packages 없이 파일 fixture로 테스트할 수 있습니다.
- **`golang.org/x/tools`를 `source` 밖에서 import 하지 마세요.** 수확 기술이
  새 나가면 같은 저장소가 어디서 스캔됐냐에 따라 다른 그래프가 됩니다.
  수확은 원문을 옮기기만 하고, 판정·의미론은 `analysis`에 둡니다.
  `gopkg.in/yaml.v3`도 `config` 안에서만 import합니다.
- **인터페이스 디스패치를 과소 근사하지 마세요.** 인터페이스 메서드 호출은
  CHA로 모든 구현 메서드에 call 간선을 긋습니다. 간선을 빼먹으면 dead가
  살아 있는 코드를 죽었다고 보고합니다 — 과대 근사는 "살아 있다" 쪽으로만
  기울이세요. 모듈 밖 인터페이스는 호출 지점이 안 보여서 `satisfies` 사실과
  리시버 도달성으로 대신합니다(위 `dead` 절).
- **JSON 출력을 비결정적으로 만들지 마세요.** 내보내기 전에 `Document.Sort`.
  같은 입력이 매번 다른 파일이 되면 리포트 diff와 캐시가 무의미해집니다.
- **삭제 판정을 내지 마세요.** `unreachable`은 "보존 루트에서 도달할 수 없다"는
  그래프 사실이지 "지워도 된다"가 아닙니다. Go에도 `main()`이 없는 라이브러리가
  있고, 공개 API는 저장소 안에 호출자가 없어도 살아 있을 수 있습니다.
  확신이 없으면 살리는 쪽을 고르고 이유를 남기세요.
- **`limitations`를 장식으로 쓰지 마세요.** 생략한 외부 import 수, 로드 오류 수
  — 그 저장소에서 **실제로 세어서** 만듭니다. 알릴 것이 없으면 조용해야 합니다.
- **유령 정점을 만들지 마세요.** 간선은 양쪽 정점이 문서에 있을 때만 씁니다.
  끝이 없는 간선은 소비자가 존재하지 않는 코드를 찾게 만듭니다.
- **`contains`를 의존으로 섞지 마세요.** 소유(담기) 관계와 의존 관계는 다른
  사실입니다. 섞으면 dependsOn이 "잘못 채워져" 소비자를 오도합니다.
- **커버리지 숫자를 올리려고 아무것도 검증하지 않는 테스트를 쓰지 마세요.**
  CLI와 수확 입출력은 실제 fixture 모듈로 검증합니다(`internal/testutil`).

## 에이전트가 소비하는 출력

`query`와 JSON 리포트는 사람이 아니라 코딩 에이전트가 읽는다고 전제합니다.

- **잘렸으면 잘렸다고**(`truncated`), **몇 걸음인지**(`depth`), **어느 레벨인지**(`level`) 씁니다.
- **이웃에 닿는 간선은 전부 줍니다**(`edges: ["call", "implements"]`).
- **없는 선택 필드는 키가 빠집니다**(`omitempty`).
- **없는 것과 못 본 것을 구분합니다.** `notFound`는 정점이 문서에 없다는
  사실이고, limitation은 도구가 보지 못한 영역입니다.
- 종료 코드 계약: `0` 정상, `1` `--strict` 위반, `2` 사용법·분석 오류.

## Go 특화 주의점

- **`flag` 패키지는 첫 비플래그 인자에서 파싱을 멈춥니다.** `query <id> --dir .`
  같은 호출이 동작하려면 `parseInterspersed`처럼 positional을 수집하며
  재파싱해야 합니다.
- **`go.mod`가 없는 디렉터리와 빌드 태그 뒤의 파일은 `packages.Load`가
  다른 패키지 집합을 돌려줍니다.** `--pattern`과 `--dir`를 명시해서
  수확 범위를 확정하세요.
- **`Tests: true`는 외부 테스트 패키지(`x_test`)를 별도 정점으로 만듭니다.**
  이들은 원 패키지를 import하므로 패키지 레벨에서 가짜 순환처럼 보일 수
  있습니다. 켤 때는 그 사실을 결과에 남기세요.
- **`Module.Main`이 없는 패키지는 정점 필터의 기준이 됩니다.** std 패키지는
  `Module == nil`입니다. 외부 의존의 정점 포함 여부는 `--deps`로 소비자가
  선택하게 하고, 생략한 개수는 limitation으로 남기세요.

## 커밋

Conventional Commits, 본문은 한국어. 스코프는 패키지 이름을 씁니다
(`graph`, `source`, `analysis`, `export`, `cli`).

```
feat(analysis): 타입 레벨 implements 간선 수확 추가
fix(source): --deps에서 테스트 변형 패키지가 중복 정점이 되던 문제 수정
```

커밋은 작고 한 가지 목적만 담습니다. 본문에는 *왜*를 쓰세요.
`main`에 직접 커밋하지 말고 `feature/…`, `fix/…`, `refactor/…` 브랜치에서
작업하세요.

## 코드 스타일

- gofmt가 형식의 정본입니다. 주석은 한국어, 식별자는 영어.
  사용자에게 보이는 출력 문자열은 영어(오픈소스 대상).
- 모든 export 타입·함수에 문서 주석. *무엇을*이 아니라 *왜*를 적으세요.
- 함수는 하나의 역할만. 본문이 길어지면 분리를 검토하세요.
- 빈 error 무시 금지. 오류 메시지에는 원인과 해결 방향을 함께 담습니다.

## Lean Harness 및 루프 브레이커

- 정본 규칙: [isthmus `docs/HARNESS.md`](https://github.com/ictechgy/isthmus/blob/4064b54080772d0df01e9c6a2ef11cdb03ad3473/docs/HARNESS.md) · 공유 스킬: [`graph-harness`](https://github.com/ictechgy/isthmus/blob/4064b54080772d0df01e9c6a2ef11cdb03ad3473/.agents/skills/graph-harness/SKILL.md).
- 모든 PR 본문 상단에 Tier(0/1/2) 스펙 카드를 적고, `.github/workflows/graph-harness.yml`이 생성하는 `evidence.json` 아티팩트로 검증한다.
- AI 리뷰는 **Soft Gate**(머지 차단권 없음, 반례 후보 생성기)이며 `merge-base` 통과·`HEAD` 실패인 **신규 회귀만** 차단한다.
- 리뷰-수정 루프는 최대 **2라운드**(`Review-Round <= 2`)로 제한하며, 동일 비테스트 파일의 30일 3회 `fix` 핫스팟이나 `+40 LoC` 단일 반례 패치는 Tier 2 근본 스펙 또는 측정된 `limitations` 전환을 요구한다.
