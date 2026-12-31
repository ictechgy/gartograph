#!/bin/bash
# verify-cli-contract.sh — 빌드된 바이너리로 종료 코드 계약(0/1/2)을 검증한다.
# 인자 없으면 go build로 새 바이너리를 만든다 — 낡은 바이너리로 검증해
# "수정이 안 먹는다"를 오해하는 사고를 막기 위함이다(cartograph 교훈).
set -euo pipefail
cd "$(dirname "$0")/.."

BIN="${1:-}"
# BUILT는 이 스크립트가 만든 임시 디렉터리다 — 인자로 받은 바이너리의 디렉터리는 지우지 않는다
# (예전에는 dirname "$BIN"을 지워 /usr/local/bin 같은 경로를 넘기면 그 디렉터리가 사라질 수 있었다).
BUILT=""
if [ -z "$BIN" ]; then
	BUILT="$(mktemp -d)"
	BIN="$BUILT/gartograph"
	go build -o "$BIN" ./cmd/gartograph
fi
trap 'rm -rf ${BUILT:+"$BUILT"} "$FIX"' EXIT

# fixture: main → lib.Run 도달, lib.Unused 미도달, web→db 금지 의존
FIX="$(mktemp -d)"
cat > "$FIX/go.mod" <<'EOF'
module example.com/contract

go 1.27
EOF
cat > "$FIX/main.go" <<'EOF'
package main

import "example.com/contract/lib"

func main() { lib.Run() }
EOF
mkdir -p "$FIX/lib" "$FIX/web" "$FIX/db"
cat > "$FIX/lib/lib.go" <<'EOF'
package lib

func Run() {}
func Unused() {}
EOF
cat > "$FIX/web/web.go" <<'EOF'
package web

import _ "example.com/contract/db"
EOF
cat > "$FIX/db/db.go" <<'EOF'
package db
EOF
cat > "$FIX/.gartograph.yml" <<'EOF'
components:
  web: ["web"]
  db: ["db"]
deps: {}
EOF
# 모르는 키(forbidden 오타)가 든 규칙 파일 — 조용히 버리면 금지 규칙이 꺼진 채 --strict가 0으로 끝난다.
cat > "$FIX/unknown-key.yml" <<'EOF'
components:
  web: ["web"]
  db: ["db"]
deps: {web: [db], db: []}
forbiden:
  - {from: web, to: db}
EOF

fails=0
check() { # check <기대 코드> <설명> <인자...>
	local want="$1" desc="$2"; shift 2
	local got=0
	# || 로 잡아야 set -e가 비0 종료에서 스크립트를 죽이지 않는다 —
	# 종료 코드 1 자체가 검증 대상이다.
	"$BIN" "$@" --dir "$FIX" >/dev/null 2>&1 || got=$?
	if [ "$got" -ne "$want" ]; then
		echo "FAIL $desc: expected $want, got $got" >&2
		fails=$((fails+1))
	fi
}

check 0 "graph"            graph
check 0 "graph symbol"     graph --level symbol
check 0 "cycles strict"    cycles --level symbol --strict
check 1 "dead strict"      dead --strict
check 0 "dead retain"      dead --retain-public
check 1 "rules strict"     rules --strict
# 위치 인자를 받지 않는 명령은 거부한다 — 조용히 넘기면 뒤의 --strict가 버려져 게이트가 꺼진다.
check 2 "rules positional" rules . --strict
check 2 "dead positional"  dead ./... --strict
check 2 "schema positional" schema foo
check 0 "query"            query example.com/contract/lib
check 2 "query missing"    query example.com/missing
check 0 "impact"           impact example.com/contract/lib
check 2 "impact missing"   impact example.com/missing
check 0 "rules sarif"      rules --format sarif
check 2 "unknown command"  frobnicate
check 2 "usage"            ""
check 2 "bad format"       cycles --format xml
check 2 "bad rules format" rules --format xml
check 2 "rules unknown config key" rules --strict --config "$FIX/unknown-key.yml"
check 2 "bad level"        graph --level bogus
check 2 "level mismatch"   cycles --graph /dev/null
check 0 "tags flag"        graph --tags customtag
# 순회 문서(isthmus language-traversal): 사용법 오류와 root-not-found는 64다.
check 0  "reach"                 reach example.com/contract/lib.Run
check 64 "reach root-not-found"  reach example.com/missing
check 64 "reach no roots"        reach
check 64 "reach control char"    reach $'bad\tid'
check 64 "reach depth range"     reach --depth 129 example.com/contract/lib.Run
check 0  "impact traversal"      impact --format language-traversal example.com/contract/lib.Run
check 64 "impact traversal miss" impact --format language-traversal example.com/missing
check 64 "impact traversal file" impact --format language-traversal --files main.go
check 0  "impact agent"          impact --format agent example.com/contract/lib.Run
check 64 "impact agent miss"     impact --format agent example.com/missing
check 0  "reach agent"           reach --format agent example.com/contract/lib.Run
check 0  "reach json"            reach --format json example.com/contract/lib.Run
check 64 "reach bad format"      reach --format xml example.com/contract/lib.Run
check 2  "impact bad format"     impact --format xml example.com/contract/lib

check 64 "impact traversal flag" impact --format language-traversal --depth=abc example.com/contract/lib.Run
check 0  "reach type-edges all"  reach --type-edges all example.com/contract/lib.Run
check 64 "reach type-edges bad"  reach --type-edges fields example.com/contract/lib.Run
check 2  "impact json type-edges" impact --type-edges all example.com/contract/lib
# isthmus http route-decl·route-call 문서(routes): 사용법 오류는 2다.
check 0 "routes"                routes --role server
check 0 "routes client role"    routes --role client
check 2 "routes unknown role"   routes --role both
check 2 "routes server wrappers" routes --role server --wrappers w.json
check 2 "routes missing wrappers" routes --role client --wrappers /nonexistent/w.json
check 2 "routes bad timestamp"  routes --generated-at yesterday
check 2 "routes zero timestamp" routes --generated-at 0001-01-01T00:00:00Z
# isthmus bridge-facts 문서(bridges·schema): --generated-at 문법과 종료 코드는 routes와 같다.
check 0 "bridges"                bridges --generated-at 2026-09-30T00:00:00Z
check 2 "bridges bad timestamp"  bridges --generated-at yesterday
check 2 "bridges zero timestamp" bridges --generated-at 0001-01-01T00:00:00Z
check 0 "schema"                 schema --generated-at 2026-09-30T00:00:00Z
check 2 "schema bad timestamp"   schema --generated-at yesterday
check 2 "schema zero timestamp"  schema --generated-at 0001-01-01T00:00:00Z
check 64 "reach zero timestamp"  reach --generated-at 0001-01-01T00:00:00Z example.com/contract/lib.Run

# --version은 version 하위 명령과 같은 한 줄이다 — isthmus 설치본 대조가 `<tool> --version`을 읽는다.
want="$("$BIN" version)"
got="$("$BIN" --version)" || { echo "FAIL --version exit code" >&2; fails=$((fails+1)); }
if [ "$got" != "$want" ] || ! printf '%s' "$got" | grep -Eq '^gartograph [0-9]+\.[0-9]+\.[0-9]+'; then
	echo "FAIL --version must match version: got '$got', want '$want'" >&2
	fails=$((fails+1))
fi

# 사용법 오류는 표준 출력을 비운다 — root-not-found 문서와 구별되는 신호다.
out="$("$BIN" reach $'bad\tid' --dir "$FIX" 2>/dev/null || true)"
if [ -n "$out" ]; then
	echo "FAIL reach usage error must leave stdout empty" >&2
	fails=$((fails+1))
fi
# --roots-from(JSON 배열)은 위치 인자 다음 순서로 root가 된다.
ROOTS="$(mktemp)"
printf '["example.com/contract.main","example.com/contract/lib.Run"]' > "$ROOTS"
out="$("$BIN" reach example.com/contract/lib.Run --roots-from "$ROOTS" --dir "$FIX" 2>/dev/null || true)"
rm -f "$ROOTS"
case "$out" in
*'"id": "example.com/contract/lib.Run"'*'"id": "example.com/contract.main"'*) ;;
*) echo "FAIL reach --roots-from order" >&2; fails=$((fails+1)) ;;
esac

# root-not-found는 문서를 표준 출력에 쓴 채 64다 — 빈 출력이면 계약 위반이다.
out="$("$BIN" reach example.com/missing --dir "$FIX" 2>/dev/null || true)"
case "$out" in
*'"root-not-found"'*) ;;
*) echo "FAIL reach root-not-found must write the document" >&2; fails=$((fails+1)) ;;
esac

if [ "$fails" -gt 0 ]; then
	echo "$fails contract checks failed" >&2
	exit 1
fi
echo "cli contract OK"
