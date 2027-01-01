# gartograph

<img src="icon.png" alt="gartograph's bird mascot" width="112" height="112" align="right">

Go dependency graph tool — read a Go module, build its dependency graph,
and run queries on top: cycles, reachability, symbol neighbors, layer rules.

The design in one sentence: **the graph is the artifact; everything else is
a query over it.**

[한국어](README.ko.md)

Sibling projects: [cartograph](https://github.com/ictechgy/cartograph) (Swift) ·
kartograph (Kotlin/Android) · dartograph (Dart/Flutter) ·
[schemagraph](https://github.com/ictechgy/schemagraph) (databases) ·
isthmus (cross-language joins).

## Quick start

Run these commands in a Go module you want to inspect. The install example targets v0.13.0; confirm the tag on GitHub Releases; findings and limitations are evidence for review.

```sh
go install github.com/ictechgy/gartograph/cmd/gartograph@v0.13.0
gartograph --version
gartograph graph --level symbol
gartograph dead
```

[Contributing](https://github.com/ictechgy/gartograph/blob/main/CONTRIBUTING.md)

## Why

Go already has `deadcode`, `goda`, `go-arch-lint`, and `go-callvis` — but each
answers one kind of question with its own output shape. gartograph instead
builds **one versioned graph** at four levels (module/package/type/symbol) and
expresses every analysis as a query over it, with a deterministic JSON contract
meant for coding agents: facts and evidence, never delete verdicts.

## Patch impact and migration

`impact --base COMMIT [--head COMMIT]` returns `mode: "patch"` with separate
`before` and `after` candidate sets. Without `--head`, the latter captures the
working tree, including non-ignored untracked files. Commits are resolved once;
each source snapshot is copied into a temporary directory and harvested separately.
No Git worktree, index, hooks, filters or source files are modified. Renames are
old-path removals plus new-path additions, so removed declarations remain visible
on the before side. Snapshot content hashes include function bodies, configuration
and Git file modes, not just topology. Candidate seeds compare the captured endpoints;
an intervening index deletion followed by identical restoration is not a net change.
Working-tree modes follow Git's `core.filemode` policy (index modes for tracked files
when executable bits are not trusted). Concurrent edits detected during capture fail the
request; the result describes captured contents, not a promise of future freshness.

Each candidate has its reason, declaration location and `via` predecessor IDs on
the same snapshot. Follow `via` toward a depth-zero seed to inspect propagation.
`--tests` includes test packages and marks connected Go test entry candidates.
These are review candidates: they neither predict test failures nor justify
skipping tests. File seeds include **all declarations and their package**; changes
to configuration or other unmapped files remain explicit. No candidates is not
a safety result, and `complete` stays false.

`depthLimited` and `outputLimited` distinguish the restrictions; patch `truncated`
is their union. `--max` caps reported candidates (including seeds), not graph
harvesting or traversal work. `preparationMillis` measures source acquisition;
`analysisMillis` includes materialization and both harvests/traversals. Source
capture is limited to 20,000 files and 128 MiB per side; exceeding it is an error.
Package loading stops after 15 minutes; there is no memory budget. Symlinks, submodules, external local
module replacements require explicit source preparation and produce an error.
Patch loading fixes `GOENV=off`, empty `GOFLAGS`, `GO111MODULE=on` and
`GOPACKAGESDRIVER=off`; inherited or persisted overlays, modfiles and other build
flags are ignored. Use `--tags`, `--goos` and `--goarch` for explicit build scope.
Each side uses only the nearest captured `go.work`, or disables workspace mode;
its `workspace` records that repository-relative path or `off` and
`scope.loaderEnvironment` records the fixed settings. Other environment/toolchain
settings remain outside the source hash. Ignored/generated files are not reconstructed;
Go toolchain, environment and module-cache contents are outside the content hash.
Patch `--pattern` accepts `.` and local `./...` patterns within `--dir`; absolute
paths, `file=` queries and external package patterns are rejected to keep source
selection inside each capture. Changes elsewhere in the repository remain in
`files`/`unmappedFiles` relative to `--dir` (for example `../go.mod`), so ancestor
module/workspace changes are still visible when analyzing a subdirectory.
Directory symlink aliases in the selected `--dir` and Git worktree root are
resolved before checking containment. This preserves the root or subdirectory
scope when macOS reports a temporary path through its `/private/var` alias.
This does not allow symlinks inside captured source. Raw Git paths must have
canonical UTF-8 components; duplicate entries and names that collide under the
capture filesystem's case or Unicode rules fail instead of overwriting inputs.
The directory hierarchy must remain stable during capture; it is not an atomic
filesystem snapshot.
Runtime callback wiring, reflection, HTTP/DB payload compatibility and dynamic
configuration remain unassessed or limited by the harvested graph.

Existing `impact ID`, `--files`, `--since`, saved-graph and language-traversal
commands remain available. `--since` still maps files onto **one current graph**;
it does not become a historical analysis. Snapshot JSON adds `mode`, `freshness:
"unverified"`, `max`, `depthLimited` and `outputLimited`; its legacy `truncated`
continues to mean the output cap. For historical callers migrate to `--base`.

MCP `gartograph_impact` accepts `{"base":"HEAD~1","head":"HEAD"}` or
`{"base":"HEAD"}` with the same result and the server's startup scope flags.
`id` and `files` keep querying the fixed session graph. Patch mode requires a
source-backed MCP session without `--graph` or explicit `--config`; each captured
side reads its own `.gartograph.yml`. `base/head` cannot be combined with `id/files`.

## Install

```bash
brew install ictechgy/tap/gartograph
# or
go install github.com/ictechgy/gartograph/cmd/gartograph@latest
```

`go install` and source builds need Go 1.27.1 or newer (the `go` line in
`go.mod`); the Homebrew formula installs a prebuilt binary.

Or from source:

```bash
git clone https://github.com/ictechgy/gartograph.git
cd gartograph
go build -o gartograph ./cmd/gartograph
```

## Usage

```bash
# Emit the dependency graph (deterministic JSON)
gartograph graph                          # package level
gartograph graph --level symbol           # call/implements/embeds/references
gartograph graph --level module           # modules (go.work workspaces)
gartograph graph --level type --format mermaid    # or --format dot for Graphviz
gartograph graph --level symbol --out .gartograph/graph.json

# Detect dependency cycles — package cycles are impossible in Go,
# so real checks run at type/symbol level. Only definite dependencies count:
# candidate edges (CHA interface-dispatch fan-out and //go:linkname bindings)
# stay in the graph for reachability but are not cycle evidence, so recursion
# that goes only through an interface call does not fail --strict; the report
# counts those excluded relations in limitations.
gartograph cycles --level symbol --strict

# Report symbols unreachable from retention roots (main, init)
# Symbol level includes struct fields — unreferenced members are reported
# with kind "field" (see limitations for reflection/serialization blind spots)
gartograph dead                           # symbol level, always
gartograph dead --retain-public           # libraries: keep exported API
gartograph dead --root my/pkg.Setup       # extra retention root
gartograph dead --explain my/pkg.F        # why alive? show a reachability path
gartograph dead --algo rta                # RTA precision: needs source, not --graph
gartograph dead --algo rta --explain my/pkg.F   # path on the RTA call graph itself
# Source-level keep: //deadcode:keep or //gartograph:keep on a declaration
# (also on a struct field) marks it as a retention root in the document.
# cgo //export, //go:wasmexport and //go:linkname functions are roots too.

# Emit an isthmus bridge-facts document (platform "go")
# Go reports cgo via unscanned-ffi-interop limitations — no channel facts.
# generatedAt is the extraction time; --generated-at TS (RFC 3339, as for
# routes and reach) fixes it so the same input gives the same bytes. The zero
# time 0001-01-01T00:00:00Z means "not set" and is a usage error everywhere.
gartograph bridges --out go-facts.json
gartograph bridges --generated-at 2026-09-30T00:00:00Z --out go-facts.json

# Emit isthmus persistence facts: SQL relation references harvested from
# typed database/sql·sqlx·pgx·gorm calls, SQL literals, TableName() bindings,
# and db/sql/gorm column tags (platform "go", target "persistence").
# --generated-at TS fixes generatedAt here too.
gartograph schema --out go-schema-facts.json

# Emit isthmus http route declarations: net/http ServeMux, chi, gin, echo
# routes as (method, canonical path template) with the handler's vertex id
# (platform "go", target "http", roles ["server"]).
gartograph routes --role server --out go-routes.json

# Emit isthmus http route calls: net/http and resty v2 requests plus
# wrappers declared in an isthmus http-wrappers v1 file, as (method, canonical
# path template) owned by the enclosing declaration (roles ["client"]).
gartograph routes --role client --wrappers http-wrappers.json --out go-calls.json

# isthmus language-traversal documents for `isthmus trace`: what the roots
# depend on (reach) and what depends on them (impact), many roots in one pass.
# Struct field types are followed from the fields that name them
# (--type-edges members, the default); --type-edges all restores the old spread.
gartograph reach --roots-from go-routes.json
gartograph impact --format language-traversal --roots-from go-schema-facts.json
gartograph impact --format language-traversal --roots-from go-calls.json

# The same traversal as compact text for a coding agent: one line per symbol
gartograph impact --format agent 'example.com/m/store.(Repo).List'

# Check layer rules from .gartograph.yml
gartograph rules --strict

# Ask about one vertex: what it uses, what uses it (JSON for agents).
# query/impact/path/shared harvest at symbol level by default, so package,
# type, function, and method IDs all resolve; --level package is faster
# on large repos but only package IDs exist there.
gartograph query github.com/ictechgy/gartograph/cli --depth 2
gartograph query 'github.com/ictechgy/gartograph/graph.(Document).Sort'

# Current-snapshot reverse dependencies to review if this vertex changes
gartograph impact github.com/ictechgy/gartograph/graph --depth 2

# Current-snapshot file candidates (does not reconstruct historical callers)
# (needs git 2.24+; a value that starts with '-' or holds control characters
# is a usage error). git runs without the repository's filter drivers,
# fsmonitor hook, diff drivers, index refresh, and object fetching, and stays
# out of submodules (see Security); a file whose timestamps changed counts as
# changed.
gartograph impact --since origin/main...HEAD          # or --files cli/cli.go

# Actual patch: capture each side and traverse it independently.
gartograph impact --base origin/main --head HEAD --tests
gartograph impact --base HEAD --tests                 # staged + unstaged + untracked

# Shortest dependency path: why does 'from' reach 'to'
gartograph path github.com/ictechgy/gartograph/cmd/gartograph github.com/ictechgy/gartograph/graph

# Shared reachables: what do two roots both pull in (and each alone)
gartograph shared example.com/a example.com/b

# go.mod hygiene: requirements no package imports (test imports count)
# like go mod tidy, imports in files excluded by build constraints (not //go:build ignore)
# — in the module's packages and in the dependency packages they import — and imports
# that failed to load count too; limitations count the load errors and the excluded files
# importing packages this run did not load (std-only files are silent). Dependency
# packages' test files follow tidy's rule: their imports count when the module graph tidy
# builds from the dependency modules (every one's go.mod requirements, followed through
# go 1.17- modules via the module cache, minus the main go.mod's excludes; go.mod files
# are chosen with the main go.mod's replaces only, as tidy ignores go.work) does not
# reach that module at the selected version. When unused requires remain, limitations
# count those test files that import packages this run did not load and dependencies
# loaded from vendor/ (it keeps neither their go.mod nor their tests). With a go.work in
# effect, unused verdicts carry a limitation: go mod tidy ignores go.work, while workspace
# modules load as main modules (a required workspace module stays an unused direct
# require, so --strict still fails) and go.work use/replace change versions and files —
# rerun with GOWORK=off to match tidy.
# A directory with no file for this platform or tags (say, a windows-only package) loads
# no package, so its imports are not read and requires used only there stay in unused:
# limitations count such directories under patterns ending in /... (./..., ./x/...,
# module-path/...) and all/work, skipping what go list ./... and tidy skip (testdata, _x,
# .x, nested modules, vendor subtrees, go.mod ignore) and //go:build ignore-only ones —
# check them with --goos, --goarch, or --tags. A literal pattern's directory with no file
# is a load error instead. An unreadable directory stops that pattern's walk (go list
# stops there too) and is counted
gartograph unused-deps --strict

# Compare two saved documents: structure drift and breaking signals
# breaking = exported symbol removed/unexported, kind changed, signature
# reference dropped, interface gained a method or changed a method
# signature (declared or through any embedding, io.Reader included, when
# both documents carry interface method sets), constraint type set changed,
# struct field contract broken, exported const value changed, exported
# type no longer comparable
gartograph diff old.json new.json --strict

# Coupling metrics (Ca/Ce/instability) + abstractness (A) and
# main-sequence distance (D = |A+I-1|) + orphan packages.
# Harvested at type level so A has a denominator; a package-level saved
# document omits A/D and says so in limitations.
gartograph metrics                # component-level when .gartograph.yml exists
gartograph mapping                # how packages resolve to components

# Scaffold .gartograph.yml — deps mirror observed imports, so rules pass clean.
# Harvest limitations (a pattern error, for example) go to stderr.
gartograph init

# Serve the harvested document to agents over MCP stdio
gartograph mcp --level symbol

# Query a saved document instead of re-harvesting
gartograph cycles --graph .gartograph/graph.json --level type
gartograph dead   --graph .gartograph/graph.json
```

Saved graphs, bridge/schema/route facts, and baselines use a unique temporary file in the output directory, then replace
the destination only after writing and closing successfully. Concurrent writes never share a temporary name. New artifacts
are owner-readable/writable only (0600); replacing an existing regular file preserves its permission bits. Output symlinks
are replaced, not followed. A failed write preserves the previous artifact.

Harvest flags (all analysis commands):

| Flag | Default | Meaning |
|---|---|---|
| `--dir` | `.` | module root to analyze |
| `--pattern` | `./...` | package pattern (repeatable); patterns go list reports an error for are counted in `limitations`, and so is a harvest whose patterns match no package at all |
| `--tests` | off | include test variant packages (Test/Benchmark/Example/Fuzz become retention roots); without it, packages imported only by other packages' `_test.go` files (test helpers) are counted in `limitations` |
| `--deps` | off | include dependency packages/modules outside the main module |
| `--tags` | — | build tags for the loader; files excluded by constraints are counted in `limitations` |
| `--goos`/`--goarch` | host | harvest for another target platform; a `limitations` note records the choice |
| `--graph` | — | read a saved graph document instead of harvesting |

Exit codes: `0` ok · `1` `--strict` violation · `2` usage/analysis error.
Commands that take no positional arguments exit 2 when given one
(`rules . --strict`); pass the directory with `--dir`.

## Rules configuration

`gartograph rules` reads `.gartograph.yml` (or `.gartograph.yaml`) at the
module root. Components map module-relative package paths; `deps` is an
**allowlist** — a component with no entry may depend on nothing outside
itself.

The rules file must be a regular file, or a symlink to one, of at most 16 MiB.
Every harvesting command reads `.gartograph.yml` for `exclude`, so a device,
named pipe, or larger file is an error (exit 2) instead of an endless read.
`rules`, `metrics`, `mapping`, and `mcp` take `--config FILE` instead: that
file supplies both the rules and the `exclude` that sets the harvest scope,
and `.gartograph.yml` in `--dir` is not read — the rules and the packages
they check come from one file.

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

Two optional sections narrow it further:

```yaml
deny:                     # hard bans — beat deps entries
  analysis: ["cli"]       # analysis must never reach back into cli
  web:                    # entries may carry a reason for the reader
    - {to: db, reason: "go through internal/store instead"}
signature:                # public-API type leakage (needs symbol level)
  api:      ["core"]      # api's exported signatures may only name core types
```

- `deny` wins over `deps` — "usually allowed, but this pair is forbidden".
- `signature` checks `signature` edges of **exported** symbols: a component's
  public API may only reference types from listed components, even when body
  dependencies are allowed. Violations carry `rule: "deny"|"signature"|"allow"`.

More optional sections widen the contract vocabulary:

```yaml
common: ["core"]          # every component may depend on these, unlisted
visibleTo:                # provider-side rule: who may depend on me
  db: ["store"]           # only the store component may import db
forbidden:                # transitive bans — no path at all, direct or not
  - {from: api, to: db}   # api must not reach db even via other components
independent: [web, cli]   # web and cli must not reach each other either way
```

- `common` removes allowlist boilerplate for shared components.
- `visibleTo` is the mirror of `deps`: `deps` says what *I* may use,
  `visibleTo` says who may use *me*. Both are allowlists — `visibleTo`
  only narrows, never widens. Violations carry `rule: "visibleTo"`.
- `forbidden` checks reachability, not just direct edges — deps can only
  see direct imports. A violation reports one witness `path`.
- `independent` is a bidirectional `forbidden` between every listed pair —
  the name keeps the intent. Violations carry `rule: "independence"`.
- `stability: true` enforces the stable-dependencies direction —
  dependency-cruiser's `moreUnstable`. A component may not depend on a
  component with higher instability (I = Ce/(Ca+Ce), the same number
  `metrics` reports). Violations carry `rule: "stability"` and both
  instability values in the reason.
- `limits` caps component size: `maxOut` bounds how many *other* components
  it may depend on (Ce), `maxIn` bounds how many may depend on it (Ca) —
  dependency-cruiser's `max-dependencies` contract. Exceeding a limit is a
  component-level fact, not an edge violation — violations carry
  `rule: "limit"`, `name: "maxIn"|"maxOut"`, and the observed count.
- `exclude` is a harvest-time filter, not a rule: packages matching its
  patterns (same glob semantics as components — relative to the package's
  own main module, full import path otherwise) never become vertices, and
  imports to them are counted in `limitations`. Use it for generated or
  vendored trees:
- `fileRules` scopes a ban to the *file* where the import happens —
  dependency-cruiser's `not-to-dev-dep` contract. `from` is a glob matched
  against the file basename, or the path relative to the file's own module
  root when it contains `/`; a leading `!` inverts it. Violations carry
  `rule: "fileScope"`, the rule `name`, and the offending position. Edges
  without positions can't be checked and are counted in `fileScopeUnchecked`.
- `deny` entries accept a `reason` — it lands on the violation so the
  reader knows what to do instead.
- Every name referenced by a rule must be a defined component — `Load`
  rejects dead references instead of letting a typo pretend to be a rule.
- Unknown keys are rejected too (exit 2, with the line and the known keys):
  at the top level, in `deny`, `forbidden`, `fileRules`, and `limits` entries,
  and in mappings merged with `<<` or referenced by an alias (an aliased key
  such as `*k : b` reads as its target's name, as yaml.v3 decodes it). A
  misspelled `forbiden:` or `exclud:` used to be dropped silently, so
  `rules --strict` passed with the ban off and the harvest kept packages meant
  to be excluded. Every command that reads the file stops on it — `rules`,
  `metrics`, `mapping`, `mcp`, and the harvesting commands that read its
  `exclude` (`bridges`, `unused-deps`, `diff`, and `init` do not read it).
  Anchor-only keys (`x-common: &c [...]`) count as unknown — define the
  anchor at its first use inside a section and reuse it
  (`deps: {web: &core [db]}` then `signature: {web: *core}`, or
  `fileRules: [&b {...}, {<<: *b, name: x}]`). A second YAML document after
  `---` is rejected for the same reason (only the first was read), at its
  `---` line; merge the documents. An empty trailing document is fine. A key
  added by a newer gartograph fails the same way in an older one — `version`
  is accepted but not read.

```yaml
fileRules:
  - name: no-testdeps-in-prod       # production files may not import test helpers
    from: "!*_test.go"              # files NOT matching the glob violate
    to: testhelpers                 # a component
    reason: "test helpers must not leak into production code"

stability: true                     # deps must point toward more stable components
limits:                             # size caps, not direction
  - {component: web, maxOut: 4}     # web may depend on at most 4 components
  - {component: db, maxIn: 2}       # at most 2 components may depend on db
exclude: [gen/**, testdata/**]      # these packages are never harvested
```

**External/vendor rules.** Component patterns also match the full import
paths of external packages harvested with `--deps`, so `deps`/`deny` can
gate third-party modules:

```yaml
components:
  store: ["internal/store/**"]
  aws:   ["github.com/aws/**"]     # matches external vertices under --deps
deps:
  store: ["core", "aws"]           # only the store layer may import AWS
```

Run `rules --deps` so external vertices exist. A component pattern matching
zero packages is reported in `unmatchedComponents` — the signal that an
external pattern ran without `--deps` (or the pattern is stale). External
packages matching no component are reported separately as
`unmappedExternal`.

**go.work workspaces.** When a harvest holds packages from two or more
workspace modules (`use ./a` and `use ./b`, run with `--dir a`, or from the
workspace root with `--pattern ./a/... --pattern ./b/...`), component,
`exclude`, and `fileRules` patterns are relative to the module each package or
file belongs to: `util` matches `example.com/b/util` as well as
`example.com/a/util`, and `impact --dir a --files ../b/util/util.go` resolves to
`example.com/b/util`. Packages of the other workspace modules are internal —
`rules` checks imports into them, `mapping` and `metrics` count them as
mapped, `unmapped`, or `orphans` rather than `unmappedExternal`, and `init`
scaffolds them, giving one component to a path that two modules share. Only
`--deps` dependencies match by full import path, so name a sibling module's
package by its module-relative path (`util`), not `example.com/b/util`.

**Baseline.** Adopting rules on an existing repo: record today's violations
once, then only new violations fail `--strict`. The same flags work on
`cycles` and `dead` — each kind carries its own baseline file kind, so a
file can't silently cross-apply.

```bash
gartograph rules  --write-baseline .gartograph-baseline.json
gartograph rules  --baseline .gartograph-baseline.json --strict
gartograph cycles --level symbol --write-baseline .cycles-baseline.json
gartograph dead   --baseline .dead-baseline.json --strict
```

Baselined violations are reported under `baselined`; entries that stop
occurring come back as `staleBaseline` — regenerate when they pile up.
SARIF output and `--strict` see only fresh violations.
Entries match on what they name, never on line numbers or the checkout path
(a `fileRules` violation matches by rule, import edge, and file name),
so a baseline committed from one machine still matches in CI.
`--write-baseline` writes each `position.file` relative to the module root
(the directory of `go.mod`, `/`-separated), so a committed baseline carries
no path of the machine that wrote it. A file outside the module root — the
standard library (fields of `type T time.Time` are declared there), a
dependency, another go.work module — keeps only its file name. Baselines
written with absolute paths by earlier versions still match, and
`staleBaseline` returns entries as the file stores them.

Patterns: exact match, `x/**` recursive prefix, `*` segment glob. Packages
matching no component are reported as `unmapped` — a mapping gap is "rules
don't know this area", not "no rules apply".
Loading the rules file rejects any other syntax in components, `exclude`, and
`fileRules.from` (exit 2): `?`, `[...]`, `{...}`, `\`, more than one `*` in a
segment, `**` anywhere but a trailing `/**`, a `*` before that `/**`, and
empty segments — such a pattern could never match, so a rule built on it
would pass silently.

`rules`, `cycles`, and `dead` all accept `--format sarif` for CI code
scanning — cycles report as `dependency-cycle` errors, unreachable symbols
as `unreachable-symbol` warnings (a fact, not a deletion verdict).
Rule violations report as `layer-<rule>` errors, and every rule a result can
name (`layer-stability` and `layer-limit` included) is in
`tool.driver.rules`. A `limits` violation is a component-level fact with no
vertex: its message and only logical location name the component (no
`kind` — a component is neither a SARIF module nor a namespace), and the
text report prints it as `violation[limit:maxOut]: component web`.
SARIF logs carry results only — `limitations` (what the harvest could not
see, including pattern errors) are in the text and JSON reports, so read one
of those alongside the SARIF upload. Each `artifactLocation.uri` is the file's path relative to the module root,
percent-encoded per segment (RFC 3986), with `"uriBaseId": "%SRCROOT%"`;
`run.originalUriBaseIds` describes `%SRCROOT%` without an absolute path, so
an uploaded log carries no local path. A result whose file is not under the
module root has no `physicalLocation` and says so in its message.
`startColumn` counts UTF-16 code units (the SARIF default); when
the source file cannot be read, as with a saved document on another machine, it
stays the byte column of the graph document. GitHub
code scanning reads relative URIs against the repository root, so when
`go.mod` sits in a subdirectory, prefix the URIs before uploading:

```bash
gartograph rules --dir svc --format sarif |
  jq '(.runs[].results[].locations[].physicalLocation | select(. != null)
       | .artifactLocation | select(.uriBaseId == "%SRCROOT%") | .uri) |= "svc/" + .' > rules.sarif
```

## Security

gartograph starts two external programs: the `go` command, through
`golang.org/x/tools/go/packages`, to load packages for every harvest, and as
`go env` in `unused-deps` (`go env GOWORK` in the analyzed directory, `go env
GOMODCACHE` in the system temporary directory); and `git`, only for:

- `impact --since`: `git diff`, and `git config` to explain a failure in a
  partial clone;
- `impact --base/--head` (and the MCP `base`/`head` arguments): `git rev-parse`,
  `git ls-tree`, `git cat-file --batch`, `git ls-files`, and `git config`;
- the `revision` of a traversal document (`reach`, `impact --format
  language-traversal`) without `--revision` or `--graph`: `git ls-files`,
  `git status`, `git rev-parse`.

It runs the first `git` on `PATH`. A git command that runs longer than 5
minutes, a `go env` longer than 1 minute, or a package load longer than 15
minutes is stopped (SIGTERM first, then killed), and the output of `git`,
`go env` and `go list` (128 MiB) is capped; both are errors, never a partial
answer. The `go list` cap and the package load limit each cover the whole load,
not one command. `go/packages` reads `go list` itself and offers no cap, so
gartograph first runs the same `go list` queries only to measure their output.
`GOPACKAGESDRIVER` is always `off`: a driver from the environment or `PATH` is not run.

Every one of those git calls keeps the analyzed repository's git configuration
from running commands:

- Right before the call, gartograph lists the filter drivers git sees
  (`git config -z --includes --get-regexp '^filter\..*\.(clean|smudge|process)$'`,
  which covers the repository, your own and the system configuration) and
  overrides each with empty `clean`, `smudge`, and `process` commands and
  `required=false`, so git runs none of them. This holds for drivers named in
  `.gitattributes` and in `.git/info/attributes`.
- It turns off `core.fsmonitor`, the untracked cache, `log.showSignature`, and
  optional locks (`GIT_OPTIONAL_LOCKS=0`); `git diff` also gets
  `--no-ext-diff --no-textconv` and `diff.autoRefreshIndex=false` — refreshing
  the index would write it and run the `post-index-change` hook.
- It never starts git inside a submodule: `git diff` gets
  `--ignore-submodules=dirty`, and `git status` does not run at all when the
  index has a submodule (`--ignore-submodules=all` otherwise).
- It lets git fetch nothing (`GIT_NO_LAZY_FETCH=1`, an empty
  `GIT_ALLOW_PROTOCOL`, and `-c protocol.allow=never`). In a partial clone, git otherwise starts `git fetch`
  for an object a call needs but the clone lacks, and that fetch runs the
  transport commands the repository configures (`remote.<name>.uploadpack`,
  `core.sshCommand`, credential helpers). The empty protocol list stops every
  transport, also on git older than 2.44, which ignores `GIT_NO_LAZY_FETCH`.
- It drops every inherited `GIT_*` environment variable. `GIT_DIR`,
  `GIT_WORK_TREE`, and `GIT_INDEX_FILE`, which git sets for hooks, would
  otherwise win over `--dir` and answer from another repository or index. This
  also drops configuration passed through `GIT_CONFIG_COUNT`,
  `GIT_CONFIG_PARAMETERS`, or `GIT_CONFIG_GLOBAL`: put a needed
  `safe.directory` in your own git configuration file.
- `impact --base/--head` refuses a git configuration whose `include` or
  `includeIf` path is standard input, a device, or a pipe: it would swallow the
  object IDs gartograph sends to `git cat-file --batch`.
- When the drivers cannot be listed, or a driver name contains `=` or a control
  character (git's `-c` splits at the first `=`, so such a driver cannot be
  overridden), no other git command runs: `impact --since` exits 2 with the
  cause and points to `--files`, and `impact --base/--head` exits 2; a traversal document omits `revision` (with a
  `revision-unverified:` limitation for the driver name).

What this changes:

- A file that a filter normalizes (git-lfs and the like) is compared as raw
  content. When git's stat cache is stale for it, it counts as changed:
  `impact --since` lists it, and a traversal document records no `revision`
  instead of claiming a clean `HEAD` it could not verify.
- `impact --since` lists a file whose timestamps changed even when its content
  did not, since git no longer re-reads it. In a checkout you trust, run
  `git status` first to refresh git's stat cache.
- Submodules: `impact --since` still lists a submodule checked out at a commit
  other than the recorded one, but not uncommitted changes inside it. A work
  tree with submodules gets no automatic `revision` and a
  `revision-unverified:` limitation; pass `--revision` to record one.
- Partial clones: a call that needs an object the clone lacks fails instead of
  fetching it. When the trees of the `--since` revision are not local (a
  treeless clone, `--filter=tree:0`), `impact --since` exits 2 with git's error
  and a partial-clone hint; when `HEAD`'s tree is missing, a traversal document
  records no `revision`. A blobless clone (`--filter=blob:none`) keeps every
  tree and works as before. In a checkout you trust, run the same `git diff`
  once to fetch what is missing, or pass `--files`.

The rest of the git configuration applies as usual, and `--files` needs no git
at all.

The `go` command runs with gartograph's own environment plus `GOOS`/`GOARCH`
from `--goos`/`--goarch`, and with `GOTOOLCHAIN=local` when the `GOTOOLCHAIN`
environment variable is unset or empty. A `go` or `toolchain` line in the
analyzed `go.mod` or `go.work` therefore cannot make it download and run another
Go toolchain:

- A repository that needs a newer Go than the installed one fails with exit
  code 2 and the go command's `requires go >= …` message, followed by the way
  out: install that Go release, or, for a repository you trust, rerun with
  `GOTOOLCHAIN=auto`.
- A `toolchain` line newer than the installed Go no longer switches toolchains;
  the installed Go loads the packages.
- A `GOTOOLCHAIN` set in the environment (`auto`, `local`, `go1.N.M`, …) is
  passed through unchanged. A value saved with `go env -w GOTOOLCHAIN=…` does
  not apply: the environment variable gartograph sets takes precedence over it,
  and gartograph does not run `go env` to read it. (`unused-deps` does run
  `go env GOWORK` in the analyzed directory, under the same
  `GOTOOLCHAIN=local` default.)

Module downloads are unchanged: the go command still fetches the modules the
analyzed `go.mod` requires that are missing from the module cache, through
`GOPROXY`, and checks them against `go.sum`. Set `GOPROXY=off` to keep a harvest
offline.

Files named by an argument or by the analyzed project — `--graph`,
`--baseline`, `--wrappers`, `--roots-from FILE`, the documents of `diff`,
`go.mod` — must be regular files, or symlinks to one. A device, a named pipe, or
shell process substitution (`--graph <(…)`) is an error instead of an endless
read; write a temporary file first, or use `--roots-from -` for standard input.
Graph documents are read up to 512 MiB and the others up to 16 MiB. `bridges`
does not read a `.go` link that leads outside the project, a non-regular file,
or a file over 16 MiB; it counts them in `unparsed-sources:`.

Apart from the 15-minute limit on package loading, a harvest has no overall time
or memory budget. Declarations that each use the
previous one twice — nested aliases (`type A1 = struct{ a, b A0 }`,
`type F1 = func(F0, F0)`) and union constraints
(`type U1 interface{ U0 | U0 }`) — no longer make gartograph's own spelling
work, memory, or output grow exponentially: it memoizes each type's spelling
length, caps each spelling at 64 KiB (a type, a method signature, a whole
union element, or an anonymous interface's name; see
[Graph document](#graph-document)), expands each interface term of a union
once, and visits each type once when it filters anonymous interfaces. Type
checking (`go/types`) itself still takes time exponential in the depth of some
of these chains (union chains, struct alias chains, and named struct chains
such as `type S1 struct{ a, b S0 }`). A document still grows with the number
of declarations, fields, and methods: each entry holds up to 64 KiB of spelling
besides its field or method name, and nothing bounds the document as a whole —
that would need a document-wide spelling budget, which gartograph does not
have. Run gartograph on an untrusted repository under an external limit: a
timeout, `ulimit`, or a container.

## Output contract (for agents)

- Deterministic JSON: sorted keys, sorted arrays — same input, same bytes.
- `query` reports `depth`, `truncated`, and every edge kind between
  neighbors (`edges: ["call", "implements"]`). It preserves the source graph's
  observed `limitations` in CLI and MCP responses, including queries with no
  neighbors; the optional field is omitted when there are no limitations.
  Traversal stops once all reachable neighbors have been visited, even when
  the requested depth is very large.
- `dead` reports `state` + `reason` + `exported` per finding and always
  includes the `roots` it used — reachability depends on them. `exported`
  is the triage axis: an unexported unreachable symbol is confined to the
  repo, while an exported one may have external callers, reflection, or
  plugin use — classify on the fact, the tool does not grade confidence.
- Public-API retention is off by default, on purpose. `dead` starts from
  program entry points (`main`, `init`, package initializers, keep markers,
  directive roots, and test entry points with `--tests`); `--retain-public`
  (MCP `retainPublic: true`) adds every exported symbol as a root. A call
  across Go packages needs an exported name, so in an application module
  most exported symbols serve other packages of the same module, not outside
  callers: rooting them by default would hide the unused ones, and the
  `exported` fact is there to triage them instead. Go also has no file that
  declares a module's public API the way a Dart package's
  `lib/<package>.dart` does (which is why dartograph retains public API by
  default); the public surface is every exported name of every package
  another module can import.
  - If other modules import yours — a library, including one that also ships
    a `main` package — run `dead --retain-public`. What it still reports is
    code that no exported symbol or entry point reaches. It roots exported
    symbols of every package, `internal/` and `main` included (nested
    modules can import `internal/`, and a plugin's host looks up `main`
    symbols by name), so it leans toward "alive".
  - Do not wait for the `(use --retain-public)` limitation. It appears only
    when the harvest has vertices but no symbol root at all, or a `main`
    package has no `func main`; a library with an `init` function, a package-level variable
    whose initializer calls a function, a keep marker, a directive root, or
    `--tests` gets the whole unused exported API reported without the hint.
  - To keep a few entry points rather than the whole exported surface, use
    `--root ID` or a keep marker. For a package imported only by code the same
    harvest sees (its own module, or a `go.work` workspace analyzed together),
    leave `--retain-public` off: those unreachable exported symbols really
    have no caller.
- `dead` also reports struct fields (`kind: "field"`) — a field with no
  named access (`x.F`, `T{F: v}`, positional literal, promotion path,
  `==`) is unreachable. Reflection, serialization, and whole-struct copies
  are invisible — the report carries that limitation when fields appear.
  A type defined from another struct type (`type T2 T1`, or `type H G[int]`
  from a generic instance) shares that struct's field declarations: each
  type has its own field vertex (at the same line), and a named access
  through either type references both vertices (for `type H G[int]`, an
  access through `H` or through `G[int]` in `H`'s own package; `G[int]` in
  another package, or another instance such as `G[string]`, references
  `G`'s vertex only), since the line cannot go while one of them is read.
  The edge to the vertex of the type the code did not go through carries
  `shared: true` — so does every edge from a read through a type declared
  inside a function, which has no vertex of its own. `dead` counts the
  fields kept only by such edges (`N fields count as reachable only because
  another type that shares their declaration … uses them; no reachable code
  names them through their own type`), and `dead --explain` marks such a
  step `(shared declaration: …)` — a fact about that step only; another
  path may read the field through its own type. A keep marker on a shared
  declaration roots every vertex of it.
  An embedded field through which its struct implements an interface (a
  method promoted from it is the implementation, as with a gRPC
  `Unimplemented…Server` embedded by value or a `transform.NopResetter`) is
  referenced by the struct type itself, so it stays alive while the struct
  is reachable: calls through the interface name no field, yet removing the
  field breaks the implementation. The interfaces are the module's named
  ones, those `satisfies` knows (named interfaces of imported packages,
  `error`, anonymous interfaces in dependency source), and module interfaces
  with no package-scope name (assertion literals, interfaces declared in a
  function, unnamed constraints) where a method is called through them; an
  unnamed module interface used only in a conversion or a comma-ok assertion
  does not count. A struct that is never used as that interface leaves the
  field unused, so `dead` counts the fields kept only this way in a
  limitation (`N embedded fields count as reachable only because …`), and
  `dead --explain` marks the struct → field step `(interface promotion: …)`.
  A field finding keeps the vertex's `tagKeys`, and the report counts
  unreachable exported fields that carry struct tags in a limitation
  (encoders such as `encoding/json` skip unexported fields). Tagged fields
  stay reported and still fail `--strict`; the keys say the field may be
  part of a wire format (`json`, `yaml`, `db`, …) read through reflection.
- A finding declared in a generated file (`// Code generated ... DO NOT
  EDIT.`, including cgo's `_Cgo_*`/`_cgo_*` infrastructure in the build
  cache) carries `generated: true` (text: `(generated)`), and the report
  counts such findings (those left after `--baseline`) in a limitation.
  They stay reported and still fail `--strict` — marked, never hidden;
  filter on the fact or baseline them.
- `//deadcode:keep` and `//gartograph:keep` on a declaration (function,
  method, var, const, type, or struct field) mark it as a retention root
  in `roots` — the keep intent lives next to the declaration, not in a
  CLI flag. The marker must be the first token of its comment line
  (`//deadcode:keep` or `// deadcode:keep <reason>`); put it on the doc
  comment above the declaration or on a field line inside a struct —
  a trailing comment after a `func` body does not attach to it.
- Compiler directives that call code from outside the graph are roots too:
  a cgo `//export Name` function and a `//go:wasmexport name` function (the
  export name may differ from the function name). A `//go:linkname local
  importpath.name` pair whose two sides are both package-level module
  symbols is tied by one candidate `references` edge, from the bodyless
  declaration to the body the linker supplies (the body does not depend on the
  declaration), and the side with a function body becomes a root (RTA stops at
  the bodyless declaration). A one-argument `//go:linkname name` or a function body
  pushed to a name outside the module is a root as well. Only directives
  that cannot be tied to a package-level module symbol (method targets,
  unknown names) are counted in `limitations`.
- Module functions and variables that a Go assembly file (`.s`) of a harvested
  package names are kept alive too: no Go code shows that use. An assembly file
  that cannot be read is counted in `limitations`, and so are assembly calls and
  jumps whose target is not one symbol: a register, memory (`CALL (R0)`), or an
  unknown name. A macro defined in the file, or in a header it includes from the
  package (the package directory first, even for a name the toolchain also has),
  is expanded where it is used, so a macro nobody uses keeps nothing alive; one
  that cannot be expanded, and a header that cannot be read or that includes itself
  without end, are counted the same
  way. The file is read from top to bottom as the assembler does: a macro applies
  from its `#define` to its `#undef`, a header is read where it is included, and
  both branches of an `#ifdef` whose flag the file does not decide are kept. Names follow the assembler's rules (`·` and `∕` are letters, an empty macro
  argument leaves the parameter name in place), and string literals name nothing.
- `limitations` is counted per run (omitted external imports/references,
  `reflect` use, unresolved `//go:linkname`, packages without type info) — absent
  means nothing to report, not a boilerplate warning. Omitted references count
  once per source vertex, edge kind, and site: a call is both a `call` and a
  `references` fact, and `var a, b = …` attributes its whole initializer to
  each name, so it counts once per name. References to module symbols that
  have no vertex in the document (functions, methods, variables, constants,
  and fields at type level; packages outside `--pattern` or matched by
  `exclude`) are counted apart from references to symbols outside the module.
- Pattern errors are counted, not dropped. A typo'd `--pattern`
  (`./interal/...`), a missing directory, an import path no module provides,
  a `--dir` outside any module, a missing `replace` target, or an unreadable
  subdirectory makes go list return an error entry for the pattern, alongside
  any packages the pattern did match. The graph document and the text and
  JSON reports of every harvesting command carry `N package patterns reported
  errors from go list (first: …)`, followed by `no packages were loaded, so
  nothing was harvested — check --pattern and --dir` when nothing else was
  loaded, or `packages they could not resolve were not analyzed` when other
  packages were. A harvest whose patterns matched no package at all (a
  directory without Go files) reports `no packages matched the patterns (…)`.
  Exit codes do not change — limitations never count toward `--strict`, so
  `cycles --strict` and `dead --strict` still pass on an empty graph, now with
  the reason in `limitations`, and `dead` drops the `(use --retain-public)`
  hint when there are no vertices. Commands that already refused an empty
  harvest name the pattern error instead of guessing: `unused-deps` (exit 2;
  it needs the module's go.mod and imports), `dead --algo rta` (exit 2; no
  function to start from), `init` (exit 2, with the limitations; on success
  it prints them to stderr after writing the file), and
  `query`/`impact`/`path`/`shared` (`vertex not found`, exit 2, with the
  limitations; the MCP tools add the same hint). isthmus documents keep their
  prefixes: `schema` counts the error in `unparsed-sources:`, `routes` in
  `route-coverage:` and `route-call-coverage:` (a `routes` run that scans no
  package of the module says so under the same prefixes); `reach` and `impact
  --format language-traversal` carry the graph limitation. With `--deps`, the
  error no longer becomes a vertex without a name.
- No delete verdicts. `unreachable` is a graph fact ("not reachable from
  retention roots"), never "safe to delete".
- Methods implementing interfaces declared outside the module (`error`,
  `fmt.Stringer`, `flag.Value`, `encoding.TextUnmarshaler`, …) carry
  `satisfies` and `receiver` in the symbol graph. Their callers live in
  the standard library or a dependency, so `dead` counts such a method as
  reachable whenever its receiver type is reachable. A reported method
  keeps its `satisfies` list as a triage fact, and `dead --explain` marks
  the receiver → method hop as `(external dispatch: …)` because no graph
  edge backs it. The rule applies to `dead` only — `shared`, `path`, and
  `impact` follow dependency edges. Anonymous interfaces in dependency
  source (`errors.Is/As/Unwrap`'s `interface{ Unwrap() error }`, function-
  local interface types, interface-literal parameters, package-scope
  aliases) count too, named by their method set without parameter names
  (`interface{Unwrap() error}`). Documents harvested this way carry
  `anonymousDispatch: true`; older saved documents get a re-harvest
  limitation instead. Dispatch through reflection or generic interfaces is
  still invisible and the report says so.
- Optional fields are omitted when empty (`omitempty`).
- Text output (`--format text` reports, `diff`, `metrics`, `mapping`,
  `unused-deps`, `dead --explain`) escapes control characters in IDs, paths,
  reasons, and limitations — C0/C1, DEL, U+2028/U+2029, and invalid UTF-8 —
  as `\xNN`/`\uNNNN`, so a crafted file name, rule `reason`, or saved
  document cannot start a new output line (a GitHub Actions `::` workflow
  command) or send terminal escape sequences. The two command forms the
  Actions runner reads within a line are escaped the same way: a leading
  `::` after any whitespace (NBSP included) becomes `\x3a:`, and every `##[`
  becomes `\x23#[`. Other strings print unchanged; JSON and SARIF keep the
  original strings, JSON-escaped.
- Error messages on stderr follow the same rule, line by line: the first line
  is `error: …` and every further line of the message (a YAML error list, the
  go command's `errors parsing go.mod:` lines, or a newline inside an
  argument) is indented by two spaces. Each line is escaped like text output,
  and the indent does not shield a `::` from neutralization, so a path, ID,
  flag name, or value from a saved document or the go command cannot forge a
  workflow command or an `error:` line (`error: reading nope` then
  `  \x3a:error::x: …`). Flag parse errors (`flag provided but not defined:
  -…`) use the same rule; the flag list printed after them is unchanged.

## Graph document

`version: 2`, `tool: "gartograph"`, `level`, `root` (filesystem dir),
`module` (module path), `roots` (harvested retention roots: `main` and
`main` package vertices, `init`, package initializers `pkg/path._`,
declarations marked `//deadcode:keep` or `//gartograph:keep`, cgo `//export`
and `//go:wasmexport` functions, `//go:linkname` bodies the linker can call
from outside or bind a bodyless declaration to, plus
`Test*`/`Benchmark*`/`Example*`/`Fuzz*` entry points under `--tests`),
`vertices`, `edges`, `limitations`, `moduleLocalDispatch: true` when
interface calls through module interfaces with no package-scope name
(assertions like `x.(interface{ M() })`, type switch cases, interfaces declared
in a function, unnamed generic constraints) fan out to their implementers
(symbol-level harvests; older documents lack it and `dead` suggests
re-harvesting), `anonymousDispatch: true` when
method `satisfies` facts include anonymous interfaces from dependency
source (symbol-level harvests; older documents lack it), and
`interfaceMethodSets: true` when interface type vertices carry `methods`
(the full method set, embeddings included, as sorted `Name(params) results`
entries — without the marker an absent list means "not harvested", with it
"no methods"). Types in `fields` and `methods` are canonical — aliases
resolved, `byte`→`uint8`, type parameters by position (`P0`…) — so a
spelling-only refactor (`interface{}`→`any`, renaming `T`→`E`) is not a
breaking change. Constraint interfaces also carry `typeSet` — the effective
type elements (an intersection), with embedded constraints (unexported ones
included) and interface union terms flattened, union terms sorted,
`comparable` kept as an entry (marker `interfaceTypeSets: true`). `diff`
reports an exported constraint whose type set changed (narrowing breaks
instantiations, widening can break generic code relying on the allowed
operations); an empty set renders as `any`. Equivalent rewrites of a
multi-element intersection may still be reported.

`moduleDir` is the directory of `module`'s `go.mod`, and package vertices
outside the main modules (`--deps` dependencies, nested modules) carry
`external: true`. A go.work harvest with packages from two or more workspace
modules also carries `workspaceModules` (each module's `path` and `dir`, sorted
by path) and `module` on package vertices of the workspace modules other than
the document's `module`; rules, `mapping`, `metrics`, `init`, and
`impact --files` read patterns and files against each package's own module
with them. Documents without `workspaceModules` — single-module harvests and
workspace documents saved by earlier versions — are read against `module`
alone, so re-harvest an old workspace document.

A canonical spelling — one type, one method signature, one union element with
all its terms, or the name of an anonymous interface — is capped at 64 KiB
(65536 bytes). Real code stays far below it (the longest spelling in x/tools,
pgx, the Kubernetes modules we measured, and this repository is under 400
bytes), but declarations that each use the previous one twice double a
spelling at every level (`type A1 = struct{ a, b A0 }`,
`type A2 = struct{ a, b A1 }`, …). Past the cap, a `fields`, `methods`,
`typeSet`, `promoted`, `methodSet`, `pointeeMethods`, `satisfies`, or `signature` entry spells it as its first 256 bytes, `…sha256:`,
and a hex SHA-256 of its structure: equal types still give equal entries and
different types different ones, so `diff` compares them as before. Field names
(`name:`) and method names stay in front. A union element and an anonymous
interface's name are abbreviated as a whole once their terms or methods
together pass the cap, even when each one alone is under it. A `limitations`
entry counts the entries that carry an abbreviation, and
`--type-edges members` treats an abbreviated field type as naming any type,
since the rest may lie past the prefix.

Five document markers tell "harvested, and absent" from "an older document that
did not record it":

- `apiShapes: true`: type vertices carry `struct` (an empty struct has no
  `fields` to show it), `embedded` (which `fields` are embedded), and
  `promoted` (the exported fields and methods its embedded fields promote;
  `(*) ` marks a method only `*T` has), every type other than an interface
  carries `methodSet` (its exported methods, declared or promoted, in the same
  form), methods carry `pointerReceiver`, and
  declarations carry `signature`, their canonical type without parameter names.
  `diff` uses them to report `func F(int)` → `func F(string)`, an unembedded
  field (`struct{ Base }` → `struct{ Base Base }`), exported methods and
  promoted fields a type lost (`struct{ error }` → `struct{}`, or an embedded
  method hidden by one declared on `*T`; an embedded method replaced by the same
  declared one is compatible, at type level too), a value
  receiver that became a pointer receiver, and changes of an empty struct as
  breaking. Inside a type's text, an embedded field of an unnamed
  struct is marked `(embedded) ` and an unexported field with its package,
  `(package m/p) x int`, since the same name in two packages is two fields. When only one of the two documents has the marker, `diff`
  says in a note what it could not compare.
- `aliasShapes: true`: an alias vertex carries `alias: true` and the shape of the
  type it names (`struct` with its `fields`, `interface` with its `methods` and
  `typeSet`, or `underlying`, such as `[]int`), and a pointer to a named struct
  (`type T = *inner`) carries `underlying: "*struct"` and the fields selectable
  through it in `promoted`. With `type T = inner`, an unexported `inner` that loses
  an exported field or turns from a struct into an interface breaks users of `T`,
  and `diff` reports it. When only one document has the marker, `diff` compares the
  vertices whose shape both documents recorded (documents without the marker may
  still record an alias of an interface), leaves the others out, and says so in a note.
- `pointeeShapes: true`: a vertex whose type is a pointer carries `pointee` when its
  text does not say what it points to: the pointer behind an alias (`type T = inner`
  with `type inner *struct{ X int }`) or the methods and type elements of a named
  interface it points to. `diff` treats its absence in an older document as unknown.
  A defined pointer type (`type T *elem`, or an alias of one) also carries
  `pointeeMethods`, the methods callable as `(*t).M()` in the form of `methodSet`;
  it is `[]` when there are none, so its absence means the document did not record it.
- `fieldTypeRefs: true`: field vertices carry `typeRefs`, the module types their
  declaration names, including the symbols an array length uses
  (`[len(Row{})]byte`). `--type-edges members` follows these; for an older document
  it infers them from the text of `fields` and says so in a
  `field-types-inferred:` limitation.
- `comparability: true`: an exported type vertex whose values cannot be compared
  with `==` (a slice, map or function somewhere in it, unexported fields included)
  carries `notComparable: true`; for a generic type that means for every type
  argument its constraints allow. When it depends on the arguments,
  `comparableArgs` lists the type parameters (0-based) whose arguments must be
  comparable: `struct{ x T }` lists `T`, `struct{ x *T }` does not. `diff` reports a
  type that stops being comparable, or that needs another argument to be, as
  breaking. When only one document has the marker, or the type parameters
  themselves changed, it says so in a note.
- `packageOwnership: true`: `external` is complete, so rules match an external
  nested module by its full import path even when that path starts with the
  document's `module`.

`dispatchEvidence: true` (symbol-level harvests) marks documents whose edges
carry `candidate: true` when no site of the relation is compiler-resolved: every
site is an interface-dispatch (CHA) fan-out to a possible implementation, or a
`//go:linkname` binding from a bodyless declaration to the body the linker
supplies (one direction only — the body does not depend on the declaration), or
a type that only may implement the interface (a generic type whose match depends
on its type arguments). A
relation with at least one compiler-resolved site stays unmarked. Traversal
documents grade evidence from it; older saved documents lack the marker and are
not graded.

Edges carry `positions` — every source site where the relation holds
(import decls for `import`, call expressions for `call`, and so on). A
selector (`x.Name`, a qualified `pkg.Type`) is one site, at its start.
Relations without a single site (`contains`, `implements`, module edges)
omit it. `dead --algo rta` swaps the harvested CHA edges for SSA-based
rapid type analysis — narrower, source-only, and it under-approximates:
the report says so in `limitations`.

Vertex IDs: `pkg/path` for packages, `pkg/path.Name` for package-level
symbols, `pkg/path.(Recv).Name` for methods. Each package has at most one
package-initialization root vertex `pkg/path._` (kind `var`, positioned at a
hand-written contributing declaration when there is one, so it is
`generated` only if all contributions are), like `init`, created only when
the contributing declarations reference module symbols (an iota-skipping
`const ( _ = iota )` creates none); documents carry `initializerRoots: true`,
and `dead` on an older saved document suggests re-harvesting. It references
what blank `var _`/`const _` declarations use (`var _ I = (*T)(nil)` uses
`T` and `I`) and what named variable initializers that execute a call use
(`var registered = register()` runs `register` at init even if `registered`
is never read). Initializers without a call (a table of function values,
conversions, builtins, function-literal bodies) stay behind their variable;
an initializer expression that does execute a call is attached as a whole
(function values and literal bodies in the same expression included — an
over-approximation toward "alive"). `dead --algo rta` roots every loaded
package's synthetic initializer for the same reason. A package path with a dot (`example.com/m/x.y`, or the
`--tests` main package `x.test`) can equal a symbol ID (`y` or `test` in
`example.com/m/x`); only such colliding symbol IDs get a `#symbol` suffix
(`example.com/m/x.y#symbol`) — `#` cannot appear in an import path, so the
package keeps its plain path and every other ID is unchanged. The suffix
depends on which packages are harvested (a sibling `x.y/` directory, `--tests`,
`--deps`, `exclude`), so `diff` and baselines pair `ID` with `ID#symbol` as
the same symbol.
`dead --algo rta --explain` may route through `pkgpath#init`, the synthetic
package initializer (not a graph vertex). Vertex `kind`:
`module`/`package`/`type`/`func`/`method`/`var`/`const`. Vertices carry
`generated: true` when they come from files marked
`// Code generated ... DO NOT EDIT.` — marked, never hidden. Type vertices
also carry `interface: true` or `fields` (declared `"name:Type"` list) so
`diff` can classify interface method additions and struct-field contract
breaks as breaking. Field vertices with a struct tag carry `tagKeys`, the
sorted keys `reflect.StructTag.Lookup` finds (`json:"a" yaml:"b"`
→ `["json", "yaml"]`; a key whose value is exactly `-` is left out). Tags
are only readable through reflection, so the keys record an access path
(encoders, ORMs, validators) the graph cannot see. Method vertices implementing interfaces declared
outside the module carry `satisfies` (sorted interface names) and
`receiver` (the receiver type vertex ID). Named interfaces module code
cannot name (unexported like `context.stringer`, or under an `internal/`
path) are listed only when no other interface (exported named, `error`, or
an anonymous method set) explains the method — the list stays non-empty,
so reachability is unchanged.
Edge `kind`:
`import`/`contains`/`embeds`/`implements`/`references`/`call`/`signature`
(signature = type references inside declaration signatures; a dependency
edge, unlike `contains` which is ownership). A `references` edge with
`shared: true` comes only from code that named the same field declaration
through another type (`type T2 T1`, `type H G[int]`); a site through the
field's own type drops the mark. At symbol level a struct type
also `references` its own embedded field, with no position, when a method
promoted through that field implements an interface method for the type (in
a multi-level promotion each struct on the path references its own embedded
field); fields have no outgoing edges, so these edges never form a cycle.

Interface calls get CHA fan-out: an edge to the interface method *and* to
every known implementation — over-approximation errs toward "alive" so
`dead` never reports reachable code.

## Architecture

```
go/packages ──> source ──> graph.Document ──> analysis ──> export ──> cli
                (harvest)   (pure domain)      (queries)     (json/mermaid)
```

- `graph` — pure domain, zero external deps. The artifact.
- `source` — the only package importing `golang.org/x/tools`. Harvests, never judges.
- `analysis` — queries over the document (SCC cycles, neighbors, reachability, rules).
- `config` — `.gartograph.yml` parsing (the only yaml.v3 importer).
- `export` — deterministic JSON, Mermaid, graph file I/O.
- `cli` — commands and the exit-code contract.

## Development

```bash
go test ./...                    # tests
go vet ./...                     # vet
Scripts/coverage.sh              # tests + 90% coverage gate
Scripts/verify-cli-contract.sh   # exit-code contract on a fixture module
```

Dogfooding — this repo's own `.gartograph.yml` encodes the layering:

```bash
go run ./cmd/gartograph rules --strict
go run ./cmd/gartograph cycles --level type --strict
go run ./cmd/gartograph cycles --level symbol --strict
go run ./cmd/gartograph dead
```

## isthmus exchange — `schema` usr and traversal documents

`schema` relation-use facts carry `symbol: {qualifiedName, usr}` where `usr` is
the enclosing declaration's vertex id — the same id `query`/`impact`/`reach`
use (`pkg.Func`, `pkg.(Type).Method` with the pointer stripped and type
parameters dropped, `pkg.init`, `pkg.var`, and `pkg._` for blank package-level
declarations that run at initialization; `#symbol` suffixed ids when a symbol
collides with a package path). The owner is whatever the symbol harvest draws
that site's edges from: functions and methods (closures fold into them), type
declarations (struct column tags attach to the type — a handler that reaches
the row type is taken to depend on its mapped columns), and package variables
(value `i` of `var a, b = x, y` belongs to name `i`). `qualifiedName` is the id
from the last import-path element (`shop.(Handler).GetOrder`). A usr is only
written when it is a symbol vertex of the graph `impact` would harvest with the
same `.gartograph.yml` excludes; facts without one (blank functions, blank
declarations that touch no module symbol, excluded packages, packages without
type information) carry no `symbol` and are counted in the chain-only
`missing-relation-usrs:` limitation.

SQL text is read by a token scanner, not a parser: the name after
`FROM`/`JOIN`/`INTO`/`UPDATE`/`TABLE`/`TRUNCATE` is a relation use, except
where the shared producer rules for SQL text in the isthmus contract
([GRAPH-EXCHANGE](https://github.com/ictechgy/isthmus/blob/main/docs/GRAPH-EXCHANGE.md))
say it is not — `FROM` inside function arguments (`EXTRACT(YEAR FROM
created_at)`, `TRIM`, `SUBSTRING`; a subquery there still counts), an
unqualified name that is a CTE of the same `;`-separated statement (unquoted
names compare case-insensitively, quoted names as written; the rule is
statement-wide, so `WITH users AS (SELECT * FROM users …)` drops the real
`users` its body reads), and the operand of `IS [NOT] DISTINCT FROM`. A
clause word in a relation position (`DO UPDATE SET`, `FROM the …`) ends the
list, and the `FROM` of `GRANT`/`REVOKE` names a grantee, not a relation. A
placeholder where a relation name belongs (`%s`, `{}`, `?`, `$1`, `:name`,
`@name`) is not a relation either, and neither is a name that is only partly
constant (`log_%s`, `"%s"`, `"… FROM events_" + year`; also
`"… FROM users" + where`, since the value may continue the name): the literal becomes one `dynamic` fact,
and the count goes to its own `unjoined-dynamic-relations:` limitation next to
the table-valued function operands. A concatenation is read as one statement with
a gap where each non-constant value goes (`"SELECT " + cols + " FROM users"` names
`users`, `"DELETE FROM " + t` is `dynamic`). Constants declared elsewhere and
joined by name, and `+=`, are not pieced together. Whether a backslash escapes a quote depends on the
database; when the two readings of a literal differ, only the relations common
to both are reported, and a limitation counts such literals.

SQL verbs are ordinary English words, so a string is read as SQL only when it
is an argument of a known database call (through a function value too:
`f := db.Query; f(q)`, or as a named constant: `db.Exec(purge)`) or has the shape of a statement (`SELECT … FROM t`,
`UPDATE t SET`, `INSERT INTO t (`, in either case). Other strings with an SQL
verb (`"failed to update profile"`) emit nothing and are counted in
`skipped-sql-literals:`. Prose that happens to be valid SQL (`"select a profile
from settings"`) is still read; a lowercase `truncate t` outside a database call
is only counted. A database method passed on as a value (`run(db.Query)`) is one
`dynamic` fact, counted in `unjoined-dynamic-relations:`.

Known database calls are those of `database/sql`, sqlx (its package functions
too), pgx (`Conn`, `Tx`, `Batch`, `pgxpool`, `pgconn`), gorm, bun, and ent's
drivers, plus methods of your own interfaces that match a handle's (sqlc's
`DBTX`). gorm methods that take the table from an argument's type (`Find(&users)`,
`Create(&Order{})`) resolve through `TableName()`. A call whose tables
cannot be read from its arguments (a model without `TableName()`, a query builder,
`Preload`, pgx `CopyFrom`, sqlx `LoadFile`) is one `dynamic` fact, so a consumer does
not take an unlisted table for an unused one. gorm chains kept in a variable are not
followed (`q := db.Model(&User{}); q.Count(&n)` adds a `dynamic` fact), and other
database packages are not recognized.

`schema` takes `--tags`, `--goos`, and `--goarch` like the harvest commands, and
counts files that build constraints excluded in `unparsed-sources:`.

`reach` (direction `dependencies`) and `impact --format language-traversal`
(direction `dependents`) write an isthmus
[`language-traversal` v1](https://github.com/ictechgy/isthmus/blob/main/docs/LANGUAGE-TRAVERSAL.md)
document over the same dependency edges as `impact`:

- Roots are positional ids plus `--roots-from FILE|-` (a JSON string array or a
  bridge-facts document, whose `facts[].symbol.usr` are used), deduplicated in
  first-seen order; that order is the meaning of `reached[].roots`.
- One multi-root pass: every symbol reached from a root other than itself, the
  ascending indexes of all roots that reach it (64 at most, then
  `rootsTruncated`), the nearest root's `depth` and a shortest-path `via`
  witness, and the edge kinds of the via hop. Checked against a per-root BFS
  oracle on random graphs.
- `evidence` on every reached symbol is the per-root lower bound: `direct` when
  every root that reaches it does so over compiler-resolved edges only,
  `candidate` when some root needs an interface-dispatch fan-out edge. Calls
  through function values and reflection are not counted, so the document
  carries neither `dispatch` nor `unresolvedCalls` (no completeness claim).
- `--depth` (1–128, default 128) and `--max` (1–100000 reached, default
  100000) cut with `truncationReasons` `depth`/`max-reached`. `rootsTruncated`
  describes the listed symbols only: symbols dropped by `--max` do not set it.
- `project` is the same realpath `schema` writes; `revision` is `--revision` or
  git `HEAD` when the work tree is clean (omitted with `--graph`, and with a
  `revision-unverified:` limitation when a clean tree cannot be checked without
  running the repository's git configuration — a tree with submodules, see
  [Security](#security)); `graphRevision` is the SHA-256 of the graph JSON;
  `--generated-at` fixes the timestamp.
- Ids that are not vertices are listed in `roots` without `symbol`, with a
  `root-not-found:` limitation and truncation reason; the document is written
  and the command exits 64. Usage errors (no roots, control characters,
  out-of-range numbers, a bad `--revision`/`--generated-at` (including the zero time), `--since`/`--files`
  or a non-symbol `--level` with the traversal format) exit 64 with empty
  stdout.

`--format agent` on `reach` and `impact` prints the same traversal as compact
text: a header (roots, reached count, deepest level reached), one line per symbol
with `path:line`, short name, `evidence` and the source line (omitted with
`--graph`, whose source may have changed), nearest first. It lists 20 symbols at
most and counts the rest, names roots that are not vertices, and folds
`limitations` into a count. Exit codes are those of the traversal document.
`reach --format json` is another name for its default document; `impact --format
json` stays the single-root `impact` report, so with several roots or
`--type-edges` use `--format language-traversal` for the full list.

`--type-edges members|all` (default `members`) decides how struct field types
are followed. The symbol harvest draws a struct's field-type references from the
type vertex, so with `all` every method of a shared `Handler` struct reached the
row types behind every field through its receiver (`/api/health` → the `users`
columns), and in reverse a field type spread to every method of its container.
`members` moves each field-declaration edge `T → X` (references/signature, not
from the type-parameter header) to the vertices of the fields whose type names
`X` (`typeRefs`: `a, b *X`, `m map[K]X`, `Box[X]`, `struct{ x X }`; in a document
without `fieldTypeRefs`, the text of `fields`, where a type abbreviated past the
spelling cap counts as naming any `X`), so `T.f → X`: reaching `T` no longer reaches `X`;
code that reads `f` still does. Code that reads a field of an unreached struct
now reaches the field's type, which `all` missed. Both directions stay
one plain graph, so `depth = via depth + 1` and the roots-inclusion rule of the
contract hold. What `members` gives up: a whole struct value handed to
reflection without naming the field (`json.Marshal(h)`, an ORM `Save(&u)`) does
not reach the non-embedded field types (embedding is an `embeds` edge and is
kept; the type itself and its own tags are still reached). When it cut anything
the document says so with a `type-edges-members:` limitation counting the
symbols `all` would add at the same roots and depth; rerun with
`--type-edges all` for the previous over-approximation. Old graph documents
without field lists have nothing to move and traverse as `all`. The plain
`impact` JSON format is unchanged (`--type-edges` there is a usage error).

`isthmus trace` then joins route declarations (`routes`) to handler reach and
handler reach to relation uses by exact usr — route → handler → relation-use →
tables and back.

## isthmus exchange — server routes (`routes`)

`gartograph routes --role server` writes an isthmus bridge-facts http document
(`platform: "go"`, `target: "http"`, `roles: ["server"]`,
`dispatch: "specificity"`, `sourceSets.tests: "excluded"`) with one
`route-decl` per (method, canonical template) a registration serves. Calls are
recognized by type (package path, receiver type, name), not by name:

| Router | Registrations | Prefix composition |
|---|---|---|
| net/http `ServeMux`, `http.Handle`/`HandleFunc` (DefaultServeMux) | `Handle`, `HandleFunc` | `mux.Handle("/api/", http.StripPrefix("/api", inner))` mounts `inner` under `/api` |
| chi v5 (`Mux`, `Router`) | `Get`…`Trace`, `Handle`/`HandleFunc` (`"POST /x"` too), `Method`/`MethodFunc` | `Route`, `Mount` (chi routers; an opaque handler serves `P`, `P/`, `P/*`), `Group`, `With` |
| gin v1 (`RouterGroup`, `IRoutes`, `IRouter`) | `GET`…`OPTIONS`, `Handle`, `Any`, `Match`, `Static*` | `Group` (`joinPaths`: `path.Join` keeping the relative trailing slash) |
| echo v4 (`Echo`, `Group`) | `GET`…`CONNECT`, `Add`, `Any`, `Match`, `Static*`, `File*` | `Group` (string concatenation), `Host` (`narrowed`) |

Router values are followed flow-insensitively through variables, struct fields,
function parameters/results and chi `Route`/`Group` callbacks; a local variable
that is reassigned (`h = http.StripPrefix("/api", h)`) is read through the
assignments that reach each use. A `ServeMux` mounted without `StripPrefix` still
sees the full path, so only its patterns that overlap the outer pattern are
emitted, narrowed to it (`/{**}` under `/v1/` → `/v1/{**}`, `/{v}/list` →
`/v1/list`). When narrowing leaves two handlers on one path, only the one the router
picks by the original patterns is emitted. A registration
whose router cannot be traced to a constructor (a `Register(g *gin.RouterGroup)`
called only from outside the module, or a router that escapes through a call
gartograph does not model) is emitted with `pathAnchor: "base"` and a
`templateSuffixes`-scoped `unresolved-route-prefix:` limitation. A non-constant
path is a `dynamic` fact plus `route-coverage:`; a non-constant method (chi
`Method`, gin/echo `Match`) emits no fact and a `route-coverage:` limitation
scoped to that template. Methods outside the contract (`CONNECT`, `PROPFIND`)
emit nothing: no modeled call can send them.

Pattern semantics were read from the official sources (Go 1.27.1 `net/http`
`pattern.go`/`routing_tree.go`, chi v5.2.5 `tree.go`/`mux.go`, gin v1.10.1
`tree.go`/`routergroup.go`/`utils.go`, echo v4.16.0 `router.go`/`group.go`) and
checked against the real routers (below):

- ServeMux (Go 1.22+): `[METHOD ][HOST]/PATH`; literals compare after
  `url.PathUnescape`; `{x}` is one non-empty segment (not the trailing slash);
  `{x...}` and a trailing `/` match the rest including nothing, so `/a/` →
  `/a/{**}` plus `/a/`; the root `/` → `/{**}` plus `catchAllPrefix` `/`;
  `{$}` is the trailing slash only. A pattern that panics or can never match
  (unclean path with a method) emits nothing. A host pattern is `narrowed`. `go`
  below 1.22 in go.mod, a go.mod `godebug httpmuxgo121=1` or a
  `//go:debug httpmuxgo121=1` switches to the old literal/subtree patterns.
- chi: `{name}`/`{name:regexp}` run to the next tail byte, so `/{name}.json` is
  a partial segment; a regexp is anchored and becomes `paramConstraints`
  (`int` for `[0-9]+`/`\d+`, otherwise `regex` with the pattern); `*` only ends
  a pattern and also matches nothing. A partial parameter followed by a literal
  accepts an empty value, so `/f/{name}.json` also emits `/f/.json` (the
  contract's empty-value variant). Two parameters in one segment are not a
  canonical template (`route-coverage:`).
- gin: `:name` runs to `/` (`/:file.json` is a whole-segment parameter named
  `file.json`) and may follow a literal prefix (`/avatar_:n` → `/avatar_{}`);
  `*name` ends a path after `/` and matches `/x/` too.
- echo: `:name` runs to `/` (`\:` is a literal colon); `*` matches the rest
  including nothing. A parameter node without children takes the rest of the
  path across `/` (`isLeaf` in `Find`): those routes get `trailingSlash:
  "optional"` and a `route-coverage:` limitation scoped to their templates and
  methods. `e.Static("/static", …)` registers `/static*`: `/static`,
  `/static/`, `/static/{**}` plus a `route-coverage:` limitation (prefix of the
  parent) for `/staticX` paths.
- Empty-value variants for whole-segment parameters in the middle of a path
  (chi and gin accept `/users//posts`) are not emitted: they only come from
  unclean paths and would add a `route-decl-without-call` warning per route.
  A variant is dropped when the same router declares that template explicitly.

`trailingSlash`: ServeMux `strict`, except templates ending in `/` (a request
without the slash is redirected with 301) which omit it; chi and echo `strict`,
omitted when the module uses `middleware.StripSlashes`/`RedirectSlashes` or echo
`Add/RemoveTrailingSlash`; gin `optional` (`RedirectTrailingSlash` defaults to
true and answers 301/307 to the other form), `strict` when the engine sets it to
a constant `false`; omitted for `{**}` templates.

Dispatch is `specificity` for all four. ServeMux rejects at registration two
patterns where neither is more specific, so in a running program its tree order
(literal, then single wildcard, then multi wildcard, left to right with
backtracking) is exactly the most specific match; the chi/gin/echo radix trees
also try static before parameters before catch-alls from the left with
backtracking. Known differences from the consumer (false matches at worst, never
a false error): chi tries a regexp before a partial segment; chi, gin and echo
GET routes do not answer HEAD (405/404, checked by request) although the
consumer joins HEAD calls to GET declarations; for OPTIONS only echo answers a
known path (204), chi and gin do not.

`symbol.usr` is the handler's vertex id: a method value (`s.handleX`) or
function; a handler constructor call without handler arguments (`handleX(db)`,
whose returned closure's edges start at that function); the inner handler of a
wrapper with exactly one handler argument (`auth(h)`, `http.TimeoutHandler`);
`http.HandlerFunc(f)`; the `ServeHTTP` method of a module type. A function
literal (or a local variable holding one) is attributed to the enclosing
declaration and counted in `anonymous-route-handlers:`. Handlers outside the
module (static file servers, `promhttp.Handler()`) and excluded packages carry
no symbol and are counted in `missing-route-usrs:`. Imports of routers
gartograph does not harvest (gorilla/mux, httprouter, fiber, chi v1–v4 paths,
echo v3/v5, grpc-gateway, …) add an unscoped `route-coverage:` limitation, so
a zero-fact document never reads as "scanned, none"; so does a run that scans
no package of the module (`--pattern ./docs/...` on a directory without Go
files) without a load error to explain it. The document is
self-checked against the contract (templates, methods, catch-all prefix
originals) before it is written, and a `limitationScopes` entry the consumer
would reject is dropped (the limitation then stays document-wide, the broader
reading); `conformance/` vendors the isthmus `http-template`, `http-dispatch`,
`http-limitation-scope`, `url-compose` and `sql-relations` vectors
(`conformance.lock`), and all 155 producer cases pass (51 for route
declarations, 27 for limitation scopes, 63 for route calls, 14 for SQL
relation names). `dynamicScope` cases are skipped because gartograph does not
emit that field.

`experiments/routes-oracle` (a separate module; `run.sh` fetches chi, gin and
echo from proxy.golang.org) builds synthetic ServeMux/chi/gin/echo servers and
compares the document with each router's own table (`chi.Walk`,
`Engine.Routes()`, echo `Routes()`/`Routers()`, the ServeMux registration index
read by reflection) by executing sample requests: precision and recall are 100%
for all four (19/16, 28/34, 20/24, 19/23 facts/entries).

A module with several servers (separate `main` packages) should emit one
document per server with `--pattern ./cmd/api/...` and `--service NAME`;
otherwise their routes share one scope and collide as `route-decl-conflict`.

## isthmus exchange — client route calls (`routes --role client`)

`gartograph routes --role client [--wrappers http-wrappers.json]` writes an isthmus
bridge-facts http document (`platform: "go"`, `target: "http"`,
`roles: ["client"]`, `sourceSets.tests: "excluded"`) with one `route-call` per
request a call site builds. Calls are recognized by type, not by name:

| Library | Calls | Base URL |
|---|---|---|
| net/http | `http.Get`/`Head`/`Post`/`PostForm`, the same `(*http.Client)` methods, `http.NewRequest(WithContext)` — the fact sits where the request is built, since `client.Do` sends that URL | none: the URL string as written |
| resty v2 | `R()`/`NewRequest()` chains ending in `Get`…`Patch` or `Execute`, clients followed through variables, fields, parameters and results | `SetBaseURL`/`SetHostURL` (trailing `/` trimmed) or a direct `BaseURL`/`HostURL` assignment (not trimmed) |
| declared wrappers | `http-wrappers` v1 entries with `"language": "go"` | the declaration's `pathAnchor` |

URL expressions resolve string constants (folded across packages), `+`,
`fmt.Sprintf` (`%s`/`%v` inline their argument, constant `%d` renders),
locals and unexported package variables assigned once, a local whose every
assignment is empty or starts with `?` (a query tail), `url.URL{Scheme, Host,
Path}` (`Path` is the decoded path, escaped as `EscapedPath` does; a
non-constant `Host` cannot carry a path because `String()` escapes `/`, so the
path stays root without an `authority`), `url.Parse`/`ParseRequestURI`,
`(*url.URL).String`/`JoinPath`/`ResolveReference`/`Parse`, `url.JoinPath`,
`path.Join` and `strings.TrimSuffix`/`TrimRight(x, "/")`. Anything else — fields,
parameters, call results, exported package variables another module could
reassign, variables whose address is taken — is a value: a value that fills a
whole segment is `{}`, a value inside a segment makes the call dynamic with a
`channelPrefix`.

Base joins follow the isthmus `http-wrappers` join styles
([HTTP-WRAPPERS "Go, Rust, Python clients"](https://github.com/ictechgy/isthmus/blob/main/docs/HTTP-WRAPPERS.md)),
read from Go 1.27.1 `net/url` (`resolvePath`, `joinPath`) and `path`, and resty
v2.17.2 `client.go`/`middleware.go` (`parseRequestURL`); tests also compare every
literal case with the real `url.JoinPath`, `ResolveReference` and `path.Join`:

| Join style | API | `/x` after an unknown base | `x` after an unknown base | Literal base |
|---|---|---|---|---|
| `rfc3986` | `ResolveReference`, `(*URL).Parse` | `root` (no authority) | `base`; a `..` climbing into the base or an empty reference is dynamic + `ambiguous-base-join:` | RFC 3986 merge and dot-segment removal; `//host/p` takes that host |
| `go-join-path` | `url.JoinPath`, `(*URL).JoinPath` | `base` | `base`; a `..` climbing into the base is dynamic + `ambiguous-base-join:` | `path.Join` cleaning (`//` collapsed, `..` may leave the base path), the last element's trailing `/` kept |
| `resty-base-url` | resty base URL | `base` | `base` | base (trimmed by `SetBaseURL`) + the path with a leading `/`; `//` and dot segments are sent as written; an absolute URL ignores the base |

String concatenation (`+`, `fmt.Sprintf`) is not a join: the URL string is
composed as written (`//` and dot segments are sent unchanged). A value followed
by a `/`-rooted literal is a `base` tail, a value followed by anything else is
dynamic + `ambiguous-base-join:` (the contract's rule for joins without a
vector); `path.Join` cleans its arguments the same way and a leading value is a
`base` tail. A string URL with a dynamic host (`"https://" + host + "/v1"`) is
`base` (the value could carry a path); a net/http path-only URL is `base` but is
not counted as an unresolved base (no base expression was joined). resty path
params are resolved per receiving client: `{name}` becomes `{}` when a
`SetPathParam(s)` on that client or its requests sets it (resty path-escapes the
value, one segment), a raw param (`SetRawPathParam(s)`) may contain `/` and makes
the call dynamic, also when the same key has an escaped setting (the analysis
ignores call order, so it takes the reading that claims less), a
client with no path params sends `{name}` literally (`%7Bname%7D`), and an
untraceable client leaves `{name}` as `{}` (a literal would risk a false
`route-call-without-decl` error). Several base URLs for one client give one fact
each. Methods are fixed per API; `NewRequest`/`Execute` need a string that
resolves to a contract verb (`""` is GET, as in `http.NewRequest`), otherwise the
fact carries `methodDynamic`. Method expressions (`(*http.Client).Get(c, u)`)
shift the receiver out of the argument list.

Go wrapper declarations: a package function has `owner` = import path, a
method `owner` = `importpath.Type` (the declaring type, interfaces included);
`kind: "constructor"` matches struct literals `T{…}`/`&T{…}` with `owner` =
`importpath.T` and `name` = `T`. An `owner` that reads both ways (a last path
element with a dot, `example.com/api.v2`) resolves to the package function when
one exists. `index` is the call argument position (the receiver excluded) and
`label` the declared parameter (constructor: field) name; `methodEnum` keys are
constant names (`api.Get` → `Get`). A declared wrapper's own dynamic requests
are not reported; call sites whose `pathArg` does not bind are counted under
`http-wrapper-unresolved:`. Unknown fields or invalid entries exit 2, as does a
`--service` different from an entry's `service`.

`symbol.usr` is the enclosing declaration's vertex id, the same attribution as
`schema` relation uses, so `impact --format language-traversal --roots-from
go-calls.json` walks from each call site to its callers. `location` is where the
call expression starts. Dynamic facts carry `channel: null` (the source
expression could hold credentials); userinfo, query and fragment are stripped,
and high-entropy or webhook segments are masked (`maskedSegments`). `baseRef`
is the vertex id of the field or package variable holding an unresolved base,
for workspace `match.baseRefs`. Client-side limitations are counted, not
guessed: `route-call-coverage:` (load errors, no package of the module scanned, imports of unmodelled clients —
resty v1/v3, fasthttp, req, retryablehttp, … — and requests built without a URL
argument: `http.Request` literals, resty `Send`), `unresolved-base-url:`,
`ambiguous-base-join:`, `url-rewrite-interceptors:` (assignments to a built
request's `URL`/`Method`), `http-wrapper-unresolved:`,
`http-wrapper-undeclared:` (functions that pass a parameter as the URL head or
method) and `missing-route-usrs:`. No `limitationScopes` are emitted.

The shared `url-compose` vectors (isthmus c76e105, `conformance.lock`) pass 63/63 cases for this
producer, 22 of them the `producer:gartograph` Go joins (`dio-concat` runs as
plain concatenation — its cases do not use dio's `//` or dot handling; Spring,
Rust and Python cases belong to other producers). `experiments/client-oracle` (a separate
module; `run.sh` fetches resty v2.17.2 from proxy.golang.org) runs 32 synthetic
calls through an `httptest` server on 127.0.0.1 set as `HTTP_PROXY`, records
each request's method, host and path, and compares them with the facts:
30 match, 2 are dynamic, 0 mismatch. `source/clientoracle_test.go` replays the
recording offline against a resty stub.

isthmus accepts go `route-call` facts from 3a45450 (#133). With that build,
`check` parses all 32 oracle facts, and a workspace `trace` follows
`GET /users/{}` from the Go server handler to the Go client call site and its
callers.

## MCP server

`gartograph mcp` serves the harvested document over MCP stdio
(newline-delimited JSON-RPC): `gartograph_summary`, `gartograph_query`,
`gartograph_impact`, `gartograph_path`, `gartograph_shared`,
`gartograph_cycles`, `gartograph_dead`, `gartograph_rules`,
`gartograph_metrics`, `gartograph_mapping`. The document is harvested once
at startup so every tool call answers over the same snapshot.

The report tools build their answers with the CLI's own code and return the
same JSON as `--format json`: `gartograph_cycles` returns the `cycles`
envelope `{cycles, limitations}`, `gartograph_dead` the `dead` report
(`algorithm: "cha"`, roots, and the same root, dispatch, and field
limitations), and `gartograph_rules`, `gartograph_metrics`, and
`gartograph_mapping` the `rules`, `metrics`, and `mapping` reports of the
same document — under `--level package`, `gartograph_rules` carries the same
`signature checks skipped` limitation as `rules --graph` on a package-level
document. The server keeps no baseline, so `baselined` and `staleBaseline`
never appear. A malformed argument (`{"retainPublic": "true"}`) is an
`isError` result that names it, not an answer built from the default.

A request line over 8 MiB is answered with a `-32600` error and the server goes
on with the next line; when it can no longer write to stdout it exits 2.
`initialize` accepts protocol versions 2025-11-25, 2025-06-18, 2025-03-26, and
2024-11-05, and answers any other version with the newest of them.

`--config FILE` names the rules file of `gartograph_rules`,
`gartograph_metrics`, and `gartograph_mapping`, and its `exclude` sets the
harvest scope (see Rules configuration). When the server harvests, it reads
that file at startup, so a missing or broken one stops it with exit 2; with
`--graph`, the tools read it when called. Example client config:

```json
{"mcpServers": {"gartograph": {
  "command": "gartograph",
  "args": ["mcp", "--dir", "/path/to/repo", "--level", "symbol"]}}}
```

## Roadmap

- ~~Symbol/type level harvest~~ — done via `go/packages` + `go/types` + AST
- ~~`dead`, `rules`, persisted `graph.json`~~ — done
- ~~Module-level graph~~ — done (go.work workspaces; `--deps` adds dependency modules)
- ~~Verification scripts + CI~~ — `Scripts/coverage.sh`, `Scripts/verify-cli-contract.sh`
- ~~Homebrew tap~~ — `brew install ictechgy/tap/gartograph`
- ~~`impact`, `deny`/`signature` rules, SARIF, MCP, `--tags`, generated marking~~ — done
- ~~`path`, `diff`, `impact --since/--files`, rules baseline, external
  (vendor) rules, `--format dot`~~ — done
- ~~`visibleTo`, `common`, transitive `forbidden`, deny reasons, `metrics`,
  `mapping`, `init`~~ — done
- ~~isthmus bridge-facts producer~~ — `bridges` emits platform `go` docs;
  cgo observations are `unscanned-ffi-interop` limitations per the v1 contract
- ~~RTA~~ — `dead --algo rta` (opt-in; Andersen pointer analysis deferred)
- ~~Edge positions (schema v2)~~, ~~test-variant deduplication~~ — done
- ~~`fileRules`, cycles/dead SARIF + baselines, deeper `diff` breaking
  classification~~ — done
- ~~`schema` usr, `reach` / `impact --format language-traversal`~~ — done
- ~~`routes --role server` (ServeMux·chi·gin·echo), `--type-edges members`~~ — done
- ~~`routes --role client` (net/http·resty v2·declared wrappers)~~ — done

## License

MIT — see [LICENSE](LICENSE).
