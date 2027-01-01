# gartograph

<img src="icon.png" alt="gartograph" width="80" height="80" align="right">

**Before you change a Go function, trace which callers and tests depend on it across packages.** [한국어](README.ko.md)

## 30-second quick start

Use Go 1.27.1+ with its bin directory on your `PATH`. Find the caller of `cli.Run` in the source downloaded by `go install`.

```sh
go install github.com/ictechgy/gartograph/cmd/gartograph@v0.13.0
src="$(go env GOMODCACHE)/github.com/ictechgy/gartograph@v0.13.0"
gartograph impact --format agent --dir "$src" github.com/ictechgy/gartograph/cli.Run
```

One line from the result shows the direct caller (`d1` means one hop).

```text
  d1 cmd/gartograph/main.go:12 gartograph.main [direct] | func main() {
```

| Question | Start with | Trade-off |
| --- | --- | --- |
| Where does this text appear? | `grep` | Finds literals and comments, including unrelated names. |
| Who refers to this symbol? | LSP (`gopls`) | Jump to typed references in your editor’s workspace. |
| What depends on it indirectly? | `gartograph` | Loads packages to trace paths. Dynamic calls can escape analysis. |

**Crossing languages?** Start with [isthmus](https://github.com/ictechgy/isthmus). gartograph is its **Go engine** for tracing HTTP calls through handlers to database tables.

## Trace a change in your module

Run these commands from the directory containing `go.mod`. Choose a function in place of `example.com/shop/store.Load`. For a method, quote the receiver as in `'example.com/shop/store.(Repo).Load'`.

```sh
id=example.com/shop/store.Load
gartograph impact --format agent --tests "$id"
gartograph reach --format agent "$id"
gartograph query "$id" --depth 2
```

- **`impact`** follows dependencies back to the code that uses the symbol. Add `--tests` to include test packages.
- **`reach`** follows dependencies in the other direction, from the symbol to what it uses.
- **`query`** returns both directions as JSON. Use `path FROM TO` to explain the shortest connection or `shared ID1 ID2` to compare dependencies.

### Reading `--format agent`

The header gives the roots, number of symbols reached and deepest hop. Up to **20 symbols** follow, nearest first. Each line shows depth, location, name, evidence and a source preview when available. A saved graph (`--graph`) omits previews.

| Marker | Meaning |
| --- | --- |
| `[direct]` | Compiler-resolved paths support the result. Use `d1`, `d2`, … for distance. |
| `[candidate]` / `[unassessed]` | A path relies on a possible edge, or an older graph lacks evidence. |
| `... +N more` / `truncated` | The display omitted rows / the traversal itself stopped short. |
| `not-found` / `unknown` | Missing root IDs / the number of repo-wide limitations. |

For the full traversal document, use `reach --format json` or `impact --format language-traversal`. Plain `impact --format json` returns the single-symbol report for an ID. Use the traversal format for multiple roots or `--type-edges`.

## Review a patch

| Command | What it analyzes |
| --- | --- |
| `gartograph impact --base HEAD --tests` | HEAD and the working tree, including non-ignored untracked files |
| `gartograph impact --base origin/main --head HEAD` | Two commits, each with its own graph |
| `gartograph impact --since origin/main...HEAD` | Changed paths mapped onto the current graph only |
| `gartograph impact --files cli/cli.go` | Named files in the current graph, without Git |

Use `--base` to find callers of a deleted function. Follow `via` from each candidate back to a changed declaration in `before` or `after`. A file seeds every declaration in it and its package. Check `unmappedFiles` too. An empty list cannot justify skipping tests.

<details>
<summary>Snapshot limits and patch fields</summary>

- Patch mode (`mode: "patch"`) captures each side in a temporary directory. Renames count as removal and addition. The graph cannot establish runtime behavior, so `complete` stays false.
- In patch mode, `truncated` combines `depthLimited` and `outputLimited`. `--max` limits reported candidates including seeds. For current snapshots, `truncated` only describes the output cap and `freshness` is `"unverified"`.
- Each side supports up to 20,000 files and 128 MiB. Symlinks in the capture, submodules and external local replacements cause errors. Use `.` or a local pattern such as `./pkg/...` under `--dir`. Keep the tree stable during capture.
- Each side uses its nearest captured `go.work` or disables workspace mode. Patch loading sets `GOENV=off`, clears `GOFLAGS` and sets `GO111MODULE=on` and `GOPACKAGESDRIVER=off`. Select the build explicitly with `--tags`, `--goos` and `--goarch`.

</details>

## Check a module in CI

```sh
gartograph cycles --level type --strict
gartograph cycles --level symbol --strict
gartograph dead --retain-public
gartograph rules --strict
gartograph unused-deps --strict
```

- Go already rejects package import cycles. **`cycles`** checks at the type and symbol levels catch finer cycles and exclude edges supported only by possible dispatch or linker bindings.
- **`dead`** reports symbols unreachable from the selected roots. For a library, `--retain-public` keeps exported API reachable for outside callers. For an application, omit it to review unused exports too. Verify reflection, serialization and callbacks before deleting anything.
- Run **`gartograph init`** once to generate `.gartograph.yml` from current imports. Tighten the rules before enforcing them. `mapping` shows package assignments and `metrics` reports coupling and instability.
- **`unused-deps`** checks `go.mod` requirements. Check other platforms and build tags before removing a module. In a workspace, rerun with `GOWORK=off` to compare with `go mod tidy`.

### Rules configuration

<details>
<summary>Layer rules, baselines and SARIF</summary>

Put `.gartograph.yml` or `.gartograph.yaml` at the module root. Here `cli` may use `analysis` and `core`, while `core` has no outgoing dependencies on other components. See [this repository’s rules](.gartograph.yml) for a working example.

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

- Match paths relative to each module with exact names, `*` within a segment or a trailing `/**`. With `--deps`, use full import paths for external packages. Check `unmapped` and `unmatchedComponents` for gaps.
- `deps` lists allowed targets. `common` adds shared targets, `deny` overrides permissions and `visibleTo` restricts callers. `forbidden` bans whole paths, `independent` bans them in both directions and `signature` checks types in exported signatures.
- `fileRules` restricts imports by file, `stability` checks dependency direction and `limits` caps `maxIn` or `maxOut`. `exclude` removes packages before analysis. For `rules`, `mapping`, `metrics` and `mcp`, `--config FILE` also supplies `exclude`.

```sh
gartograph rules --write-baseline rules-baseline.json
gartograph rules --baseline rules-baseline.json --strict
gartograph rules --baseline rules-baseline.json --format sarif > rules.sarif
```

Keep a separate baseline for `rules`, `cycles` and `dead`. Only new findings count for `--strict` and SARIF. JSON also shows `baselined` and `staleBaseline`. Read text or JSON for coverage gaps. SARIF paths are relative to the module root, so prefix them when uploading from a subdirectory.

</details>

## Output contract (for agents)

**Check `limitations` even on exit 0.** It records gaps observed during this run, such as omitted imports or package load errors. An empty graph can pass `--strict`. Empty optional fields are omitted.

| Exit | Meaning |
| --- | --- |
| `0` | Completed. Findings may still be present. |
| `1` | A check failed under `--strict`. |
| `2` | Usage or analysis error for ordinary commands. |
| `64` | Invalid traversal arguments or missing roots. Missing roots still produce output. |

<details>
<summary>JSON fields, retention roots and traversal bounds</summary>

- `query` returns `id`, `kind`, `depth`, `dependsOn` and `dependedBy`. Each neighbor has `{id, edges}` with every connecting edge kind. Inspect `truncated` and `limitations` when present.
- `dead` reports `roots` and each finding’s `state`, `reason` and `exported`. Roots include `main`, `init`, package initializers, keep markers, entry points exposed by compiler directives and test entries with `--tests`. Public retention defaults to off. `--retain-public` includes exported symbols in `internal/` and `main` too.
- Add `--root ID` or put `//deadcode:keep` or `//gartograph:keep` above a declaration or field. Use `dead --explain ID` to see why it is reachable. `dead --algo rta` requires source and can miss calls. The default CHA analysis includes possible interface implementations.
- `dead` also keeps methods satisfying external interfaces when their receiver type is reachable. `path`, `shared` and `impact` follow dependency edges only. For `kind: "field"`, check `tagKeys` for possible encoder or ORM use.
- Traversals accept IDs and `--roots-from FILE|-` (a JSON array of IDs or `facts[].symbol.usr` from a bridge document). `--depth` ranges from 1 to 128 and `--max` from 1 to 100000. Both default to their upper bound. `via` gives a shortest path. `rootsTruncated` flags a list cut at 64 root indexes.
- `--type-edges members` (default) follows a field’s type through that field. Try `--type-edges all` when passing whole structs to reflection. It can also bring in unrelated fields.

</details>

## Graph document

Review the [security notes](#security) before loading unfamiliar code. Save a symbol graph once to run several queries on the same snapshot. `--out` also prints the graph to stdout. Use `--format mermaid` or `--format dot` for diagrams.

```sh
gartograph graph --level symbol --out graph.json > /dev/null
gartograph dead --graph graph.json --retain-public
gartograph cycles --graph graph.json --level type
gartograph graph --level package --format mermaid
```

`graph` defaults to `package`. Use `module` for a `go.work` overview, `type` for type relationships and `symbol` for individual declarations and calls. Compare two saved files with `gartograph diff old.json new.json --strict` to check for breaking API changes.

<details>
<summary>Scope flags and JSON schema v2</summary>

| Flag | Default | Meaning |
| --- | --- | --- |
| `--dir` | `.` | Module directory |
| `--pattern` | `./...` | Package selection, repeatable |
| `--tests` | off | Include test variants and entry points |
| `--deps` | off | Include dependencies outside the main module |
| `--tags` | — | Comma-separated build tags |
| `--goos`/`--goarch` | host | Target OS and architecture |
| `--graph` | — | Read a saved document in commands that support it |

The sorted JSON document records `version: 2`, `tool: "gartograph"`, `level`, `root`, `module`, `moduleDir`, `roots`, `vertices`, `edges` and any `limitations`. `workspaceModules` identifies multiple workspace modules. See [graph](graph) for the Go types.

- `pkg/path`, `pkg/path.Name`, `pkg/path.(Recv).Name` and `pkg/path._` identify packages, declarations, methods and package initializers. Drop receiver pointers and type parameters. Use the `#symbol` suffix only when the graph records a collision with a package path.
- `import`, `embeds`, `implements`, `references`, `call` and `signature` are dependencies. `contains` records ownership. `positions` lists source sites where available. `candidate: true` means no site for that relationship was resolved by the compiler.
- A missing marker in an older graph means the information may be unknown. Rebuild before comparing signatures, interface methods, field layouts, constraints, constants or comparability. Canonical type spellings over 64 KiB use a prefix and a SHA-256 digest.

| Graph markers | What they cover |
| --- | --- |
| `initializerRoots`, `packageOwnership` | Package initialization and external module ownership |
| `anonymousDispatch`, `moduleLocalDispatch`, `dispatchEvidence` | Anonymous interfaces, local interfaces and candidate edges |
| `interfaceMethodSets`, `interfaceTypeSets` | Interface methods and constraint type sets |
| `apiShapes`, `aliasShapes`, `pointeeShapes` | Public declarations, aliases and pointer targets |
| `fieldTypeRefs`, `comparability` | Field `typeRefs`, `notComparable` and `comparableArgs` |

</details>

## Connect Go to isthmus

With `gartograph` on `PATH`, [isthmus](https://github.com/ictechgy/isthmus) recognizes a Go project by its `go.mod`. For an HTTP check across languages, run `npx isthmus-cli try ./server ./web` with both projects’ engines installed.

To prepare inputs for `isthmus trace`, export the routes and database references, then follow dependencies from handlers or work back from database calls.

```sh
gartograph routes --role server --out go-routes.json
gartograph schema --out go-schema.json
gartograph reach --roots-from go-routes.json > go-reach.json
gartograph impact --format language-traversal --roots-from go-schema.json > go-impact.json
```

<details>
<summary>Exchange formats, SQL and HTTP support</summary>

[GRAPH-EXCHANGE](https://github.com/ictechgy/isthmus/blob/main/docs/GRAPH-EXCHANGE.md) defines `bridge-facts`. The enclosing declaration’s vertex ID (`symbol.usr`) links a route or relation to a [language-traversal v1](https://github.com/ictechgy/isthmus/blob/main/docs/LANGUAGE-TRAVERSAL.md) document. `bridges` reports cgo as `unscanned-ffi-interop` without channel facts. For reproducible timestamps, pass a nonzero RFC 3339 time to `--generated-at`.

**`schema`** recognizes `database/sql`, sqlx, pgx, gorm, bun, ent drivers and compatible interfaces such as sqlc’s `DBTX`. It reads SQL tokens, `TableName()` and `db`/`sql`/`gorm` tags. Check `dynamic`, `unjoined-dynamic-relations:`, `skipped-sql-literals:` and `missing-relation-usrs:` for unresolved tables and owners.

**`routes --role server`** emits `route-decl` entries. Separate multiple servers with `--pattern` and `--service`. Check `route-coverage:` and `unresolved-route-prefix:` before assuming a route is absent. Router behavior is documented for Go 1.27.1, chi v5.2.5, gin v1.10.1 and echo v4.16.0.

| Router | Registrations | Prefix composition |
|---|---|---|
| net/http `ServeMux`, `http.Handle`/`HandleFunc` (DefaultServeMux) | `Handle`, `HandleFunc` | `mux.Handle("/api/", http.StripPrefix("/api", inner))` mounts `inner` under `/api` |
| chi v5 (`Mux`, `Router`) | `Get`…`Trace`, `Handle`/`HandleFunc` (`"POST /x"` too), `Method`/`MethodFunc` | `Route`, `Mount` (chi routers; an opaque handler serves `P`, `P/`, `P/*`), `Group`, `With` |
| gin v1 (`RouterGroup`, `IRoutes`, `IRouter`) | `GET`…`OPTIONS`, `Handle`, `Any`, `Match`, `Static*` | `Group` (`joinPaths`: `path.Join` keeping the relative trailing slash) |
| echo v4 (`Echo`, `Group`) | `GET`…`CONNECT`, `Add`, `Any`, `Match`, `Static*`, `File*` | `Group` (string concatenation), `Host` (`narrowed`) |

For **client calls**, `gartograph routes --role client --out go-calls.json` records `route-call` entries at the request construction site. Supply custom clients via `--wrappers http-wrappers.json` ([HTTP-WRAPPERS](https://github.com/ictechgy/isthmus/blob/main/docs/HTTP-WRAPPERS.md)). Watch for `route-call-coverage:`, `unresolved-base-url:` and `ambiguous-base-join:`. Dynamic calls omit the raw URL.

| Library | Calls | Base URL |
|---|---|---|
| net/http | `http.Get`/`Head`/`Post`/`PostForm`, the same `(*http.Client)` methods, `http.NewRequest(WithContext)` — the fact sits where the request is built, since `client.Do` sends that URL | none: the URL string as written |
| resty v2 | `R()`/`NewRequest()` chains ending in `Get`…`Patch` or `Execute`, clients followed through variables, fields, parameters and results | `SetBaseURL`/`SetHostURL` (trailing `/` trimmed) or a direct `BaseURL`/`HostURL` assignment (not trimmed) |
| declared wrappers | `http-wrappers` v1 entries with `"language": "go"` | the declaration's `pathAnchor` |

**URL composition** follows Go 1.27.1 and resty v2.17.2. The [client fixtures](experiments/client-oracle) use resty v2.17.2.

| Join style | API | `/x` after an unknown base | `x` after an unknown base | Literal base |
|---|---|---|---|---|
| `rfc3986` | `ResolveReference`, `(*URL).Parse` | `root` (no authority) | `base`; a `..` climbing into the base or an empty reference is dynamic + `ambiguous-base-join:` | RFC 3986 merge and dot-segment removal; `//host/p` takes that host |
| `go-join-path` | `url.JoinPath`, `(*URL).JoinPath` | `base` | `base`; a `..` climbing into the base is dynamic + `ambiguous-base-join:` | `path.Join` cleaning (`//` collapsed, `..` may leave the base path), the last element's trailing `/` kept |
| `resty-base-url` | resty base URL | `base` | `base` | base (trimmed by `SetBaseURL`) + the path with a leading `/`; `//` and dot segments are sent as written; an absolute URL ignores the base |

</details>

## MCP server

Use `gartograph mcp --level symbol` for repeated queries over stdio. The server loads one graph at startup. Restart it to pick up edits to that snapshot.

<details>
<summary>Client configuration and patch requests</summary>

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

Available tools are `gartograph_summary`, `gartograph_query`, `gartograph_impact`, `gartograph_path`, `gartograph_shared`, `gartograph_cycles`, `gartograph_dead`, `gartograph_rules`, `gartograph_metrics` and `gartograph_mapping`. Use `retainPublic: true` for libraries. Reports use CLI JSON without baselines.

`gartograph_impact` with `{"base":"HEAD"}` or `{"base":"HEAD^","head":"HEAD"}` reads fresh snapshots. Start from source without `--graph` or `--config`. Each side uses its own rules. Keep `base`/`head` separate from `id`/`files`.

The server accepts newline-delimited JSON-RPC, up to 8 MiB per line. Supported protocol versions are 2025-11-25, 2025-06-18, 2025-03-26 and 2024-11-05.

</details>

## Security

Analyze untrusted repositories in an isolated environment with time and memory limits. gartograph runs `go` to load packages and `git` for patch analysis and revision checks. Go can download missing dependencies. Set `GOPROXY=off` to disable module downloads.

<details>
<summary>Toolchain, Git and file handling</summary>

- Unless explicitly set in the environment, `GOTOOLCHAIN` defaults to `local`. If a project requires a newer Go, install it first. `GOPACKAGESDRIVER` is always off.
- `impact --since` requires Git 2.24+. Git calls discard inherited `GIT_*` variables and disable filter drivers, fsmonitor and object fetching. Timestamp changes can appear as edits. Partial clones may lack objects. Use `--files` to select paths without Git.
- Timeouts are 15 minutes for package loading, 5 minutes for Git and 1 minute for `go env`. Output from `go list`, Git and `go env` is capped at 128 MiB. There is no overall memory limit.
- Use regular files or symlinks to them. [Graph document](#graph-document) input is limited to 512 MiB, configuration and baseline files to 16 MiB. Use `--roots-from -` for stdin. Saved graphs, facts and baselines replace the destination after a successful write. New files use mode `0600`. Output symlinks are replaced in place.

</details>

## Installation and development

Homebrew provides a prebuilt binary with `brew install ictechgy/tap/gartograph`. Check the installed version with `gartograph --version`. For a source build, run these commands in a checkout with Go 1.27.1 or newer.

```sh
go build -o gartograph ./cmd/gartograph
go test ./...
go vet ./...
Scripts/verify-cli-contract.sh
Scripts/coverage.sh
```

`source` reads Go packages into `graph.Document`. `analysis` runs queries, `config` loads rules, `export` writes results and `cli` exposes the commands. For release history see the [changelog](CHANGELOG.md).

[Contributing](https://github.com/ictechgy/gartograph/blob/main/CONTRIBUTING.md) · [MIT license](LICENSE) · [cartograph (Swift)](https://github.com/ictechgy/cartograph) · [schemagraph (SQL)](https://github.com/ictechgy/schemagraph)
