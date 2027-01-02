# Changelog

이 프로젝트의 주요 변경 사항을 기록한다.

## [Unreleased]

## [0.14.0] - 2027-01-02

### Changed

- Align `gartograph mcp` to the 9-tool common MCP v1 standard: canonical short tool names (`gartograph_*` kept as callable aliases), 1 MiB frame limit (`-32700`), batch rejection (`-32600`), strict `initialize.params` validation, and dual `structuredContent` output.

## [0.13.0] - 2027-01-01

### Added

- `impact`·`reach`: 1심볼 1줄 압축 출력 `--format agent`(최대 20줄, 생략 수와 한계 수를 밝힘)를 더하고 `reach`가 `--format json`(기본 문서와 같음)도 받는다. 기본 출력은 그대로다.

## [0.12.1] - 2026-12-30

### Added

- 그래프 문서: 비교할 수 없는 공개 type 정점의 `notComparable`과 문서 표시 `comparability`. 비교 가능성이 타입 인자에 달린
  제네릭 타입은 그 타입 파라미터의 번호를 `comparableArgs`로 싣는다. 표시가 없는 옛 문서에서 부재는 "몰랐다"다.
- `schema`: SQL 동사가 있지만 읽지 않은 문자열 리터럴 수를 `skipped-sql-literals:`로, 부르지 않고 값으로 넘긴 DB 메서드를
  dynamic 사실과 `unjoined-dynamic-relations:`로 센다.
- `schema`: pgx(v4·v5, `pgxpool`·`pgconn`), sqlx 패키지 함수와 인터페이스, bun, ent 드라이버, sqlc의 `DBTX`처럼 DB 핸들과
  모양이 같은 인터페이스의 호출에서 SQL을 읽는다. gorm `Find`·`Create`·`Joins` 등은 모델과 조인 절에서 테이블을 읽는다.

### Changed

- 위치 인자를 받지 않는 명령(`graph`·`cycles`·`dead`·`rules`·`metrics`·`mapping`·`init`·`unused-deps`·`bridges`·`schema`·
  `routes`·`mcp`)은 위치 인자를 받으면 종료 2다. 전에는 Go의 플래그 해석이 첫 위치 인자에서 멈춰 `rules . --strict`가
  `--strict`를 버리고 위반이 있어도 0으로 끝났다. 분석할 디렉터리는 `--dir`로 준다.

### Fixed

- `const` 묶음에서 식을 생략한 이름(`B` ← `A = base + iota`)이 앞 식의 참조를 잇지 않아, 그 이름만 쓰는 코드에서 `base`가
  `dead`에 뜨고 `impact`가 끊기던 것.
- `diff`: 공개 타입이 비교할 수 없게 된 변경(비공개 필드에 슬라이스·맵·함수가 생김)을 breaking으로 본다. `==`와 맵 키로
  쓰던 코드가 컴파일되지 않는다. 제네릭 타입은 타입 인자 하나를 넣어 보지 않고 제약과 구조로 판정해, 비교하려면 더 많은
  타입 인자가 비교할 수 있어야 하게 된 변경(`*T` → `T`)도 잡는다. 한 문서에만 표시가 있거나 타입 파라미터가 바뀌었으면
  안내만 적는다.
- `schema`: 별칭을 단 쉼표 목록(`FROM users u, orders o`)과 하위 질의가 낀 목록에서 둘째 테이블부터 잃던 것.
- `schema`: 산문의 동사(`"failed to update profile"`)를 SQL로 읽어 없는 테이블을 내던 것. DB 호출의 인자로 증명된 문자열은
  그대로 읽고, 나머지는 SQL 문장 모양일 때만 읽는다. 소문자 SQL도 받는다. 문법에 맞는 산문(`select a profile from
  settings`)은 여전히 사실이 되고, DB 호출 밖의 소문자 `truncate t`는 세기만 한다.
- `schema`: 이름 일부가 실행 때 정해지는 테이블(`"… FROM events_" + year`, `log_%s`, `"%s"`)을 `events_`·`log_`·`%s`로
  확정하던 것. 이제 `dynamic`이다. 상수가 아닌 값이 바로 붙은 이름은 `"… FROM users" + where`여도 확정하지 않는다. 다른
  곳에서 선언한 상수를 이름으로 이어 붙인 것과 `+=`는 조각끼리 잇지 않는다.
- `schema`: 이름 전체가 변수인 연결(`"DELETE FROM " + t`)과, 동사와 테이블이 다른 조각에 있는 연결(`"SELECT " + cols +
  " FROM users"`)을 표시 없이 빠뜨리던 것. 이어 붙인 식을 빈자리가 있는 한 문장으로 읽는다.
- `schema`: 관계를 읽지 못하는 DB 호출(쿼리 빌더, ORM 연관, `COPY`, `TableName()` 없는 gorm 모델)을 표시 없이 지나치던 것.
  호출마다 dynamic 사실을 내고 센다. dynamic 사실이 없으면 isthmus가 쓰이는 테이블을 확정 미사용으로 보고한다.
- `schema`: 함수 값에 담아 부른 DB 메서드(`f := db.Query; f(q)`)의 SQL을 표시 없이 빠뜨리던 것.
- `schema`: 닫히지 않은 `$tag$`가 많은 리터럴에서 길이의 제곱에 비례하던 시간을 선형으로 줄였다.
- `routes --role server`: 지역 변수에 다시 담은 라우터(`h = http.StripPrefix("/api", h)`)의 접두사를 잃던 것과,
  `StripPrefix` 없이 붙인 안쪽 `ServeMux`의 경로를 바깥 패턴과 견주지 않고 내던 것. 바깥 패턴으로 닿을 수 없는 경로는
  내지 않고, 더 넓은 안쪽 catch-all과 파라미터는 바깥 패턴으로 좁힌다. 좁힌 뒤 한 경로에 놓인 핸들러 가운데서는 원래
  패턴으로 요청을 받는 것만 낸다. 자식이 없어 여러 세그먼트를 받는 echo 끝 파라미터는 한계와 함께 지킨다. 조건부로 다시
  담으면 두 경로를 모두 낸다.

## [0.12.0] - 2026-12-27

### Added

- `schema --tags`·`--goos`·`--goarch`: 다른 수확 명령과 같은 빌드 범위를 받는다. 빌드 제약으로 빠진 파일은
  `unparsed-sources:`로 센다.
- 그래프 문서: type 정점의 `struct`·`embedded`·`promoted`·`methodSet`, method 정점의 `pointerReceiver`, 선언의 `signature`(파라미터 이름을 뺀 정규 타입), field 정점의
  `typeRefs`와 문서 표시 `apiShapes`·`fieldTypeRefs`·`packageOwnership`. 별칭·포인터 type 정점의 `alias`·`underlying`과
  가리키는 타입의 형태, 포인터가 가리키는 타입의 `pointee`와 역참조해 부르는 메서드 `pointeeMethods`, 문서 표시 `aliasShapes`·`pointeeShapes`. 표시가 없는 옛 문서에서 부재는 "몰랐다"다.
- `bridges`·`schema --generated-at TS`: bridge-facts 문서의 `generatedAt`(계약상 추출 시각, 기본 지금)을 고정한다.
  `routes`·`reach`와 같은 문법(RFC 3339, 문서에는 UTC 밀리초 `2026-09-30T00:00:00.000Z`)이고, 틀린 값은 스캔과
  `--out` 쓰기 전에 같은 문구(`--generated-at must be an RFC 3339 timestamp such as …`)의 종료 2다. 같은 입력과 같은
  값이면 같은 바이트가 된다 — 전에는 두 명령만 실행마다 `generatedAt`이 달라 문서 비교·캐시에 쓸 수 없었다.
- `init`: 설정을 쓰고 성공해도 수확 limitation을 stderr에 `limitation: …` 줄로 낸다(거부할 때와 같은 줄). 전에는
  `--pattern ./lib --pattern ./interal/...`이 lib만 담은 설정을 아무 표시 없이 쓰고 0으로 끝났다. 표준 출력과
  종료 코드는 그대로다.

### Fixed

- `routes --role server`: 라우터 값이 함수 값·반환·필드·`StripPrefix`·미들웨어로 흘러가 접두사를 증명할 수 없는데도
  전체 경로를 확정하던 것. 이제 따라가거나, 따라가지 못하면 `pathAnchor: "base"`·dynamic으로 낮춘다. 요청 경로를
  고치는 구조체 미들웨어, 요청의 얕은 복사(`WithContext`)로 고친 URL, struct·슬라이스·맵·채널·반환값에 담겨 나간
  라우터도 같다. ServeHTTP를 새로 정의한 함수 타입으로의 변환은 받은 요청을 그대로 넘긴다고 증명될 때만 잇고, 공개
  패키지 변수로는 바깥에서 닿는 필드·메서드의 라우터만 나간 것으로 본다. 다른 라우터 아래에 놓이면서 서버에도 바로 올린
  라우터는 두 경로를 모두 낸다(`http.DefaultServeMux`도 같다). 서버를 시작하기 전에 `s.Handler`를 다른 값으로 덮어쓰면 옛
  핸들러의 경로는 내지 않고, 조건부로 덮어써 가릴 수 없으면 한계로 센다. 덮어쓰기 전에 돌아가는 갈래와 `defer`로 시작하는
  서버, 복사한 서버 값(`new(s)`), `copy`·`append`로 바뀐 슬라이스 원소의 옛 경로는 지우지 않는다. 같은 서버임이 증명될 때만
  덮어쓴 것으로 보고, 메서드 값(`run := s.Serve`)은 부를 때 시작한 것으로 보며, 부르지 않는 함수 리터럴은 요청을
  넘기는 증거로 쓰지 않는다. 공개 변수의 필드·원소를 거쳐 닿는 접근자
  메서드의 라우터도 나간 것으로 본다. 인자 전부를 다중 결과 호출로 받은 등록(`m.HandleFunc(parts())`)은
  `route-coverage:`로 센다.
- `routes --role client`: 별칭이나 도우미 함수로 고친 `*url.URL`·바이트 슬라이스를 옛 경로로 확정하던 것, resty
  설정이 다른 요청으로 새던 것, 분기 안에서만 정한 base URL을 유일한 base로 보던 것, `String()`이 있는 상수와
  문자 변환을 원시 값으로 찍던 것. 역참조(`(*v).Path`)·승격 필드·`append`를 거친 URL 쓰기와 잘라 낸 슬라이스의 `append`·`Read`로 덮어쓴
  바이트를 따라가고, 인터페이스에 담거나 임베드로 승격한 메서드가 고친 슬라이스도 잇되 문자열로 복사한 값
  (`[]byte(string(b))`)과 출력 메서드가 없는 타입의 출력은 원래 경로를 지킨다. `fmt.Sscan` 계열이 부르는 `Scan`과 `encoding/json`이 부르는 직렬화
  메서드는 철자가 아니라 타입으로 견줘, 별칭(`[]octet`)으로 적은 서명도 찾는다. 인터페이스로 돌려준 값은 실제로 든 타입의
  메서드를 보고, 든 타입을 모르면 dynamic으로 둔다. 값으로 넘겨 부를 수 없는 포인터 리시버 메서드와 그 함수가 부르지 않는
  메서드(`json.Marshal`의 `MarshalBinary`)는 쓰기로 보지 않되, `omitzero` 필드의 포인터 리시버 `IsZero`는 불린다고 본다.
  `new(v)`로 복사한 슬라이스는 원래 배열과 잇는다. 저장해 둔 resty
  요청은 설정을 공유하며, 다른 클라이언트나 조건부 도우미의 base 설정은 미설정 갈래를 지우지 않는다. 래퍼 선언은 이름 대신 타입 객체로 맞춘다.
- `schema`: `FOR UPDATE`·`ON DUPLICATE KEY UPDATE`·트리거·외래 키의 UPDATE 뒤 단어, 준비된 문장의 바인드 값을 테이블로
  내던 것. 겹친 인용 부호·달러 인용·역슬래시·배열 첨자를 어휘 단계에서 구분하고, 역슬래시 해석이 갈리면 공통
  관계만 낸다. 승격·별칭·`DBTX` 인터페이스로 부른 SQL과 `AutoMigrate`의 둘째 이후 인자를 놓치지 않는다. 테이블은
  이름이 아니라 타입 객체에 묶는다.
- 심볼 레벨 수확·`dead`: 이름 없는 인터페이스의 구현자를 철자로 묶어 다른 타입의 구현자를 쓰던 것, 이름 없는
  struct·함수 안 타입·제네릭 인스턴스의 구현을 놓치던 것, 별칭 포인터로 승격한 필드와 어셈블리(`.s`)만 부르는
  함수를 unreachable로 내던 것, 타입 파라미터 제약의 의존이 빠지던 것. `--deps`가 외부 메서드를, `init`이라는
  이름의 메서드가 초기화 루트를 만들지 않는다. 구현이 타입 인자에 달린 관계는 후보(`candidate`)로 싣고,
  제약을 어기는 타입 인자로는 구현을 만들지 않는다. 어셈블리 `DATA` 표에만 적힌 함수, `·helper (SB)`처럼 공백을
  둔 호출, 점이 든 패키지 경로(`example·com∕m·f`)도 살리고, 대상을 심볼 하나로 풀지 못한 어셈블리 호출·분기는 한계로
  센다. 파일 안에 정의한 매크로(`INVOKE(CALL,·helper(SB))`)는 부르는 자리에서 펴서 읽고, 펴지 못한 매크로도 한계로 센다.
  패키지에서 `#include`한 헤더의 매크로도 같고(도구 헤더와 이름이 같아도 패키지 파일을 먼저 읽는다), 읽지 못한 헤더는
  한계로 센다. 부르지 않는 매크로가 적은 함수는 살리지 않는다. 가운뎃점·나눗셈 빗금이 든 매크로 이름(`CALL·GO`)과 빈
  매크로 인자(`INVOKE()`)를 어셈블러처럼 읽고, 문자열 리터럴 안의 매크로 이름과 심볼은 읽지 않는다. 매크로는
  `#define`과 `#undef` 사이에서만 펴고, 헤더는 `#include`한 자리에서 읽으며, 주석이 낀 `#include`도 읽는다.
  매크로가 달라진 채 자기를 다시 읽는 헤더는 이어서 읽고, 끝나지 않는 되읽기는 한계로 센다.
- `diff`: 이름 없는 struct 안의 임베드 해제(`var V struct{ Base }` → `var V struct{ Base Base }`)를 놓치던 것. 정규
  표기가 임베드 필드를 `(embedded) `로, 비공개 필드를 `(package m/p) `로 표시한다 — 비공개 필드의 이름은 패키지마다
  달라 `M(struct{ x int })`를 다른 패키지의 승격 메서드가 대신하지 못한다. 공개 메서드는 선언과 승격을 가리지 않고 타입의 메서드 집합으로 견준다 —
  `struct{ error }`를 `Error()`의 직접 선언으로 바꾸면(반대도) 호환이고, 임베드가 그대로여도 `*T`의 선언이 승격 메서드를
  가리면 breaking이다. 타입 레벨 문서도 같은 결론을 낸다. 인터페이스의 별칭 정점도 `interface`·`methods`·`typeSet`을 담아
  `type T = inner`에서 비공개 inner의 메서드·타입 원소가 바뀐 것을 잡는다(`metrics`의 추상성도 그 별칭을 인터페이스로 센다).
  struct의 별칭과 포인터 별칭(`type T = *inner`)이 잃은 공개 필드, 비공개 inner의 종류가 바뀐 것(struct → 인터페이스,
  `[]int` → `map[int]int`)도 `T`의 breaking이다. 정의한 포인터 타입(`type T *elem`)을 역참조해 부르던 메서드가 사라진 것도 같다.
- `reach`·`impact --format language-traversal`: `members`가 필드 표기 문자열에서 타입을 짐작해 태그나 같은 철자의
  이름에 닿던 것. 이제 `typeRefs`(배열 길이 식의 심볼 포함)를 따라가고, 옛 문서면 `field-types-inferred:` 한계로 알린다.
- `impact --files`: 심볼릭 링크를 거친 경로와 `--dir`을 맞추지 못하던 것, 경로로 만든 ID가 외부 패키지에 맞던 것.
- `dead --algo rta --explain`: 클로저를 지나는 경로를 찾고, 도달했지만 경로를 댈 수 없는 경우를 미도달과 구분한다.
- `path`: 최단 경로의 관계 종류를 간선 한 번 훑기로 싣는다(8,000개 사슬에서 약 114 ms → 1.75 ms).
- SARIF: `startColumn`을 바이트가 아니라 UTF-16 코드 단위로 적는다.
- `mcp`: 8 MiB를 넘은 줄에 `-32600`으로 답하고 계속한다. stdout에 쓰지 못하면 종료 2로 끝난다. 모르는 규격
  버전에는 요청한 버전을 되풀이하지 않고 지원하는 가장 새 버전으로 답한다.
- README의 `//go:linkname` 설명을 실제 동작(본문 없는 선언 → 본문, 한 방향)으로 고치고, 보안 절의 git·go 호출
  목록과 적합성 벡터 커밋(`c76e105`)을 맞췄다.
- 심볼 레벨 수확(`graph`, 그 문서를 읽는 `dead`(`--algo rta`·`--explain` 포함)·`query`·`impact`·`path`·`shared`·
  `reach`·MCP): struct가 인터페이스를 임베드 필드에서 승격한 메서드로 구현해도 그 임베드 필드를 아무도 참조하지 않아
  `dead`가 unreachable로 보고하던 것. 필드 참조는 이름 있는 접근(`x.F`, `T{F: v}`, 위치 리터럴, 승격 선택자)만
  간선이 됐는데, 인터페이스 호출은 필드 이름을 적지 않는다 — 값으로 임베드한 gRPC `Unimplemented…Server`,
  `transform.NopResetter`, x/tools `go/ssa`의 `anInstruction`처럼 지우면 인터페이스 만족이 깨져 컴파일되지 않는
  필드가 보고됐다(x/tools v0.50.0에서 `ssa.Defer`의 `anInstruction`을 지우면 `*Defer does not implement Instruction
  (missing method Block)`, x/text v0.42.0의 `charmapDecoder.NopResetter`는 `charmapDecoder does not implement
  transform.Transformer`). 이제 승격한 메서드가 struct의 인터페이스 메서드 구현이면 struct 타입이 그 임베드 필드를
  위치 없는 `references`로 가리킨다(여러 단계 승격은 경로의 struct마다 자기 임베드 필드를). 필드 ID는 필드 객체가
  아니라 그 단계의 소유 타입에서 만들어, 필드 객체를 공유하는 타입(`type T2 T1`, `type H G[int]`)에서도 간선은 늘
  "타입 → 자기 필드"다. 대상 인터페이스는 implements를 긋는 모듈 명명 인터페이스(제네릭 포함), satisfies가 아는
  모듈 밖 인터페이스(import한 패키지의 명명 인터페이스, universe `error`, 의존 소스의 이름 없는 인터페이스), 그리고
  패키지 스코프 이름이 없는 모듈 인터페이스(단언 리터럴·함수 안 선언·이름 없는 제약) 중 그 인터페이스로 메서드를
  부르는(메서드 값 포함) 지점이 있는 것이다. 그런 지점 없이 변환·comma-ok 단언에만 쓰인 이름 없는 모듈 인터페이스는
  세지 않아 그 필드는 지금처럼 보고된다. 필드는 나가는 간선이 없어 이 간선은 순환을 만들지 않는다. 규칙은 그 struct가 실제로 그 인터페이스로
  쓰이는지는 보지 않는다(CHA·satisfies와 같은 "살아 있다" 쪽 과대 근사 — staticcheck v0.8.2 U1000도 적대 fixture에서
  이 규칙이 살리는 비공개 임베드 필드를 모두 쓰인 것으로 봤다) — 그래서 `dead`가 이 간선으로만 산 필드 수를
  `N embedded fields count as reachable only because a reachable struct type that embeds them (directly or through
  other embedded fields) implements an interface through methods promoted from them (interface calls name no field);
  they are unused if that struct is never used as such an interface`로 센다(CLI·MCP 같은 값). `dead --explain`은 그
  struct → 필드 걸음을 `(interface promotion: …)`으로 표시한다. 대조(main 바이너리, 같은 입력 — 아래 공유 선언 수정을
  뺀 빌드로 이 수정의 몫만 쟀다): x/mod v0.41.0·x/sync v0.23.0·x/text v0.42.0·x/net v0.59.0·x/crypto v0.57.0·x/tools
  v0.50.0·pgx v5.11.0과 이 저장소에서 type 레벨 문서와 `cycles --level symbol` JSON은 바이트가 같고, 심볼 문서는
  정점·기존 간선·limitation이 같으며 더해진 것은 이 간선뿐이다(x/tools 110, x/text 52, x/net 45, x/crypto 23, x/mod 7,
  pgx 1, x/sync·이 저장소 0). 이 수정으로 dead 보고에서 빠진 것은 모두 필드이고 새 보고는 없으며, 빠진 수가 새
  limitation의 수와 같다: 기본 루트 x/tools 2386 → 2351, x/text 4526 → 4495(그중 `NopResetter` 28), x/net 3960 →
  3953, x/crypto 3663 → 3662, `--retain-public` x/tools 57 → 28(`go/ssa`의 `anInstruction` 6, signature-fuzzer 믹스인
  23), x/text 1268 → 1266, `--algo rta`도 같은 수만큼 줄었다(x/mod·x/sync·pgx·이 저장소의 보고는 같다). 빠진 필드에
  실제로 쓰이지 않는 것도 있다 — x/crypto autocert의 `lockedMathRand.Mutex`는 그 필드를 읽는 `int63n`이 도달하지
  않는데 struct가 `sync.Locker`를 구현해 살아난다. 그 몫이 limitation 수에 든다. 같은 문서를 옛 버전과 `diff`하면
  이 간선이 `+ edge`로 나온다.
- 심볼 레벨 수확(위와 같은 명령): 다른 struct 타입으로 정의한 타입(`type T2 T1`, 제네릭 인스턴스로 정의한
  `type H G[int]`)과 선언을 공유하는 필드의 이름 있는 접근을 그 선언을 공유하는 정점 하나로만 기록하던 것. 두
  타입은 필드 객체를 공유하는데 수확이 필드 객체마다 정점 ID 하나(나중에 만든 타입의 것)만 남겨, 어느 타입으로
  읽든 그 ID로 기록됐다 — pgx v5.11.0은 `type connRow baseRows` 때문에 `baseRows`의 필드 접근이 전부
  `(connRow).…`로 기록돼 dead가 실제로 읽히는 `(baseRows).args` 등 17개를 unreachable로 냈고(`args`를 지우면
  `r.args undefined`), 읽은 적 없는 `(connRow).…`는 그 잘못 붙은 간선으로 살아 있었다. 이제 이름 있는 접근(선택자,
  승격 선택자의 경유 임베드, 키·위치 리터럴, `==` 비교)은 코드가 거친 타입의 정점을 확정 references로, 선언을
  공유하는 다른 정점을 `shared: true` references로 가리킨다(같은 관계에 자기 타입으로 읽은 지점이 하나라도 있으면
  표시가 빠진다) — 정점은 타입마다 있지만 선언 줄은 하나라 한 타입으로라도 읽히면 지울 수 없다. 함수 안에서 선언한
  타입(정점이 없다)으로 읽으면 이름이 패키지 타입과 같아도 모든 정점이 공유 관계다. 제네릭 인스턴스로 정의한 타입은
  같은 인스턴스로 읽을 때만 묶인다(`type H G[int]`은 `H`나 `H`와 같은 패키지 안의 `G[int]`로 읽으면 `(H).v`와
  `(G).v`, 다른 패키지의 `G[int]`나 `G[string]`로 읽으면 `(G).v`만 — 그때 `(H).v`는 보고된다). `dead`는 공유
  간선으로만 산 필드(도달하는 코드 어디서도 자기 타입으로 이름을 적지 않은 필드)를 `N fields count as reachable only
  because another type that shares their declaration (type T2 T1, type H G[int]) uses them; no reachable code names
  them through their own type`로 센다(CLI·MCP 같은 값, 위 승격 수와 겹치지 않는다 — 승격 간선도 있으면 승격 수에만
  든다). `dead --explain`은 그런 걸음을 `(shared declaration: this step names it through another type that shares its
  declaration)`으로 표시한다 — 그 걸음만의 사실이고 다른 경로에서는 자기 타입으로 읽힐 수 있다. 필드 keep
  표지는 그 선언을 공유하는 정점 모두를 루트로 삼는다(표지가 붙은 줄이 모두의 선언이다). 대조(위 승격 수정까지 든
  빌드와 비교, 같은 입력): 빠진 보고는 모두 필드이고 새 보고는 없으며, 빠진 수 = 자기 타입으로 읽히는 필드(전에
  거짓이던 보고, 세지 않는다) + 공유 간선으로만 사는 필드(센다)다 — pgx 기본 54 = 36(`baseRows` 17,
  `pgproto3.ErrorResponse` 19) + 18(`pgconn.Notice`, `type Notice PgError`), `--retain-public` 17 = 17 + 0, x/net 기본
  9 = 9(`http3.roundTripState`) + 0, `--retain-public` 12 = 10 + 2(`http2.bufferedWriter`), x/text 기본 8 = 8 + 0,
  `--retain-public` 7 = 7 + 0(`compact.Tag`·`triegen.builder`·`pipeline.Text`); x/mod·x/sync·x/crypto·x/tools·이
  저장소는 보고가 같다. 새 limitation 수는 그 빠진 몫에 더해, 예전에 잘못 붙은 간선으로 살아 있어 보고도 계수도
  없던 필드를 함께 센다: pgx 기본 54 = 18 + 36(`NoticeResponse` 19, `connRow` 17), `--retain-public` 17 = 0 + 17,
  x/net 기본 8 = 0 + 8(`http3.transportResponseBody`), `--retain-public` 11 = 2 + 9, x/text 기본 5 = 0 + 5
  (`pipeline.rawText` 4, `triegen.simpleCompacter` 1), `--retain-public` 4 = 0 + 4, x/crypto 기본 16 = 0 + 16(모듈 밖
  struct로 정의한 `acme.certOptTemplate` 11 — `x509.Certificate`, `ssh.ecdsaPublicKey` 3, `ssh.rsaPublicKey` 2 — 그
  필드는 모듈 밖 타입으로만 읽힌다). 심볼 문서는 정점·문서 limitation이 같고, 간선은 더해지거나(확정 references
  pgx 156, x/text 240, x/net 23, 공유 references pgx 26, x/text 41, x/net 3) 예전의 잘못 붙은 간선이 `shared: true`를
  얻을 뿐이다(pgx 156, x/crypto 146, x/text 240, x/net 23 — 다른 바뀐 간선은 없다). type 레벨 문서와 `cycles` 출력은
  같다. dead limitation 가운데 태그 필드 보고 수만 그만큼 줄었다(x/text 141 → 137).
- type·symbol 레벨 수확(`graph`, 그 문서를 읽는 `dead`·`cycles`·`query`·`impact`·`path`·`shared`·`reach`·`metrics`·
  MCP): 선택자 `x.Sel` 하나를 참조 지점 둘로 기록하던 것. 선택자 시작 위치로 참조를 기록한 뒤 Sel 식별자에서 같은
  객체를 다시 기록해, references 간선의 `positions`에 같은 식이 두 번(선택자 시작 열·Sel 열 — 이 저장소
  `export/export.go`의 `d.Sort()`가 `18:2`와 `18:4`) 실렸고, signature 간선의 한정 타입 이름(`lib.Doc`)도 그랬으며,
  `N references to symbols outside the module were omitted`가 모듈 밖 선택자를 한 번 더 셌다 — `fmt.Println("x")` 한
  호출이 3이고 점 import로 쓴 같은 호출 `Println("x")`는 2였다. 이제 선택자는 그 시작 위치 한 지점이다. 생략 참조 수는
  출발 정점·간선 종류·지점마다 하나다: 호출은 call과 references라 어느 철자든 2이고, 여러 이름 선언(`var a, b = …`)은
  초기화식 전체를 이름마다 출발 정점으로 삼아 간선을 긋듯 이름마다 센다(`var c, d = fmt.Sprint(1), 2`는 4 — 전에는 6,
  `var c = fmt.Sprint(1)`은 2 — 전에는 3). 선택자의 X 쪽(`cfg.Name`의 `cfg`)과 선택자로 쓴 객체를 선택자 밖에서 다시 쓴
  지점(`T{Name: …}`의 키)은 다른 참조라 그대로 기록한다 — 건너뛰기는 객체가 아니라 Sel 식별자 노드 단위다. 정점·간선
  집합(`candidate` 표시 포함)과 수 문장 밖의 limitation은 그대로다 — 이 저장소와 실제 모듈 7개(x/mod v0.41.0·x/sync
  v0.23.0·x/text v0.42.0·x/net v0.59.0·x/crypto v0.57.0·x/tools v0.50.0·pgx v5.11.0)의 심볼 문서에서 정점·간선이 main과
  같고, 사라진 위치는 모두 선택자의 Sel 식별자였다. 수는 심볼 레벨에서 이 저장소 9202 → 5722, x/tools 56411 → 34525,
  x/mod 2318 → 1497이고, type 레벨(이 저장소 142 → 71)도 같은 이유로 줄었다. limitation은 문자열로 정렬되므로 수가
  바뀌면 줄 순서가 바뀔 수 있다(`30 references …`는 `3 imports …` 뒤였지만 `15 references …`는 앞이다). `fileScope`
  위반은 import 간선 위치만 보므로 바뀌지 않고, 간선의 첫 위치(순환 근거·위반 위치)는 원래 선택자 시작이라 그대로다.
- type 레벨과 `--pattern` 밖이거나 `exclude`에 걸린 모듈 패키지(위와 같은 명령): 정점이 없는 **모듈 안** 심볼 참조를
  `N references to symbols outside the module were omitted`로 셌다. type 레벨에는 함수·메서드·변수·상수·필드 정점이
  없어 `type A [lib.N]int`의 모듈 상수 `lib.N`이, `--pattern .`이면 import한 모듈 패키지의 심볼 참조 전부가 "모듈
  밖"이 됐다 — 거짓 문장이다. 이제 대상 패키지가 주 모듈(go.work면 워크스페이스 모듈) 소속이면 `N references to
  module symbols that have no vertex in this document were omitted (functions, methods, variables, constants, and
  fields are vertices only at symbol level, and packages outside --pattern or matched by exclude have no symbol
  vertices)`로 따로 센다. 소속은 경로 접두사가 아니라 적재 사실(`Module.Main`)로 가른다. 버리지 않고 옮겨서 두 수의
  합은 위 수정 뒤의 한 수와 같다: type 레벨 x/mod 27 → 1 + 26, x/text 67 → 10 + 57, x/net 353 → 11 + 342, x/crypto
  343 → 17 + 326, x/tools 566 → 3 + 563, 이 저장소 `--pattern ./cli` 심볼 레벨 1572 → 387 + 1185. 모든 패키지를 심볼
  레벨로 수확한 문서(이 저장소·실제 모듈 7개)에는 정점 없는 모듈 심볼 참조가 없어 바뀌지 않는다.
- `rules`의 `limits` 위반(정점 없는 컴포넌트 사실) 출력: SARIF 메시지가 빈 정점을 간선 문구에 넣고 상한 종류를
  fileScope 규칙 이름으로 읽어 ` may not depend on  (fileScope "maxOut": web -> ): …`(fileScope 위반이라는 거짓
  문구)였고, 논리 위치로 같은 `{"fullyQualifiedName": "", "kind": "module"}` 둘을 실어 SARIF 2.1.0 스키마의
  `logicalLocations` `uniqueItems`를 어겼다(공식 스키마 검증 실패 — 그 로그는 무효였다). 이제 `component web
  (limit rule: maxOut): depends on 3 components; limit maxOut is 1`이고 논리 위치는 컴포넌트 하나(`kind` 없음 —
  선택 속성이고 맞는 값이 없다)다. `tool.driver.rules`에 없던 `layer-stability`·`layer-limit`을 더해 모든 결과의
  ruleId가 색인에 있다. 텍스트는 `violation[limit:maxOut]:  (web) ->  ()` 대신 `violation[limit:maxOut]:
  component web`이다. 다른 위반의 텍스트·SARIF와 JSON 보고(`from`·`to` 빈 문자열 포함)는 바이트가 같다.
- `graph --deps`·`unused-deps`(심볼 레벨 포함): 풀리지 않은 import 경로를 `--pattern`으로도 주면 같은 패키지를
  패턴 오류와 로드 오류로 두 번 셌다. go/packages는 그 경로의 가짜 패키지 하나를 패턴 루트와 import 그래프에 함께
  싣는데, 패턴 오류로 센 뒤 import를 따라 다시 닿아 `1 package patterns reported errors …`와 `1 packages reported
  load errors …`가 함께 나왔다(심볼 레벨은 import한 패키지 자신의 타입 오류와 합쳐 2). 이제 그 패키지는 패턴 오류
  limitation만 센다 — 로드 오류 계수에는 import한 패키지 자신의 오류만 남는다. 정점 집합은 그대로다(`--deps`의
  이름 없는 정점은 main과 같이 남는다). 같은 경로를 패턴으로 주지 않으면 지금처럼 로드 오류로 센다.
- `graph --level module`(MCP 포함): 모듈 간선에 공백을 남기는 로드 오류를 센다(`N packages reported load errors;
  module edges through them may be incomplete`) — 정점이 되는 모듈(주 모듈, `--deps`면 의존 모듈)의 패키지 오류와,
  어느 모듈도 제공하지 않는 import 경로다. 둘째는 `--deps` 없이도 센다(패키지 레벨은 그 import를 "주 모듈 밖 import
  생략"으로 세지만 module 문서에는 그 수치가 없다). 예전에는 module 레벨이 로드 오류를 하나도 세지 않아 주 모듈
  패키지의 import 블록을 읽지 못해도 limitation이 없었고, 풀리지 않은 import는 std가 아닌데 `N packages have no
  module (builtin)`으로 세였다(점 없는 `fmtt`·`myapp/missing`은 main에서도 그랬다). std 패키지는 오류가 있어도(이
  플랫폼 파일이 없는 `syscall/js` — go list가 GOROOT 디렉터리를 싣는다) 지금처럼 builtin으로 센다 — std는 모듈
  간선과 무관하다. 점 없는 경로라도 go list가 디렉터리를 찾지 못한 것(std 오타 `fmtt`, `module myapp`의
  `myapp/missing`)은 풀리지 않은 import로 센다. 패턴 오류 limitation이 이미 센 경로는 다시 세지 않는다. 로드 오류가 없는
  문서는 바이트가 같다.
- `unused-deps`: 의존 패키지의 빌드 제약 제외 파일이 import하는 모듈도 사용으로 센다. go mod tidy는 주 모듈이
  import하는 패키지 전체의 모든 태그·플랫폼 파일을 보고 그 require를 go.mod에 남기는데, 예전에는 주 모듈 파일만
  읽어 미사용 indirect로 오보했다 — `golang.org/x/tools` v0.50.0의 `golang.org/x/sys`(x/telemetry의 windows 파일),
  `modernc.org/sqlite` v1.59.0의 `github.com/mattn/go-isatty`·`github.com/ncruces/go-strftime`(두 모듈 모두
  `go mod tidy -diff`가 차이를 내지 않는다), `sijms/go-ora` v2.9.0의 `goccy/go-json`·`json-iterator/go`(xorm의
  `//go:build gojson`·`jsoniter` 파일). 의존 패키지의 `_test.go` 파일은 여기서 무조건 세지 않고 아래 테스트 의존
  규칙으로 판정한다. 제외 파일이 이번에 적재하지 않은 패키지를 import하면 기존 limitation(`N source files excluded
  by build constraints import packages that were not loaded; …`)으로 센다. 이 저장소와 실제 모듈 14개에서 판정이 바뀐 것은 위 셋(모두 사용
  쪽)이고, 그 limitation 수만 바뀐 것이 넷이다(go-mssqldb 5→6, x/crypto 0→2, x/net 3→5, modernc.org/libc 9→10).
- `unused-deps`: 의존 패키지 테스트만 import하는 require를 tidy처럼 판정한다. tidy는 "all"의 테스트도 적재하고,
  테스트만의 의존 모듈은 "all"의 모듈(루트)에서 만든 모듈 그래프가 그 모듈을 고른 버전 이상으로 제공하지 못할 때
  go.mod에 남긴다(go1.27.1 modload `tidyPrunedRoots`). 그 그래프를 같은 규칙(`readModGraph`)으로 근사한다 — 모든
  루트의 go.mod require, go 1.17 미만(go 지시문이 없거나 `1.17rc1`처럼 1.17 앞인) 루트에서는 모듈 캐시의 go.mod를
  따라간 전이 require(같은 모듈 버전이라도 루트 읽기와 가지치기 없는 걸음은 따로 센다), 주 go.mod의 `exclude`에
  걸린 require 제외. go.mod는 주 go.mod의 replace만 적용해 고른다 — tidy는 go.work를 보지 않는다. 어느 루트의
  go.mod든 같은 버전 이상을 제공하면 지우고, 아니면 남긴다. 예전에는 의존 패키지 테스트를 보지 않아 남는 경우도
  미사용 indirect로 냈다 — pgx v5.11.0의 `gopkg.in/check.v1`(yaml.v3 v3.0.1의 go.mod는 2016년 판을 require하고 pgx는
  2020년 판을 고른다; `go mod tidy -diff`가 지킨다). 테스트 파일은 tidy처럼 모든 태그·플랫폼 파일을 읽는다
  (`//go:build ignore`와 go 명령이 무시하는 `_`·`.`로 시작하는 이름 제외). 루트와 파일은 정렬해 처리해 같은 입력의
  판정이 실행마다 같다. 테스트가 이번에 적재하지 않은 패키지를 import하면 그 패키지의 import(와 tidy가 그 모듈을
  루트로 더하며 늘어나는 그래프)는 보지 못하므로, 미사용 판정이 남을 때 `N test files of dependency packages import
  packages that were not loaded; requires that go mod tidy keeps only for those packages' imports may be reported as
  unused`로 센다 — pgx의 `github.com/kr/pretty`(check.v1이 import한다)는 그 limitation과 함께 미사용으로 남는다.
  읽지 못한 테스트 파일·디렉터리·go.mod는 `N dependency test files, package directories, or go.mod files could not be
  read; …`로, vendor/로 적재해 go.mod도 테스트 파일도 없는 의존 모듈은 `N dependency modules were loaded from vendor/,
  …`로 센다. 같은 모듈 버전의 go.mod는 한 번만 읽는다(못 읽은 파일도 한 번만 센다). 모듈 캐시 위치는 의존 모듈 go.mod
  경로에서 정확한 꼬리를 떼어 얻고(캐시가 파일 시스템 루트여도 맞다), 그런 모듈이 없으면 `go env GOMODCACHE`(`go env
  -w` 값 포함)로 묻는다. 다른 근거로 모든 require가 이미 사용이면 테스트 파일을 읽지 않는다(그 공백은 미사용 판정만
  거짓으로 만들 수 있다).
- `unused-deps`: go.work가 적용된 적재에서 미사용 판정이 남으면 `N requires reported unused were judged with a go.work
  file in effect, which go mod tidy ignores; … (rerun with GOWORK=off to match tidy)`를 싣는다. tidy는 go.work를 보지
  않는데, 워크스페이스 모듈은 주 모듈로 적재돼 사용한 의존도 테스트 의존 루트도 되지 않고(주 모듈이 require하는
  워크스페이스 모듈은 미사용 직접 require로 남는다 — `--strict`는 여전히 1이다), go.work의 `use`·`replace`는 고른 버전과
  적재한 파일을 바꾼다. 예전에는 그런 판정이 limitation 없이 나갔다. go.work 적용 여부는 go list와 같은 디렉터리·환경으로
  `go env GOWORK`에 묻는다(`GOWORK=off`면 적용되지 않는다). 판정은 바꾸지 않는다 — `GOWORK=off`로 다시 돌리면 tidy와 같다.
- `unused-deps`: 빌드 제약 제외 파일 limitation이 cgo 파일(`import "C"` — `CGO_ENABLED=0`이면 플랫폼·태그와 무관하게
  빠진다)을 셀 때 안내에 `or CGO_ENABLED=1 for cgo files`를 더한다. cgo 파일이 없으면 문구는 그대로다.
- `mcp`: `tools/list` 입력 스키마에 `"required": null`을 싣지 않는다. 필수 인자가 없는 도구 일곱(summary·impact·
  cycles·dead·rules·metrics·mapping)이 그렇게 실어, 스키마를 검증하는 클라이언트(ajv 6.15: `data.required should
  be array`)가 도구 정의를 거부했다. 필수 인자가 없으면 키를 뺀다(cartograph MCP와 같다).
- go list가 오류를 낸 패턴을 버리지 않고 센다. `--pattern` 오타(`./interal/...`), 없는 디렉터리, 어느 모듈도
  제공하지 않는 import 경로, 모듈 밖 `--dir`, 없는 `replace` 대상, 읽을 수 없는 하위 디렉터리면 go list는 패턴
  오류만 담은 가짜 패키지를 (그 패턴이 고른 실제 패키지가 있으면 함께) 돌려주는데, 수확이 그것을 주 모듈 밖
  패키지로 버린 뒤 로드 오류를 세어 limitation이 없었다 — `cycles --strict`·`dead --strict`·`rules --strict`·MCP가
  아무것도 보지 않고 "0"으로 성공했고, `dead`는 엉뚱한 `(use --retain-public)` 안내를 냈다. 이제 수확하는 모든
  명령의 문서와 텍스트·JSON 보고에 `N package patterns reported errors from go list (first: …)`가 실리고, 본 사실만
  덧붙인다: 다른 패키지가 하나도 적재되지 않았으면 `; no packages were loaded, so nothing was harvested — check
  --pattern and --dir`, 적재됐으면 `; packages they could not resolve were not analyzed`(같은 패턴이 고른 패키지의
  수확은 그대로다). `first:` 발췌는 go list 문구의 첫 줄이고, 다음 줄을 소개하는 절(`; to add it:`)은 뗀다.
  오류 없이 패턴이 고른 패키지가 없으면(Go 파일 없는 디렉터리) `no packages matched the patterns (…)`가 실린다.
  종료 코드와 `--strict` 판정은 그대로다(limitation은 판정에 들어가지 않는다). 정점이 없는 문서에는
  `(use --retain-public)` 안내를 붙이지 않는다. 원래 빈 수확을 거부하던 명령은 원인을 바로 말한다:
  `unused-deps`는 패턴 오타에도 "is there a go.mod?"라고 하던 것을 패턴 오류·패턴 불일치·주 모듈 밖 패키지로 가르고
  (종료 2 그대로, 일부 패턴만 틀리면 판정을 내고 같은 limitation을 싣는다), `dead --algo rta`는 패턴 오류를 "타입·로드
  오류 패키지"로 세던 것을 따로 센다(종료 2 그대로). `init`은 거부 문구 뒤에 수확 limitation을 싣고,
  `query`·`impact`·`path`·`shared`의 `vertex not found`는 정점이 없는 그래프면 그 limitation을 덧붙인다(MCP
  `gartograph_query`·`_impact`·`_path`·`_shared`도 같다). isthmus 문서는 기존 접두사로 센다 — `schema`의
  `unparsed-sources:`, `routes`의 `route-coverage:`·`route-call-coverage:`(전에는 `--dir`에 go.mod가 없거나
  `--pattern`이 틀려도 0이었다). `routes`가 주 모듈 패키지를 하나도 스캔하지 못하고 로드 오류로도 설명되지 않으면
  (Go 파일 없는 디렉터리의 `--pattern ./docs/...`) 같은 접두사로 `route-coverage: no package of the module was
  scanned for the patterns (…)`·`route-call-coverage: …`를 싣는다 — 전에는 사실도 limitation도 없는 문서가 나가
  isthmus가 "선언한 라우트 없음"으로 읽고 호출을 `route-call-without-decl`로 냈다. `--deps`에서 가짜 패키지가 이름
  없는 유령 정점이 되던 것과, module 레벨에서 "packages have no module (builtin)"으로 세던 것도 함께 고쳤다.
- `bridges`·`schema`·`routes`·`reach`·`impact --format language-traversal`: 영(零) 시각 `--generated-at
  0001-01-01T00:00:00Z`(같은 순간의 다른 오프셋 포함)를 사용법 오류로 거부한다(bridge-facts 명령 2, 순회 문서 64,
  문구 `--generated-at must not be the zero time …`). 전에는 bridge-facts 명령이 그 값을 "주지 않음"으로 읽어 지금
  시각을 조용히 실었고, `reach`는 그대로 실어 같은 값을 두 통로가 다르게 읽었다 — `reach`에서는 받던 값이 거부되는
  변경이다.

- `dead`(CLI·MCP)·`graph --level symbol`: 패키지 스코프에 이름이 없는 모듈 인터페이스의 메서드 호출을 CHA로
  구현 메서드에 퍼뜨린다 — 선택적 인터페이스 단언(`v, ok := x.(interface{ Validate() error })`), type switch의
  이름 없는 case, 함수 안에 선언한 인터페이스, 이름 없는 제네릭 제약(`func f[T interface{ Ping() }](x T)`), 그
  메서드 값. 전에는 정점이 없다는 이유로 팬아웃이 막혀 살아 있는 메서드가 unreachable로 보고되고 `--strict`가
  실패했다. RTA의 필드 판정도 같은 그래프를 따르므로 그 메서드가 읽는 필드도 살아난다. 이 호출은 모듈 안
  참조라 "references to symbols outside the module were omitted" 수치에서 뺀다. 심볼 문서에 표시
  `moduleLocalDispatch: true`를 싣고, 표시가 없는 옛 문서(`--graph`)의 CHA 메서드 보고에는 재수확을 권하는
  limitation을 붙인다. 모듈 밖 인터페이스는 계속 satisfies·receiver 규칙을 따른다.
- `dead`: `//go:wasmexport name` 함수를 보존 루트로 둔다(cgo `//export`와 같은 종류 — wasm 호스트가 부른다).
- `dead`: `//go:linkname local importpath.name`의 양쪽이 모두 모듈의 패키지 수준 심볼이면 본문 없는 선언 → 본문
  한 방향 후보 references 간선으로 잇고 본문 있는 함수 쪽을 루트로 둔다 — 다른 패키지에서 당겨 쓰는 구현이
  unreachable로 보고되던 문제다. 본문은 선언에 의존하지 않으므로 역방향은 긋지 않는다(rules·query·`--explain`에
  없는 의존이 생기지 않는다). local 함수의 본문은 지시문과 다른 파일이어도 같은 패키지에서 찾는다. 인자 하나짜리
  지시문과 모듈 밖 이름으로 밀어 넣는 함수 본문도 루트다. limitation은 이제 모듈 심볼로 잇지 못한 지시문(메서드
  대상, 없는 이름, 소스에서 찾지 못한 local 선언)만 `N //go:linkname directives could not be tied to package-level
  module symbols …`로 센다 — 모듈 밖 심볼을 당겨 오는 본문 없는 선언(`runtime.nanotime`)은 모듈 안에 살릴 대상이
  없어 세지 않는다. 함수·변수 정점이 없는 type·package 레벨에서는 지시문을 잇지 않고 `N //go:linkname directives
  bind functions or variables, which are not vertices at <level> level …`로 센다.
- `dead`·`graph --level symbol`: 함수 안 인터페이스가 다른 인터페이스의 구현 목록을 빌려 쓰지 않는다 — 같은
  패키지의 두 함수가 같은 이름의 지역 인터페이스를 선언하면 먼저 계산된 쪽 결과를 재사용했고(선언 순서만 바꿔도
  결과가 달랐다), 함수 안 `V`가 패키지 수준 `V`를 가리면 패키지 `V`의 구현 목록과 거짓 확정 간선을 썼다.
  그 거짓 간선으로만 살아 있던 패키지 인터페이스 메서드(모듈 안에서 패키지 `V`로 부르는 곳이 없는 것)는 이제
  unreachable로 보고된다 — 거짓 근거를 지운 결과이며, 이 변경에서 보존이 main보다 좁아지는 경우다.
- `reach`·`impact`(윈도): 심볼 위치가 프로젝트 밖 상대 경로(`../../RUNNER~1/…`)로 실리던 문제. `filepath.Rel`이
  `..\`로 답하는데 벗어남 검사가 `../`만 보았다 — 8.3 짧은 이름 기준과 심링크를 푼 긴 이름 파일 사이에서
  드러났다.
- `cycles`: 순환 근거에서 뺀 후보 관계 수 limitation을 `N candidate dependency relations (CHA interface-dispatch
  fan-out or //go:linkname bindings) …`로 바꿨다 — linkname 묶음도 후보 관계인데 "CHA candidate"로만 셌다.
- 빌드 제약으로 빠진 파일 수 limitation이 `--tags`뿐 아니라 `--goos/--goarch`도 안내한다 — `_windows.go` 같은
  플랫폼 파일은 태그가 아니라 대상 플랫폼으로만 들어온다.
- `dead`(CLI·MCP): 루트 부재 안내(`no main or init roots found … (use --retain-public)`)를 루트 목록 길이가 아니라
  심볼 루트로 판정한다. main 패키지 정점도 루트 목록에 올라 `func main` 없는 `package main`(plugin·c-shared
  빌드)에서 안내가 사라졌다. 다른 패키지에 진입점이 있으면 `N main packages declare no func main …`을 따로 센다.
  `--retain-public`이면 둘 다 조용하다.
- `routes`: 소비자가 거부할 `limitationScopes` 항목(비정규 템플릿, 끝 슬래시 접두사, `{**}` 접두사·접미사,
  계약 밖 동사)은 문서에 싣지 않는다 — 스코프 하나가 isthmus에서 문서 전체를 입력 오류로 만들기 때문이다. 그
  한계는 스코프 없이(문서 전체 효과로) 남는다.
- 개요 도움말(`gartograph help`·`--help`): 각 명령이 받는 플래그를 빠짐없이 싣는다. `dead --algo`, 공통 수확
  플래그 `--tags`, `mcp --level`·`--config`, `routes --tags`, `reach --format`은 README와 명령별 `-h`에는 있었지만
  개요에는 없었고, 공통 수확 플래그 목록은 다섯 명령(graph·cycles·dead·rules·query)만 이름으로 들었다(`init`은
  `[flags]`도 달지 않았다). 이제 목록은 `[flags]`를 단 명령 전부에 적용된다고 밝힌다. 테스트가 명령별 `-h`의
  플래그 정의와 개요를 대조한다. 명령의 동작과 출력은 그대로다.

### Security

- git에 물려받은 `GIT_*` 환경 변수를 모두 지운다. 훅 안에서 실행하면 `GIT_DIR`·`GIT_INDEX_FILE`이 `--dir`보다
  우선해 다른 저장소의 변경 파일과 커밋이 오류 없이 실렸다.
  - 영향: `GIT_CONFIG_COUNT`·`GIT_CONFIG_PARAMETERS`·`GIT_CONFIG_GLOBAL`로 준 설정도 쓰이지 않는다. 필요한
    `safe.directory`는 자신의 git 설정 파일에 둔다.
- 자식 프로세스에 기한(git 5분, `go env` 1분, 패키지 로드 15분)을, git·`go env`·`go list`(128 MiB)의 출력에 상한을
  건다. `go list`는 `go/packages`가 직접 읽으므로 같은 질의를 먼저 실행해 크기만 잰다(메타데이터를 한 번 더 읽는다).
  상한과 기한은 `file=` 패턴의 추가 질의까지 적재 전체가 나눠 쓴다.
- git 호출에 `-c protocol.allow=never`를 더한다.
- `impact --base/--head`: git 설정의 `include`가 표준 입력·장치·파이프를 가리키면 거부한다.
- `bridges`: 프로젝트 밖을 가리키는 `.go` 링크, 일반 파일이 아닌 것, 16 MiB를 넘는 파일을 읽지 않고
  `unparsed-sources:`로 센다.
- stderr 오류 문구의 제어 문자를 텍스트 출력과 같은 규칙으로 이스케이프한다(C0·C1·DEL·U+2028/U+2029·잘못된 UTF-8 →
  `\xNN`·`\uNNNN`, 줄 첫머리 `::`와 `##[` 무력화). 전에는 `error: reading <경로>: open <경로>: …`, `vertex not found:
  <ID>`, `no .gartograph.yml found in <dir>`, 저장 문서의 `level`, 플래그 파싱 오류(`flag provided but not defined:
  -<인자>`)가 인자를 그대로 내서, 인자 속 개행 뒤 `::error::`가 GitHub Actions 워크플로 명령으로, ESC가 터미널
  시퀀스로 읽혔다(CI가 브랜치 이름이나 변경 파일 목록을 인자로 넘기면 분석 대상이 고를 수 있는 값이다). 이제 오류
  문구는 줄마다 거른다: 첫 줄은 `error: …`, 나머지 줄(yaml unmarshal 오류 목록, go.mod 파싱 오류, 인자 속 개행)은 두
  칸 들여 쓰고, 들여쓴 줄의 `::`도 무력화한다 — 위조한 줄은 워크플로 명령도 `error:` 줄도 되지 못한다. 정상적인
  여러 줄 오류는 전과 같은 줄 구조로 읽히고 이어지는 줄만 두 칸 더 들여 쓰인다. go 명령 stderr의 끝 개행은 지운다
  (전에는 `— check go.mod and build tags`가 홀로 다음 줄로 떨어졌다). 오류 뒤에 찍는 플래그 목록은 그대로다.

### Changed

- **Breaking**: `diff`가 더 많은 변경을 breaking으로 본다 — 모듈 밖 타입만 바뀐 서명(`func F(int)` →
  `func F(string)`), 임베드 해제, 타입이 잃은 공개 메서드와 승격 필드(`struct{ error }` → `struct{}`), 값
  리시버가 포인터 리시버로 바뀐 메서드, 빈 struct의 변경. `diff --strict`가 전에 통과하던 변경에서 1로 끝날 수 있다.
  별칭이 가리키는 비공개 타입의 종류·공개 필드 변경도 같다. 두 문서가 모두 `apiShapes`를 실어야
  판정하고, 별칭과 포인터는 두 문서가 다 형태를 적은 정점만 견주며, 한쪽만 적은 것은 안내로 알린다.
  - 마이그레이션: 비교 기준 문서를 이 판으로 다시 수확한다.
- **Breaking**: `GOPACKAGESDRIVER`를 따르지 않는다(늘 `off`). 드라이버는 출력 상한과 툴체인 규칙을 지나지 않는 임의
  프로그램이다.
  - 마이그레이션: 드라이버가 필요한 빌드(Bazel 등)는 `go list`로 적재되는 모듈 배치를 마련해 그 디렉터리를 `--dir`로 준다.
- **Breaking**: 단일 모듈 문서에서도 외부 중첩 모듈 패키지를 전체 import 경로로 규칙에 맞춘다. 전에는 문서 모듈의
  접두사를 벗겨 모듈 안 패키지로 읽었다.
  - 마이그레이션: 중첩 모듈을 상대 경로로 적은 컴포넌트 패턴을 전체 import 경로로 바꾼다.
- **Breaking**: `--graph`·`--baseline`·`--wrappers`·`--roots-from FILE`과 `diff`의 두 문서는 일반 파일(또는 그 링크)만
  받는다. 장치·이름 있는 파이프·프로세스 치환(`<(…)`)은 오류다. 그래프 문서는 512 MiB, 나머지는 16 MiB까지다.
  - 마이그레이션: 임시 파일로 저장해 넘기거나, 표준 입력이면 `--roots-from -`를 쓴다.
- **Breaking**: 규칙 파일(`.gartograph.yml`·`--config`): 모르는 키와 내용 있는 둘째 YAML 문서를 거부한다(종료 2,
  `line N: unknown key "forbiden" (known keys: …)`). yaml.v3가 구조체에 없는 키를 조용히 버려, `forbiden:` 오타 하나가
  forbidden 규칙을 통째로 끈 채 `rules --strict`가 "0 violations"로 0을 돌려줬고(철자를 고치면 위반 1건으로 1),
  `exclud:`면 빼려던 패키지가 아무 표시 없이 수확됐다 — 오타가 거짓 "0 violations"가 되는 것을 막는 변경이다.
  최상위 키, `deny`·`forbidden`·`fileRules`·`limits` 항목의 키(`reason`을 받지 않는 forbidden 항목의 `reason`,
  `maxin`처럼 대소문자가 다른 키), `<<`로 병합한 매핑과 별칭으로 가리킨 항목·섹션의 키를 모두 본다. 별칭 키
  (`{&k from: a}` 뒤의 `{*k : b}`)는 yaml.v3처럼 대상 이름으로 읽고, 따옴표로 감싼 `"<<"`는 병합 키가 아닌 보통
  키다. 둘째 문서 오류는 그 문서의 `---` 줄을 가리킨다(끝에 붙은 빈 문서는 받는다). 알려진 키 목록은 구조체의 yaml
  태그와 대조하는 테스트가 지킨다. 키 검사는 디코딩 뒤라 형식 오류 문구와 별칭 남용 상한(`excessive aliasing`)은
  그대로다. rustograph의 `.rustograph.yml`도 같은 이유로 모르는 키를 거부한다(serde `deny_unknown_fields`).
  - 영향: 예전에 읽히던 설정이 종료 2가 된다 — 오타·남은 키, 앵커만 두는 확장 키(`x-common: &c [a]`), `---` 뒤의
    내용. 규칙 파일을 읽는 명령이 모두 멈춘다: `rules`·`metrics`·`mapping`·`mcp`(시작할 때), 그리고 exclude를 읽으려고
    여는 `graph`·`cycles`·`dead`(`--algo rta` 포함)·`query`·`impact`(`--since`·`--files`·`--base` 포함)·`path`·`shared`·
    `reach`·`routes`·`schema`. `bridges`·`unused-deps`·`diff`·`init`은 규칙 파일을 읽지 않아 그대로다.
  - 앞으로의 호환성: 새 판이 키를 더하면 그 키를 쓴 설정은 그보다 오래된 gartograph에서 종료 2가 된다(예전에는
    조용히 무시됐다). `version` 키는 받지만 읽지 않으므로 판 사이 협상에 쓰이지 않는다.
  - 마이그레이션: 오류가 가리키는 줄의 키를 알려진 키로 고친다. 앵커는 섹션 안 첫 사용 지점에 정의하고 별칭·병합으로
    다시 쓴다(`deps: {web: &core [db]}` 뒤의 `signature: {web: *core}`, `fileRules: [&b {name: a, from: "!*_test.go",
    to: th}, {<<: *b, name: b, from: "!*_gen.go"}]`). 여러 문서는 하나로 합친다.
- `unused-deps`: 빌드 제약 제외 파일과 의존 패키지 테스트 파일을 import 선언이 끝날 때까지만 읽는다(16 KiB부터 두
  배씩, 상한 1 MiB는 그대로). 예전에는 모든 제외 파일을 1 MiB까지 읽었다 — modernc.org/sqlite v1.59.0은 의존 제외
  파일 767개에서 약 47 MB를 읽었고, 이제 첫 16 KiB 안에서 끝난다(상한 약 6 MB). 판정은 같다.
- Go API: `source.BridgeFacts(dir, generatedAt, toolVersion)`·`source.SchemaFacts(opts, generatedAt, toolVersion)`에
  `generatedAt time.Time` 인자가 생겼다(공개 함수 시그니처 변경 — 이 저장소에서는 `cli`만 부른다). 영 시각이면
  예전처럼 지금 시각을 싣는다. 마이그레이션: 기존 호출에 `time.Time{}`를 둘째 인자로 넣는다.
- isthmus 적합성 벡터를 `c76e105`로 다시 벤더링하고 `http-limitation-scope`·`sql-relations`를 더했다. 생산자
  사례는 114건에서 155건이다(`scope.validate` 9, `scope.applies` 18, `relations.*` 14). 분류 테스트는 이 생산자
  대상이 아닌 사례(consumer 전용, 다른 생산자 전용)를 실행하지 않고, 생산자 대상인데 모르는 ruleId만 실패로
  본다 — 소비자 전용 사례가 늘 때마다 재벤더링이 깨지던 문제다. SQL 관계 이름 공통 사례는 손으로 옮긴 사본
  대신 벡터를 직접 읽는다.

## [0.11.0] - 2026-11-03

- 실제 `//export` cgo 콜백을 실행 루트로 보존하고 생성 인프라의 물리 소스 provenance를 표시한다. Go 테스트 이름·시그니처를 확인해 일반 helper를 테스트 루트로 오인하지 않는다.

- CHA 후보 호출은 도달성 그래프에 유지하되 확정 순환의 근거로 세지 않는다. CLI와 MCP는
  제외한 입력 후보 관계 수를 limitation으로 보고한다.
- 같은 간선의 여러 규칙·위치 위반을 전체 키로 정렬해 입력 순서에 따른 baseline diff를 막는다.
- `dead`(CLI·MCP): 생성 파일(`// Code generated ... DO NOT EDIT.`, 빌드 캐시의 cgo `_Cgo_*`·`_cgo_*` 인프라
  포함)에 선언된 finding에 정점 사실 `generated: true`를 옮겨 싣고(텍스트 보고는 `(generated)`), 그런 finding이
  있으면 그 수를 limitation `N unreachable findings are declared in generated files …`로 센다. 보고 범위와
  `--strict` 판정은 그대로다 — 생성 심볼도 계속 보고된다. baseline 파일의 해당 항목에도 같은 키가 실린다(짝짓기
  키는 그대로라 기존 baseline도 맞는다).
- `graph --level symbol`: struct tag가 붙은 field 정점에 `tagKeys`(`reflect.StructTag.Lookup`이 찾는 키를
  정렬한 목록, 값이 정확히 `-`인 키 제외)를 싣는다. 태그는 reflection으로만 읽혀 인코더·ORM·검증기의 접근이
  그래프에 없다는 수확 사실이다. 태그가 붙은 필드가 있는 저장소의 심볼 문서는 이 키만큼 바이트가 늘고, 다른
  정점과 `diff` 판정은 그대로다.
- `dead`(CLI·MCP): 필드 finding에 정점의 `tagKeys`를 옮겨 싣고, 태그가 붙은 unreachable 공개 필드가 있으면 그 수를
  limitation `N unreachable exported fields carry struct tags (tagKeys) …`로 센다(인코더가 건너뛰는 비공개 필드는
  키만 싣고 세지 않는다). 보고 범위와 `--strict` 판정은 그대로다
  — 태그 필드를 보존할지는 정하지 않았다. 이 변경 전에 저장한 문서(`--graph`)에는 키가 없어 limitation도 없다.
  생성 파일·태그 필드 수는 `--baseline`으로 거른 뒤 실제로 보고하는 finding만 센다.
- `rules`: `independent` 목록에 같은 컴포넌트가 거듭 나오면(`[a, b, a]`) 거꾸로 된 쌍 (b, a)를 새 쌍으로 보고 같은
  independence 위반을 두 번 내던 문제를 고친다. 쌍은 순서 없이 한 번만 검사한다.
- `--tests` 없이 수확하는 명령(`graph`·`dead`·`metrics`·`rules`·`cycles` 등, module 레벨 제외): 적재한 어느 패키지의
  제품 파일도 import하지 않고 다른 패키지의 `_test.go` 파일만 import하는 주 모듈 패키지(테스트 헬퍼)를 세어
  limitation `N packages are imported only by _test.go files of other packages (first: …) … (use --tests to
  include)`로 남긴다. `--pattern`이나 모듈 하위 `--dir`로 범위를 좁히면 범위 밖 importer는 적재되지 않으므로 문구가
  `… among the loaded packages …`로 범위를 밝힌다. 테스트 파일의 import는 go/build로 읽고, 한 파일의 오류(헤더
  문법, 테스트의 cgo, 정규 파일 아님)는 그 파일만 뺀다. 빌드 제약은 go list를 띄우는 환경을 따른다: `--goos`/`--goarch`,
  `--tags`(없으면 환경 변수 GOFLAGS의 `-tags`), CGO_ENABLED(없으면 크로스 플랫폼에서 cgo 끔). `go env -w`로
  저장한 GOFLAGS·CGO_ENABLED와 C 컴파일러가 없어 cgo가 꺼지는 호스트는 반영하지 않는다 — 그런 설정으로만 켜지는
  테스트 파일의 import를 세는지만 달라진다. `metrics`의 orphan과 `dead`의 보고는 그대로다. 이 저장소에서는 `internal/testutil`이 해당한다. 테스트 파일만
  읽으므로 1000개 패키지·테스트 파일 2000개 합성 모듈의 package 레벨 수확이 약 0.16초(10회 중앙값 1.08→1.25초)
  늘었다.

## [0.10.0] - 2026-10-22

### Added

- patch 캡처는 저장된 GOENV·상속 GOFLAGS·외부 패키지 driver를 끄고 캡처 내부 go.work만 사용한다. 결과의 `scope.loaderEnvironment`와 각 side의 `workspace`에 실제 설정을 남긴다.
- `impact --base COMMIT [--head COMMIT]` 및 MCP `gartograph_impact`의 `base/head`: 실제 Git 또는 작업 트리 입력을 content hash로 기록하고 이전/이후 소스를 별도 수확·순회한다. 삭제·rename의 과거 선언과 호출자, 파일 seed 이유, `via` 경로, 연결된 테스트 후보를 보존한다. 파일 전체 seed, 미해결 설정·동적 경로와 캡처·깊이·출력 제한을 명시한다.
- 기존 한쪽 snapshot impact는 호환성을 유지하고 `mode`, `freshness`, `max`, `depthLimited`, `outputLimited`를 추가한다. 기존 `truncated`는 출력 상한 의미를 유지하며 patch 모드에서는 깊이/출력 제한의 합집합이다.
- patch 패턴은 캡처 내부의 상대 경로만 허용하며, 하위 디렉터리 분석에서도 상위 module/workspace 설정 변경을 `files`/`unmappedFiles`에 보존한다. Git 파일 모드만 바뀐 경우도 변경 seed로 선택한다.
- Windows의 병렬 산출물 교체를 직렬화하고 일시적인 공유 오류를 제한적으로 재시도한다. 플랫폼 경로 fixture와 SHA-256 고정 conformance 파일의 줄바꿈을 정규화한다.

### Security

- `impact --since`, `reach`·`impact --format language-traversal`의 `revision` 판독: 분석 대상 저장소의 git
  설정이 정한 명령을 더는 실행하지 않는다. git 호출마다 바로 앞에서 설정된 filter 드라이버(clean·smudge·process)를
  모아 빈 명령으로 덮고, fsmonitor 훅·외부 diff·textconv·서명 표시를 끄며, `git diff`가 index를 갱신하지 않게
  한다(index를 쓰면서 `post-index-change` 훅이 돌았다). 서브모듈 안에서는 git을 띄우지 않아 서브모듈 저장소의
  설정도 실행하지 않는다. 부분 clone(promisor remote)에서 빠진 객체를 받으려는 `git fetch`도 띄우지 않는다
  (`GIT_NO_LAZY_FETCH=1`, 빈 `GIT_ALLOW_PROTOCOL`) — 그 fetch가 분석 대상 설정의 전송 명령
  (`remote.<이름>.uploadpack`, `core.sshCommand` 등)을 실행했다. 드라이버를 모으지 못하거나 이름에 `=`·제어
  문자가 있어 덮을 수 없으면 git을 실행하지 않는다. 자세한 내용은 README의 Security 절에 있다.
- `graph --level type|symbol`과 그 수확을 쓰는 명령(`dead`, `query`, `impact`, `reach`, `metrics`, `schema`,
  `routes`, MCP 등): 앞 선언을 두 번 쓰는 중첩 타입 별칭(`type A1 = struct{ a, b A0 }`, `type F1 = func(F0, F0)`)과
  유니언 제약(`type U1 interface{ U0 | U0 }`)이 정규 타입 표기를 깊이마다 두 배로 키워 메모리와 출력이 지수적으로
  늘던 문제를 막는다. 타입마다 표기 길이와 구조 해시를 메모하고, 표기 하나를 64KiB로 묶고(항을 이은 유니언
  원소와 이름 없는 인터페이스 이름도 전체를 묶는다), 유니언의 인터페이스 항은 한 번만 펼치고, 의존 소스의 이름
  없는 인터페이스를 거를 때 타입마다 한 번만 본다. 항이 각각 상한 아래인 100항 유니언(소스 1.3KB)의 `typeSet`
  항목은 3.5MB에서 328바이트가 되고, 서명이 각각 상한 아래인 이름 없는 인터페이스의 `satisfies` 이름은 구현
  메서드마다 실려 메서드 수의 제곱으로 커지던 문서(메서드 20개에서 13.9MB)가 선형이 된다(27.6KB). `graph --level type`
  기준(3회 중앙값) 별칭 struct 사슬 깊이 24는 4.1초·RSS 1.6GB·출력 285MB에서 0.17초·17MB·33KB가 되고, 함수
  별칭 사슬 깊이 24는 3.8초·1.1GB·185MB에서 0.02초·17MB·44KB가 되며(깊이 60도 0.03초), 유니언 사슬 깊이 22는
  4.5초·615MB에서 2.6초·17MB가 된다(출력은 같다). 타입 검사(`go/types`) 자체의 지수 시간(유니언·struct 사슬)은
  남고, 수확 전체의 시간·메모리 예산은 없다 — README의 Security 절.
- 수확하는 모든 명령(`bridges`·`diff`를 뺀 전부, `dead --algo rta`·`routes --pattern`·`mcp` 포함): `GOTOOLCHAIN`
  환경 변수가 없거나 비었으면 go 명령(go/packages의 `go list`)을 `GOTOOLCHAIN=local`로 실행한다. 분석 대상
  `go.mod`·`go.work`의 `go`·`toolchain` 줄이 더는 다른 Go 툴체인을 내려받아 실행하게 하지 못한다. 예전에는 호스트
  기본값(`auto`)을 물려받아, 받을 수 있는 것은 공식 릴리스 툴체인뿐이지만 신뢰하지 않는 저장소 하나가 호스트에서
  툴체인 다운로드와 다른 Go 바이너리 실행을 일으킬 수 있었다. 환경 변수로 준 값은 그대로 넘긴다. require 모듈
  다운로드는 그대로다(`GOPROXY=off`로 막는다) — README의 Security 절.

### Changed

- `impact --since`: git-lfs처럼 filter로 정규화되던 파일은 git의 stat 캐시가 낡으면 바뀐 파일로 나온다 — filter를
  거치지 않은 원문으로 비교하기 때문이다. 내용이 같아도 시각이 바뀐 파일도 바뀐 파일로 나온다(git이 다시 읽어
  거르지 않는다). 영향 집합이 넓어지는 쪽이다. 신뢰하는 checkout이면 먼저 `git status`로 stat 캐시를 새로 고친다.
- `impact --since`: 서브모듈 안의 커밋하지 않은 변경은 더는 바뀐 경로로 내지 않는다. 서브모듈이 기록된 커밋과
  다른 커밋에 있으면 그 경로는 지금처럼 나온다.
- `impact --since`: filter 드라이버를 모으지 못하거나 덮을 수 없는 이름이 있으면 git diff를 실행하지 않고, 원인과
  `--files` 안내를 담은 오류(종료 코드 2)로 끝난다. 바뀐 파일은 `--files`로 줄 수 있다.
- `reach`·`impact --format language-traversal`: filter로 정규화되던 파일의 stat 캐시가 낡으면 작업 트리를
  깨끗하다고 보지 않아 `revision`을 싣지 않는다(fail-safe). 서브모듈이 있는 작업 트리와 덮을 수 없는 filter
  드라이버 이름이 있는 저장소는 `revision`을 싣지 않고, `revision-unverified:` limitation으로 이유를 알린다.
  `revision`이 필요하면 `--revision`으로 준다.
- `impact --since`·`reach`·`impact --format language-traversal`(부분 clone): git이 clone에 없는 객체를 더는
  받아 오지 않는다. `--since` revision의 트리가 로컬에 없으면(treeless clone, `--filter=tree:0`)
  `impact --since`는 git 오류와 부분 clone 안내(`--files` 포함)를 담아 종료 코드 2로 끝나고, `HEAD` 트리가
  없으면 순회 문서는 `revision`을 싣지 않는다. 예전에는 git이 빠진 트리를 promisor remote에서 받아 와 성공했다.
  blobless clone(`--filter=blob:none`)은 트리를 모두 가지고 있어 출력이 같다. 신뢰하는 checkout이면 같은
  `git diff`를 한 번 직접 실행해 받아 두거나 `--files`를 쓴다.
- `schema`: SQL 리터럴의 관계 판독이 계열 생산자 공통 규칙(isthmus GRAPH-EXCHANGE)을 따른다. 같은 문장의 CTE
  이름, 함수 인자 안의 `FROM`(`EXTRACT`·`TRIM`·`SUBSTRING` 등), `IS [NOT] DISTINCT FROM`의 피연산자를
  relation-use로 내지 않는다 — isthmus가 이 이름들을 선언과 잇지 못해 완전한 카탈로그와 맞추면 거짓
  `relation-use-without-decl` error를 냈다. 규칙이 문장 단위라 자기 본문에서 같은 이름의 실제 테이블을 읽는
  CTE(`WITH users AS (SELECT * FROM users …)`)는 그 사용도 내지 않는다.
- `schema`: 관계 자리의 절 키워드(`DO UPDATE SET`의 `SET`, 산문의 `the` 등)는 관계 이름이 되지 않고,
  `GRANT`·`REVOKE` 문장의 `FROM`은 권한 주체라 관계가 아니다(tsograph 판독과 같다).
- `schema`: 관계 자리의 자리표시자(`%s`·`{}`·`?`·`$1`·`:name`·`@name`)를 관계로 내지 않는다(예전에는
  `FROM %s`가 관계 `s`를, `FROM ? WHERE`가 `WHERE`를 냈다). 그 리터럴은 위치의 `dynamic` 사실 하나로 남고, 수는
  새 limitation `unjoined-dynamic-relations: N SQL placeholder operand(s) …`로 테이블 값 함수 수와 따로 센다.
  인용 식별자 안이나 이름 접두 뒤의 자리표시자(`"%s"`, `log_%s`)는 지금처럼 이름으로 읽는다.
  이전 판독으로 돌리는 옵션은 없다.
- `graph`(type·symbol 레벨): 정규 타입 표기 하나(타입 하나, 메서드 서명 하나, 항을 모두 이은 유니언 원소
  하나, 이름 없는 인터페이스 이름 하나)가 64KiB(65536바이트)를 넘으면 `fields`·`methods`·`typeSet`·`satisfies`
  항목에 처음 256바이트, `…sha256:`, 구조의 SHA-256(hex)으로 축약해 적는다. 같은 타입은 같은 축약, 다른 타입은
  다른 축약이라 `diff`의 문자열 비교는 그대로이고, 필드 이름(`name:`)과 메서드 이름은 앞에 남는다. 유니언
  원소와 이름 없는 인터페이스 이름은 항·메서드 서명 하나하나가 상한 아래여도 이은 전체가 넘으면 통째로
  축약한다. 축약이 든 항목 수는 새 limitation `N fields/methods/typeSet/satisfies
  entries abbreviate a type spelling over 65536 bytes as its first 256 bytes followed by …sha256: and a structural
  hash`로 센다. 실측한 실제 저장소(x/tools·pgx·Kubernetes 모듈·이 저장소)의 가장 긴 표기는 400바이트 미만이라 그
  문서는 바이트 단위로 같다. 전체 표기로 돌리는 옵션은 없고, 이 변경 전에 만든 문서와 `diff`하면 그런 항목은 바뀐
  것으로 나온다.
- `reach`·`impact --format language-traversal`의 `--type-edges members`: 축약된 필드 타입은 앞부분 밖의 어떤
  타입이든 담을 수 있다고 보고 구조 간선을 그 필드로도 옮긴다 — 앞부분만 보면 그 필드를 읽는 선언이 뒤쪽 타입에
  닿지 못한다.
- **Breaking**: MCP `gartograph_cycles`: 맨 순환 배열 대신 CLI `cycles --format json`과 같은 `{cycles, limitations}`
  객체를 돌려준다. 맨 배열에는 문서 limitation(생략한 외부 import 등)을 실을 자리가 없어, 순환 0개가 다 보고 낸
  결과인지 소비자가 가를 수 없었다. 예전 목록은 `.cycles`에 있다.
- MCP `gartograph_dead`·`gartograph_rules`·`gartograph_metrics`: CLI `dead`·`rules`·`metrics`와 같은 보고 조립
  함수를 써서 같은 문서에서 같은 JSON을 낸다(서버에는 baseline이 없어 `baselined`·`staleBaseline`만 빠진다).
  `gartograph_dead`는 `algorithm: "cha"`(예전에는 빈 문자열)와 알 수 없는 루트·main/init 루트 없음·외부
  디스패치·필드 도달성 limitation을, `gartograph_rules`는 signature 규칙 미검사(`mcp --level package`)·unmapped·
  fileScope 미검사 limitation을, `gartograph_metrics`는 abstractness/distance 생략 limitation을 더 싣고, 세 도구
  모두 limitation을 정렬한다. 예전 MCP는 main 없는 라이브러리의 공개 API 전부를 unreachable로 내면서
  `--retain-public` 안내도, reflection 디스패치를 못 본다는 말도 싣지 않았고, signature 규칙을 검사하지 못한
  package 레벨 문서에서 위반 0을 아무 limitation 없이 돌려줬다.
- MCP `gartograph_dead`·`gartograph_cycles`: 형식이 틀린 인자(`{"retainPublic": "true"}`, `{"level": 3}`)를 버리고
  기본값으로 답하지 않고, 원인을 담은 `invalid arguments: …` `isError` 결과로 거부한다. `arguments`가 없거나
  `null`인 호출은 빈 인자와 같다.
- `rules`·`metrics`·`mapping`·`mcp`: `--config FILE`을 주면 그 파일의 `exclude`로 수확하고 `--dir`의
  `.gartograph.yml`은 읽지 않는다. 예전에는 규칙은 `--config` 파일에서, 수확 범위는 `.gartograph.yml`에서 왔다.
  그래서 `.gartograph.yml`이 뺀 패키지가 `--config` 규칙의 검사에서 조용히 빠졌고(`rules --strict`가 위반을 두고
  0으로 끝났다), `--config` 파일의 `exclude`는 효과가 없었다. 두 파일의 `exclude`가 다르면 수확되는 패키지가
  바뀌고, `--config`를 줄 때는 `--dir`의 `.gartograph.yml`이 깨져 있어도 오류가 아니다. `--config`가 없으면
  지금처럼 `.gartograph.yml`이 규칙과 수확 범위를 함께 정한다.
- `mcp`: 수확할 때는 규칙 파일(`--config`, 없으면 `--dir`의 `.gartograph.yml`)을 수확 전에 읽는다. 없거나 깨진
  `--config`는 도구 호출 때의 `isError` 대신 기동 오류(종료 코드 2)가 된다. `--graph`로 저장 문서를 읽으면
  지금처럼 도구를 부를 때 읽는다.
- `rules`·`dead`의 `--write-baseline`: `position.file`을 수확한 머신의 절대 경로 대신 모듈 루트(`go.mod`가 있는
  디렉터리) 기준 `/` 구분 상대 경로로 쓴다. 커밋한 baseline에 사용자 이름과 디렉터리 구조가 남지 않는다. 모듈
  루트 밖 파일(`type T time.Time`의 필드처럼 표준 라이브러리에 선언된 것, 의존 모듈, 다른 go.work 모듈)은 파일
  이름만 남긴다 — `../` 경로는 머신마다 다른 GOROOT·모듈 캐시 위치를 담는다. 형식 버전은 1 그대로이고 짝짓기
  키가 경로를 보지 않으므로(fileScope는 파일 이름) 절대 경로로 쓴 기존 baseline도 그대로 맞는다. `staleBaseline`은
  항목을 파일에 적힌 그대로 돌려주므로 새 baseline의 항목은 상대 경로로 나온다. v0.9.2까지의 바이너리는 fileScope
  위반을 경로 전체로 짝지어 새 baseline의 fileScope 항목을 맞추지 못한다 — baseline을 쓰는 쪽과 `--baseline`으로
  읽는 쪽을 이 판 이후로 맞춘다.
- `rules`·`cycles`·`dead`의 `--format sarif`: `artifactLocation.uri`가 절대 경로 대신 모듈 루트 기준 상대 경로를
  세그먼트마다 RFC 3986으로 퍼센트 인코딩한 값이고 `"uriBaseId": "%SRCROOT%"`를 단다. `run.originalUriBaseIds`는
  `%SRCROOT%`를 절대 경로 없이 설명만 한다(SARIF 2.1.0 §3.14.14가 허용하는 형태). 파일이 모듈 루트 밖에 있는
  결과는 `physicalLocation`을 싣지 않고 메시지 끝에 `(location omitted: the file is not under the module root)`를
  붙인다. GitHub code scanning은 상대 URI를 저장소 루트 기준으로 읽으므로, `go.mod`가 저장소의 하위 디렉터리에
  있으면 업로드 전에 그 디렉터리를 URI 앞에 붙인다(README의 `jq` 예). 물리 위치가 하나도 없는 로그는 바이트가
  같다.
- **Breaking**: `rules`·`mapping`·`metrics`·`init`·`impact --files`(go.work 워크스페이스): 컴포넌트·`fileRules`
  패턴과 파일→패키지 해석이 `exclude`처럼 패키지(파일)마다 그것이 속한 워크스페이스 모듈 기준 상대 경로를 쓴다.
  예전에는 `exclude`만 패키지마다 자기 모듈을 벗기고 나머지는 문서의 첫 모듈만 기준으로 했다. 그래서 `use ./a`·
  `use ./b`를 `--dir a`로 수확하면 `util` 컴포넌트가 `example.com/b/util`에 맞지 않았고, 형제 모듈 패키지가
  외부(`unmappedExternal`)로 분류돼 `rules --strict`가 그쪽으로의 금지 의존을 두고 0으로 끝났으며,
  `impact --files ../b/util/util.go`는 그 파일을 `unmappedFiles`로 냈다. 이제 형제 모듈 패키지는 내부라서
  `rules`가 그 의존을 검사하고(새 위반이 나올 수 있다), `mapping`·`metrics`는 그 패키지를 매핑·`unmapped`·
  `orphans`로 세고, `init`은 그 패키지의 컴포넌트를 만든다. 두 모듈의 같은 상대 경로(`a/util`·`b/util`)는 같은
  패턴에 맞고 `init`도 한 컴포넌트로 묶는다. 형제 모듈 패키지를 전체 import 경로(`example.com/b/util`)로 적은
  컴포넌트 패턴은 더는 맞지 않으므로 모듈 상대 경로(`util`)로 바꾼다. 전체 import 경로로 맞는 것은 `--deps` 의존
  (경로가 워크스페이스 모듈 밑에 있는 중첩 모듈 포함)뿐이다. 주 모듈이 하나인 수확의 출력은 같다.
- `graph`(go.work 워크스페이스): 그래프에 패키지가 있는 워크스페이스 모듈이 둘 이상이면 문서에
  `workspaceModules`(모듈마다 `path`·`dir`, 경로순)를, 문서 `module`이 아닌 모듈의 패키지 정점에 `module`을
  싣는다. 형식 버전은 2 그대로다(선택 필드만 더했다). 이 목록이 없는 문서(단일 모듈, 이 판 이전에 저장한
  워크스페이스 문서)는 예전처럼 문서 `module` 하나로 해석하므로, `--graph`로 읽는 옛 워크스페이스 문서는 다시
  수확해야 새 해석을 쓴다.
- `unused-deps`: 이 플랫폼·빌드 태그로 빌드할 파일이 하나도 없는 디렉터리(예: `_windows.go`만 있는 패키지)를 새
  limitation `N directories have Go files but none for this platform or build tags, so go list loaded no package
  from them; …`으로 센다. go list는 그런 디렉터리를 패키지로 내지 않아 그 import를 읽지 못한다 — 거기서만 쓰는
  require는 지금처럼 `unused`에 남고(판정과 `--strict` 종료 코드는 그대로다), limitation이 그 공백을 알린다.
  `--goos`·`--goarch`·`--tags`로 그 플랫폼을 수확해 다시 확인한다. 순회는 go list `./...`와 tidy의 규칙을 따른다.
  `.`·`_`로 시작하는 디렉터리, `testdata`, 하위 모듈, vendor 밑, go.mod `ignore` 지시문이 가리키는 디렉터리는
  건너뛰고, 디렉터리 심링크는 따라가지 않으며, tidy도 읽지 않는 `//go:build ignore` 파일만 있는 디렉터리는 세지
  않는다. 범위는 `/...`로 끝나는 패턴(기본 `./...`, `./x/...`, 주 모듈을 덮는 import 경로 `…/...`)과 `all`·`work`다.
  와일드카드 없는 패턴은 걷지 않는다 — go list가 파일 없는 디렉터리도 오류 패키지로 실어 지금처럼 로드 오류
  limitation이 센다. 목록을 읽지 못한 디렉터리에서는 그 패턴의 순회를 멈추고(go list도 같은 자리에서 멈춘다)
  `N directories could not be read, …`로 센다. 그런 디렉터리가 없는 모듈의 출력은 같다(이 저장소, x/tools, pgx,
  Kubernetes 계열 모듈, fsnotify에서 바이트 단위로 확인했다). golang.org/x/sys는 darwin·linux 수확에서 8개
  (`plan9`, `windows/...`)를 센다.
- **Breaking**: 수확하는 모든 명령: 설치된 Go보다 새 Go를 요구하는 저장소(`go` 줄이 더 높은 `go.mod`·`go.work`)는
  그 툴체인을 받아 실행하는 대신 go 명령의 `requires go >= … (running go …; GOTOOLCHAIN=local)` 오류와 해결
  방향(그 Go 설치, 신뢰하는 저장소면 `GOTOOLCHAIN=auto`로 다시 실행)을 담아 종료 코드 2로 끝난다. 설치된 Go보다
  새 `toolchain` 줄만 있는 저장소는 그 툴체인으로 바꾸지 않고 설치된 Go로 수확한다. 예전 동작이 필요하면
  `GOTOOLCHAIN=auto`를 환경 변수로 준다 — `go env -w GOTOOLCHAIN=…`로 저장한 값은 gartograph가 넣는 환경 변수에
  덮여 쓰이지 않는다. go 줄이 설치된 Go 이하이고 더 새 `toolchain` 줄이 없는 저장소의 출력은 같다.
- `dead --algo rta`(`--explain` 포함): 문서를 수확한 적재 결과로 SSA를 만들어 프로그램을 한 번만 타입 검사한다
  (예전에는 같은 패키지를 다시 적재했다). 출력과 종료 코드는 같고, x/tools·pgx·이 저장소에서 실행 시간이
  31.0~40.0% 줄었다.
- `schema`·`routes`(`--role server`·`--role client`): 사실의 `usr`를 정하려고 만드는 symbol 문서에서 정점만
  모으고 쓰지 않는 간선 단계를 건너뛴다. 출력과 종료 코드는 같고, 실행 시간이 합성 2000·4000 패키지 모듈에서
  24.0~43.9%, x/tools·pgx에서 2.2~10.5% 줄었다.
- Go 패키지 `source`를 직접 import하는 코드: 자유 함수 `RTAReachable(opts, …)`·`RTAAdjacency(opts, …)`를
  지웠다. `LoadSession(opts)`가 symbol 문서(`opts.Level`과 무관)와 함께 돌려주는 `*Session`의 메서드
  `RTAReachable(doc, roots)`·`RTAAdjacency(doc, roots)`를 쓴다. 문서와 SSA가 한 적재 결과를 쓰게 해 두 번째
  적재로 돌아갈 길을 남기지 않으려는 것이다. CLI와 출력은 그대로다.
