# LeanKG PRD — Unified Product Document

**Version:** 4.19-data-hygiene
**Date:** 2026-10-20
**Status:** Active Development — **single source of truth** (this document + `docs/prd-task-tracker.md`; superseded documents are not kept in the tree). **Operating focus from 2026-09-14: the self-host dogfood loop (§3.10, M10)** — this repo served by its own dynamic HTTP server (MCP + REST + dashboard), indexed, embedded, memorized; LeanKG builds LeanKG first, then scales outward to nested-repo parents.
**Codebase Version:** 0.35.3 (Go engine at the repository root — module `github.com/FreePeak/LeanKG`, moved out of `go/` per #403; root-tagged releases since v0.33.0; the Rust tree was removed in f7624143)
**Storage:** SQLite WAL default (FTS5 L2 rung, float32-BLOB vectors, DB-resident watermarks); PostgreSQL + pgvector opt-in (`LEANKG_DB_ENGINE=postgres` + `LEANKG_PG_URL`) with schema-per-project, per-model HNSW and the advisory-locked audit chain.

---

## Changelog

### search-words: several words rank by the words an element holds (SEARCH-WORDS-01) (2026-12-27)

**Requirement (SEARCH-WORDS-01).** A query of several words ranks elements by how many of its words each one holds, and a guessed name falls back to the nearest real name. Search uses no embeddings.

The calling agent's model is the semantic part: it is taught to send likely names, other words and the doc line and signature it expects instead of the question, and a compact search of 3 words or more with no limit lists up to 30 rows to choose from.

### search-hook: one graph line after a search, opt-in in Claude Code (SEARCH-HOOK-01) (2026-12-27)

**Requirement (SEARCH-HOOK-01).** `leankg hook search` is an opt-in hook for Claude Code that adds one line of graph facts after a search. A live session was checked; the benefit is not shown yet.

### ui-one-web: one dashboard for usage, sessions, code map, failures and knowledge (UI-ONE-WEB) (2026-12-27)

**Requirement (UI-ONE-WEB).** One dashboard app shows usage, sessions, code map, failures and knowledge, served by `leankg dashboard` and `leankg serve --ui`. The ui-v2 app is removed.

### index-robust: a directive or an unreadable file does not stop the index (INDEX-ROBUST-01) (2026-12-27)

**Requirement (INDEX-ROBUST-01).** A line directive does not crash the index. A file that cannot be extracted is skipped and counted in the index summary.

### hub-auth: a token, account or web page gains nothing beyond what it was given (FR-HUB-AUTH-01) (2026-12-27)

**Trigger:** a review of commit 6d887c9: a viewer could become a full admin through an org it created, any account could claim any project, and a web page could mint a token on an open server.

**Acceptance:** (1) an org role never raises a token; a minted token keeps its minter's org and project scope and ends with it. (2) Only a server admin claims projects, or registers accounts on a gated hub; a scoped admin manages only its own scope. (3) An open server refuses cross-origin browser requests and, on loopback, foreign `Host` names. (4) `auth admin init` refuses a git-tracked env file and a password it did not generate. (5) An unauthenticated request body that stalls is cut after 30 seconds.

### hub-files: a shared server keeps files, memory and tools inside the caller's reach (FR-HUBFILE-01) (2026-12-27)

**Trigger:** a review of commit 6d887c9: a viewer could read a project's `.env`, which holds the admin password, and host files through pushed memory links.

**Acceptance:** (1) No read, import or index path takes a secret-bearing file, also through a symlink or another letter case. (2) A caller limited to some projects reads only its project's files and, under `--memory-global`, only that project's bank. (3) A link inside a repository's memory tree that leaves the tree is refused on every run; a memory folder link leaving the project is refused on an untrusted server and followed on a local run. (4) A server that indexes pushed content or serves several projects runs no repository tool at index or query time.

**Requirement (HUB-SEC-03).** A listening server refuses to start when a repository file names a store or a root outside the repository, unless `LEANKG_TRUST_REPO=1` is set. Secret files with a language code in the name are refused.

### store-file-modes: what LeanKG keeps is its owner's alone (FR-STORE-MODE-01) (2026-12-27)

**Trigger:** `leankg.db` was created `0644` in a `0755` home, and the telemetry ledger and memory indexes the same, so other local users could read them.

**Acceptance:** (1) A new SQLite database (store, fleet registry, telemetry ledger, memory index) is `0600`, its `-wal` and `-shm` too, and a LeanKG home or database directory that is made is `0700`, under any umask. (2) A writer tightens an existing one only in LeanKG's home, directly in it or in its `memory` tree, and the directory itself only for `~/.leankg`. (3) A database in a project directory or a path the user chose keeps its mode, as does a folder that already existed. (4) A read-only open changes no mode. (5) Processes that start together on a new telemetry ledger all open it. Tests: `filemode_test.go` in `internal/store`, `internal/telemetry`, `internal/memory`, `internal/harnessdocs` and `internal/registry`, `internal/index/lockmode_test.go`, `internal/leankghome/database_test.go`, `internal/refresh/filemode_test.go`, `cmd/leankg-embed/filemode_test.go`. Limits: Markdown memory files and `registry.json` keep their mode; a project's `.leankg` that another writer made first stays `0755`; with `LEANKG_HOME` set, an older `--memory-global` index under `~/.leankg` is not tightened.

### concurrent-first-start: servers that start together on a new store all start (FR-START-01..02) (2026-12-27)

**Trigger (v0.43.0):** six servers started together on an empty home, and five exited while migrating, most on `UNIQUE constraint failed: schema_migrations.version`.

**Acceptance:** (1) Concurrent first opens of a missing store all succeed and leave each migration recorded once, the larger page size and WAL. (2) A start with nothing pending takes no write lock, so it does not wait for an index run. (3) A migration, the adoption of legacy rows and the FTS terms rebuild check again after taking the lock, and each happens once. (4) Five rounds of six servers on an empty home: none exits, and every round stores the elements, relationships and migrations of a single first start. (5) A first start indexes the project, one server of several doing the work, unless an `mcp.*` setting switches auto-index off: `serve` starts it after the store is open. Tests: `internal/store/migrate_race_test.go`, `internal/store/migrate_concurrent_test.go`, `cmd/leankg/firststart_test.go`. Limits: SQLite only, the PostgreSQL migrator still reads its ledger without a lock; an older binary starting at the same moment can still exit, and when it held the index lock that start indexes nothing; the auto-index gate does not read the stored auto/manual setup choice.

### release-regressions: fixes against v0.43.0 (FR-REG-01) (2026-12-27)

- Indexing, refresh, import and watch work on a project directory that cannot be written, with the shared store.
- `serve --memory` answers `initialize` at once during a memory index rebuild; memory calls report that the index is being prepared.
- Search matches rows an older release writes into the current memory index.
- The post-index summarize pass does not hold the index lock while it waits on the LLM.

### hub-merge: what the hub slices do together (FR-HUB-MERGE-01..02) (2026-12-27)

**Acceptance:** (1) `leankg index` releases the index lock before it embeds. (2) A received push and its commit wait for a running index and answer 503 past the bound. (3) A writer waits at most 2 s for the bank lock, so a session start still prints its memory block while another process holds it. (4) The harness index is masked by `~/.leankg/memory/scrub.txt` also when `LEANKG_HOME` moves its banks, and no memory command changes those banks.

### embed-config-gate: `"embed": false` turns automatic embedding off (2026-12-27)

`"embed": false` in the project's `.leankg/config.json`, else in `$LEANKG_HOME/config.json`, stops every automatic embed path and names the file on the `embed skipped` line; `--no-embed` and `setup --embed` win over both, `leankg-embed` always embeds, and query-time embedding in `serve` is unaffected. A `false` that an earlier release wrote unasked (next to `setup`, without `config_version`) is ignored. An empty backlog spawns no sidecar while the collection identity and sidecar command line are unchanged. Acceptance: `TestIndexEmbedConfigGate`, `TestRefreshEmbedConfigGate`, `TestIndexNothingToEmbedStartsNoSidecar` (`cmd/leankg/index_embedoff_test.go`), `TestSaveNeverInventsEmbed` (`internal/setupcfg`).

### auto-index-lock: one index run per store (FR-LOCK-01..04) (2026-12-27)

**Trigger (v0.43.0):** six `serve --stdio --memory` processes started on one stale store all auto-indexed. One failed with `SQLITE_BUSY`, the graph ended with fewer relationships than one run produces, a later reindex did not restore them, and `status` said fresh. The orphan sweep of one run removed edges into files another run had deleted and not yet rewritten; unchanged directories are never re-linked, and the file records read as current. The `indexed ...` line also went to stdout, the MCP stream.

**Acceptance:** (1) every writer of a project's graph takes `.leankg/index.lock`; start-up auto-index never waits, and re-checks freshness once it has the lock. (2) Concurrent auto-index on a stale store ends with the element and relationship counts of one run. (3) A `--stdio` start on a stale store writes only JSON-RPC to stdout. (4) Two projects writing the shared store at once do not fail with `SQLITE_BUSY` (RW transactions take the write lock at begin). Who waits and who skips: [CLI reference](cli-reference.md#one-index-run-per-store). `leankg gc` and `leankg vacuum` wait for it before they sweep. (5) A run that changes the graph and does not finish, a first index included, reads `possibly_stale` and is resumed by auto-index. Open limits: a first index interrupted by an older version carries no mark; a project without git is auto-indexed only with `require_git_for_auto_index: false`.

### hub-incremental-sync - a hub stays in step with its repositories (HUB-01..HUB-03) (2026-12-27)

**HUB-01, exit status.** A rejected `leankg push` or `leankg pull` exits 1 with the reason on stderr. Before this a `413` or `401` exited 0 and looked like a success. Acceptance: `TestPushAndPullExitNonZeroWhenTheRemoteRefuses` (`cmd/leankg/federation_test.go`).

**HUB-02, batched push with deletes.** `leankg push` compares a hash per file with the receiver (`GET /api/v2/graph/manifest`), sends the changed files in requests under the unchanged 1 MiB cap (`POST /api/v2/graph/push`), and then removes stale rows (`POST /api/v2/graph/commit`). Provenance stays in row metadata (`federation_source`, `federation_push`, `federation_shared`), so there is no migration. Acceptance: a symbol and a file deleted locally leave the hub; rows the hub indexed, or another source wrote, stay; an interrupted push removes nothing and repeating it converges; `?project=` obeys the project grant; a read-only project refuses (`internal/federation/sync_test.go`, `cmd/leankg/push_project_test.go`).

**HUB-03, git webhook.** `POST /api/v1/webhook/git?project=<name>` on the REST listener fetches and fast-forwards that project's checkout, then runs `leankg index` as a child process. It is off unless `LEANKG_WEBHOOK_SECRET` is set, verifies a GitHub HMAC or GitLab token, takes nothing from the payload, answers 202 and coalesces signals per project. A dirty or diverged checkout is left alone and logged. Acceptance: `internal/webhook/webhook_test.go`, `internal/sources/fastforward_test.go`, `cmd/leankg/webhook_test.go`. Setup: `docs/deployment.md`.

**HUB-SEC, content and callers a hub does not trust.** An index on a server runs no command the repository names, the webhook fetches without the index lock and runs no hook or checkout-configured command, a push writes only its own source (bound to a repository and an owner, with a checked `push_id`), an empty or half-indexed store is not pushed, pull writes under the index lock, `forget` refuses where `supersede` does, and telemetry masks the text of memory writes. Acceptance: `internal/index/repoexec_test.go`, `internal/federation/sync_test.go`, `internal/federation/server_test.go`, `internal/sources/fastforward_test.go`, `cmd/leankg/webhook_test.go`, `cmd/leankg/federation_test.go`, `internal/ccmemory/notes_test.go`, `internal/telemetry/writer_isolated_test.go`.

**HUB-SEC-02, a pushed repository chooses no store.** On a server that indexes pushed content or serves several projects, `db.standalone_db_path`, `db.url` and anchors leaving the project are ignored and logged without values; `.leankg` and config links leading outside it are refused or not followed. Local runs are unchanged. Acceptance: `cmd/leankg/webhook_repoconfig_test.go`, `cmd/leankg/sharedserve_test.go`, `cmd/leankg/repolink_test.go`, `internal/projectcfg/projectcfg_test.go`.

### graph-accuracy: callers and callees answer per call site; the Go extractor reads the AST (2026-11-20)

**Trigger:** callers returned a name list with no call lines, a bare name shared by several functions answered for one of them only, and the Go regex tier missed package-level constants, variables and interface methods.

- **callers / callees** (`internal/core/actions.go`, `graphCallSites`). A bare name walks every callable it resolves to (`seeds`, `seed_counts`). `sites` holds one `"<file>:<line> <caller_qn> <confidence>"` line per call site with a use line (a caller whose edge has none still counts in `callers` but lists no site), production callers first, capped at 50 or `limit` (`total_sites`, `truncated`, `site_limit`, `rel_types`). A line gets ` seed=<qn> via=<rel_type>` when the answer spans several seeds or the relation is not `calls`. `callers` and `callees` cap at 200 names (`callers_truncated`, `callees_truncated`), and `seeds_truncated` marks a seed set cut by the store row cap or the spec expansion cap. `args.rel_type` filters the edge type (callers and callees only). `args.scope` (`all|code|prod`) drops sites by file and reports `filtered_out`. An unknown seed answers `resolved: false` with `did_you_mean`.
- **Seeds** (`internal/core/core.go`, `seedAliases`). `pkg.Name`, `pkg.Type.Method` and `dir/file.go::Name` resolve when the element's directory (or path) matches; `resolved_from` echoes the text as written. `Type.Method` without a package does not resolve.
- **Types, constants, variables.** Their callers read `references` edges as well as `calls`. A callable seed reads only references that carry a use line.
- **Interface specs.** An interface method is a `method` element with `interface_spec: true`. A caller walk on a spec also walks its implementers (`internal/graph/specseeds.go`, `ExpandSpecSeeds`).
- **Package context.** `context` on a package directory reports `incoming_imports_summary` (`non_test`, `test_only` counts) and `incoming_imports_test_only`.
- **Search scope.** One population per name, on every search rung and in every graph verb: `scope=prod` drops test files (any convention: `_test.go`, `*.test.ts`, `*.spec.*`, `test_*.py`, `tests/`, `__tests__/`, `spec/`, Java/Kotlin/C#/Swift `*Test`, Ruby `*_spec.rb`), fixtures (`testdata`, `fixtures/`, `fixtures.js`) and `docs/archive/`; `scope=code` is prod minus markdown (`.md`, `.mdx`). The Go predicate is `testPathFilter` in `internal/core/testrank.go`; `isTestPath` is derived from it.
- **Commit lookup.** A query of 7 to 40 hex characters is looked up by its first 7 characters and admits `git:` rows without `include_git`.
- **Hit shape.** The content snippet is capped at 200 bytes. Every search hit carries `language` and `line_end` at any window: the output shape is contractual (`docs/mcp-tool-contract.md`, stable tools), so no window drops them. A shape that omitted them above limit 5 was tried and withdrawn; the window (including the ladder's 2x demotion window) does not change the shape.
- **Go extractor** (`internal/index/goast.go`, `crosspkg.go`, `packages.go`). Package-level `const`, `var` and every `type` kind come from `go/parser`, with exact line ranges. Call-site lines are kept in each edge's `lines` metadata. Cross-package calls resolve through the import alias (confidence 0.8), a typed receiver's method by name (0.4), or interface dispatch and interface specs (0.3); an unknown receiver makes no edge. Each directory is a `package` element, and `imports` edges link package directories with `test_only` metadata.
- **Store hygiene.** Same-named elements of one file get distinct qualified names (the first repeat is `name (2)`; each later repeat takes the lowest free number). The index sweeps orphan edges next to the orphan vectors, and its summary prints the stored totals, which equal `leankg status`.
- **extractorVersion 4 to 20.** Stores recorded under another version re-extract every file once. The version history is the comment at `internal/index/index.go:283`.

### harness-index - which rule, skill, agent or command covers X (FR-HARNESS-01) (2026-12-27)

**Requirement.** An agent in any harness can ask which rule, skill, agent, command or memory covers a subject and get the path to read, across Claude Code, opencode, Antigravity and `~/.agents`. Only allow-listed paths are opened; settings, auth, token, database and history files never are.

**Acceptance.** `leankg harness sync` then `harness search <query>` (CLI) and `query action=memory command=harness_search` (MCP) return name, kind, harnesses, scope, path, description and an excerpt of at most 300 characters. Symlinked and identical copies are one row. Project rows are visible only from their project; excluded projects are not indexed. A project-limited token is refused and hosted mode serves nothing. `memory sync`, `migrate` and `restore` leave the `cci-h-` banks alone. Claude Code plugin files are not indexed, because enablement is recorded only in `settings.json`. Details: [harness index](harness-index.md).

### dirty-tree-signal: answers say when the working tree has uncommitted changes (2026-12-27)

**Trigger:** on v0.43.0 an uncommitted function is absent from the graph (by design), yet answers read `freshness=fresh head_sync=match`.

**Acceptance** (`internal/core/worktree_test.go`): `status` and `query` of a git-backed project carry `worktree {dirty, files, sample, guidance}` when indexable files differ from HEAD, and a hit in such a file carries `file_changed: true`. A clean tree, a non-git project, ignored or unindexed files, and a failing git leave both out. `freshness` and `head_sync` are unchanged. One `git status` (1 s bound, no index lock) answers for 3 s per project.

**Requirement (FRESHNESS-02).** An answer that names a file with uncommitted changes is `possibly_stale`, and a short commit id made only of letters is found.

### central-agent-memory - memories shared across repositories, derived from Claude Code's files (CAM-00..CAM-20) (2026-11-27)

**Requirement (CAM-00..CAM-20).** A `user` or `feedback` memory written in one repository is recallable from, and injected into, a session in any other repository. `project` and `reference` memories stay repository-scoped unless a caller asks for all memories. Claude Code's memory files stay canonical: LeanKG keeps a derived, one-way, idempotent copy in `cc-` banks, synced at `SessionStart`. The hook fails open, a deny-list masks secrets and user-listed patterns before any store write, and the MCP surface stays at four tools. Plan, decisions and task breakdown: `docs/plan-central-agent-memory.md`.

**Status.** Implemented in PRs #619 (CAM-02..CAM-11, CAM-20: `leankg memory sync`, `leankg memory migrate`), #620 (CAM-12..CAM-15: `agent_recall` query action, `leankg memory recall`) and #621 (CAM-16..CAM-19: `leankg memory hook`, `install --register-memory`, reference docs). Assumption A3 is verified on a real install (2026-11-27); A2 is supported but not verified for linked worktrees; A6 is not verified. Tracker rows are in `docs/prd-task-tracker.md` under `central-agent-memory`.

**Requirement (MEM-RECALL-01).** Memory recall answers within half a second on a 12 MB bank and does not wait for an embedding provider. `embed: false` stops the provider.

### agent-memory-write - an agent saves, corrects and drops central memories (CAM-21) (2026-12-27)

**Requirement (CAM-21).** Through the `import` tool (`action=memory`) and `leankg memory`, an agent can `remember`, `supersede` and `forget` a memory that `agent_recall` returns at once. Each fact is a readable Markdown file under the central root, the banks are derived from it, and `memory sync` rebuilds them. Claude Code's files are never written; a forgotten or superseded one is hidden until its text changes. Exclude, isolate and scrub rules apply, and the MCP surface stays at four tools.

**Acceptance.** Remember then recall; update in place; rebuild after deleting banks and index; sync of either source leaves the other's rows; forget archives; an interrupted supersede never loses both; two writers lose nothing; path traversal and symlink escape are refused; `dia`, `don`, `dem` and decomposed queries find `địa`, `đơn`, `đêm`. Guide: `docs/central-agent-memory.md#saving-memories`.

### hosted-multi-tenant - one cell serves many orgs, each seeing only its own projects (FR-HOST-01..04) (2026-11-25)

**Requirement (FR-HOST-01).** A hosted cell (`leankg serve --hosted`) serves many organisations from one listener. A token is bound to an org (`org_id`) and sees only that org's projects. A request for another org's project is answered exactly like a request for an unknown project, so the response does not reveal that the project exists. Every request must name its project (FR-ZCP-02 fail-closed rule applies). Routed project stores are read-only; the cell home store (tokens, org claims, registry) stays writable.

**Refusals.** `serve --hosted` refuses `--read-only`, `--memory-global`, `--ui`, `--rpc`, `--stdio`, serving without `--rest`, and serving without a token source. Each refusal runs before any store is opened (`cmd/leankg/hosted.go:18-40`, `checkHostedFlags`; the gate refusal is `hostedGateError`).

**Runtime registration (FR-HOST-02).** `POST /api/v1/projects {dir, org_id}` and `DELETE /api/v1/projects` add and remove projects on the running cell. Each registration writes an ownership claim in the home store, and startup restores the claimed projects, skipping any claim whose directory no longer holds a store (`cmd/leankg/projectadmin.go:18-41`, `cmd/leankg/main.go:620-621`, `internal/projects/projects.go:221-258`).

**Bounded open projects (FR-HOST-03).** Routed projects open lazily and are evicted least-recently-used. In hosted mode the cap is `LEANKG_HOSTED_MAX_OPEN_PROJECTS` (default 64; no cap outside hosted mode) (`internal/projects/projects.go:84-107`). The Postgres pool per project is capped by `LEANKG_PG_POOL_SIZE` (default 2, `internal/store/store_pg_pool.go:15`).

**Secrets and credentials (FR-HOST-04).** Text sent to an embedding provider is redacted first (`internal/embed/run.go:167`, `telemetry.Redact`; PR #610 commit `ac475fa43c`). Git credentials for `--source` travel in the git child environment as `GIT_CONFIG_*` headers, never in the clone URL or argv (`internal/sources/git.go:118-120`, `:269`; PR #610 commit `a8451a4613`, with `5cded47120` scrubbing credentialed remotes from existing checkouts and `1d152f998a` redacting credentials from errors and progress lines). `leankg connect --token-env <VAR>` writes an env-var `Authorization` header for claude-code, cursor, opencode and codex (`cmd/leankg/connect.go:53-59`, `:196`; PR #610 commit `1b62c8953b`).

**Error hygiene.** Hosted project errors carry no host paths; the REST 401 hint names the token when a bearer was sent (`internal/auth/auth.go:190-194`); REST `/health` answers without a token on a hosted listener (`cmd/leankg/helpers.go:61`). Graph writes against a routed project return the typed refusal `LEANKG_ERROR_ROUTED_READ_ONLY` (`internal/errs/errs.go:146-149`). The MCP HTTP 401 body is a bare `{"error":"unauthorized"}` (`internal/mcp/server.go:343`).

**Shipped.** PRs #610 (hosted serving hooks, merged 2026-11-24), #611 (restore registrations at startup and hold the open-project cap, merged 2026-11-24), #613 (publish SHA256SUMS with the release archives, merged 2026-11-25), #614 (no host paths in project errors, clearer 401 hint, public REST /health, merged 2026-11-25). Releases v0.37.0 (2026-11-24), v0.37.1 (2026-11-24) and v0.37.2 (2026-11-25, the first with SHA256SUMS among its assets; `.github/workflows/release.yml:158-175`).

**Open items.** (1) The embedding provider defaults to `local` (`cmd/leankg-embed/main.go:90`); a hosted deployment should set `LEANKG_EMBED_PROVIDER` explicitly (`.env.example:13`). (2) `leankg index <dir> --source` is refused only when the resolved source tree is not the store's project root. `runIndex` calls `sameIndexRoot` and returns `refusing to index ... into the store of ...` when the roots differ and the check returns no error (`cmd/leankg/helpers.go:371-372`). When the roots match, the run proceeds. The refused run leaves the project's elements in place (`cmd/leankg/indexroot_test.go:61-115`, `TestIndexSourceDoesNotSweepProject`). Hosted ingestion uses `leankg refresh --project <dir> --source <url> --ref-name <sha>` (`cmd/leankg/main.go:199`). (3) `refresh` embeds in the same run: its `Start` hook is `embedStartFromEnv()` (`cmd/leankg/refreshverb.go:42`, `cmd/leankg/helpers.go:290`). (4) `GITLAB_TOKEN` takes precedence over `GIT_TOKEN` in `sourceAuth` (`cmd/leankg/main.go:1170-1177`). (5) `session_recall` reads the top-level `query` only (`internal/core/actions.go:548-553`).

### route-roles: every route declares its role; isWritePath is gone (CX-38, CX-49) (2026-11-15)

The gate resolves the caller once and stores its role in the request context. Each route on a gated listener declares its access at registration: `auth.Require(role, h)` or `auth.Public(h)`. `TestRouteRegistrationsDeclareRole` fails on a route without a declaration, so a route with no role cannot ship. The path lists (`isWritePath`, `writePrefixes`, `memoryWritePrefixes`) are deleted.

Live matrix, base against this change, gate on (`--http`, `--rest`, `--rpc`, `--ui`, `--memory`, `--hindsight-compat`). Every other route answers as before. The differences:

- `/api/file` on the `--ui` listener needs a bearer token when the gate is on (Viewer minimum). With the gate off it is served only on a loopback `--ui` bind and answers 403 `PERMISSION_DENIED` on any other bind. This is decision D1.
- `GET /api/v1/ontology/matches` is a read. A Viewer now gets 200; the old prefix `/api/v1/ontology/match` also matched it and answered 403.
- A path with no registered route, under the old write prefixes (`POST /api/v1/import/extra`) or the old DELETE rule for the memory mount (`DELETE /api/v1/memory/banks/{bank}/memories/{id}`), answers 404 to a Viewer instead of 403.

Store roles (rule 3.3.2): auth, maintain, embed and orgknowledge depend on the store roles they call, not on `store.Backend`. `store.RecordedRoot`, `store.RefreshInventory`, `store.CurrentModelID` and `index.DeleteFiles` take the narrow role they read.

### self-ontology — LeanKG ships an ontology of itself (2026-11-08)

The repository now carries `ontology/concepts.yaml` (19 concepts: MCP surface, core engine, search ladder, store backends, indexer, embeddings, git history, ontology, path confinement, auth gate, authenticate tool, login lockout, admin bootstrap, REST/ConnectRPC, web UI, tree-sitter tier, version source) and `ontology/workflows.yaml` (5 workflows: index then query, git history import, search ladder resolution, ontology import and match, admin bootstrap and login). Every path is grounded in a current Go file. `internal/ontology/repo_ontology_test.go` loads both files through the production loaders and fails on a duplicate id, an unknown concept type, or a named path that no longer exists. Import is explicit (`import {action: "ontology", path: "ontology"}`); nothing syncs it automatically. Documented in `AGENTS.md`.

### git-history-followup — git history stays out of default search; git imports serialize (2026-11-08)

Two defects in the git-history index (`docs/git-history.md`). **Search leak:** `git:` commit, author and file rows reached the default `search` ladder (exact, fuzzy, semantic). One predicate, `searchKeep` (`internal/core/core.go:2250`), now drops them unless the caller sets `args.include_git: true`; `history`, `cochange` and `churn` are unaffected. **Import race:** two git imports over one store could interleave the cursor write. A per-store single-slot semaphore (`internal/core/githistory.go`, `gitImportSlot`) serializes them, and a caller waiting for the slot gives up when its context ends. The lock is in-process only, not cross-process. Known limit: a fuzzy window of 3x limit (min 50) can come back short when git rows fill it.

### v4.19-markdown-sections — a heading stores its own text, not its descendants' (2026-10-21)

**Trigger:** a measurement of the live leankg store's own content. 4,566 of its
11,584 elements are `doc`, and they hold 14,545,212 of the store's 20,234,194
content bytes — **71.9 %** of everything LeanKG stores — for 249 markdown files
that are 3,407,965 B on disk. The expansion is **4.27×**; the worst file
expands **14.9×** (a workflow document: 19,509 B on disk
→ 290,340 B stored).

**The cause.** `internal/index/extract.go` resolved a heading's section as "up
to the next heading of a strictly HIGHER level". A `##` therefore reached past
every `##` that followed it, so a document's text was stored once per heading
that preceded it: the same paragraph lived in the `#` element, in its `##`
element, and in every deeper element beneath it.

**What changed.** One element per heading, as before — the element COUNT and
the key scheme are unchanged. A heading's text is now its OWN lines plus the
TITLES of its descendant headings, never a descendant's body. The document's
own top-level heading keeps the WHOLE document, so document-level
summarization keeps working, and a file that starts at `##` (no `#` title)
promotes its first heading to the same role. The total lands at about 2× the
source size instead of 4.27×.

**A second defect, found on the way.** Two headings with the same text in one
file (`## Notes` twice) produced the SAME qualified name (`<rel>::<heading>`),
and the store's UNIQUE index on `qualified_name` silently dropped one of them:
the file would hold fewer elements than it has headings. Repeated titles now
carry a numeric suffix, mirroring the doc indexer's own slug disambiguation.

**Tests:** `internal/index/markdown_sections_test.go`.
`TestMarkdownSectionsDoNotStoreDescendantBodies` — verified to FAIL on
`origin/main` ("stored bytes = 1627, want <= 60% of the pre-fix 1627";
"stored bytes: 1627 (source 403, pre-fix 1627)") and PASS on this branch.
`TestMarkdownRepeatedHeadingsGetDistinctNames` — FAIL on `origin/main`
("duplicate qualified name \"doc.md::Notes\": the store would drop one of
them"), PASS on this branch.

**Residual, reported not fixed here:** the markdown indexer
(`internal/index/extract.go`, key `<rel>::<heading>`) and the doc indexer
(`internal/docindex/docindex.go`, key `<rel>#<slug>`) write the SAME
`file_path` with DIFFERENT key schemes, so the source-scoped `DeleteByFile`
wipes the other indexer's rows. This branch does not touch
`internal/docindex`.

### v4.17-scheduled-reclaim — the store cleans itself up, on a schedule, across every project the server fronts (2026-10-20)

> **Trigger:** an operator asked why LeanKG was eating the disk, and the
> answer was a measurement, not a hunch. On the self-host, 2.9 GB of LeanKG
> footprint resolved to: a 1.2 GB bulk index of the portfolio root that
> nothing could reach, 538 MB of stale binary copies, a 117 MB manual
> backup, and — inside the live stores — 18,438 rows belonging to two
> ABANDONED embedding collections.
>
> The abandoned collections were the interesting part. `emb_stamp` keeps
> every model a store ever embedded with, and the vectors and
> `embedding_state` rows under each one live forever:
> `ClearVectors` is called only for the CURRENT model, when its stamp
> drifts (internal/embed/run.go:224). Nothing ever dropped a collection
> the model id no longer named. The L3 rung searches exactly one
> collection — the one under the embedder's model id (core.rungSemantic)
> — so the other two were pure weight: 27 MB of vectors and 18,438 state
> rows in the leankg store alone, and the next model swap would double
> it again.
>
> The second finding was bigger: the maintenance pass ran on the DEFAULT
> project's store and nothing else. A serving process fronts every
> `LEANKG_PROJECT_DIRS` project — 286 of them on the self-host — and the
> routed projects accumulated orphans with nothing ever reclaiming them.

**Landed:**

- **The reclaim sweep is part of the maintenance pass.** One pass now
  purges, then reclaims: orphan edges (the ones pointing INTO a deleted
  file, which `DeleteByFile` does not own), orphan vectors (the residue
  `leankg-embed` reports as Orphans), and vector collections under a
  model id nothing queries any more. The sweep runs BEFORE the vacuum,
  because the sweep returns rows to the freelist and the vacuum hands
  the freelist to the filesystem — the other order reclaims the space an
  interval late.
- **The live collection is named by the query path, so the purge cannot
  guess wrong.** The keep set is the embedder's model id, which is
  precisely the collection the L3 rung queries. A server with no embedder
  wired has an EMPTY keep set, and an empty keep set is a no-op: a
  process that cannot say which collection is live must not be able to
  delete it.
- **A store whose keep collection is ABSENT is BEHIND, not STALE.** The
  first fleet run got this wrong and paid for it — see the incident
  below. The rule now is: the sweep only drops a collection when the
  store HAS the keep collection, so a store that has not caught up with
  the current model keeps its vectors instead of losing them.
- **The pass is a FLEET.** It sweeps the server's own project and every
  project the server routes to, each opened for the pass and closed
  again (the serving process does not want 286 stores resident), and only
  when its store already exists on disk — opening a missing one would
  CREATE it, and its schema, for a project nobody has indexed.
- **`leankg gc --keep-model ID`** exposes the same purge to an operator
  who runs a store with no server in front of it. Without the flag every
  collection is kept, which is the pre-existing behavior.

**Verified live** (2026-10-20, the built binary against real stores):
a seeded second collection was dropped by the server's own ticker
(`maintain: swept … 1 stale collection(s) (500 vectors)`) and by
`leankg gc --keep-model embeddinggemma-2`; a three-project server swept
all three; a second pass over the same stores was a no-op.

**The first fleet run destroyed 30,680 vectors, and the fix is the rule
it violated.** The fleet's first pass dropped the ONLY collection of
three projects (`svc-a` 22,064, `svc-b` 5,332,
`svc-c` 3,284). The cause: those stores were embedded under
model id `local` — the old default, before `LEANKG_EMBED_MODEL` became
`embeddinggemma-2` — while the server's embedder reported
`embeddinggemma-2`. The sweep saw a collection outside the keep set and
dropped it, and a store whose only collection is dropped has nothing
left to search. Those three projects' L3 was ALREADY degraded (the
server searched for a collection they did not have), which is a truth
about the store, not a licence to delete it: the vectors were the
project's searchable content, and an operator mid-migration needs them
or has to re-embed them.

The rule is now **"drop a stale collection only when the store HAS the
keep collection"**. A store that has not caught up with the current
model is BEHIND, not STALE. The regression is pinned by
`TestDeleteStaleStampsKeepsACollectionTheStoreDoesNotHaveTheKeepFor`
and `TestPassKeepsACollectionWhenTheKeepOneIsAbsent` — the E2E that
should have caught it seeded the keep collection in every fixture, so
it passed for the wrong reason, and the fleet was the first place the
gap showed. The three projects were re-embedded under
`embeddinggemma-2` afterwards, which also repairs their L3.

**Left alone on purpose.** The `leankg writer` gets the orphan sweep and
the vacuum (it is the process that produces the garbage) but NOT the
stale-collection purge: it has no query embedder, so it cannot name the
live collection. Dropping a collection is not recoverable; leaving one
behind costs disk.

### v4.19-store-page-size — a vector row no longer owns a whole page (2026-10-21)

**Trigger:** a `dbstat` measurement of the live leankg store's own pages. The
`embedding_vectors` table held 46,936,064 bytes, of which **22,256,720 bytes —
16 % of the whole 138,678,272-byte store — was unused page space**, and the
rows were one per page: 11,429 rows, `AVG(LENGTH(vec))` = 2,048.0, and not one
overflow page.

**The arithmetic.** With `page_size = 4096` the max local payload is
`usable − 35 = 4,061` bytes, and one vector row is 2,134 bytes (a 2,048-byte
float32 blob for 512 dims plus its row overhead). **Two rows never fit in one
page**, so every vector owned a whole 4 KiB page with 1,948 bytes (48 %) of it
empty. With `page_size = 8192` the max local payload is 8,157 and three rows
fit per page: ~2,734 bytes per vector.

**What changed**

- **A NEW store is created with the 8 KiB page.** The order is the whole
  trick: SQLite keeps the page size in the file header, and switching the
  database into WAL writes that header, so the page size has to be set BEFORE
  the journal mode — which is why a new store does not take `journal_mode`
  from the DSN (the driver's pragmas run at connect, before the page size can
  be set on an empty file).
- **An EXISTING store keeps its page size.** SQLite adopts a new one only
  while a VACUUM rewrites the file, and rewriting a live store's file layout
  is an operator's decision, not this package's.
- **The upgrade is opt-in and lossless:** `leankg vacuum --page-size 8192`
  runs `PRAGMA journal_mode = DELETE` → `PRAGMA page_size = N` → `VACUUM` →
  `PRAGMA journal_mode = WAL` (a WAL database cannot change its page size at
  all), and it counts the vector rows before and after: a rewrite that lost a
  vector is a bug, not a compaction, and the count says so.

**Measured, on a 300-vector store:** 1,236,992 bytes at 4 KiB against
**835,584 bytes at 8 KiB — 32.4 % smaller**, with every vector byte-identical.

**Not done, on purpose:** the vector blob format is unchanged and
`sqlite-vec` is not adopted — it would invalidate every existing vector and
force a full re-embed.

**Tests:** `internal/store/pagesize_test.go`.
`TestNewStoreUsesTheLargerPageSize` — verified to FAIL on `origin/main`
("a new store has page_size 4096, want 8192") and PASS on this branch.
`TestExistingStoreKeepsItsPageSize`, `TestUpgradePageSizePreservesEveryVector`
(hash of every vector byte, before and after), `TestUpgradePageSizeRefusesAnImpossibleSize`.

### v4.18-serve-bind-loopback — a wildcard bind is refused, not warned about (2026-10-21)

> **Trigger:** the fix wave measured the live server instead of reasoning
> about it. `leankg serve --rest :9700` bound the REST listener to the IPv6
> wildcard and every LAN interface, and with no `LEANKG_TOKEN_*` in the
> environment and no token in the store the auth gate was OFF — so every
> caller resolved to Admin.
>
> ```
> curl http://<internal-host>:9700/api/v1/status      → 200
> POST http://<internal-host>:9700/v1/default/banks/lanprobe-1792524856/memories
>                                                     → 200 {"written":1}
> ```
>
> A LAN host read the project graph, wrote to the memory banks, and could
> index. The code KNEW: `warnIfExposed` logged "every caller is Admin" and
> then bound the listener anyway. A warning is not a control.

**Landed:**

- **The refusal replaces the warning.** `internal/servebind` holds the
  policy; `cmd/leankg/main.go` applies it to the MCP, REST and ConnectRPC
  listeners before any socket is bound. A non-loopback address with the gate
  OFF is an error, and the error names both ways out: bind `127.0.0.1`, or
  configure a token first (`leankg auth token create`, or
  `LEANKG_TOKEN_ADMIN` / `_CONTRIBUTOR` / `_VIEWER`). The rule mirrors the
  dashboard's existing precedent (`internal/dashboard.CheckListen`).
- **The ConnectRPC listener had no exposure check at all** — it was never
  in the warning path, so it is now covered by the same rule, as is the MCP
  listener (the surface that indexes and imports, so the widest door of the
  three).
- **The UI listener is deliberately excluded.** The dashboard is public by
  design — the Render demo serves `leankg serve --read-only --ui :${PORT}`
  to the internet — so it keeps its loud warning instead of a refusal. That
  is a conscious exception, not an oversight.
- **Loopback is untouched.** The omp memory backend depends on
  `http://127.0.0.1:9700` (hindsight-compat), and the default MCP bind was
  already `127.0.0.1:9699`; both keep working with no token at all.
- **The shipped commands are loopback-correct.** The docs and the install
  script showed `--http :9699 --rest :8080` wildcard forms; they now show
  `127.0.0.1`. The xdev autoStart recipe (which spawned the wildcard and
  duplicated the launchd supervisor's port) binds loopback too.

**The test that should have caught it did not exist.** The old
`TestExposedWithoutAuth` pinned the WARNING RULE — a boolean predicate that
said "this address is exposed" and then let the caller ignore it. The new
`cmd/leankg/servebind_test.go` checks the PROCESS: a non-loopback `--rest`
with no token must exit non-zero with the actionable message, the same bind
with a token must come up, the loopback REST listener must still serve, and
the RPC and MCP listeners must refuse too. On the pre-fix code the same
test sees "leankg serve (REST) on :49313" and fails.

**Verified:** `go build -p=2 ./...`, `go vet ./...`, `gofmt` clean,
`go test ./cmd/leankg/ ./internal/servebind/ -count=1` green; the regression
test fails on `origin/main` (the server binds and answers) and passes on
this branch (the server refuses with the fix named).

### v4.19-registry-auto-prune — the registry forgets nothing on its own, and a store whose root moved is reported (2026-10-21)

> **Trigger:** auditing the fleet registry against the live self-host. The
> registry is the SERVER-side project table — the org-scale list of what a
> deployment serves (9 registered projects on the live fleet). Two facts
> about it were measured:
>
> ```
> grep -rn "portfolioreg.Prune\|portfolioreg.Forget" --include=*.go .
>   → cmd/leankg/portfolio.go:119   (the manual --forget verb)
>   → cmd/leankg/portfolio.go:139   (the manual --prune verb)
> ```
>
> One caller each, both a human at a terminal. **Nothing pruned the
> registry automatically**, so a row for a project that left the fleet
> outlived the project forever — the same failure the T0 manifest already
> records ("84 of 108 registered rows had a deleted directory", 2026-10-11),
> and the fleet kept answering questions about directories that no longer
> existed.
>
> And "the store is present" was a pure ENOENT probe
> (`portfolioreg.go:408-430`): a store whose **recorded index root** no
> longer matches the directory it sits in counted as present. Measured on
> this machine: `<other-repo>/backend/svc-e/.leankg/leankg.db`
> (14.3 MB) records the root `<other-repo>/group-p6/svc-d` — a
> directory that is GONE — while the directory it now sits in is a
> different, live git repo. That store can never be repaired either: the
> index root guard (`internal/index/index.go:185-206`) refuses to walk a
> store from a different root, because every path in a store is relative
> to the root it was built from. It is dead weight that no sweep, doctor
> or route can see.

**Landed:**

- **`AutoSweep` is the automatic prune** (`internal/portfolioreg/sweep.go`).
  It forgets the rows whose project directory is gone and reports the rows
  that need a human. It is safe to run unattended on the live registry: it
  removes **registry rows only**, never a file; a row whose directory is
  still live is never removed, whatever state its store is in; and a sweep
  of a healthy registry changes nothing at all. A missing registry is an
  empty report, not an error.
- **`CheckStore` says what a project's store actually is**, opening it
  READ-ONLY: `ok`, `no_store`, `unreadable`, or `root_mismatch`. A
  `root_mismatch` — the store records an index root that is not the
  directory it lives in — is **reported, never deleted**. The store file
  and the row both survive; only a human can decide whether to rebase the
  root or forget the project.
- **The rule for a row with no store is now explicit.** A registry row's
  life is bound to the project **DIRECTORY**, not to the store. A
  registered project whose directory is still a live project keeps its row
  even when it has no store (registered, never indexed — a legitimate
  state, and the `games` row in the live registry is exactly that), and a
  row whose directory no longer exists goes. Before this, that rule lived
  only implicitly in the manual `Prune` verb, and nothing automatic
  applied it.

**The caller is wired.** The sweep rides the SAME tick as the store
maintenance in the serve path (`cmd/leankg/main.go`): the fleet-target
callback `maintain.RunFleet` runs once per pass, so the registry is swept
as often as the fleet is maintained, with no second ticker. It is quiet on
a healthy registry — the log line prints only when a row was removed or a
root mismatch was found. Under `--read-only` the whole maintenance block
is skipped, so a reader never writes the registry.

**Verified:** `go build -p=2 ./...`, `go vet ./cmd/leankg/ ./internal/portfolioreg/`,
`gofmt` clean, `go test ./cmd/leankg/ ./internal/portfolioreg/ -count=1`
green. Each of
the three regression tests fails on `origin/main` (`22dd194`) — the sweep
API does not exist there — and passes on this branch. The root-mismatch
test plants its root through `index.RebaseRoot`, the indexer's own writer,
so a rename of the root key fails the test instead of silently blinding
the detection. The caller's own tests (`cmd/leankg/registrysweep_test.go`)
pin both halves: that the sweep forgets a vanished project and keeps a
live one, and — by reading `main.go`, the way internal/index's label guard
does — that the serve path actually CALLS the sweep inside the
maintenance tick.

**Measured on the live registry** (run against a COPY of
`~/.leankg/portfolio.db`; the live file was never opened for write):

```
removed=0 kept=9 no_store=1 unreadable=0 root_mismatch=0
  NO_STORE <scan-root>/games
```

The live registry has no row whose directory is gone, so the sweep
removes nothing — a healthy registry is untouched. The one `no_store` row
is `games`: a live directory with real content (`HACKATHON.md`,
`MOBILE.md`, `RULES.md`, …) and no `.leankg` store — registered, never
indexed. The sweep reports it and keeps it, which is the rule above
applied to the live fleet.

### v4.16-project-selector-fail-closed — an unknown project no longer answers from another one (2026-10-20)

> **Trigger:** reviewing the v4.15-mcp-project-scoping work on the live
> 286-project self-host. The schema now tells the model to name a project,
> so the model names one — and a name that matches nothing came back with
> an answer anyway.
>
> ```
> {"project":"totally-not-a-real-project-xyz"}
>   → the leankg project's status, 11,246 elements, no error
> ?project=totally-not-a-real-project-xyz
>   → HTTP 200
> ```

> The serve process's cwd is the leankg repository, and on the self-host that
> repository is a REGISTERED project. The resolver canonicalized a bare name
> against the cwd and then walked up the filesystem, so a name that matched
> nothing climbed to the cwd and resolved to that project. That is the
> silent wrong-project fallback FR-ZCP-02 forbids, and it is the exact
> failure the fail-closed rule exists to prevent: a confident answer built
> from the WRONG graph, handed to a model that asked about a repository
> that is not there.

**Landed:**

- **The ancestor walk is for paths only.** A path says "this place"; a bare
  name says "this project". A name now matches a project's basename or
  errors. The order changed for paths too: a path inside a registered
  project resolves to THAT project even when its basename is also another
  project's name.
- **The two errors are actionable.** "unknown project" says how to pick one
  — the absolute path of the repository you are in, since a path inside a
  project resolves to that project — and lists the known projects as name
  and path, bounded to 10 with a count of the rest. "ambiguous" names the
  candidates instead of only saying that some exist.
- **A path to a file that does not exist yet routes to its project.**
  `EvalSymlinks` fails outright when the leaf is missing, so a
  not-yet-created file came back unresolved while the project directory it
  points into came back resolved, and the two never compared equal.
- **The agent protocol says what THIS surface requires.** The initialize
  response carried one hedged sentence for every surface ("project= is
  required only on multi-project HTTP servers") — a condition the model
  cannot evaluate, since it sees the tool list and not the server's
  environment. A multi-project server now says the project is REQUIRED and
  how to supply it; a server that serves one project says it is fixed.

**The test that should have caught it passed for the wrong reason.** The
rule "an explicit unknown key never falls back to the default" had a test,
and it was green — because the test process's cwd was not a registered
project, so the walk climbed out of the repository and found nothing. The
new test puts the cwd INSIDE a registered project, which is the live
configuration.

**Verified:** `go test ./internal/projects/ ./internal/mcp/ ./cmd/leankg/`,
`go vet ./...`, `gofmt` clean; live on the 286-project self-host, a bogus
project NAME is now refused with the actionable error (an absolute path
outside every project already was), and `?project=<bogus name>` answers
404 instead of the cwd project's data.

**OD1 is closed.** The xdev autoStart recipe bound the wildcard `:9699`
while the launchd supervisor holds `127.0.0.1:9699` — different address
families, so the duplicate bound successfully and a client resolving
`localhost` to `::1` reached the DUPLICATE (a single-project server, since
the recipe sets no `LEANKG_PROJECT_DIRS`: its schema did not require a
project, and its answers came from the wrong graph). The recipe now binds
`127.0.0.1:9699`, and the duplicate was re-created on purpose to measure
it: `bind: address already in use`, and `lsof` shows the supervisor as the
only listener.

### v4.18-no-migrate-on-read — a read must not rewrite the store it reads (2026-10-21)

**Trigger:** a read-intent MCP query mutated the store of the project it
asked about. `Config.open` (`internal/projects/projects.go`) opened a ROUTED
project's store and then called `st.Migrate()` on it, on the way to answering
a query. Two consequences, both measured:

- **A query migrated a store that was behind.** The routed project's schema
  was rewritten in the read path, where nobody asked for a write — and the
  fleet doctor's "behind by N" verdict then depended on WHO looked first.
- **A query created a project that was never indexed.** Opening a missing
  store read-write CREATES it, so one query against an unindexed project
  left a store, a schema and a `.leankg/` directory behind, and the project
  then looked indexed forever. Measured with the engine's own probe: after a
  read-only open the file did not exist, after the read it did, and a
  read-write open with no schema answered `no such table: code_elements` —
  a broken store, materialised by a question.

**The rule the codebase already knew.** The maintenance fleet in
`cmd/leankg/main.go` opens a routed project only when
`maintenanceStoreExists` says there is a store, and says why in a comment:
*"Only a store that already exists: opening a missing one would CREATE it
(and its schema) for a project nobody has indexed yet."* The router did not
follow it, and the writer verbs did not either (they now refuse, naming the
store and the command that creates it).

**Why a per-request intent cannot fix it.** The router opens a routed project
with the SERVER's context and caches ONE handle per project directory
(`Router.Open` → `Router.EngineFor`), and the HTTP MCP surface serves reads
AND writes over that same handle. The MCP layer knows the tool of each call,
but the open happens once, before the call. So the intent cannot reach the
open — the fix has to be structural.

**The fix — the read path reads, the write path writes:**

- **`internal/projects/projects.go`** — `Config.open` no longer migrates. It
  asks first whether there is a store to serve (`store.Exists`: a `stat` for
  sqlite, a read-only probe for postgres) and refuses a project that has
  none: *"project alpha is not indexed: no store at …/.leankg/leankg.db — run
  `leankg index …` to create it"*. A refused project leaves nothing behind —
  no store, no schema, no `.leankg/` directory.
- **`internal/core/core.go`** — the write path owns the schema:
  `Engine.Import` migrates the store it is about to write to, for the
  actions that write to the store (`docs`, `prd`, `repo`, `dir`,
  `ontology`). The memory actions write markdown files, and the compress
  read reads, so neither migrates. A read-only store is left alone: the
  write that follows reports the refusal itself, which names the real cause.
- **`internal/store/existence.go`** (new) — `store.Exists` and
  `store.SQLitePath`, the "is there a store to serve" question, asked without
  writing.
- **`internal/store/store_pg.go`** — `(*PGStore).Mode()`, the PostgreSQL
  twin of `(*Store).Mode`, so the read-only check covers both backends.

**Consequences, stated rather than hidden.** An import into a routed project
that has NO store is now refused ("not indexed — run `leankg index <dir>`")
instead of silently creating a schema; an indexed routed project still
accepts writes, and its store is migrated by the write path. A routed project
whose store is behind is no longer silently migrated by a read — the doctor's
verdict becomes stable and honest (the pre-017 stamp read is already
tolerant, see `v4.18-stamp-pre017`).

**Verified:** `go build -p=2 ./...` clean; `go vet ./...` clean; the three
regression tests fail before the change and pass after it (a read leaves
`schema_migrations` untouched on a genuine pre-017 store; a project with no
store is refused and leaves nothing behind; an import migrates the store it
writes to).

## Dogfood waves 1-24 (FR-SELF-04, PR #449)

These are the loop's own entries, kept as the record of what it found and
measured. Most of them were landed separately, in the newer line above, with
newer designs: the name arm became `v4.15-name-arm-rarity`, the fusion weight
became `v4.15-fusion-weight` and #535, the annotation guard became
`v4.15-annotation-target`, the bench became `v4.15-retrieval-instrument` and
#533, the extractor identity became #534. Where a wave and that line differ,
the line above is the shipped one; what follows is the evidence the loop
produced, and the parts of it that line did not carry (the store the refusal
searched, the memory write target, the REST list shapes, the advertised
contract).

### v4.18-stamp-pre017 — the L3 rung names the read error instead of a collection that was never missing (2026-10-21)

**The defect, measured.** The L3 rung degraded on a store that had never
run migration 017 (`embed-stamp-text-cap`), and it named a cause that was
false. `internal/store/vectors.go` read the stamp with one unconditional
statement:

```sql
SELECT model_id, revision, dimensions, distance, provider,
	COALESCE(chunker_version, 0), COALESCE(query_prefix, ''), COALESCE(document_prefix, ''),
	COALESCE(text_cap, 0)
	FROM emb_stamp
```

`text_cap` came with migration 017. On a store that has not run it, the
column does not exist, and the whole read dies with
`OperationalError: no such column: text_cap` — the `COALESCE` protects
against a NULL *value*, not against a missing *column*.

Then `internal/core/core.go` made it worse:

```go
stamp, err := e.st.Stamp(modelID)
if err != nil || stamp == nil {
	return degrade(fmt.Sprintf("no vector collection for model %s; degraded from L3", modelID))
}
```

The read error was swallowed into the missing-collection branch, so the
operator was told **"no vector collection"** about a store that holds
**2314 vectors**. The advice that follows a missing collection is a
rebuild; a rebuild cannot fix a column that the reader cannot name, so the
operator was sent to do work that could not have helped, against a cause
that was not the cause.

**What is fixed.** The stamp read and write now follow the columns the
store's schema ACTUALLY has: the optional columns are probed once per call
(`pragma_table_info('emb_stamp')` on sqlite, `pg_attribute` on PostgreSQL),
and an optional column the schema does not have is projected as its
documented default — `text_cap` 0 = "cap never recorded", `chunker_version`
0 = "unversioned", empty prefixes. The row shape, and the scan behind it,
never change with the schema version, so a pre-017 store reads and writes
its stamps. The PostgreSQL twin gets the same treatment (PG 16 is the last
version before the cap column; sqlite has no 016, so its pre-017 schema is
015).

The degrade reason now separates the two failures the old line conflated:

- a stamp that could not be READ →
  `vector collection stamp for model <id> could not be read (<error>); degraded from L3`
- a collection that genuinely does not exist → unchanged:
  `no vector collection for model <id>; degraded from L3`

The read error is surfaced verbatim, so the operator can see the column the
reader could not find. A healthy L3 says exactly what it said before.

**Tests.** `TestStampReadsPre017Store` and
`TestWriteStampOnPre017Store` (sqlite) and `TestPGStampReadsPre017Store` /
`TestPGStampAfterMigratingPre017Store` (PostgreSQL, gated on
`LEANKG_TEST_PG_URL`) build a REAL pre-017 store — the engine's own
migration DDL, applied in order, up to version 015 (sqlite) / 016 (PG),
with 017 NOT applied — and assert the stamp reads back with `text_cap` 0
and the identity intact. `TestStampAfterMigratingPre017Store` pins that
the migration still turns the store into a normal one: the legacy row reads
as "cap never recorded" and a stamp written afterwards records its cap.

`TestL3DegradeReasonNamesUnreadableStamp` and
`TestL3DegradeReasonStillSaysNoVectorCollection` (internal/core) pin the
two reasons apart: the unreadable stamp names the read error and does NOT
claim a missing collection; the missing collection still says "no vector
collection".

Verified: `go build -p=2 ./...`, `go vet ./...`, `go test ./internal/store/
./internal/core/ -count=1` green (embed env cleared). Each new test was
checked to FAIL on `origin/main` — the store tests with the defect's own
`no such column: text_cap`, the core test with the false reason
`"no vector collection for model deterministic-4; degraded from L3"` — and
to PASS on this branch.

### v4.19-telemetry-retention — the ledger must be swept, and it must shrink (2026-10-21)

**Trigger:** the telemetry ledger audit of the live self-host. Four defects
in `internal/telemetry`, all of them the same class: the ledger grows
forever and nobody notices, because nothing enforces the retention window
that the config promises.

**D.1 — the sweeper was installed only when capture was on.**
`internal/telemetry/open.go` returned `Nop{}, nil` when the effective level
was `Off`, *before* `OpenSQLite` and `startRetention`. With capture off
there was therefore no ledger and no sweeper; a ledger that already existed
was never reclaimed, and the gap lasted until the next consent reload.
The retention window is a promise about the ledger's size, not about
whether the server records anything today, so the sweeper now runs for a
ledger that exists whatever the capture level is. The sweeper is keyed by
ledger path, so the two open paths (the normal open and a later consent
reload) share one ticker over one file instead of racing two.

**D.2 — the sweep error was discarded.** `retention.go` ran the sweep
under a one-minute timeout and dropped the error (`_, _ = …`), so a failing
sweep was invisible: the ledger kept growing and nothing said why. The
error is now logged *and* recorded in the ledger's `meta` table under
`last_error`, so it is visible to a later `leankg telemetry status` read and
not only to whoever was watching the log.

**D.3 — the purge never touched `ab_runs`.** The purge listed `calls`,
`memory_events`, `session_links` and `sessions`, while the A/B runs table
was inserted into at the same rate and never deleted. It is now purged with
the same retention window (`imported_at < cutoff`).

**D.4 — the ledger never shrank.** The DSN set no `auto_vacuum`, so
`PRAGMA incremental_vacuum` is a documented no-op on that file: the freed
pages stayed on the freelist and the file only ever grew. Measured on the
live `~/.leankg/telemetry.db`: 10,063,872 B plus a 3,135,352 B WAL,
`auto_vacuum=0`, `freelist_count=0`, `page_count=2464`, holding 12,148
calls / 2,937 memory_events / 735 sessions at ~1,118 calls/day — no purge
had ever run. A ledger created from now on is created with
`auto_vacuum=INCREMENTAL`, the purge runs `PRAGMA incremental_vacuum` to
hand the freed pages back, and the sweep runs
`PRAGMA wal_checkpoint(TRUNCATE)` so the `-wal` file does not keep growing.
An existing ledger needs the one-time `PRAGMA auto_vacuum=INCREMENTAL;
VACUUM;`, exposed as the opt-in `telemetry.EnableIncrementalVacuum` — it
rewrites the whole file, so it is never run automatically on a live ledger.

The default retention window stays 30 days (`DefaultRetentionDays`): the
calls ledger costs ≈8.7× the bytes per usage unit of `context_metrics`
(230 B/row), so the window, not the vacuum, is the real lever.

**Regression tests** (one per defect, `internal/telemetry/retention_regression_test.go`),
each verified to FAIL on `origin/main` and PASS on this branch:
`TestOpenWithCaptureOffStillSweepsAnExistingLedger` (main: "Open returned
Nop for an existing ledger"), `TestRetentionSweepErrorIsRecorded` (main:
"the sweep failure was dropped: no \"last_error\" row in meta"),
`TestPurgeRemovesExpiredABRuns` (main: "the expired A/B run survived the
purge"), `TestPurgeReclaimsPagesAndTruncatesTheWAL` (main: "auto_vacuum =
0, want 2 (INCREMENTAL)").

### v4.35.0-the-second-wire-cannot-say-what-it-refused — ConnectRPC (2026-10-01)

**Trigger:** wave 24 of the loop (FR-SELF-04, still on PR #449), the axis after wave 23: **the other transport.** ConnectRPC serves the same engine over a second wire with its own generated descriptor, and nothing in the previous twenty-three waves had driven it.

**The defect is bigger than a message.** The descriptor types `args` as `map<string,string>` — a protobuf comment on the field even says clients "may send typed values over other transports", which is true and is also the whole problem. Over this wire **every non-string action argument is unreachable**: `limit`, `depth`, `insert_line`, `retained_through_user_turn`, and the array-valued `turns`. An agent that learned the contract over MCP, where `args` is a free-form object taking any JSON value, and replays it here gets a protobuf type error. Wave 23 fixed the advertisement; this wave found that the second wire does not merely *describe* a different contract — it **cannot express the same one**.

And the refusal was the wave-23 class at its worst:

```
unmarshal message: … proto: (line 1:48): invalid value for string field value: 2
```

It names `value` — a descriptor field the caller never sent — not `depth`, the argument they did. A client reading that cannot tell which of its arguments was refused, so a confident agent concludes its request was malformed and retries it identically.

**What is fixed and what is not, stated plainly.** The descriptor is generated code and the repository keeps **no `.proto` source**, so retyping the map to `map<string, google.protobuf.Value>` is a schema change with no regeneration story — a product decision this loop does not make unilaterally, and the wave does not pretend otherwise. What *is* a fix is legibility: the codec's refusal is translated where it is written, into a sentence that shows the rejected value, states the wire's limitation, and names a surface that does accept it:

```
args value 2 is not a string and this wire cannot carry it: this ConnectRPC
descriptor types args as map<string,string>, so only STRING action args reach it
(over MCP the same call takes any JSON value); send it as a string here, or use
the MCP or REST surface for typed args (…the codec's own wording, kept)
```

The codec's detail is kept in parentheses so nothing is lost; the actionable sentence leads. It has to be an HTTP wrapper rather than service code because the failure happens while **decoding** the request, before any handler and before any interceptor runs — the service cannot see a request it never received.

**The honest limit, recorded rather than papered over:** the codec reports a byte OFFSET, not a field path, so the argument's KEY is not recoverable here. Recovering it would mean buffering every request body to improve one message, which is the wrong trade. The answer gives the caller what they can act on — what they sent, why it cannot go, where it can.

**Tests:** `TestTheSecondWireRejectsTheSameShapeTheFirstDoes` (the top-level `limit` works on both wires; the `args` form MCP silently overrides is REJECTED here, and the answer must lead with the wire's limitation) and `TestNonStringArgsAreNamedOnRefusal` (a number and an array each get a refusal that shows the value and names a surface that accepts it). Full suite green (54 packages), `go vet ./...` clean, `gofmt` clean.

**Loop status: 32 defects found, 32 fixed, 0 open** across twenty-four waves — and the wave's other finding is a decision the loop is NOT taking silently: **the second wire's `args` cannot carry typed values, and retyping the descriptor needs a `.proto` source this repository does not have.** That is recorded here as an open schema question rather than patched around, because a workaround that hides it would be the twenty-fifth instance of the class this loop exists to remove.

### v4.18-status-health-signal — healthy is derived, not asserted (2026-10-21)

**Trigger:** the fix wave's severity ranking put "status reports FALSE
HEALTH" fourth. The measurement is one line of code — `internal/core/core.go`
assigned `"healthy": true` as a CONSTANT, and `embeddingsState()` swallowed
the one read whose failure could still degrade a delivered payload:

```go
"healthy": true,                        // the only assignment in non-test code
...
stamps, err := e.st.Stamps()
if err != nil { return []map[string]any{} }   // the error is SWALLOWED
```

So a store whose `emb_stamp` table could not be listed published
`"embeddings": []` — an empty list that reads as "no embeddings configured" —
next to `healthy: true`, while the store actually held thousands of vectors.
The operator was told the store had no embeddings; it had thousands, and the
failure was invisible in the payload entirely.

**The rule, now written down:** `healthy` is true iff every read that FEEDS A
PUBLISHED FIELD succeeded.

- The inventory counts (elements / relationships / files / by-type /
  watermark) already fail the whole call when they cannot be read, so they
  never reach a payload — a delivered payload means those succeeded.
- The embeddings layer was the one read left that could still degrade a
  delivered payload. It now decides `healthy`: a store whose stamps listing
  fails is NOT healthy.
- Reads whose failure simply OMITS their field (`space`, `last_embed_run`)
  publish no substitute value, so they do not falsify the payload either.

**The failure is named, not swallowed.** A failed stamps listing returns the
error instead of an empty list; the payload carries `embeddings_error` with
the cause, and the `embeddings` list is published as **null** (unknown), not
as an empty array. That is what makes the two cases distinguishable: an
empty ARRAY means "the read succeeded and there are no embeddings
configured", a null list plus `embeddings_error` means "the read failed".
A per-model vector-count failure is reported the same way — the models that
could be counted are still published, the failed one is named in the error.

**Provider reachability stays a separate fact.** `query_embedder.reachable`
is its own field with its own error: an unreachable query provider degrades
the L3 rung, it does not make the store unreadable, so it never touches
`healthy`. A healthy store with a dead provider is healthy, and a degraded
L3 is reported where the agent looks for it.

**A healthy payload is byte-for-byte what it was:** the same fields, the same
`healthy: true`, no `embeddings_error` key. Only the failure case adds a
field, so existing consumers and the golden payload are untouched.

**Tests:** `TestStatusUnhealthyWhenEmbeddingsReadFails` (a store whose
stamps read fails reports `healthy: false`, names the cause in
`embeddings_error`, publishes no list, and still delivers the rest of the
payload — verified to FAIL on the pre-fix code), `TestStatusHealthyStoreReportsHealthy`
and `TestStatusHealthyStoreWithoutEmbeddings` (a readable store is healthy
either way, and the no-embeddings case publishes an EMPTY list with no
error — the other half of the distinction), and
`TestStatusProviderUnreachableIsNotUnhealthy` (a dead query provider does not
make the store unhealthy). `go build -p=2 ./...` and `go vet ./...` clean;
`go test ./internal/core/ ./internal/mcp/ -count=1` green with the embed
env cleared.

### v4.19-memory-lifecycle — a memory row the agent cannot delete, and a dedupe that can never fire (2026-10-21)

**Trigger:** the self-host audit, reading the live leankg memory bank
`xdev-gateway.jsonl`: 448 rows for 304 distinct bodies, the worst group 67
copies of one 46-byte body, and a recall for that body returned the same
sentence 72 times.

**C.1 — the dedupe that can never fire.** The recall path dedupes on the row
`id`, but the id is minted per WRITE (`"<unixnano>-<index>"`), so two rows of
the same body never share one and the dedupe never fires. The rewrite path
that could collapse them selects rows by `metadata.document_id`, and 666 of
the 756 live rows had none. **Seam:** the row's identity. A row written
without a client document id now carries a content identity — the sha256 of
the normalized body — as its `document_id` fallback, and the write path drops
the rows that identity supersedes before it appends. Rows the client owns
(an explicit `metadata.document_id`) are exempt: the Hindsight
replace/append contract is theirs, and a chunked document keeps every chunk.

**C.2 — no delete for bank rows on the MCP surface.** The only delete in the
system was the REST route (`DELETE /v1/default/banks/{bank}/documents/{id}`),
so an MCP client — the primary surface for the omp memory backend — could
never remove a memory row. The import tool's command enumeration now carries
`delete_document`, resolved through the one bank-resolution path
(`memory.WriteBank`), answering with the deleted-row count.

**C.3 — compaction touched only the FTS side.** `Compact()` reclaimed the
FTS index and left the bank JSONL alone, so the duplicates stayed on disk
where the source of truth lives (~88.6 KB/day, ~45 rows/day). The compaction
now rewrites every bank file with the duplicate rows collapsed, crash-safely
(temp file + rename) and with no row lost — a line that does not parse is
kept verbatim.

**C.4 — memory maintenance never reached the fleet.** The fleet builder set
`Mem` only for the default project, so the routed projects' memory indexes
were never compacted (measured: `xdev/.leankg/memory/index.db` at 4 KB plus a
124.8 KB WAL, untouched for a week). The fleet now opens the memory layer of
every routed project that HAS one; a project without one is skipped, because
opening the layer would create the tree.

**C.5 — the stale memory vector collection.** `dense.go` keys vectors by
model, so a collection under a model id nobody queries any more is never
collected: the live index held 427 vectors (655,872 B) under
`local|bge-small-en-v1.5-f16.gguf|local|384` next to the live collection's
690 rows (1,413,120 B). The sweep mirrors the store-side stale-stamp sweep:
the collections that are not live go, and with no live collection known
nothing is dropped at all.

**Tests:** `internal/memory/contentid_test.go` (the same body retained 3
times leaves ONE row and recalls once; distinct bodies all survive; a
client-owned chunked document keeps every chunk; an explicit replace still
wins; a rewrite leaves no temp file and loses no row),
`internal/memory/compaction_test.go` (after compaction the bank holds one
copy of a duplicated body and every distinct body survives),
`internal/memory/lifecycle_test.go` (the stale collection is swept, the live
one survives, and a sweep with no live model known removes nothing),
`internal/mcp/delete_document_test.go` (an MCP `import` command that deletes
a document removes exactly that row, a delete without a document_id is
refused, the schema advertises the command) and
`cmd/leankg/fleetmemory_test.go` (one fleet pass compacts the memory index of
every project that has one; a project without one gets no memory tree).
Every one of them was verified to FAIL on `origin/main`.

### v4.34.0-the-advertised-contract — a call the agent cannot form is not published (2026-10-01)

**Trigger:** wave 23 of the loop (FR-SELF-04, still on PR #449), enumerating the last axis the previous twenty-two waves had not touched: **the MCP wire itself** — the schema an agent reads to decide what to call, and whether every advertised call can actually be formed from it.

**The defect is in the ADVERTISEMENT, not the engine.**

1. **Two names for one value, with no statement of which wins.** The query schema advertises a top-level `limit` and an `args.limit`; the engine reads the top-level one for `search` and the graph verbs, and `args.limit` only for the full-scan tools. Live, on this repository:

   ```
   {"action":"search","query":"rank","limit":2}                      -> 2 hits
   {"action":"search","query":"rank","limit":2,"args":{"limit":1}}   -> 2 hits
   ```

   An agent that reads "`args` carries limit" and sends both gets the other one. The precedence was never wrong — every transport reads the top-level — but the schema presented two names and said nothing about which wins.
2. **Six ontology sub-commands advertised nowhere.** `matches`, `trace`, `status`, `concept_search`, `feature_flow`, `traceability` all work; `args.cmd` was one sentence of prose naming none of them, so an agent could not enumerate what it may ask for.
3. **Four advertised actions unusable without an argument the schema never mentions where it matters.** `path` needs `args.to`, `pattern` needs `args.pattern`, `lsp` needs `args.lang`, `service_context`/`env_conflicts` need `args.service`. Each appears as a plain enum value, and the agent discovers the requirement from a 400.

**Fixed entirely in the schema** — precedence unchanged, so no caller can break. Live after the change, **21 of 23 advertised actions are formable from the schema alone**; the two that still refuse (`pattern` wanting `args.lang` when a tree has several languages, `compress` wanting captured tool output) refuse for reasons no schema can enumerate in advance, and both messages already name what to send.

**This is the read-side twin of waves 15–17.** Wave 16 made an annotation *refuse* an unanchored target; this makes the annotation's own contract *formable* in the first place. The rule behind both: **a call the agent cannot form correctly is a call the product has not really published** — and the failure mode is the same either way, a confident agent acting on a contract that does not match the engine.

**Test:** `TestTheAdvertisedArgsAreTheOnesTheEngineReads` — and it reads the schema **off the wire**, through `tools/list` on a live session. The registered Go value is not what an agent sees, and the two are exactly what this wave found disagreeing; a test that read the source would have passed against every one of these defects.

**Loop status: 31 defects found, 31 fixed, 0 open** across twenty-three waves.

### v4.18-cmd-verb-surface — a verb that opens a store read-write creates one, so it must ask first (2026-10-21)

**Trigger:** the fix wave's severity ranking, and the measurement behind it.
Three verbs opened a project's store read-write WITHOUT asking whether the
project had one. Opening a MISSING store creates it — the file, the schema
and all — so each materialised a store for a project nobody indexed:

```
$ leankg metrics --project /tmp/never-indexed    # exit 0, creates /tmp/never-indexed/.leankg/
$ leankg dashboard --format json --project DIR   # exit 0, creates DIR/.leankg/
$ leankg migrate --project DIR                   # exit 0, creates DIR/.leankg/
```

**The blast radius is not local, and that is what makes it severe.** The
portfolio registry holds a row for `<scratch>` (name `tmp`), so a writer
sweep over the fleet materialises `<scratch>/.leankg` — and that ONE
stray directory breaks the WHOLE REPO TEST SUITE:

```
$ mkdir -p <scratch>/.leankg
$ go test ./internal/projectcfg/
FAIL internal/projectcfg  "no marker: got \"/tmp\", want \"/tmp/TestFindProjectRootWalksUp.../002\""
$ rm -rf <scratch>/.leankg
$ go test ./internal/projectcfg/    # ok
```

Mechanism: `internal/projectcfg/projectcfg.go:272` `FindProjectRoot` walks
up and latches onto the first ancestor that owns a `.leankg` entry or a
`leankg.yaml` — so one stray directory in an ancestor re-points EVERY
project-root resolution below it. A read verb that cannot create a store
cannot cause that; three write-ish verbs could.

**The rule, now written down:** a verb that opens a store read-write asks
whether the store EXISTS before it opens one, and refuses when it does not.

The check is the CLI's existing shared guard — `maintenanceStoreExists`
(`cmd/leankg/main.go:719`), the one definition of "this project has a
store" the maintenance fleet already uses — so the fleet and the verbs can
never disagree about a project. Two resolutions the shared guard does not
model are answered alongside it, because they ask about a store that is NOT
at `<dir>/.leankg/leankg.db`: a **standalone** store (FR-P2 —
`LEANKG_DB_PATH` / `leankg.yaml db.standalone_db_path`) is the configured
FILE, and the **postgres** DSN a verb opens is the PROJECT's
(`projectcfg.PGURL`: the environment first, then `leankg.yaml db.url`),
while the shared guard probes with the environment alone. A postgres probe
that fails for any reason OTHER than a missing schema (a bad DSN, a refused
connection) is not a verdict about the project, so the verb proceeds and
its own open reports the real error.

**The refusal is the diagnosis `leankg doctor` prints for the same state**,
and exits with doctor's FAIL code (2):

```
FAIL not indexed: no store at /tmp/never-indexed/.leankg/leankg.db (project /tmp/never-indexed)
     run `leankg index .` in this project, then `leankg metrics` again
```

It goes to **stderr**, because these verbs print their payload on stdout —
doctor's own report IS its stdout, but a metrics summary, a dashboard table
and a migrate result are all stdout contracts, and a text line in the middle
of one corrupts it.

**The semantics, decided rather than defaulted.** `metrics` needs read-write
for `--reset`, `--cleanup` and `--seed`, and for `Migrate` to add the
telemetry ledger table (migration 011) to a store created before it — so
EVERY metrics run requires an existing store, the read-only default and the
write flags alike: a write run cannot reset what does not exist, and the
read run must not create what does not. `dashboard`'s text/JSON mode reads
the project store, so it requires one; the web dashboard serves the
telemetry ledger from `$HOME` and never opens a project store, so it is
untouched. `migrate` on a project with no store is not a request anyone can
make sense of — there is nothing to migrate until the project is indexed,
and indexing is what creates the store with every migration already applied
— so the refusal names `leankg index .` as the command that does create one.
`status`, `query` and `doctor` keep their existing behaviour and exit codes.

**Tests:** `TestWriterVerbsRefuseAnUnindexedProject` (for a project
directory with NO store, `metrics`, `dashboard --format text`,
`dashboard --format json` and `migrate` each exit 2 with the diagnosis on
stderr, an EMPTY stdout, and NO store on disk — verified to FAIL on
`origin/main`, where every one of them exited 0 and left a store behind) and
`TestWriterVerbsStillRunOnAnIndexedProject` (a project that HAS a store
keeps working, so a guard that refused everything cannot pass the test
above). `TestMigrateCLI` now seeds the state it means to test — "a store
whose migration ledger is empty", which is what a project indexed by an
older leankg looks like — because `migrate` no longer creates the store
itself. `go build -p=2 ./...` and `go vet ./...` clean;
`go test ./cmd/leankg/ -count=1` green with the embed env cleared.

**A related side effect, measured and left alone:** `leankg status` opens
the store read-only, and SQLite's WAL mode creates a `-wal`/`-shm` sidecar
next to it while the handle is open (both are removed on a clean close, so
nothing is left behind). That is a property of WAL, not of the verb: the
store is opened with `query_only(ON)`, and the sidecars appear because the
DATABASE FILE is in WAL mode. Avoiding them would need `immutable=1`, which
tells SQLite the file cannot change — and a live writer's committed rows
live in the `-wal` until it checkpoints, so an `immutable=1` reader would
serve STALE DATA. The read-only guarantee is not worth trading for a
sidecar that disappears on close.

### v4.19.1-reconcile-refreshes-the-inventory — a reconciled store is not a stale one (2026-10-22)

**Trigger:** the wave's own live run. The first pass of the new reconcile
reported itself in the serve log — *"reconciled 6 stale file(s) (67 element(s))
with HEAD"* — and the very next fleet doctor reported two of the nine projects
as **`possibly_stale`**: `agentloop` and `x-trader`, the two projects the
reconcile had just touched. Before the wave they were `fresh`.

**The cause.** Freshness is DERIVED, not asserted: the inventory's seq is
compared with the write watermark, and a difference reads `possibly_stale`
(`internal/store/backend.go:319-336`). A delete advances that watermark —
`DeleteByFile` and `DeleteFileRecord` both call `BumpWatermark()` — so the
reconcile moved the watermark and left the inventory behind. The signal then
said "the tree may have moved" about a store that had just been made to MATCH
the tree, and the doctor's own hint was *"re-index the stale projects"*.

**The fix.** The reconcile makes the store's summary match the store: when the
inventory is behind the watermark — because this pass deleted content, or
because an earlier pass did — it is refreshed (`store.RefreshInventory`),
exactly as the core layer does after an index. The refresh is CONDITIONAL on
the inventory actually being behind, because every content-writing path
refreshes it already (the CLI index, the core import, the watcher, the
embedder, `gc`); that keeps the hourly pass from writing to every store every
hour, and it heals the two live projects the first pass of the wave left
saying `possibly_stale`.

**Measured on the live fleet, before the fix:** `agentloop` and `x-trader`
reported `possibly_stale`; after it, every in-scope project reports `fresh`
again, and the doctor's fleet verdict is unchanged otherwise.

**Tests:** `internal/maintain/reconcile_inventory_test.go`.
`TestReconcileKeepsTheStoreFresh` — verified to FAIL on `origin/main`
("the store reports \"possibly_stale\" after the reconcile, want \"fresh\" — a
reconciled store is not a stale one") and PASS with the fix.
`TestReconcileRefreshesTheInventoryCounts` — FAIL on `origin/main` ("the
inventory says 2 elements, the store holds 1"), PASS with the fix.
`TestReconcileHealsAnInventoryLeftBehind` — FAIL on `origin/main` ("the pass
must heal the inventory it left behind"), PASS with the fix.

### v4.19-reconcile-with-head — the store mirrors the tree, and the payload says so (2026-10-21)

**The defect, in two halves.** A store is a copy of a tree, and nothing kept
the copy honest.

| measured | before |
|---|---|
| `svc-a` store: paths HEAD no longer contains | **1,397** (13,006 elements — 59 % of its 22,164) |
| how far behind HEAD that store was | **5.3 days** |
| `x-trader` store: stale files | 5 files = 67 elements + 198 relationships + 67 vectors |
| in-scope stores reporting `freshness: fresh` | **16 of 16**, including the 59 %-behind one |

**Half one — the store never reconciled with the tree.** `leankg index`
deletes the files a walk does not see, but the hourly maintenance pass only
swept orphans and vacuumed: nothing compared a store against the
repository's HEAD. So a deleted file's elements, relationships and vectors
stayed in the store until somebody re-indexed the project by hand, and every
reader was served that stale content meanwhile.

**Half two — freshness could not see the drift.** `store.Freshness` compares
`write_watermark.seq` with `inventory.LastInventorySeq`: two counters inside
the SAME database. It can prove the store has not been written since the
inventory snapshot; it can never prove the TREE has not moved. Hence 16/16
"fresh", including a store 5.3 days behind.

**The fix.**

*Reconcile with HEAD* (`internal/maintain/reconcile.go`): the hourly fleet
pass now removes the store content of the paths HEAD no longer contains. It
reuses the index's own delete step — `index.DeleteFiles`, extracted from the
index run — rather than writing a second copy of the delete logic.

**The safety gate is the point of this section.** A wrong delete destroys
live, still-queried content, so a path is deleted only when ALL of these
hold:

1. the store's recorded index root is a git repository whose HEAD is
   **readable** (an unborn or unreadable HEAD deletes nothing);
2. the stored `code_files.content_hash` for that path starts with **`git:`**
   — the marker the git-object index writes, so the store's copy of the path
   IS the committed content. A filesystem-scanned store records a SHA-256
   there instead, so **a store that was not git-indexed can never be
   touched**; and
3. the path is **ABSENT from HEAD**. A path HEAD contains is never deleted,
   whatever mode it has.

**Truthful freshness** (`internal/store/headstate.go`): the git commit id the
store was indexed from is recorded through the same `kv` table the index
uses for its root marker (namespace `index`, key `head`), and compared with
the current HEAD at status time. The status payload gains **`head_sync`**:
`match` | `stale` | `unknown`. `unknown` means the store was not git-indexed,
the head id was never recorded, or HEAD cannot be read — never a freshness
claim that was not proven.

**Non-breaking by construction.** The existing `fresh`/`possibly_stale`/
`cold` labels keep their exact meaning (the doctor and the fleet read them);
`head_sync` is a NEW field beside them, not a redefinition. An unchanged
head id is not rewritten, so a no-op index run does not bump the write
watermark and turn a fresh store `possibly_stale`.

### v4.33.0-null-was-two-claims — the last unswept surface, and the last shape (2026-10-01)

**Trigger:** wave 22 of the loop (FR-SELF-04, still on PR #449), sweeping the last surface the previous twenty-one had not: every REST route, checking the status **and** the body of each failure **and** each empty answer.

**The defect.** Three routes answered a nil slice as `null`:

| route | before | what `null` claimed |
|---|---|---|
| `GET /api/v1/ontology/matches` | `{"matches": null}` | on a project with no catalog this reads as *"no concept appears in this corpus"* when it means *"no catalog was ever imported"* |
| `GET /api/v2/incidents` | `{"incidents": null}` | unconfigured store vs. a filter that matched nothing |
| `POST /api/v1/memory/banks/{bank}/recall` | `{"entries": null}` | an unwritten bank vs. a query that matched nothing |

Those are **different facts with opposite next steps** — import a catalog, import incidents, write to the bank; or stop looking — and the wire collapsed the first two into `null`, which a client reads as "the field was never populated". It is the shape the loop has been removing since wave 15, at the very end of the value: a configuration fact dressed as a result. Wave 15 found it in a write (an annotation with no text), wave 16 in a write (a record on an element that does not exist), wave 18 in a read (a populated answer emptied by the envelope), and here in the SHAPE OF AN EMPTY ONE.

**The fix.** Go marshals nil as `null` and empty as `[]`; for a list answer the second is the honest "nothing to report", so `core.AnySlice` normalises a nil slice to an empty array at the three sites and each answer carries one sentence naming what an empty list can mean *there*. That last part is deliberate and is itself an application of the rule: **the note names the possible causes and does not pretend to pick between them**, because the engine cannot — a note claiming a distinction it cannot make would be the same defect one level down. `AnySlice` lives in `core` (not `rest`) because the same answer reaches MCP and REST from one engine method, and the wire shape must not depend on which transport asked.

**Every other list this product returns was already honest** — `hits`, `conflicts`, `refs` — so this is consistency rather than a new concept, and the three above are the outliers the twenty-two waves of enumeration never reached because they only checked for ERRORS, not for empty answers of the wrong shape.

**Two existing tests asserted the Go TYPE (`[]ontology.Match`) rather than the wire shape**, and they broke when the shape changed — correctly. They now read the answer as JSON, which is what an agent reads and what the change was about. **A test that pinned the Go type was pinning an implementation detail, and it would have blocked the fix** — the same lesson as wave 18's fixture, where a `[]any` payload passed against code broken for `[]Match`.

**Test:** `TestTheRESTSuccessShapeNeverContradictsTheBody` — for each of the three routes the list key must be an array (never `null`), and an empty one must carry the note that says whether anything is configured at all. Full suite green (54 packages), `go vet ./...` clean, `gofmt` clean.

**Loop status: 30 defects found, 30 fixed, 0 open** across twenty-two waves, and every surface the product exposes — CLI verbs, the read surface, the REST listener, the diagnosis report — has now been enumerated and driven.

### v4.18-dashboard-flags — one flag set for the dashboard verb (2026-10-21)

**The defect.** `leankg dashboard --addr 127.0.0.1:9701 --no-open --format text` — the invocation AGENTS.md:53 and `docs/plan-dashboard.md:330` both document — died with `flag provided but not defined: -addr`, and its usage listed only `-format`, `-project` and `-since`. The command the documentation promises was not the command that ran.

**The mechanism.** The verb had TWO flag sets. The web server's set declared `-addr`, `-no-open`, `-allow-remote` and `-token`; the usage tables' set declared `-project`, `-since` and `-format`. Which one ran was decided by `dashboardWantsText`, which scanned argv for a `--format` element. That scan routed the **whole argv** to the tables' set, so the web flags were parsed by a set that had never heard of them. The usage output was the same defect seen from the other side: the set that answered the failing invocation was the tables' set, so it listed only the tables' flags — the web flags were not missing from the verb, they were missing from the *answer*.

**The fix.** One flag set, and the mode decided from what it parsed. `parseDashboardFlags` declares all seven flags — `-addr`, `-no-open`, `-allow-remote`, `-token`, `-project`, `-since`, `-format` — and `cmdDashboard` reads the parsed values: `fs.Visit` on `format` records that `--format` was given, and that is the mode. The argv scan is gone, because a scan of the raw arguments is what let the two sets disagree about the same command in the first place. `dashboard.CheckListen` is untouched: a non-loopback listen still needs `--allow-remote` with a `--token`, and `--token` without `--allow-remote` still warns that it is ignored.

**The mode is named, not a boolean.** The decision is `dashboardModeWeb` or `dashboardModeTables`, and `cmdDashboard` switches on it. The web mode is the **zero value**, so a mode that was never set is never silently the tables: DS-20's default (a bare `leankg dashboard` serves the dashboard) is what an unset mode means, not an accident.

**Why this shape.** A flag set is a *contract*, and the contract was published in two halves that contradicted each other. The mode is now a property of the parsed flags rather than of the spelling of the command line, so `--format=text` and `--format text` cannot drift apart, and the usage the failing command prints is the usage of the whole verb.

**Tests:** `TestDashboardAcceptsTheWebFlagsWithTheFormatFlag` runs the documented invocation end to end and requires exit 0, the usage tables on stdout, and **no** web-server banner (the server must not have started, so no port was bound and no browser was opened). `TestDashboardFormatJSONEmitsJSON` runs `--format json` end to end and requires the JSON payload (`totals`, `by_tool`, `by_day`, `by_project`, `patterns`) and no banner. `TestBareDashboardTakesTheWebPath` asserts that a bare `leankg dashboard` parses to the web mode — on the PARSED flags, never by running the verb, because the web path binds a port, opens a browser and serves until a signal, so a bare run in a test would hang and leave a listener behind. `TestParseDashboardFlagsDecidesTheModeFromTheParsedValues` and `TestParseDashboardFlagsReadsTheWebFlagsTheTablesModeAlsoDeclares` pin the mode rule and the single-set read. `TestDashboardAcceptsTheWebFlagsWithTheFormatFlag` fails on the pre-fix code with the measured `flag provided but not defined: -addr` and exit 2.

### v4.19-scheduled-reclaim-real — the hourly pass does its job, and says so (2026-10-21)

**Trigger:** a measurement of the live self-host's own maintenance log. The
server logs *"maintenance: sweep+vacuum every 1h0m0s over 42 project(s)"* —
the pass runs, it visits every project, and it reclaims **zero bytes**. Not
because the machinery is broken: because every step of it is gated on a
threshold that never fires, or reachable only from a verb nobody runs. Five
defects, one shape — **the machinery exists and its trigger does not**.

**What the measurement said (live store, read-only copy):**

- the reclaim floor was `1 MiB` and the leankg store's freelist was
  **745,472 B** — below the floor, so the hourly pass freed nothing, on every
  store
- `context_metrics` held **6,166 rows** and grew ~167/day; the only retention
  sweep over it (`CleanupMetrics`) was reachable only from the manual
  `leankg metrics` verb, and `is_deleted` is never set to 1 anywhere
- the writer ran the pass with **no keep list**, and `Sweep` returns early
  without one — so `DeleteStaleStamps` never ran and an abandoned embedding
  collection was never pruned (the defect the v4.17 changelog claimed was
  fixed; its trigger was never wired)
- **zero** `'optimize'` / `'merge'` / `'rebuild'` calls exist in the repo: the
  keyword index is never compacted. The FTS tables hold **43,370,176 B — 31 %
  of the 138,678,272 B store** — and the segment structures inside them
  (`elements_fts_data` + `elements_fts_idx`) held 16,728,064 B. One compaction
  merges them down to 10,575,872 B: **6,152,192 B (6.15 MB) reclaimed**, with
  every keyword row intact (11,584 → 11,584)
- `embed_runs` was append-only (**36 rows**, one of them — id 21 — still
  marked `running` with `dirty=1620`, a run that ended weeks ago), and
  `RunFleet` logged only on failure, so a pass that did nothing left no trace

**What changed**

- **The floor is the caller's.** `Options.MinFreeBytes` now means "0 = reclaim
  as soon as there is anything to reclaim; negative = never reclaim". The
  built-in 1 MiB floor is gone: it was the reason the hourly pass reclaimed
  nothing fleet-wide.
- **The writer passes a keep set, derived per pass.** `Options.KeepModelIDsFunc`
  asks the store which collection is live — `store.CurrentModelID`, the model
  of the newest embed run — at every pass, so a keep set frozen at start-up
  cannot delete the collection a re-embed just created.
- **The scheduled pass prunes the append-only ledgers.** `context_metrics`
  (30-day window, the one the metrics package already defines) and
  `embed_runs` (old finished runs deleted, runs stuck in `running` past the
  cutoff closed out rather than deleted, the newest row never deleted because
  it names the live collection). The one-shot `leankg vacuum` does not prune:
  it stays a space-reclaim tool.
- **The keyword index is compacted.** `Backend.CompactFTS` merges the FTS5
  segments on a slow cadence (daily at the default interval, never every tick —
  it rewrites the index); the PostgreSQL implementation is a no-op, because its
  keyword rung is a GIN-indexed `tsvector` column, not a segment list.
- **The pass is visible.** `RunFleet` logs what the pass did — bytes reclaimed,
  rows pruned, stuck runs closed, indexes compacted — on the first pass and
  then on a low cadence.

**Tests:** `internal/maintain/scheduled_reclaim_test.go` and
`internal/store/embed_runs_prune_test.go`. The three that compile on
`origin/main` were run there and FAILED, with the defect in the message:
`the pass skipped a 90112-byte freelist`, `the fleet never pruned the metric
ledger: 2 rows remain`, `the fleet never logged what the pass did`. The rest
(`KeepModelIDsFunc`, `CurrentModelID`, `CompactFTS`, `PruneEmbedRuns`) need an
API that did not exist before this change.

### v4.32.0-every-diagnosis-names-its-subject — the convergence, applied to doctor (2026-10-01)

**Trigger:** wave 21 of the loop (FR-SELF-04, still on PR #449), which took wave 20's convergence — **a diagnosis must name the thing it looked at, or it cannot be acted on** — and applied it to the largest diagnosis in the product: `doctor --deep`, the surface a user reaches for precisely when something is wrong, and therefore the one that cannot afford to be vague.

**`index-freshness` named nothing it knew.** It compares the files it recorded against the files on disk, and reported:

```
2 missing file(s) not indexed, 0 stale (0%)
Run `leankg index` (or watch mode) to refresh; a large delta usually means the
index was built from a different root or env.
```

Three facts it already had, all discarded. It walked the tree: it could print the two paths. It ran against `env.ProjectRoot`: it never said which root. And its own escape hatch — "the delta usually means a different root" — is exactly the case the reader **cannot rule out, because the root is not in the message.** The STALE branch one case above already samples three paths; this branch threw the same information away, and this is the branch users hit most. It now reads `4 missing file(s) … under <repo-path>/.worktrees/agent-infinity; e.g. cmd/leankg/refusalstore_test.go, internal/budget/cut_test.go, …`, and the hint tells the reader to compare that root with the one the check named.

**`embedding-coverage` had a percentage with two opposite fixes and no way to tell them apart.** `1% uncovered (9350/9386 embedded)` is identical whether vectors were never built for new elements (`leankg-embed run`) or the collection was built for a **different model** (`leankg-embed full` — the rebuild the stamp guard exists to make safe). The advice was a coin flip and the model was nowhere in the finding. It now reads the STORE's own stamp (`emb_stamp`, behind an optional probe so no existing `Probes` implementation has to change) and says `… embedded; collection: bge-small-en-v1.5-f16.gguf; e.g. internal/docgen/docgen.go::WriteFileTo, …`, with a hint covering both causes.

**The distinction it draws is the same one wave 10 drew.** It names the collection's model — read from the STORE, not from the environment — because what the reader needs is *which collection this percentage is about*, not which one the environment would build. That is the indexer's-identity-versus-the-files' distinction again, one layer up: wave 10 put the extractor's identity in the store, and here the freshness could see staleness and still not say what it saw.

**Tests:** `TestTheFreshnessWarnNamesTheFilesAndTheRoot` and `TestTheCoverageWarnNamesTheCollection`. Full suite green (54 packages), `go vet ./...` clean, `gofmt` clean.

**Loop status: 29 defects found, 29 fixed, 0 open** across twenty-one waves — and the shape of waves 15 through 21 is one sentence applied seven times: *a write must report itself empty and unanchored; a read must be populated; a diagnosis must name its subject.*

### v4.18-test-env-hermeticity — the suite's result must not depend on the operator's shell (2026-10-21)

**Trigger:** the fix wave's acceptance gate — `go test ./...` had to be
green both with the embed environment CLEARED and with it SET to the values
an operator's shell plausibly exports. It was green only when cleared. With
the ambient configuration exported (`LEANKG_EMBED_PROVIDER=local`,
`LEANKG_EMBED_MODEL=embeddinggemma-2`,
`LEANKG_EMBED_BASE_URL=http://127.0.0.1:9103/v1`, `LEANKG_EMBED_DIMS=512`)
four tests failed:

```
--- FAIL: TestIndexHookAttachesToRunningLocalProvider   cmd/leankg/index_embed_test.go:173
--- FAIL: TestStandaloneEmbedRunIsSelfContained         cmd/leankg/standalonepath_test.go:83
--- FAIL: TestServeSurvivesUnusableEmbedProvider        cmd/leankg/wiring_test.go:264
--- FAIL: TestRunIndexesCodeDocsAndEmbeds               internal/refresh/refresh_test.go:50
```

**The root cause is that the embed provider is configured ENTIRELY by the
environment**, and nothing in the test surface said so. Every embed reader
reads its variable with `os.Getenv` and compares it against `""` — there is
no `os.LookupEnv` anywhere on the `LEANKG_EMBED_*` names, so an unset
variable and an empty one are the same thing, and that empty state is the
neutral baseline. The provider name, the model, the endpoint and the width
are four separate knobs, and a test that inherited the ambient ones was
asserting about THAT MACHINE rather than about the code under test. Each
failure is that mistake, once per knob:

| test | what it inherited | what it asserted |
|---|---|---|
| `TestIndexHookAttachesToRunningLocalProvider` | the ambient 768-wide catalogued model | a 4-wide fixture; the model's own widths do not include 4, so the attach was refused |
| `TestStandaloneEmbedRunIsSelfContained` | the ambient model and width | `st.VectorCoverage("deterministic-384")` — a stamped collection named by something else matches nothing |
| `TestServeSurvivesUnusableEmbedProvider` | the ambient endpoint | a BROKEN sidecar under test; the server attached to the operator's RUNNING sidecar instead, so the degradation never happened |
| `TestRunIndexesCodeDocsAndEmbeds` | the ambient model and width | a vector count under the deterministic collection the test pinned |

**The fix has three layers, and the guard is the one that keeps them
honest.**

- **A shared helper** — `internal/embed/embedtest` names the eleven
  `LEANKG_EMBED_*` variables (`Vars`), the plausible operator configuration
  (`HostileEnv`), and the two ways to neutralise it: `Clear(t)` for one test
  and `UnsetProcess()` for a whole test binary.
- **A package `TestMain` that starts from an unconfigured environment.**
  `cmd/leankg` and `internal/refresh` now call `embedtest.UnsetProcess()`
  before anything else, so the binary — and every CLI child it spawns —
  starts from the same baseline everywhere, whatever the operator's shell
  exported. A test that needs a value states it.
- **Tests that state what they depend on.** Each of the four tests now
  sets the variables its subject is about (`LEANKG_EMBED_MODEL=""`,
  `LEANKG_EMBED_DIMS=""`, an explicit `LEANKG_EMBED_BASE_URL=""` for the
  spawned server), so each is correct on its own and not only under the
  package's `TestMain`. `internal/refresh`'s `isolateEnv` helper states the
  WHOLE embed baseline — provider, endpoint, model, width, revision, API key
  — instead of half of it.

**The guard is a CHILD process, because a guard that runs in the same
process cannot see the defect.** `embedtest.RunInHostileEnv(t, pattern)`
re-runs the matching tests in a child whose embed environment IS the
hostile one, and fails when that child fails. The child is marked so the
package's own `TestMain` does not wipe the hostile environment before the
test runs — otherwise the guard would assert nothing. Each package carries
one: `TestSuiteIsGreenUnderAnExportedEmbedEnv`.

**Test:** `TestSuiteIsGreenUnderAnExportedEmbedEnv` in `internal/embed`,
`cmd/leankg` and `internal/refresh` — the suite must be green under the
hostile environment. Verified green with the embed environment CLEARED and
with it SET to the hostile values. `go build -p=2 ./...`, `go vet ./...` and
`gofmt` clean.

### v4.31.0-the-refusal-names-its-store — twenty waves, re-run (2026-10-01)

**Trigger:** wave 20 of the loop (FR-SELF-04, still on PR #449), and deliberately a different KIND of wave: a regression sweep. Every battery from the nineteen previous waves, re-run against the current binary on a scratch project indexed through `LEANKG_DB_PATH`, to confirm that a wave which changes a shared mechanism has not quietly undone an earlier one.

**Twenty of twenty-one checks passed unchanged.** The standalone store is read by every verb and no project-scoped store is created; dot-files are skipped; `index` refuses a missing path; `doctor` names its command; REST retain refuses an unreadable body and reports `skipped` on a cursor-gated re-send; `register-project` refuses a missing path; `obsidian push` exits 2 with no vault and works after `init`; `generate` prints and writes nothing without `--out`; the extractor's identity is stamped; the ontology answer keeps its payload and reports `cut: ["matches"]`. Waves 18 and 19's mechanism changes — the protected-key set, the typed-slice normalisation, the marker shape, the cut list — broke nothing.

**The one failure was not a regression but the last hole in wave 16's guard**, and the sweep found it only because it ran the batteries against a store that was not the one it had indexed.

**The defect.** `annotate` refuses a `qualified_name` the index does not have and advises `leankg query <name>` to find the right one — but **the refusal and its own advice resolve the store the same way.** A project indexed through `LEANKG_DB_PATH=/tmp/store.sqlite` holds `main.go::Alpha`; run `leankg annotate "main.go::Alpha"` from it without the env var and the guard answered:

```
no indexed element matches "main.go::Alpha" — annotations attach to an element
the index has, so run `leankg index .` if this project is stale, or `leankg query
<name>` to find the right qualified_name
```

…while the project-scoped store it actually opened holds a different index. The message was accurate about what it searched and useless about the only thing the caller needs. **Two situations — a typo, and the wrong store — produced identical words, and they have opposite fixes.** Following the advice made it worse: `query` opens the same wrong store and says the same thing.

**The fix is one clause:** the refusal names the store path it searched. Live, the three cases now read differently — the wrong store shows `./.leankg/leankg.db` and names the override that would point elsewhere, the correct store works, and a real typo shows `/tmp/store.sqlite` so the caller knows the lookup was in the right place.

**This is the same class at its third layer, and the loop has now hit it three times.** Wave 1: one verb read a store path only `serve` honoured. Wave 10: freshness could not see its own staleness. Here: **a diagnosis that shares its blind spot with its remedy** — the advice resolves exactly the thing the failure could not see. The generalisation twenty waves have converged on is small and worth stating: **a diagnosis must name the thing it looked at, or it cannot be acted on.** Wave 19's truncation marker and this refusal are that same requirement, in a report and in an error.

**Test:** `TestTheRefusalNamesTheStoreItSearched` — the refusal names the store path, and keeps naming the rebuild. Full suite green (54 packages), `go vet ./...` clean, `gofmt` clean.

**Loop status: 28 defects found, 28 fixed, 0 open** across twenty waves — and no wave since wave 13 has found a defect the previous nineteen had already fixed, which is the first thing this sweep set out to test and the answer it produced.

### v4.18-scan-root-scope — the served fleet must be the projects LeanKG owns (2026-10-21)

**Trigger:** the self-host scope rule (2026-10-13) says LeanKG runs only under `<workspace>/<org>/<group>`, and `other-repo` is served by other-kg. The served fleet said otherwise. `<launcher-wrapper>` computed `SCAN_ROOT="${LEANKG_SCAN_ROOT:-<workspace>}"` and the launchd plist set no `LEANKG_SCAN_ROOT`, so the wrapper swept **every** git repo under `<workspace>`. Measured 2026-10-21: **287 repos, 231 of them `other-repo`** company code that was never in scope. That is why the live server answered for projects nobody put it in charge of — and why a project-less call was refused at all: the multi-project refusal fires on fleet size, and the fleet was mostly out-of-scope code.

**The definition was not in the repository.** The scan root lived in two files outside it (`~/.local/bin/leankg-serve-wrapper`, `~/.local/bin/leankg-scan-repos`) plus the launchd plist, so it could not be reviewed, diffed or tested — only re-measured on the live machine, and the wrong default survived every re-measure because nobody could see it in a diff.

**The fix — the scope is versioned, and it is checked:**

- **`scripts/leankg-serve-wrapper.sh`** — the wrapper, drop-in installable as `~/.local/bin/leankg-serve-wrapper`. There is no default scan root: `LEANKG_SCAN_ROOT` must name it, and the wrapper exits with an error when it is unset. The scan is the same `find … -maxdepth 4 -name .git -type d`; the serve invocation is the same, with **loopback** binds: `--http 127.0.0.1:9699 --rest 127.0.0.1:9700 --memory --embed-provider local --hindsight-compat`.
- **`scripts/leankg-scan-repos.sh`** — the standalone scanner; it takes the root from its first argument or `LEANKG_SCAN_ROOT`, same output format.
- **`scripts/test-scan-root.sh`** (`make scan-root-check`) — builds a fake `HOME` holding one repo inside the root and one outside it, runs the real scripts against it with a stub `leankg` binary (no server is started, nothing outside the temp dir is touched), and asserts: the in-scope repo **is** registered, the out-of-scope `other-repo` repo is **not**, the two scripts agree, the binds are loopback, and `LEANKG_SCAN_ROOT` still widens the scope on purpose. It fails when the default is widened back to `<workspace>` — verified by widening the default in a copy of the scripts, where the test fails on the out-of-scope repo.
- **The docs that taught the old scope now teach the new one:** `docs/architecture-flow.md` (the fleet diagram, the runbook, the file listing), `docs/mcp-multi-project-scoping.md` (the fact row; the 286 counts stay as the measurement of the defect), the wildcard-bind examples in this PRD, and the shared-server hint `scripts/install-go.sh` prints.

**Verified:** `bash scripts/test-scan-root.sh` → `SCAN-ROOT OK`; `sh -n` clean on all three scripts; `go build -p=2 ./...` clean; `go vet ./...` clean; `go test ./cmd/leankg/ -count=1` green with the embed env cleared.

**Not in this change:** the live `~/.local/bin` copies and the launchd plist are the operator's to install (the wrapper ships in the repo; the plist sets `LEANKG_SCAN_ROOT` explicitly). `AGENTS.md`'s CLI table still shows the wildcard `--http :9699 --rest :8080` form and the wrapper's old bind — that file is owned by the loopback-bind change and is reported here, not edited.

### v4.30.0-the-marker-names-what-it-cut — a report you cannot act on is not a mechanism (2026-10-01)

**Trigger:** wave 19 of the loop (FR-SELF-04, still on PR #449), finishing the job wave 18 opened. Wave 18 stopped a populated answer arriving as nothing but its own marker. This wave asked what that fix left behind — and the answer was that **the marker was not usable either.**

```
query {"action":"search","query":"rank","limit":200}
  _token_budget: {"max":4000,"pre_truncation_tokens":40330,
                  "actual":3820,"truncated":true}
```

20,510 tokens are missing. The caller knows something was cut and **cannot learn what**: not whether `hits` went from 200 to 12, not whether a key was dropped, and therefore not what limit to re-query with. `truncated: true` can be observed but not acted on — which is the whole difference between a report and a mechanism, and this marker exists precisely so an agent can adapt its next call.

**The fix is provenance, not a new mechanism.** The truncator already knows which children it shortened and which keys it removed; that information was being discarded one layer up, where the marker is built. It is now collected (`truncateValueCut` / `truncateObjectCut`, with the old entry points kept as thin wrappers so existing callers pay nothing), sorted and deduplicated so two runs of the same query agree, and carried on both `Stats` and the wire.

**Verified live, on the exact calls that motivated it:**

| call | pre | actual | `cut` | delivered |
|---|---|---|---|---|
| `search` limit=200 | 40,330 | 3,824 | `["hits"]` | 18 hits |
| `search` limit=500 | 104,523 | 3,812 | `["hits"]` | 18 hits |
| `ontology` | 17,181 | 3,990 | `["matches"]` | 126 matches |
| `import ontology` | 17,184 | 3,993 | `["matches"]` | kept |
| `search` limit=2 | — | — | *(no marker)* | whole, untruncated |

The two search calls now say the same thing about the same answer — `hits` was shortened to 18 — which is exactly the fact a caller needs to choose its next limit, and which the counts alone could never convey.

**The sweep that got here, recorded so the next wave does not repeat it:** every REST route under a 200-token envelope, and every list-shaped query action at a large limit. After wave 18's fix the only remaining silent emptiness was this marker, so the fix belongs in the envelope rather than in another verb — which is the wave-17 shape again: fix the mechanism once, not the instances.

**Test:** `TestTheMarkerSaysWhatWasCut` — a trimmed key must be named, a key that SURVIVED must not be (naming it would send the caller to re-query for nothing), and the list must reach the wire. Full suite green (54 packages), `go vet ./...` clean, `gofmt` clean.

**Loop status: 27 defects found, 27 fixed, 0 open** across nineteen waves.

### v4.18-ci-release-gate — the release commit that shipped untested, and the gate that could not have stopped it (2026-10-21)

**Trigger:** the v0.35.0 release (PR #551, merged 2026-10-20 17:45:33) touched exactly four files — `CHANGELOG.md`, `.release-please-manifest.json`, `cmd/leankg/VERSION`, `internal/mcp/server.go` — and the release commit `24e8dbb` that landed on `main` has **no CI run at all**: `actions/runs?head_sha=24e8dbb` returns exactly one run, and it is `Release`, not `CI`. The version bump the release exists for was never tested.

**Two causes, and both of them were silent.**

1. **The trigger filtered the release out.** `push: branches: [main]` in `.github/workflows/ci.yml` carried a `paths-ignore` listing **exactly those four files**. The filter's own comment — "the release PR already ran CI" — was true of the PR and false of the merge commit: a merge commit is a different commit, and it is the one `main` carries.
2. **The gate had no teeth.** Repository ruleset `20681464` carried **no `required_status_checks`**, so a red CI run could not have blocked a merge either. Run `39468719087` (CI, `pull_request` @ `59d40361`) is what the gate actually did: created 17:44:36, ended 17:45:34, **zero jobs**, conclusion `failure` — the branch was deleted before a runner picked the run up. A report nobody reads is not a gate.

**The fix, in both halves.**

| half | before | after |
|---|---|---|
| the trigger | `paths-ignore: [CHANGELOG.md, .release-please-manifest.json, cmd/leankg/VERSION, internal/mcp/server.go]` on `push: branches: [main]` | no path filter at all — **every** push to `main` runs the suite |
| the gate | ruleset `20681464`: `deletion`, `non_fast_forward`, `creation`, `pull_request` (squash only) — no status checks | the same four rules **plus** a `required_status_checks` rule carrying the four CI job contexts |

The contexts are the CI job NAMES, read off a real run (`39468558804`, commit `3074f22d`): `Dual Engine (sqlite + live pgvector)`, `Go Engine (build + vet + test)`, `Cold TTFV Gate (Go, < 300s)`, `Frontend (ui-v2 e2e + dashboard unit)`. `strict_required_status_checks_policy` is off on purpose: the requirement is that the PR's own head commit was tested, not that the branch is rebased onto a moving `main` — with one runner slot, a strict policy would turn every `main` push into a re-run demand.

**Enforced, not documented.** `scripts/ci_workflow_guards.py` is a CI step (it runs inside the `Go Engine` job) and now pins two more invariants:

- **the push-to-main trigger cannot path-filter away a release metadata file** — a `paths-ignore` entry covering one of the four files, or a positive `paths` filter that cannot reach one, fails the guard. The files are matched by name against GitHub's path-filter glob (`*` does not cross `/`, `**` does), so `cmd/leankg/**` is caught as well as `cmd/leankg/VERSION`.
- **the four required check contexts must still be produced by a job** — GitHub takes a job's check context from the job's `name:`, so renaming `Go Engine (build + vet + test)` would leave the ruleset waiting for a context no run reports, and the merge would hang in "Expected — Waiting for status to be reported" forever.

**Proved by breaking it:** re-adding the `paths-ignore` makes the guard exit 1 with one line per ignored file; renaming a job makes it exit 1 on the missing context; the restored file exits 0. The three pre-existing invariants (the concurrency group with `cancel-in-progress`, per-job `timeout-minutes`, the hosted-only npm cache) are untouched and still pass.

**Test:** the guard is the test — `scripts/ci_workflow_guards.py`, run in the `Go Engine` job on every push and every PR. `go build -p=2 ./...` and `go vet ./...` clean; no Go code changed.

### v4.29.0-envelope-eats-the-answer — a populated answer that arrived as nothing but its own truncation marker (2026-09-30)

**Trigger:** wave 18 of the loop (FR-SELF-04, still on PR #449), which enumerated the READ surfaces the way waves 16 and 17 enumerated the write verbs: every action in the query schema, called once, checking whether each answer is POPULATED rather than merely successful. One was not.

```
query {"action":"ontology"}
{"_token_budget":{"max":4000,"actual":22,"pre_truncation_tokens":17184,"truncated":true}}
```

The store held **673 matches**. The delivered answer was the marker and nothing else — a successful response whose entire payload had been discarded. An agent cannot distinguish "this project has no concept matches" from "the answer was thrown away to fit the envelope", and the marker that was supposed to explain it is the only thing left. Wave 2 built that envelope and pinned its ACCOUNTING; nobody had checked that a populated answer SURVIVES it.

**Two causes, both of the kind that looks correct in review.**

1. **`matches` was missing from `protectedKeys`.** That set is documented as carrying "the query identity and the primary payload, so the response keeps its shape", and it lists `results`, `elements`, `findings`, `relationships`, `incidents`, `conflicts`. It did not list the one key `action=ontology` answers under, so the object-truncation pass deleted the payload key whole.
2. **A typed slice matched no truncation case at all.** `truncateValue` switches on `[]any` and `map[string]any`; the engine returns `[]ontology.Match`, a slice of structs, so the recursion shrank nothing, the object stayed over budget, and the caller fell through to deleting the key. The array truncator handles 673 items correctly — it keeps the largest prefix that fits and never zero — it simply never saw them.

So `matches` is protected, and `truncateValue` normalises a typed collection through JSON before giving up: one marshal of a payload about to be marshalled for the marker anyway. The guard is on the value's **kind**, not on a retry, because a string normalises to itself identically for ever and the retry loop was found and killed inside the existing tiny-budget test.

**Verified live, in both directions.** `action=ontology` now answers `{"matches": [126 items], "_token_budget": {"pre_truncation_tokens": 17181, "actual": 3986, "truncated": true}}` — a SHORTENED answer the caller can see is short, carrying the same matches that were previously discarded. `import action=ontology` keeps `concepts` and `matches` through the same envelope, and an untruncated answer still arrives whole with no marker.

**A correction to the wave's own first test, which is the most transferable finding in this entry.** The test was written against `[]any` and **PASSED against the broken code** — a fixture in the one shape that happens to work proves nothing about the shape that does not. Rewritten against the engine's real typed slice, it fails on the unfixed code and passes on the fixed one. When a defect is a TYPE not being handled, the fixture must be the type the product actually returns, or the test is decoration.

**The generalisation, which is the same shape as waves 15–17:** a response that reports success must contain the thing it reports success about. Waves 15/16/17 were writes that did not report themselves; this is the read-side twin — a successful answer that had been emptied by the machinery meant to keep answers small. The envelope is a good idea implemented with one missing key and one unhandled type, and the only reason anyone noticed is that a wave enumerated the actions and looked at whether each answer had anything IN it.

**Tests:** `TestTruncationKeepsAProtectedKeyEvenWhenItAloneExceedsTheBudget` (the engine's real shape, a typed `[]match` of 673 items: the payload must survive, be trimmed, and the marker must say so) and `TestASmallAnswerIsNeverReducedToJustTheMarker`. Full suite green (54 packages), `go vet ./...` clean, `gofmt` clean.

**Loop status: 26 defects found, 26 fixed, 0 open** across eighteen waves.

### v4.28.0-write-verbs-report-themselves — the rule applied to every write verb, not the one just found (2026-09-30)

**Trigger:** wave 17 of the loop (FR-SELF-04, still on PR #449). Waves 15 and 16 found a lesson that wrote nothing and an annotation that wrote to nothing, and between them stated a rule. This wave applied that rule to **every remaining write verb** rather than to the one that had just been found. Three verbs failed it, in three different ways.

**1. `leankg generate` wrote into the repository without being asked.** Documented as "render AGENTS.md from the graph"; it printed the body, and then — with no flag, no announcement, and no configurable destination — wrote `docs/AGENTS.md` into the current directory. In a repository whose `docs/` is tracked, the next `git status` showed a file the operator never asked for and never knew to review. It is the rule one level up: waves 15 and 16 wrote *nothing*; this wrote *something somewhere the caller did not name*. It now **prints by default and writes only when the caller names a destination** (`--out`), reporting which — and a new `docgen.WriteFileTo` writes the exact path given rather than inventing one.

**2. `leankg annotate --description "   "` stored a whitespace annotation and answered `Created annotation`.** The wave-16 guard checked the target and not the text, so the empty half of the rule was still unenforced on the same verb. Now refused with the reason.

**3. `leankg obsidian push` with no vault printed "Vault not initialized. Run 'leankg obsidian init' first." and exited 0.** The message was honest and the exit code was a lie: a caller driving the verb by `$?` — the ordinary way to run a CLI from a script or an agent — believes a push happened against no vault at all. It now exits 2. **A refusal must be visible to the caller that is not reading stderr.**

**The standing check, so the next write verb is covered by adding a case rather than by remembering.** `TestWriteVerbRuleHoldsAcrossTheProduct` runs the write verbs that take a name or a path against targets that do not exist and fails if any reports success; `TestGenerateIsAPrintOnlyVerbWithoutOut` pins the print-only default and the `--out` opt-in separately, because "generate writes a file" is specific enough to deserve its own assertion.

**Verified live:** `generate` prints and leaves no `docs/AGENTS.md` — the wave's own probe had already created one, which is why the case exists and why that file is now deleted rather than committed; `generate --out PATH` writes there and reports the path; a blank description exits 1 with the reason; `obsidian push` with no vault exits 2; a real annotation still works.

**Loop status: 25 defects found, 25 fixed, 0 open** across seventeen waves — and the shape of the last three waves is a method rather than a fix: state a rule from what the data shows, then sweep the surface the rule applies to instead of patching the instance that revealed it.

### v4.27.0-annotate-anchor — a write that cannot report itself unanchored (2026-09-30)

**Trigger:** wave 16 of the loop (FR-SELF-04, still on PR #449), which did the enumeration wave 15 pointed at: **every verb the product exposes** — 55 of them — and drove the ones no battery had touched.

**The defect.** `leankg annotate` and `leankg link` are the only ways an agent records business knowledge against a specific element: the prose a code reader cannot get from the source. Both take a `qualified_name`; neither checked the index has one:

```
$ leankg annotate "no.such.go::Nope" --description x
Updated annotation for 'no.such.go::Nope'
$ leankg link "no.such.go::Nope" STORY-1
Linked 'no.such.go::Nope' to story STORY-1
```

Both report success and both persist. This is the silent-write class waves 6, 7, 11 and 15 exist to remove, and it is the **worst instance yet, because an annotation is the one place a human writes what the code does NOT say.** An annotation attached to a typo'd or renamed identifier is not merely wrong — it is *unreachable*: it never surfaces in a query (the element is not in the graph), it appears in `search-annotations` only if the agent guesses to grep for it, and it is never migrated when the element is renamed. The knowledge is stored and invisible.

**The fix, and the rule it completes.** `requireIndexedElement`, one guard called by both verbs before any write: an empty element is an error; a `qualified_name` the index does not contain is an error that names the **index** as the reason and the way out (`leankg index .` if stale, `leankg query <name>` to find the right name) — because an agent seeing only "not found" cannot tell a typo from a stale index, and those want opposite next steps. It does not rename, does not suggest a near-match, and does not warn-and-continue.

Together with wave 15 this completes a two-part rule worth stating once:

> **A write must be able to report itself empty and unanchored.**
>
> Wave 15 was a lesson that wrote nothing (`summary` stored as an empty string). Wave 16 is an annotation that wrote to nothing — an element that does not exist. Both are silent successes; both are now refusals, and both refusals name the reason and the way out.

**Verified live, in both directions.** The correct `qualified_name` still annotates and links (`Created annotation for '…::OpenBackend'`, `Linked … to story STORY-9`, and `search-annotations "configured store path"` finds it); a missing element exits 1 and writes nothing. The guard also proved itself on the wave's own probe: `internal/store/backend.go::Open` was refused, and the real symbol is `…::OpenBackend` — so a typo in the wave's own live check was caught by the fix rather than by luck.

**Test:** `TestAnnotateAndLinkRefuseAnElementTheIndexDoesNotHave` — a real element still annotates and links; four missing/empty cases each fail without printing "Created"/"Updated"/"Linked" and each name the index in the reason; a refused annotation leaves nothing behind.

**Driven on the same pass and behaving** (recorded so the next wave does not re-check): `tunnels` (50 cross-cluster edges), `tunnels list` (rejected — no such subcommand), `quality` (322 oversized functions), `generate`, `run`, `pack` (refuses to truncate 9,371 elements past `max_nodes=5000` — a loud refusal, the right posture), `summarize` (names the three env vars it needs), `mine-conversations` (names the formats it accepts), `reflect` with unknown nodes. `team-map` answers `[]` because this project has no `service_metadata` imported — an honest empty, not a defect.

**Loop status: 22 defects found, 22 fixed, 0 open** across sixteen waves — and every verb the product exposes has now been driven at least once, which is the only way to know the list is complete.

### v4.26.0-lesson-fields — the write surface no battery had touched (2026-09-30)

**Trigger:** wave 15 of the loop (FR-SELF-04, still on PR #449), going **back to wrong answers** after four waves of retrieval work, because the retrieval arc is closed at both ends and wrong answers are what the loop was built to find. Target: the surfaces no battery had ever driven — session WRITES, ontology, org knowledge.

**One defect, and it is the fourth instance of one class.** The import schema advertises, for `action=session`, `command: offload | lesson` with `summary` ("offload summary"), `text`, `session_id`, `node_id`, `payload`. `command=lesson` therefore has a documented content field, and the schema names `summary`. `sessionWrite` read only `text`:

```
import action=session command=lesson session_id=s1 summary="query before bash"
  -> {"deduped":false}        (success; the store holds an EMPTY lesson)
```

A successful write of nothing. The second such call reports `deduped: true` — a duplicate of nothing — because the hash that dedup keys on is the hash of the empty string. The agent records that it learned something; the store holds a blank.

**Why it survived fourteen waves.** Every earlier drive read memory and offloaded sessions. **Not one had ever written a lesson.** Wave 6 fixed this exact mismatch for memory curation (`withFlatArgs`), wave 7 found the same silent success on REST retain, wave 11 found dot-files entering the index — and the lesson arm sat in the gap the whole time, because a surface nobody calls cannot be wrong.

**The fix, both halves.** `summary` feeds `text` when `text` is empty, so both spellings land; and an **empty lesson is refused** rather than written. The second half is the one that matters, and it generalises: **a write that cannot report itself empty is a write that cannot be wrong loudly.** That property is what would have surfaced this mismatch on the first call rather than the fifteenth wave.

**A correction to the wave's own first test — the third time this loop has made it.** It claimed the whole session write surface was broken, citing a live `offload session_id=s1 node_id=n1` failure. The probe was wrong: `n1` is two characters and `validID(nodeID, 3)` correctly rejects it, and `withFlatArgs` already folds `node_id`/`session_id` into `Args` — offload worked throughout. The test was rewritten to claim only what is true, and the offload half dropped rather than carried on a false premise. The lesson: probe a surface with a VALID payload before declaring it broken, or the first error you see is your own typo.

**Driven on the same pass and correctly refused** (so the next wave does not re-check): `lesson` with no content, `offload` with a too-short or empty `node_id`, `recall` of a node never offloaded, `canvas` on a session with no nodes, `ontology` with an unknown cmd (the error names the valid set), `service_context` with no service. `trace` and `concept_search` answer legitimately empty on a project with no ontology.

**Test:** `TestSessionLessonReadsTheFieldTheSchemaNames` — the schema's field lands, the legacy field still lands, three flavours of blank are refused and leave the store byte-identical, dedup still works on real content. Live over stdio: both spellings write, `summary=""` is refused with the reason, a repeat is `deduped: true`, and `lessons.json` holds exactly the two real lessons.

**Loop status: 21 defects found, 21 fixed, 0 open** across fifteen waves — and the class of the last four (`withFlatArgs` for memory, REST retain, dot-files, and now the lesson field) says the remaining surface worth driving is the one nobody calls.

### v4.25.0-weight-hatch — make both options measurable, pick neither (2026-09-30)

**Trigger:** wave 14 of the loop (FR-SELF-04, still on PR #449). Waves 12 and 13 established the trade and closed the middle path; wave 13's closing line was that the remaining decision — "which question population do you optimise for" — is a product decision a measurement cannot make. So the wave's job was to make **both** options measurable and pick neither.

**Measured before built.** From the arms the engine already returns, over all four cells:

| cell | unset (today) | with the population's weight | weight |
|---|---|---|---|
| corpus 1, behaviour (137) | 16/137 | **59/137** | `1,0` |
| corpus 1, doc (84) | 49/84 | **51/84** | `2,1` |
| corpus 2, behaviour (94) | 13/94 | **55/94** | `1,0` |
| corpus 2, doc (102) | 92/102 | **92/102** (unchanged) | unset |

Every cell reaches the per-cell best wave 13's sweep predicted, and an **unset weight is byte-identical to today's behaviour on all four** — so the hatch costs a deployment that does not use it nothing. That is the whole argument for shipping it: it does not pick a winner, it makes the choice available and reports which one an answer used.

**What landed: `query args.weight`**, formatted `"<vector>,<keyword>"` — the same convention `scripts/retrieval-policy-sweep.py` prints, so a number measured offline pastes in without translation. `weight "3,1"` trusts the vector arm more; `weight "1,0"` drops the keyword arm, which is the whole of wave 13's win. It is the same kind of lever as `args.scope`: named, optional, reported back in `retrieval.weight`, inert when absent. `ponytail:` a flat two-number string, not a nested object — the entire surface is "how much do you trust each arm", and it becomes an object the day a third arm needs its own knob.

**Three things it refuses to do, each because this loop has been bitten by its opposite:**

- **A zero weight DROPS its arm.** `store`'s `armWeight` treats a 0 field as "unset" and substitutes 1.0, so `"1,0"` would have silently become `"1,1"` — the exact silent-fallback class waves 1–11 exist to remove. The drop happens in `fuseQueryRanks`, where the caller's intent is known.
- **`retrieval.reason` names the arms actually fused.** With the keyword arm dropped, claiming `vector+keyword` would be a lie in the one field an agent reads to know why it got what it got; live, `"1,0"` reports `vector+name`.
- **An unparseable weight is an error, validated at the query boundary** — not inside the L3 path, where a store with no vectors degrades to L2 and never reads a weight, so a typo would be silently accepted on exactly the deployments least able to notice.

**A correction to wave 14's own first test, recorded because it is the same mistake the loop keeps making:** the initial version of `TestL3WeightArgIsAnEscapeHatch` asserted that `"1.5,1"` and `"  "` were errors. They are not — a fractional weight is one the bench itself prints, and whitespace is an ABSENT argument rather than a typo. The test was tightened to the documented contract, and the fixture was found to be asserting the L2 path under an L3 name (elements but no vectors, so the query never reached the fusion). Two bugs in one test, both in the test.

**Loop status: 20 defects found, 20 fixed, 0 open** across fourteen waves — and the retrieval work is now closed at both ends: what the engine indexes (waves 4, 5, 6, 9, 10) and how a caller who knows its question population ranks against it (wave 14), with waves 11–13 establishing that the two knobs cannot be merged into one setting that is right for everyone.

### v4.24.0-policy-sweep — the adaptive weight wave 12 proposed does not exist (2026-09-30)

**Trigger:** wave 13 of the loop (FR-SELF-04, still on PR #449), doing the thing wave 12 asked for: **test the adaptive weight before building it**, on all four cells, so the choice is made with the whole table rather than one cell.

`scripts/retrieval-policy-sweep.py` scores each policy over the arms the engine already returns, so any winner would be implementable without a new query, index or store round-trip. The policies: constants; `agree_boost` (scale the vector arm when the two arms' top hits agree); `agree_gate` (drop the keyword arm when they disagree); `top_overlap n` (drop it when the arms share nothing in their top n); and vector-only as the reference.

**Top-1 across the four cells (corpus 1 behaviour / corpus 1 doc / corpus 2 behaviour / corpus 2 doc):**

| policy | C1 | C2 | C3 | C4 | min | sum |
|---|---|---|---|---|---|---|
| constant(1,1) — shipped | 16/137 | **49**/84 | 13/94 | **92**/102 | 13 | 170 |
| constant(2,1) | 18 | **51** | 19 | 90 | 18 | 178 |
| constant(3,1) | 30 | 48 | 21 | 88 | 21 | 187 |
| `agree_boost` (γ = 2, 3, 5) | 16 | 49 | 13 | 92 | 13 | 170 |
| **`agree_gate`** | **59** | 40 | **55** | 84 | **40** | **238** |
| `top_overlap n=3` | 56 | 45 | 46 | 91 | 45 | 237 |
| vector only | 59 | 40 | 55 | 84 | 40 | 238 |

**Two negative results, and both matter more than a positive one would have.**

- **The adaptive weight wave 12 proposed does not exist in this data.** `agree_gate` is the best policy by maximin *and* by max-sum — and it is **byte-identical to vector-only in all four cells**. That is the tell: when the two arms disagree, the keyword arm contributes **nothing measurable** to the fused order, so gating it is not an adaptive weight at all, it is the degenerate policy wearing one. And gating is not free: it wins the two behaviour cells by 20–40 top-1 and loses the two doc-derived cells by 8–9. The choice is not "adaptive beats constant" — it is **"which question population do you optimise for"**, and the two families peak on opposite halves.
- **`agree_boost` is a complete no-op** at γ = 2, 3 and 5 (16/31/70 in all three, identical to the shipped). Boosting a term that already holds the top score in a reciprocal-rank sum cannot move it past a term that does not, because every boost scales a different denominator. It is precisely the kind of rule that looks principled, survives a code review, and does nothing — the reason it was measured rather than shipped.

**No engine change ships from this wave.** The honest options are (a) keep (1,1) and let the caller reach for `args.scope`, the escape hatch that already exists and is already reported in `retrieval.scope`; (b) add an `args.weight` escape hatch mirroring `args.scope`, so a caller who knows its question population can pick the constant that suits it; or (c) pick a population and optimise for it — a product decision, not a measurement. **A measurement cannot choose between them**, and this wave's job was to find out whether the adaptive middle path existed. It does not, and that is a result.

**Loop status: 19 defects found, 19 fixed, 0 open** across thirteen waves, with two waves (12 and 13) producing corrections and negative results rather than engine changes. That is the loop working as intended: it is now more likely to say *this does not help* than to ship a rule that looks principled and measures nothing.

### v4.23.0-behaviour-labels — waves 5 and 6 were right about the wrong questions (2026-09-30)

**Trigger:** wave 12 of the loop (FR-SELF-04, still on PR #449), doing the one thing wave 11 said it could not: a label set that does **not** flatter wave 9.

**The protocol.** `scripts/retrieval-labels-behaviour.py` builds questions that share **zero tokens** with the answer's doc comment: the question is assembled from the symbol's own domain words — what an agent would call the thing — and any candidate overlapping the comment is dropped. That check is the protocol rather than a nicety: it makes a label unanswerable by comment-matching, so the score cannot be carried by wave 9. 137 labels on corpus 1, 94 on corpus 2, every one verified to be a live `code_elements` row.

**What it found, and it corrects this document's own waves 5 and 6.** Those waves concluded **"do not tune the fusion weights"** — from doc-comment-derived labels, where both arms are strong and (1,1) sits inside the spread. On behaviour labels that conclusion is wrong, and the sweep is no longer flat:

| weights (vec, kw) | corpus 1 behaviour, top-1 / top-3 / top-10 |
|---|---|
| **1,1 (shipped default)** | 18 / 32 / 70 |
| 1,2 | 14 / 23 / 33 |
| 2,1 | 20 / 49 / 90 |
| 1,3 | 11 / 18 / 29 |
| **3,1** | **30 / 57 / 102** |

Upweighting the vector arm buys **+12 top-1 and +32 top-10**; downweighting the keyword arm hurts monotonically. The per-arm columns say why, and they are the finding:

| | keyword top-1 | vector top-1 | **fused top-1** |
|---|---|---|---|
| corpus 1, behaviour labels | 3/137 | 59/137 | **18/137** |
| corpus 2, behaviour labels | 7/94 | 55/94 | **13/94** |

**On behaviour questions the FUSION IS WORSE THAN THE VECTOR ARM ALONE.** A keyword index structurally cannot answer a question containing none of the document's words, so at equal weight it contributes noise and dilutes the one arm that can. That is not a tuning curiosity; it is the fusion doing what fusion does when one arm is blind.

**The four-cell table, because this is a trade and not a free win:**

| label set | (1,1) top-1 | (3,1) top-1 |
|---|---|---|
| corpus 1, doc-derived (84) | 49 | 48 |
| corpus 2, doc-derived (102) | 92 | 88 |
| corpus 1, behaviour (137) | 18 | **30** |
| corpus 2, behaviour (94) | 13 | **≈26** (same direction) |

(3,1) costs the doc-derived sets ~1 and ~4 top-1 and buys the behaviour sets +12 and +13. **A fixed weight cannot be right for both question populations:** the arms are not interchangeable, and any constant is right on average and wrong at both tails. That is the generalisable lesson of waves 8, 11 and 12 taken together — one corpus and one label protocol each produced a confident, wrong-sounding conclusion, and only the second corpus, and only the second protocol, exposed it.

**No default was changed in this wave, deliberately.** The measured alternative is an **adaptive weight** keyed on evidence the engine already has — how far the two arms AGREE — but that is a design change with its own risk, and shipping a constant chosen by looking at one cell of a four-cell table is precisely the mistake wave 8 made when it generalised "in-pool 81/84" from one repository. The table and both label sets are committed so the next wave chooses with all four cells in front of it.

**Loop status: 19 defects found, 19 fixed, 0 open** across twelve waves — and the first wave in four whose deliverable is a **correction to this document** rather than a change to the engine.

### v4.22.0-second-corpus — do the gains replicate where the tool was not written? (2026-09-30)

**Trigger:** wave 11 of the loop (FR-SELF-04, still on PR #449), and the question the previous ten waves should have been asking: every retrieval number in waves 4–10 was measured on **LeanKG** — the repository the tool was written for. A benchmark that only ever scores the tool on its own code cannot report a regression anywhere else, so the missing thing was not another fix, it was a second corpus with its own labels.

**Corpus 2 is `qa-agent`:** a different repository, 246 files / 2,576 elements, Go + Python + Markdown, 119 documented packages, and **102 questions derived by the same mechanical protocol** as corpus 1 (one documented symbol per package, fixed seed, doc comment minus the symbol name, 4+ words, no self-naming, every label verified a live `code_elements` row, every symbol a previous wave created excluded — trivially true here, since this corpus has none). `scripts/retrieval-bench.py` gained `--labels` to score them, and both corpora were built and embedded by their own binary.

**The gains replicate, and larger than on corpus 1.** Depth 100:

| | vector in-pool | keyword in-pool | fused in-pool | fused top-1 | fused top-10 |
|---|---|---|---|---|---|
| corpus 2, `origin/main` | 0/102 | 62/102 | 62/102 | 3/102 | 36/102 |
| **corpus 2, this branch** | **102/102** | **102/102** | **102/102** | **92/102** | **102/102** |
| corpus 1, `origin/main` | 0/84 | 47/84 | 47/84 | 3/84 | 20/84 |
| corpus 1, this branch | 74/84 | 79/84 | 81/84 | 49/84 | 71/84 |

Waves 4–10 were not corpus-specific. The **keyword arm** moving 62 → 102 is wave 9's doc-comment capture landing on text the keyword arm reads directly — the same mechanism, now visible on a repository this loop never touched.

**Two findings the second corpus produced that corpus 1 could not.**

- **A scope can COST a label.** `scope=code` scores **101/102** here against 102/102 on the full corpus. Corpus 2 has 97 markdown files to LeanKG's 4,346, so wave 5's composition lever has far less to bite — and where a label's own answer is documentation, excluding `docs/` removes it. A scope is a filter with a cost; the engine reports `retrieval.scope` so the caller can see what was dropped, and the bench now measures that cost instead of assuming the filter is free.
- **The weight sweep says the same thing on both corpora: do not tune it.** Top-1 across eight (vector, keyword) pairs spans 46–51 of 84 on corpus 1 and 79–94 of 102 on corpus 2, with (1,1) inside the spread in both and no pair dominating. Two independent corpora, same conclusion — the remaining errors are not in the weights, which is what waves 5 and 6 concluded from one corpus and could not previously claim.

**A defect the second corpus found in the rig itself:** `--sweep` crashed on both corpora, because wave 8's single-arm fallback had added a sixth field to the per-label tuple and the sweep loop still unpacked five. A rig that only runs its headline path is not a rig.

**Stated plainly, because it cuts against this wave's own numbers:** corpus 2's labels are **100% doc-comment-derived**, and wave 9 is precisely what makes doc comments indexable — so corpus 2 flatters wave 9 more than corpus 1's mixed hand-written set does. A third corpus whose labels are written against **behaviour** rather than paraphrasing a comment is the measurement that would settle it. That is wave 12, and it is the first thing in eleven waves this loop could not do with what it already had.

**Loop status: 19 defects found, 19 fixed, 0 open** — and the retrieval work is now replicated on a repository the tool was not written for: **fused top-1 3/102 → 92/102, top-10 36/102 → 102/102** on corpus 2, against 3/84 → 49/84 and 20/84 → 71/84 on corpus 1.

### v4.21.0-indexer-identity — the index records the code that built it (2026-09-30)

**Trigger:** wave 10 of the loop (FR-SELF-04, still on PR #449), closing the defect wave 9's measurement exposed instead of fixed.

**The defect, in one sentence:** `IndexDirWith` skips a file when its size+mtime match the stored record or its SHA-256 matches `ContentHash`, and **both are properties of the SOURCE** — so a change to the code that reads the source is invisible.

Measured, on this repository. Wave 9 taught the extractor to lead an element's stored content with its doc comment. The re-index that followed reported:

```
indexed .: files=15 elements=180 skipped=842
```

**842 of 857 files never visited**, the store kept element bodies extracted by the old extractor, `doctor --deep` passed `index-freshness`, and the retrieval bench moved 65/84 → 64/84 in-pool over a quietly half-old corpus. The only cure the CLI offered was `rm -rf .leankg`, which is not a cure — it is a coincidence that happened to be available. This is the same silent-staleness class waves 1–9 have been closing, one layer down, and it is the layer that makes a *tool upgrade* indistinguishable from *no change at all*.

**The fix.** The index records the identity of the pipeline that produced it (`internal/index.IndexerVersion`, in the `kv` table beside every other piece of index bookkeeping), and a run whose recorded identity differs re-extracts everything. Two structural choices:

- **One decision, handed down.** Staleness is computed ONCE, before the walk, and passed into the per-file skip. One input, one place that acts on it — not a guard in each caller, which is how the last four defects in this class happened.
- **Stamped at the END of a successful walk.** A run that failed partway never stamps a store with an extractor that did not finish writing it, so a crash cannot leave a store claiming an identity it does not have.

`ponytail:` a hand-maintained integer, not a hash of the source tree. A hash would be self-invalidating on any unrelated edit to the package, turning every commit into a full reindex; the integer costs one bump per behavioural change — the same discipline the embedding collection's `ChunkerVersion` stamp already requires, and the one a reviewer can see in the diff.

**Verified live on this repository's own store,** with the identity forced back to `1` and the sources untouched:

| | before | after |
|---|---|---|
| `leankg index .` | `files=15 skipped=842` | `files=858 skipped=0` |
| the run after that | (stayed stale) | `files=9 skipped=849` |
| bench, fused in-pool | 64/84 | 81/84 (unchanged from wave 9 — the gate re-extracts identical bytes when the extractor has not changed) |

The middle row is the one that matters: **the gate does not turn every `leankg index` into a full rebuild.** The third is the control: the gate is a no-op when the extractor is unchanged.

**Tests:** `TestIndexerChangeInvalidatesTheIndex` (a store stamped with a different extractor re-extracts, and the identity ends up as the running one) and `TestSameExtractorKeepsIncrementality` (the reason the gate is an identity rather than a `--force` flag).

**Loop status: 19 defects found, 19 fixed, 0 open** across ten waves. The retrieval work is done to the point where the next honest measurement is not a bigger number but a **second corpus** — every number in waves 4–10 was measured on this one repository, and a benchmark that only ever scores the tool on the code it was written for is a benchmark that cannot report a regression elsewhere. `scripts/retrieval-bench.py` takes `--project` and `--binary`, so the rig is ready; what is missing is a second indexed project with its own labels.

### v4.20.0-doc-comment-content — the prose an author wrote was never in the store (2026-09-30)

**Trigger:** wave 9 of the loop (FR-SELF-04, still on PR #449). Wave 8 ended by saying the 17 remaining misses were "the model's vocabulary, not the engine's". That was **wrong**, and the wave's first job was to check the claim rather than accept it. Reading each miss's source: **14 of the 17 share three or more words with their answer's doc comment, and nine ARE the doc comment verbatim minus the symbol name** — "purges orphaned relationship edges" → `cmdGC`, "returns a hash-seeded unit-vector provider" → `Deterministic`, "the fraction of elements that hold vectors" → `coverage`. Not a vocabulary gap. The text that would have answered them was in the repository the whole time.

**The defect.** `boundContent` sliced an element's text from its first line to its last, and for Go the first line is the `func`/`type` line — so the `//` block an author wrote **above** it never entered the store. Not into FTS, not into the vector, not into the name arm. **2,596 of 4,175 Go elements (62%) had a doc comment the engine could not see**, and a doc comment is precisely the prose an agent's question is a paraphrase of. Every arm was working correctly on text that omitted the explanation.

**The fix.** Element content now LEADS with the element's own contiguous comment block, then the body. Recognised across the indexed languages — `//`, `///`, `//!`, `#` (so Python/Ruby/shell are covered, not only Go), and `/* … */` blocks. Two rules keep it from stealing: contiguity only (a blank line or a second declaration ends the block, so one element's prose never leaks into another's vector), and the slice **grows** rather than shifting (a body is never shortened to make room; an element with no comment is byte-identical to what it was). Leading rather than trailing, because the local sidecar truncates to a 1000-rune budget and an explanation at the front survives every budget while an overrunning body is the first thing cut.

**Measured, same 84 labels, both corpora rebuilt from scratch with their own binary, depth 100:**

| | vector top-1 | vector top-10 | fused in-pool | fused top-1 | fused top-10 |
|---|---|---|---|---|---|
| `origin/main` (baseline) | 0/84 | 20/84 | 47/84 | 3/84 | 20/84 |
| wave 8 (this branch) | 10/84 | 36/84 | 65/84 | 8/84 | 34/84 |
| **wave 9 (doc comment)** | **40/84** | **66/84** | **81/84** | **49/84** | **71/84** |
| wave 9, `scope=code` | 43/84 | 68/84 | **82/84** | 51/84 | 71/84 |

The candidate shapes were scored BEFORE any code was written, through the engine's own cap and shrink ladder (a 1000-RUNE budget is not a token budget, so the sidecar rejects some texts and the engine halves them — a rig that skips that measures a pipeline that does not ship). `doc + qn + body` won at top-10 71/84 with **zero regressions**; the body-less alternative (`qn + doc`) was one label worse, and a control scoring the stored arm restricted to the doc-bearing 2,607 elements confirmed the gain is better TEXT and not a smaller corpus.

**A second defect fell out, worse than the first, and it is recorded rather than fixed here.** The first re-index after this change reported `files=15 elements=180 skipped=842`. Reconciliation is by **content hash**, and the source files are unchanged — only the *extractor* changed — so a change to the indexer cannot invalidate the index. The stale element bodies sit there looking fresh: `doctor --deep` passes index-freshness, and the retrieval numbers barely moved (65 → 64 in-pool) because the corpus was quietly half-old. The only cure the CLI offers is deleting `.leankg`. An extractor identity belongs in the store the way `ChunkerVersion` belongs on the embedding stamp, and the honest gate is the same one the embedding stamp already implements: a change that alters what is extracted is a REBUILD directive, never a no-op. That is the next thing this loop fixes.

**Tests:** `TestExtractedContentCarriesTheDocComment` — against the pure function rather than through the Go extractor, so each case states exactly one rule and the extractor's unrelated end-line quirk cannot make a fixture lie (it did, twice, which is why the test does not go through it). The `/* … */` case found a real bug in the first implementation: a block preceded by `//` notes kept only the notes.

**Verified:** `go test ./... -count=1` green (54 packages), `go vet ./...` clean, `gofmt` clean. Live over stdio after a full rebuild: "purges orphaned relationship edges" → `cmdGC` at rank 1; "returns a hash-seeded unit-vector provider" → `Deterministic` at rank 1.

**Loop status: 18 defects found, 18 fixed, 0 open** across nine waves, and the retrieval gains A/B'd against the branch the loop forked from now stand at **fused in-pool 47/84 → 81/84, top-1 3/84 → 49/84, top-10 20/84 → 71/84**. The wave-8 conclusion that the remainder was a model ceiling is superseded: it was a missing-text ceiling, and the fix was three lines in the extractor.

### v4.19.0-a-b-without-a-self-flattery-bias — the loop measures itself against origin/main (2026-09-30)

**Trigger:** wave 8 of the loop (FR-SELF-04, still on PR #449). Seven waves of self-reported gains raise the obvious question, and it is the one a reader should ask first: **were the numbers real, or were they small samples on a corpus the loop had been quietly reshaping?** Two rebuilds, then an A/B against the branch the loop started from.

**Both corpora were thrown away and rebuilt from scratch** — the treatment with this branch, the baseline with `origin/main` @ `c25141b` in a throwaway worktree — and each was embedded from scratch by its own binary, so the chunker difference is part of what is being measured rather than a hidden constant. `doctor --deep` on the rebuilt treatment store: 10 pass / 1 warn / 0 fail, 856 files, 9,343 elements, 9,343/9,343 embedded, 20,050 relationships.

**The label set more than doubled, to 84 unique questions**, and the derivation is MECHANICAL so it can be audited instead of believed: one documented Go symbol per package, sampled with a fixed seed across all 226 packages that have one; the question is the symbol's own doc comment with the function name removed — how an agent phrases a question it read the comment for; filtered to 4+ words, no label that names its own answer, no code-moving meta text; every label verified as a live `code_elements` row; and **every symbol this loop created excluded**, so the set does not measure the corpus the loop built. Six duplicate ground truths were dropped after the fact.

**The A/B, same 84 labels, depth 100:**

| build | vector in-pool | keyword in-pool | fused in-pool | fused top-1 | fused top-10 |
|---|---|---|---|---|---|
| `origin/main` (`c25141b`) | 0/84 | 47/84 | 47/84 | 3/84 | 20/84 |
| this branch, full corpus | 55/84 | 47/84 | **65/84** | **8/84** | **34/84** |
| this branch, `scope=code` | 58/84 | 47/84 | **67/84** | **9/84** | 38/84 |

Two things make that table trustworthy rather than flattering. **The keyword column is 47/84 on both builds** — that arm is the control, and the loop did not change it, so the fused gain cannot be an artefact of the label set. And **the bench itself had a defect the A/B exposed**: reading `origin/main`'s vector column as 0/84 was the *bench* mis-measuring an older binary, not a retrieval collapse — that engine never reaches L3 on these questions (the wave-1 ladder defect) and never emits the per-arm `ranks` the arms are derived from. The bench now scores the served answer as the keyword arm when no per-arm provenance exists, which is exactly what that binary returns, and scores the fused column as the served order rather than fusing one arm with itself (which would invent agreement the server never expressed). A rig that cannot read the baseline is a rig that cannot be trusted with the treatment.

**The honest remainder:** 17 of 84 miss in *both* arms, and they are the model's vocabulary rather than the engine's — the question says "purges orphaned relationship edges" and the symbol is `cmdGC`; "the fraction of elements that hold vectors" and it is `coverage`. Nothing built on names, keywords or a 384-d embedding reaches those; a larger model or a doc-comment arm would, and the label file now says so rather than leaving the next wave to rediscover it.

**What this wave did NOT find:** no new defect. The rebuild and the wider measurement found no wrong answer the seven waves had missed, which is a result worth recording — the loop's remaining surface is a recall ceiling, not a correctness one.

**Loop status: 17 defects found, 17 fixed, 0 open** across eight waves, and the retrieval gains are now A/B'd against the branch the loop forked from: **fused in-pool 47/84 → 65/84, top-10 20/84 → 34/84, with the keyword control unmoved at 47/84.**

### v4.18.0-destination-shapes — the last three surfaces, and one defect in three costumes (2026-09-30)

**Trigger:** wave 7 of the loop (FR-SELF-04, still on PR #449) — the REST listener, the portfolio registry and the obsidian sync, the last three areas this loop had never driven. Three defects, and the useful finding is that they are **the same defect the loop has been fixing since wave 1, in a different costume**: a command that could not do its job reported that it had.

- **The REST retain route acknowledged a body it could not read.** The route documents `{"entries": [...], "through_user_turn"}` and says so in a comment, but a plain `[]memory.Entry` slice cannot tell an absent field from an empty one, so `{}`, an empty body, and `{"items":[…]}` — the name the hindsight-compat mount on the same listener uses — all answered `200 {"ok":true,"retained":0}`. A client whose field name did not match got a successful write of nothing. It is conspicuous next to the empty-content guard sitting directly above the write, which exists so a permanently-unrecallable entry is rejected: the handler was careful about `entries[3].content` being empty and silent about the array being absent. Fixed with a pointer, so only an explicit `"entries": []` is a no-op.
- **The same route reported the count SENT, not the count WRITTEN.** `Memory.Retain` is cursor-gated by contract (resume-safety), so re-sending a batch at the same cursor wrote nothing and still answered `retained: 1` — and re-sending after a timeout is the ordinary reason to re-send. The route now answers `retained` (written) and `skipped` (gated) as counts that cannot contradict each other, plus `through_user_turn` and `bank_cursor` when a gate fired. `memory.BankCursor` is the new exported read; `Retain` stays the only writer.
- **`register-project` registered a path that does not exist.** `leankg register-project /tmp/lk-pf/typo` printed `registered typo (…): elements=0 files=0 last_indexed=never indexed` and told the operator to index a path that is not there, leaving a permanent hot-set manifest entry that can never resolve. `leankg index` has refused exactly this input since wave 2, because a typo there is a silent empty index; the registry verb is the same class of command and now agrees. "Registered, not indexed" — a REAL directory with no store — stays legal and is pinned by the test.
- **`obsidian push --vault <a regular file>` reported a successful push of nothing.** `Push complete / Notes generated: 0 / Failed: 1 / exit 0`. `Failed: 1` is the same signal any single-note write failure gives, and the exit code says the operation succeeded, so a script driving this by `$?` concludes the notes were exported when every one failed. The root was `obsidian.Status` reporting "initialized, 0 notes" for a path that exists and is not a directory; fixed there, where every obsidian verb already asks. A vault path that does not exist yet stays legal — `init` creates it, and pushing to a fresh directory is a normal first move.

**The pattern is the finding.** Six waves in, the loop's recurring defect has not been a missing feature but a **shape the engine did not check**: a store path that only one verb read (wave 1), a walk that skipped dot-DIRECTORIES but not dot-FILES (wave 2), a root that did not exist (wave 2), a field name that only half the schema used (wave 6), a body field that decoded to nil (wave 7), a cursor gate that reported the wrong count (wave 7), and now a destination that is not a destination. Each was found by driving the surface the way a user or an agent does, not by reading the code. The generalisation worth carrying: **a command that takes a path, a body or a name must refuse the shape it cannot use before it starts work**, and it must never report a count or a success that describes what it was given rather than what it did.

**Also driven across these three surfaces, and correctly refused** — recorded so the next wave does not re-check them: unknown REST route → 404, wrong method → 405, unparseable JSON → 400 naming the parse error, a query with no text → 400, an unknown query action → 400 with `LEANKG_ERROR_UNKNOWN_ACTION`, `service/context` with no service → 400, `session/read` with an unknown command → 400 naming recall/canvas, `lsp` with an unknown language → 400; `projects` on an absent registry prints "no projects registered" and `projects --forget <unknown>` says "not registered"; `obsidian push` to a missing vault says "Vault not initialized" without creating anything, `obsidian init` twice is idempotent, and a note's `leankg_annotation:` survives push → pull → push (a free-form note body is correctly NOT imported, which is the documented contract, not a defect).

**Loop status: 17 defects found, 17 fixed, 0 open** across seven waves — and with this wave every surface the product exposes has been driven at least once by a live query or command.

### v4.17.0-name-arm-and-curation-target — the arm that reads names, and the field that hid half the write surface (2026-09-30)

**Trigger:** wave 6 of the loop (FR-SELF-04, still on PR #449), in two halves: the lever wave 5 named (a name-aware arm), and the first drive of a surface waves 1–5 never touched (the memory **write** side).

## The name arm, and what the first cut got wrong

Wave 5's diagnosis left 7 of 30 labels missing and named the lever: 18 of the 30 questions contain a token of the answer's own symbol name, and neither existing arm can use it — FTS matches words, and a 384-d embedding ranks a two-line helper far below a long file using the same words. So `store.FindByNameToken` (both backends, LIKE/ILIKE over `name` + `qualified_name` only, ranked by specificity) was added as a third fusion arm, weighted **0.6** — the first non-placeholder user of the `FuseRRFWeights` extension point, `ponytail:`-marked because a name substring is weaker evidence than a body that discusses the question.

**The first cut's gate was wrong, and the measurement said so.** Requiring a capital, underscore, dot or digit fired on **2 of 30** labelled questions — because agents ask in PROSE. "take the single-flight **lock** for embedding" carries a lowercase English word, and a shape test rejects exactly the tokens the arm exists for. The replacement is **rarity in this corpus**: a token is worth a name search when few symbol names contain it (`read` in 142 and `text` in 210 discriminate nothing; `lock`, `stamp`, `runes` are unique). The bound is a fraction of the ELEMENT count (elements/500, floor 2), so it is scale-free and cannot make every English word rare on a small fixture. Rarity alone is not sufficient — an UNSEEN token counts as rare, which is how `runes` reaches an arm on a corpus that happens not to contain it, and which would also let `the` through on any project — so a **40-word function-word stop list runs first**, deliberately not an English list: every word such a list omits is a real symbol name somewhere, and a guess about which words "sound like code" is wrong in both directions.

Measured on the same 30 labels, depth 100: fused in-pool **16 → 24**, keyword arm 11 → 18, top-1 2 → 3, with and without `scope=code`. Six labels remain, and they are the ones whose questions contain no token of the answer's name — that is the body's job, i.e. the model's, and no code-side lever reaches it.

**One fixture changed, informatively:** the L2→L3 route test's keyword-noise decoy was named `Results` while the question said "results", so the new arm correctly won it. The FIXTURE was wrong, not the arm — a decoy that shares a word with the question is a name-collision decoy, and a test built to pin the L2→L3 route should be keyword noise only. Renamed to `Q3Numbers`; the assertion is unchanged and now tests what it claims.

## The curation target: half the write surface was unreachable

The same wave drove the memory **write** side for the first time — waves 1–5 only read memory — calling all nine curation commands the way an agent would. The import schema advertises the target file under two names: `path` for create/str_replace/insert/delete/rename, `file` for add/replace/remove. `withFlatArgs` folded the flat fields into `Args` **except `path`**, so the two command families read opposite fields and half the surface was unreachable with the field the schema documents for it:

```
import action=memory command=add path=MEMORY.md text="..."
  -> memory: invalid memory path: empty path
```

The error names an EMPTY path for a file the agent had just named, so it reads as an engine bug rather than a field-name mismatch — and the identical call with `file=MEMORY.md` worked. The fix is the one `withFlatArgs` already exists for: it exists because a schema-shaped call must not silently lose content (the v4.13.2 incident, where top-level `content` reported `ok:true` and wrote an empty file), and the same reasoning applies to the target — folded under both names, each only when the caller did not set that name itself, so an explicit `args` key still wins.

`TestMemoryCurationAcceptsEitherPathOrFile` calls every add/replace/remove BOTH ways against one seeded file: pre-fix, four of eight cases failed. Live after: both spellings return `ok:true` and both appends are visible in the read-back.

**Also driven, and correctly refused** — recorded so the next wave does not re-check them: `create` with no content or a non-canonical path, `str_replace` whose `old` matches nothing, `delete` of a file that is not there, `import action=read`/`prd`/`ontology` on a missing path, `lsp` with an unknown language, and `compress` with no captured output all fail with a message naming the offending value. Those are the postures an agent needs; none was changed.

**Loop status: 14 defects found, 14 fixed, 0 open** across six waves, and the fourth consecutive wave whose headline is a measured quality gain rather than a wrong answer (fused in-pool 14 → 24, top-10 5 → 12, on 30 labels with ground truth checked into the repo).

### v4.16.0-scope-the-corpus — the ranking population is the caller's decision (2026-09-30)

**Trigger:** wave 5 of the loop (FR-SELF-04, still on PR #449), aimed at the 14 labels wave 4 left in neither arm. Diagnosis per label first, then the fix the diagnosis supported.

**The diagnosis, and what it ruled out.** For each never-found label: is the element there, is it embedded, is the vector sane? All six are **present** — `code_elements`, `embedding_vectors` and the FTS row all exist — and a FRESH sidecar embedding of the exact stored text reproduces the stored vector at **cosine 1.0000**. So this is not a stale collection, not a stamping bug, not a zero-norm vector, and not a missing row: they are **ranking misses**. Scored directly against all 9,306 vectors, `FuseRRF` lands at rank 54, `Store.Space` 202, `StandaloneDBPath` 159, `Store.FindFuzzy` 591, `ftsQuery` 1018, `truncateRunes` 2533, `coverage` 5154.

**The cause is the corpus, and it is self-inflicted.** The 9,306 vectors split **3,279 production code / 1,879 test fixtures / 4,148 documentation** — a distribution this repository accumulated by indexing *itself*, which is exactly what the self-host dogfood loop is for. Scored against production code alone, the same queries give `FuseRRF` rank **7** (from 54), `Store.Space` 44, `ftsQuery` 160, `Store.FindFuzzy` 50. Asked "reciprocal rank fusion of ranked lists", a 384-d `bge-small` ranks `fuseQueryRanks`, `RankList` and `vectorSim` — the three functions wave 1 added — above `FuseRRF`, because they are the most `FuseRRF`-shaped text in the repository, and every one of them is invisible to someone asking about the feature.

**Why the previous two waves could not have found this.** Both arms of the fusion rank over the same set, so no weight pair can close a 47-rank gap — waves 3 and 4 measured that from two directions and both times the answer was "recall, not fusion". Scoping the SET is the only lever, and it is a **caller's decision, not a default**: which population you want ranked is a question about what you are doing, and a product that guesses it is guessing wrong for one of its two populations.

- `store.SearchVectorsScoped` on both backends; `SearchVectors` delegates with `nil`, so every existing caller and every existing answer is byte-for-byte unchanged. The sqlite arm is an O(n) scan already, so the predicate costs one call per row. The postgres arm over-fetches `4·k` (floor 64) and filters during the scan, marked `ponytail:` with its ceiling — a Go predicate cannot be pushed into the SQL the HNSW index serves, so an aggressive predicate can see fewer than k hits even when more matched; the upgrade path is a SQL-expressible predicate in the WHERE clause.
- `query args.scope`: `code` (production source), `prod` (code + current non-archived docs), `all` (spelled out, so a caller can undo a narrower scope it inherited). It applies to **both** arms — scoping only the vector arm would let the keyword arm reintroduce exactly the fixture the caller excluded, which is the failure the caller was trying to prevent. An **unknown scope is an error**, never a silent full corpus: answering over everything when the caller asked for a subset is indistinguishable from the scope working. A scoped answer reports `retrieval.scope`, so a narrowed corpus is visible in the answer rather than inferred.
- The query tool's advertised `args` names the scope and says plainly that the default corpus includes test fixtures and archived docs.

**Measured** on the same 30 labels (`scripts/retrieval-bench.py --scope`), fused column:

| scope | depth | in-pool | top-1 | top-3 | top-10 |
|---|---|---|---|---|---|
| full corpus (default) | 30 | 16 | 2 | 6 | 11 |
| code | 30 | 17 | 2 | 6 | 12 |
| **code** | 100 | **23** | **3** | 6 | **12** |
| prod | 100 | 23 | 3 | 6 | 12 |

Per arm at depth 100 scoped: vector in-pool **10 → 19**, keyword **11 → 17**. The vector arm gains most (the scope removes its competitors directly); the keyword arm gains too, because it was being crowded out of its own top-k by the same corpus. The default row is the guard: nothing changed for a caller that asks for nothing, which is why the win is opt-in capability rather than a silent narrowing.

**Not fixed, stated so the next wave does not re-measure it:** 7 of 30 labels still miss at depth 100 even scoped, and they are the same short unexported helpers — `coverage` ranks 1776 over code alone, `truncateRunes` 755. A 384-d `bge-small` cannot rank a two-line function above a five-hundred-line one that uses the same words, and scoping cannot manufacture a margin the model never produced. The remaining levers are a **larger embedding model** (an operator choice, not a code change) or a **name-aware keyword arm**; neither is a weight, and two waves of measuring have now said so.

**Tests:** `TestVectorSearchCanBeScoped` (new — fails to compile against the pre-fix tree; pins that a nil filter is the old behaviour exactly, and that the filter preserves similarity order rather than only membership) and `TestL3ScopeArgReachesTheVectorArm` (new — one production element plus one test fixture with IDENTICAL content, asserting the unscoped answer sees both, the scoped answer sees one and names its scope in `retrieval`, and an unknown scope is refused). Full suite green (54 packages), `go vet ./...` clean, `gofmt` clean.

**Live over stdio:** `scope=code` on "which function reports a store's byte accounting" moves the top hit off `internal/session/session_test.go::TestOffloadRecallBitForBit`; `scope=banana` errors with `unknown query scope "banana" (valid: code, prod, all)`.

**Loop status: 13 defects found, 13 fixed, 0 open** across five waves, and the shape of the work has changed: waves 1–3 fixed wrong answers, wave 4 fixed what the vector arm was built from, wave 5 fixed which population gets ranked. What is left is a model ceiling, and this loop will not paper over it by shipping a weight.

### v4.15.0-embed-the-name — the retrieval ceiling was upstream of the fusion (2026-09-30)

**Trigger:** wave 4 of the loop (FR-SELF-04, still on PR #449), aimed at the target wave 3 named. Wave 3's measurement had located the limit honestly: on 12 labelled questions, every (vector, keyword) weight pair scored 0 top-1, and for 5 of 12 the correct element was in NEITHER arm. Weights reorder what the arms return; they cannot return what neither arm had. So the target was what the vector arm is built FROM.

**The measurement rig went in the repo first,** because a fix measured against a throwaway question set is not a fix, it is a story. `docs/retrieval-label-set.md` holds 30 questions with the `qualified_name` that answers each, annotated with the file it lives in; `scripts/retrieval-bench.py` parses those labels (so questions, ground truth and code cannot drift), drives the real stdio server, and reports **per-arm and fused** in-pool / top-1 / top-3 / top-10. Per-arm is the point: "the fused answer was bad" does not say which arm to fix, and the bench's own interpretation guide says what each failure shape means — `in-pool 0` on both arms is upstream of fusion, one-arm in-pool is a fusion problem, and an in-pool/wrong-rank is fusion or model recall. Every label was checked against the live store with `select count(*) from code_elements`; labels pointing at unexported helpers, interface methods and named constants (which the Go extractor does not emit) were replaced, because a label that cannot be retrieved measures nothing but the extractor.

**Baseline on this repository's own store** (9,272 elements, 9,306 vectors, pinned `bge-small-en-v1.5` sidecar): vector arm **4/30 in-pool**, keyword 11/30, fused 14/30, top-1 2/30, and **16 of 30 labels in neither arm's top 30**.

- **The fix:** `internal/embed.embedText` builds the text a model embeds as `<qualified_name>\n<body>` instead of `<body>`. `ChunkerVersion` 2 → 3, so an existing collection is a rebuild directive — an incremental writer hard-fails with `stamp mismatch … (chunker_version 2 -> 3) — run 'leankg-embed full'` — rather than a silent mix of vectors built from differently-cut text.

- **Why the name, measured rather than assumed.** A 384-d `bge-small-en-v1.5` embeds a Go body as a bag of the identifiers that happen to appear in it, so `FuseRRF` and `FuseRRFWeighted` — one a prefix of the other, bodies differing by a dozen words — land on top of each other. Cosine against the question "reciprocal rank fusion of ranked lists" for that element, on this collection: **body only 0.618, bare name + body 0.672, qualified name + body 0.696**. The qualified name rather than the bare one because the file disambiguates the symbol from prose using the same words, and because it is what an agent searches for. The name **leads**, because the local sidecar caps text at `maxLocalTextChars`: a leading name survives every budget and a trailing one is the first thing cut.

- **Result on the same 30 labels, after `leankg-embed full` (9,306/9,306 rebuilt, 4m05s):**

| arm | in-pool | top-1 | top-3 | top-10 |
|---|---|---|---|---|
| vector | 4 → **10** /30 | 1 → **2** /30 | 1 → **5** /30 | 3 → **8** /30 |
| keyword | 11 /30 unchanged | 2 | 3 | 6 |
| **fused** | 14 → **16** /30 | 2 /30 | 2 → **6** /30 | 5 → **11** /30 |

  The gain is entirely in the vector arm, which is what the hypothesis predicted — the fix adds information to the arm that lacked it — and fused top-10 more than doubled. The keyword arm is unchanged, as it must be: the name was never its problem. The post-change weight sweep still shows no pair beating (1,1) on top-1, consistent with wave 3.

**Not fixed, stated so the next wave does not re-measure it:** 14 of 30 labels are still in neither arm's top 30. They are the short unexported helpers (`coverage`, `truncateRunes`, `validateBatch`, `ftsQuery`) and three whose prose paraphrases the function's job instead of using its words. The next lever is therefore not another weight: it is a **name-aware keyword arm** (the keyword arm is the only one that can surface a symbol nobody wrote a sentence about, and it still misses a three-word question) or a larger embedding model, which is an operator choice rather than a code change.

**Tests:** `TestEmbeddedTextCarriesTheQualifiedName` and `TestEmbeddedTextNameLeadsAnOverlongBody` (new; they fail to compile against the pre-fix tree because `embedText` does not exist, which is the strongest form of "fails first"). `TestRunLocalProviderTextBudget`'s openai arm was updated to assert the name+body text rather than the raw body — that assertion is exactly what had pinned "body only", so leaving it would have made the test contradict the fix.

**Verified:** `go test ./... -count=1` green (54 packages), `go vet ./...` clean, `gofmt` clean; `leankg-embed run` refused the v2 collection with the drift named, `leankg-embed full` rebuilt it, and the bench above ran against the rebuilt collection over the same stdio server shape an agent uses.

**Loop status: 12 defects found, 12 fixed, 0 open** across four waves — and the first wave whose change is a RETRIEVAL QUALITY improvement rather than a wrong answer, made possible only because waves 1–3 built the rig that could measure it.

### v4.14.2-firstrun-answers — the first thing a new agent reads now names the next command (2026-09-30)

**Trigger:** wave 3 of the loop (FR-SELF-04, still on PR #449). Two triaged candidates from wave 2, attacked from the first-run path: what a project that has never been indexed answers, and what the tool schema says about where the store is.

- **`leankg doctor` printed the raw storage error on a first-run project.** `FAIL store: store: read-only open of missing store <path>: stat <path>: no such file or directory`, exit 2. Every token is implementation detail — it names a syscall and a file, not the next command — and an agent cannot distinguish "not indexed yet" (ordinary, act) from "the store is broken" (not). `status` already reported the same state as `cold` and exited 0, and `doctor --deep` already said "run `leankg index` first"; the plain verb was the only outlier. It now prints `no store at <path> — this project is not indexed yet; run `leankg index .` (then `leankg-embed run` for semantic search)`, still exit 2 (a missing index IS a diagnostic fail) and still naming the path so the operator sees where the engine looked. A store that EXISTS and cannot be opened still reports the real error, untouched.
- **The `import` tool description taught FR-P2's "import the current directory" and never said where the data lands.** Wave 1 made one configured store authoritative for every verb, so in standalone mode the path an agent imports does NOT decide where the store is — and nothing in the schema said so. The description now states the rule (`<project>/.leankg/leankg.db` unless `LEANKG_DB_PATH` or `leankg.yaml db.standalone_db_path` names another file, and then *every* verb reads that one, `status` reports it in `store`), pinned by a test that also guards `status.store` so the field cannot be dropped: it is what makes "I indexed N elements and status says M" answerable without guessing.

**Closed WITHOUT a change, with evidence — the more useful half of this wave:**

- **Multi-project HTTP fan-out was already fixed by wave 1.** The candidate said the routed path still opened the default store. Proved the opposite by building `origin/main` into a throwaway worktree and driving both binaries against two projects with `db.standalone_db_path` set: `origin/main` opens the default path, reports `elements: 0 / freshness: cold` for a project with one indexed element, **and creates a second empty store** at `<project>/.leankg/leankg.db`; this branch reads the configured store, reports the element, and creates nothing. The wave-1 fix in `OpenBackend` covers the routed path because the router is just another caller.
- **The RRF tie-break cannot be fixed the way it looked.** The suspicion: the fused top-1 is a cross-arm rank-1 tie whose winner is decided by which arm was appended first, so answers depend on slice order. That tie IS common (3 of 5 sampled real questions), and it is worth naming. But the obvious repair — break ties by arm agreement, then by best rank — is a no-op, and brute force over all rank assignments confirms why: a tie requires the same number of arms, and within one arm count the reciprocals 1/(K+r) are injective, so **a same-arm-count tie can only exist between documents with the same best rank**. There is no meaning left to break it by except first appearance, which *is* the arm order. The change was written, measured, found not to alter any non-tied ordering, and reverted rather than shipped as a refactor disguised as a fix. The honest statement of the remaining problem is in "Where the retrieval ceiling actually is" below.
- **A labelled 12-question weight sweep locates the ceiling upstream of fusion.** Against this repository's own store, with the arms taken from the engine's own per-arm `ranks`, nine (vector, keyword) weight pairs were scored on top-1/top-3/top-5. Every pair scored **0 top-1 and at most 3/12 top-3**, and the correct element was absent from BOTH arms for 5 of 12 questions. Weights reorder what the arms return; they cannot return what the arms never had. On this corpus the limit is the recall of a 384-d `bge-small-en-v1.5` over Go symbol names (`Store.Space` vs `SpaceReport`, `FuseRRF` vs `FuseRRFWeighted`), not the fusion arithmetic.

**Tests,** each confirmed failing on the pre-fix code: `TestDoctorOnAnUnindexedProjectSaysWhatToRun` (names the command, does not leak the syscall text, still names the path), `TestImportToolNamesWhereTheStoreWent`. `TestStatusAnswersCarryTheStorePath` passes today and is kept as the guard that the field this wave depends on does not get removed.

**Verified:** `go test ./... -count=1` green (54 packages), `go vet ./...` clean, `gofmt` clean. Live: `doctor` on a fresh project prints the new sentence and exits 2; a deliberately corrupt store still prints `FAIL store queries: file is not a database (26)`; the import description carries the store clause over stdio; `status.store` and `status.project_dir` both resolve to the real paths.

**Loop status: 11 defects found, 11 fixed, 0 open** (5 wave 1, 4 wave 2, 2 wave 3), plus 3 candidates closed without a change on measurement — the two `origin/main`-versus-branch comparisons and the reverted tie-break are the most load-bearing findings in this wave, because each one is a place where a plausible patch would have shipped as a fix without changing a single answer.

**Next wave candidates:** the recall ceiling above is the next real target — a `bge-small` over symbol names separates `FuseRRF` from `FuseRRFWeighted` and `Store.Space` from `SpaceReport` only by noise, and no reweighting of two arms that both missed can fix it. Candidate directions, none of them a one-liner: qualify the element text that is embedded (a symbol's `qualified_name` and its doc comment, not just its body) so the document-side embedding carries the name; or add a name-aware arm to the fusion, since the keyword arm is the only one that can surface a symbol nobody wrote a sentence about. Both need a measured before/after on the same label set, and the label set itself should grow beyond 12 questions before any of it is trusted.

### v4.14.1-dogfood-walk-boundaries — the index stops lying about what it indexed (2026-09-30)

**Trigger:** the loop's second wave (FR-SELF-04, still on PR #449). A third battery drove the non-query surface — `index`, `refresh`, `gc`, `vacuum`, `install`, `setup`, `connect`, plus the error paths an agent hits on a typo — and re-indexed this repository after wave 1. Four more defects, all of the same class as wave 1: **a confident answer that describes something other than what happened**.

- **The walk skipped dot-DIRECTORIES but not dot-FILES.** The file gate only checked the extension, so every dotfile with a language extension entered the graph. Live on this repository: a dot-prefixed PR scratch note answered the real agent query "where is the single flight lock taken" at rank 1 on BOTH the vector and the keyword arm, outranking the source that documents the answer. The security-adjacent reading is the one that matters — `.env`, `.npmrc` and friends are exactly the files that must never be copied into a store that then gets embedded, exported or pushed, and a dot-DIRECTORY skip is a *partial* secret guard that reads as a complete one. Fixed name-based (one rule, not a denylist of secret filenames, which is always incomplete) in BOTH walks: the indexer's own and `SupportedFiles`, which `doctor --deep` compares against the disk. They must not drift, or the freshness check reports missing files the indexer would never have taken.
- **`leankg index ./nope` reported success.** `WalkDir` treats a missing root as an empty tree, so the command printed the ordinary `indexed ./nope: files=0 …` line and exited 0 — after creating a store AT the missing path. Every downstream signal then agreed with the lie (`status` said `cold`, `doctor` said the store was empty), and "0 files indexed" is indistinguishable from a genuinely empty project, the one case where exit 0 is correct. A typo in a path is both the most common mistake this verb gets and the most expensive one. The walk root must now exist and be a directory; an existing empty directory still indexes, pinned by its own test so the guard cannot "fix" the defect by refusing valid input.
- **`impact` answered under the ladder's `hits` key.** Same key as a text search, completely different shape (`qn` + `depth`, not elements), so a 21-entry `hits` from `impact` reads as "21 elements matched a text query" when it means "21 nodes depend on this symbol". Every other graph verb already named itself. It now answers under `impact` and keeps `hits` as a same-list alias so an agent that learned the ladder's key is not broken.
- **`query action=session` could not be asked what it supports.** The no-`args.command` call hard-errored with `unknown session read command ""`. That is the right error for a MISSPELLED command, but a session read carries no query text — the command IS the request — so it was also the one verb whose entire argument is a command and which could not be called to discover its own commands, while `action=memory` (wave 1) answers the no-command case. It now answers `{"commands":["recall","canvas"]}`; a real typo still errors naming the valid set.

**Also investigated and NOT changed:** the wave-2 battery exercised `vacuum` heavily (bounded, `--full`, repeated, over a store with a known freelist) and could not produce a case where the bounded pass reported `reclaimed 0 bytes` over a non-empty freelist. The `PRAGMA incremental_vacuum(N)` tail-of-freelist concern is real in the abstract — SQLite documents the argument as pages from the END of the freelist while reuse happens at the FRONT — but every shape reachable through the CLI drained, and a speculative rewrite of a maintenance path that works is not a defect fix. Recorded here so the next wave does not re-tread it.

**Tests,** each confirmed failing on the pre-fix code: `TestWalkSkipsDotFilesNotJustDotDirs` (one dotfile per indexable shape, asserting both that no dot-prefixed file reaches `code_files` and that no element carries a secret-shaped body), `TestIndexRefusesAPathThatDoesNotExist`, `TestIndexStillAcceptsAnEmptyDirectory`, `TestEveryGraphVerbNamesItsResult`, `TestImpactKeepsTheHitsAlias`, `TestSessionReadNamesItsCommands`. The `query_impact` golden is re-pinned with both result keys.

**Verified:** `go test ./... -count=1` green (54 packages), `go vet ./...` clean, `gofmt` clean. Live: a scratch repo containing `.env` / `.mcp.json` / `.gitignore` plus one real `.go` file now indexes `files=1` with 0 elements carrying a secret body; `leankg index ./nope` exits 1 naming the path and creates nothing while `leankg index empty` still exits 0; `impact` over stdio returns both `impact` and `hits` holding the same traversal; `action=session` alone answers the command list. This repository's own store re-indexed, gc'd and re-embedded clean — `doctor --deep` 10 pass / 1 warn / 0 fail.

**Loop status: 9 defects found, 9 fixed, 0 open** (5 in wave 1, 4 in wave 2).

**Next wave candidates:** the L3 fusion has no weight control (both arms unweighted, so a strong-vector/weak-keyword disagreement ties at rank 1 — `FuseRRFWeights` exists and is still unused); multi-project HTTP fan-out opens the default store path rather than the configured one; the MCP import tool description does not name `LEANKG_DB_PATH`; and `status` on a never-indexed directory exits 0 with `cold`, which is defensible (it is genuinely cold) but worth a stated posture.

### v4.14.0-dogfood-ladder-and-standalone-store — the first loop wave: 5 engine defects from live agent traffic (#449) (2026-09-30)

**Trigger:** the FR-SELF-04 loop started as a standing operation — one long-lived PR (#449), each phase a commit + a re-synced PR body, every change sourced from a live query answered wrongly and verified by re-asking. This wave is its first pass: build both binaries from the worktree, index the worktree itself (837 files / 9,272 elements), embed 9,269 vectors against the live `bge-small-en-v1.5` sidecar, then drive ~20 real agent questions through the stdio MCP server and the CLI. Five defects, all of the same class — **a confident, well-shaped, wrong answer**.

- **One configured store, not two (FR-P2 was unusable as documented).** Only `serve` read `LEANKG_DB_PATH` / `leankg.yaml db.standalone_db_path`; every other verb and `leankg-embed` hardcoded `<project>/.leankg/leankg.db` inside `OpenBackend`'s sqlite branch. The documented flow (`LEANKG_DB_PATH=... leankg index .`, then serve) printed a successful index into one store and then answered every query from an empty, `cold` one — a second full copy of the corpus sat in the project. `doctor`'s sqlite probe and plain `doctor` had the same hardcoded path, and `leankg-embed run` flocked at `<project>/.leankg/embed.lock`, a path standalone mode never creates, so it died before touching the store. Fixed at the shared root: `OpenBackend` resolves the configured path itself, the precedence lives in `store.StandaloneDBPath` (store cannot import projectcfg — projectcfg → lsp → store), `projectcfg.StandaloneDBPath` delegates so the two ladders cannot drift, and the embed lock sits next to the store.
- **The ladder short-circuited at L2, making L3 unreachable on an embedded project.** The router returned as soon as the keyword rung produced any hit, but D-2026-09-04-4 states the order as L3-with-vectors then L2-without — the semantic tier exists to outrank keyword noise. Live before: "how are search results ranked and fused" returned three archive-report headings, the only elements containing those words. The vector rung is now tried first; it already degrades to L2 with its own reason when the collection is missing, the stamp drifted or the provider is down, so a no-vectors deployment is unchanged. L1 still wins outright on an exact identifier.
- **sqlite L3 had no keyword arm at all.** The keyword arm was the `FTSBackend` capability, which only PostgreSQL implemented, so sqlite's L3 ranked by cosine alone and the keyword tier that sits right below it was never consulted. CX-15 deleted `FTSBackend`: `Searcher.FindFuzzy` now returns the keyword hits and the `Arm` that served them (`ArmFTS5` on SQLite), and `Hybrid` returns the keyword arm that contributed. Live before: "where is the single flight lock taken" was answered by the vector arm with three archived run reports, while the keyword arm put `cmd/leankg-embed/main.go::lock` — the element that IS the answer — first. Neither ordering is right on its own: vectors carry phrasing similarity into prose, keywords carry the identifier out of a code symbol. `rungSemantic` now FUSES both arms by reciprocal rank fusion (reusing `store.FuseRRF`), and every hit carries its per-arm ranks so the disagreement is visible rather than hidden. The keyword arm reads `FindFuzzy` — the store's own L2 rung — so sqlite fuses exactly the keyword ranking it serves on its own.
- **A misspelled or not-yet-indexed graph seed failed the whole call.** `graph.ErrUnknownNode` reached the agent as `graph: unknown node`: no verb, no seed, no next step, and the guidance every other empty graph result carries was unreachable. All six graph verbs now answer with the unresolvable end named, quoted, and the one step that fixes it. `path` still hard-errors on a *missing* `args.to` (an incomplete request is a caller error); only an unresolvable `from`/`to` answers.
- **A mistyped memory command answered as an empty search.** `query action=memory args.command=<typo>` returned `{"command":"search","hits":null}` — the router sent every command except `session_recall`/`memories` to the file search, so an agent read "the recall found nothing" instead of "that is not a command". The router now routes `search` explicitly, keeps the bare no-command search, and errors naming the valid set.

**Tests,** each confirmed failing on the pre-fix code: `TestStandaloneDBPathReachesEveryVerb`, `TestStandaloneEmbedRunIsSelfContained`, `TestLadderPrefersSemanticOverWeakKeyword` (on a fixture whose keyword rung provably returns something, so it cannot degenerate into an empty-L2 case), `TestGraphVerbsAnswerAnUnknownSeed`, `TestGraphPathUnknownEndAnswersLikeShortestPath`, `TestMemoryReadRoutesEveryAdvertisedCommand`. `TestGraphActionOverMCPWire` was rewritten — the proof the call reached the engine is now the answer carrying guidance, not the error that no longer exists — and the `query_l3_semantic` golden re-pinned for the new reason string and the fused score.

**Verified:** `go test ./... -count=1` green (54 packages), `go vet ./...` clean, `gofmt` clean; `leankg doctor --deep` 8 pass / 3 warn / 0 fail on the live store. Re-asked over stdio after the fix: "how are search results ranked and fused" returns `internal/store/pg_fts.go::FusedHit` with the archive design docs behind it; "where is the single flight lock taken" surfaces `cmd/leankg-embed/main.go::lock`; unresolvable seeds on all six verbs answer with guidance; a memory command typo errors naming the valid set. The standalone path was driven end to end on a scratch repo: `index` → `status`/`doctor`/`query` → MCP serve → `leankg-embed run`, all against the one configured store, with no project-scoped copy created.

**Loop status:** 5 defects found, 5 fixed, 0 open from this wave (3 waves to date across the repo: 12 + 5). Next candidates the wave surfaced but did not chase: L3 fusion has no weight control yet (both arms are unweighted, so a strong-vector/weak-keyword disagreement ties at rank 1 — the `FuseRRFWeights` extension point exists and is still unused); `impact` returns its hits as `hits[]` while every other graph verb returns a verb-named key; `session` reads still hard-error on a missing `args.command` where `memory` now answers.

### v4.15-mcp-project-scoping — the multi-project MCP surface says which project to name (2026-10-20)

> **Trigger:** an xdev session called `leankg_status` and got
> `LEANKG_ERROR_MISSING_PARAM: this server serves multiple projects
> (LEANKG_PROJECT_DIRS), so a tool call must name one`. The self-host
> registers 286 projects, so that is every call. Root causes, the evidence
> and the fix: [`mcp-multi-project-scoping.md`](mcp-multi-project-scoping.md).
>
> **The real cause is not xdev's config.** The Go port never implemented
> FR-ZCP-01 clause 2 (server-initiated `roots/list`, DONE in the Rust line
> on 2026-09-04, commit 87e18287 — not in this repository's history), while
> the v4.15-bare-mcp-url wave (2026-10-11) made every client writer strip
> `?project=` and emit a bare URL **because** that resolution was supposed
> to make the suffix unnecessary (`docs/prd.md:578`). On a single-project
> server the bare URL still answers; on a multi-project server it cannot
> resolve anything, so the server refuses and the client has nothing to
> send. The tool schemas also advertised `project` as optional, so the model
> had been told the argument was not needed — the rule lived only in the
> error message and the server instructions.

**Landed:**

- **The requirement is now in the contract the client reads.** On a
  multi-project server the tool schemas REQUIRE `project`
  (`internal/mcp/server.go` — `WithProjectRequired`, `schema`), and the
  property's description names what to pass. The friendly server error is
  kept: LeanKG registers its tools with the SDK's low-level `ToolHandler`,
  which performs no input validation, so the schema is a declaration to the
  client and a project-less call still gets the actionable message. Single-
  project servers and the `?project=` handler keep the argument optional.
- **stdio answers for its own project again.** `leankg serve --stdio` is one
  client over one repository (FR-ZCP-01 clause 1) and the engine resolves
  the cwd — but the multi-project fail-closed rule defeated it at the
  routing layer, so every host exporting `LEANKG_PROJECT_DIRS` had a broken
  stdio surface. Measured live before the fix: `status` over stdio returned
  `LEANKG_ERROR_MISSING_PARAM`. stdio and the `?project=` handler are now
  scoped surfaces (`cmd/leankg/main.go` — `newScopedMCPServer`); the unscoped
  HTTP surface still fails closed.
- **The unknown-project error is bounded.** It named all 286 registered
  projects as absolute paths — a context wall paid for on every retry. It
  now names 10 and counts the rest (`internal/projects`).

**FR-ZCP-01 needs a re-decision, not a port.** Its HTTP clause rides MCP
`roots/list`, which is deprecated: "the roots feature is deprecated as of
protocol version 2026-07-28 (SEP-2577). It remains functional during the
deprecation window (at least twelve months)" (go-sdk `mcp/server.go`,
`mcp/client.go`). Porting it from the Rust line would land on a 12-month
feature and would need **every** client to implement it. On this machine
the three clients solve the same problem three different ways — opencode
bakes an absolute path into its config (what the bare-mcp-url wave removed
as stale), Claude Code scopes to `other-repo`, xdev cannot
scope at all. The question the FR should now answer is "who supplies the
project", not "which mechanism resolves it": the server cannot know the
caller's repository (no cwd on the wire; roots is going away), and the
client can — xdev already scopes its own REST graph client that way
(`codeGraph.project` + `codeGraphExpectDir`).

**Verified:** `go test ./internal/mcp/ ./internal/projects/ ./cmd/leankg/`
(54 packages), `go vet ./...`, `gofmt` clean on the changed files; the
tests are the contract — the multi-project schema requires `project`, the
single-project and `?project=` schemas do not, stdio answers a project-less
call over the wire, and the unscoped surface still refuses one. Live on the
286-project self-host (a side instance on port 9799; the supervised server
was never touched): `tools/list` → `required: ["project"]` unscoped and
`[]` scoped/stdio; `status` with no arguments answers on stdio and is
refused unscoped; `status` with `{"project":"leankg"}` answers with that
project.

**Two operational defects found on the way, both outside this repository:**
an xdev session's MCP autoStart had started a **second** leankg server
(`--http :9699`, wildcard, no `pidFile`) that answered alongside the
launchd-supervised one — the duplicate the runbook warns about; and
`freepeak/.mcp.json` carries the same projectless URL as xdev.

### v4.15-retrieval-miss-analysis — the TS/JS extractor no longer invents elements (2026-10-18)

> **Trigger:** a 20-question benchmark (grep vs Gemma semantic search, 14 repos,
> 70,465 elements) found two top-10 slots of a *semantic* query occupied by
> elements that do not exist: `tsFuncRe` matched `functionality:` and captured
> `ality` as a function name. Those phantoms are embedded, indexed and ranked
> like real declarations. The same run's misses are written up, with the other
> five root causes (benchmark labels, embedding-stamp drift, keyword-only rows
> in semantic windows, element dilution beside file-level strength, and a name
> arm that never fires), in [`retrieval-miss-analysis.md`](retrieval-miss-analysis.md).

**Landed:** `tsFuncRe` requires a word boundary after the keyword
(`function\b`), so `functionality`, `functionDefs` and `functionName` no longer
yield elements while `function f()`, `export default async function main()` and
`function* gen()` are unchanged. Guarded by
`TestMatchTSFunctionKeywordNeedsWordBoundary` (`internal/index/extract_tsfunc_test.go`).
Re-indexing the affected repos is part of the follow-up in the analysis doc, not
this change.

### v4.15-portfolio-prune — the portfolio registry can reclaim dead rows (2026-10-11)

> **Trigger:** this machine's registry answered 108 rows, and 84 of them pointed
> at directories that no longer existed: 80 temp dirs that tests and CI runs
> registered and then deleted, and 4 removed worktrees. Each still answered as a
> project, and nothing could reclaim them short of `--forget`, one row at a time.
> The T0 manifest also printed `missing` for both a vanished directory and a
> registered project that is not indexed yet.

**Landed (#504, open):** `leankg projects --prune` lists the registrations whose
directory is gone. It is a dry run by default, because this registry is shared
with other tools; `--apply` forgets them, and a second `--apply` reports
"nothing to prune" instead of failing. The sweep is `portfolioreg.Prune`, which
forgets only rows whose directory is gone: a registered project whose directory
exists is never pruned, even with no store. The manifest gains `dir_exists` per
row (`ManifestEntry.DirExists`), a presence probe independent of the store flag,
and the T0 table prints `dir-gone` in the STORE column for those rows. Only a
directory that answers ENOENT counts as gone (EACCES and other stat errors keep
the row), and `--prune --apply` is refused on the postgres engine, where the
shared registry has no host identity, so one host's prune could remove another
host's rows; the dry run still works there.

**Measured, on this machine's registry (2026-10-11):** the dry run named the 84
and changed nothing (108 rows before and after). `--apply` forgot exactly those
84, and the registry reads 24 rows, all with directories that exist.

**Guards:** `TestManifestMarksGoneDirectories`,
`TestPruneForgetsOnlyVanishedDirectories`, `TestPruneKeepsRowsWhoseDirectoryCannotBeStatted`,
`TestProjectsPruneVerb`, `TestProjectsTableMarksGoneDirs`,
`TestProjectsPruneWithoutRegistry`, `TestProjectsPruneJSONContract`,
`TestProjectsApplyRequiresPrune`, `TestProjectsPruneApplyRefusedOnPostgres`,
`TestSuitePinsSQLiteEngine`.

### v4.15-lsp-handshake-budget — the handshake gets its own budget, and the first failure its reason (2026-10-13)

> **Trigger:** main went red twice on the self-hosted Mac under load. Run
> 38381811991 failed `TestEnrichAcceptsRegistryActiveLanguages` at 14.02 s with
> "no LSP-visible declarations to merge". Run 38364622057 failed
> `TestEnrichTypedResolveOffByDefault` at 14.03 s with the same reason, and
> `TestEnrichMergesLSPSymbolsIntoElements` (17.97 s) with one of its two files
> merging nothing.

**The mechanism, two defects in `internal/lsp/enrich.go`:**

- **The handshake had the request's budget.** `documentSymbols` and `hover`
  ran the spawn under a context that carries `timeout_ms` (default 5 s).
  `StartCommand` derives its handshake context from the caller's, and a child
  context cannot outlive its parent, so `initialize` ended at 5 s whatever
  `handshakeTimeout` said (10 s, or `LEANKG_TEST_LSP_TIMEOUT` in CI). The CI
  knob never reached this path. Each attempt was a 5 s deadline, so a language
  failed in two of them: the 14 s above.
- **The first failure was dropped.** `enrichLanguage` set `rep.Reason` only
  once a second file had failed. A language whose only file failed kept an
  empty reason, and the pass fell back to "no LSP-visible declarations to
  merge".

**Landed:**

- `clientFor` spawns under `handshakeTimeout` and cancels as soon as the pooled
  client is returned. Each request then gets its own `timeout_ms` budget. The
  two-attempt respawn is unchanged.
- Every failed file sets the language's `Reason`. The second failure still ends
  the language. Its message reads `failed after N files`; the old wording was
  "stopped answering after N files".

**Behaviour change:** the production spawn budget moves from 5 s to
`handshakeTimeout` (10 s). The worst case per file rises from 2 x 5 s to
2 x (10 s + 5 s). `enrichTimeout` is still checked between files only.

**Measured:**

- RED, previous code: `TestEnrichHandshakeOutlivesRequestTimeout` fails with
  `Merged = 0` at 2.84 s. `TestEnrichRecordsFirstFailureReason` fails with an
  empty language reason at 0.93 s.
- GREEN: the two tests pass in 1.44 s and 0.53 s. `go test -count=3
  ./internal/lsp/` passes (81.8 s). `go test -race -count=1 ./internal/lsp/`
  passes (43.0 s, no data race). `CGO_ENABLED=0 go build ./...` passes.

**Guards:** `TestEnrichHandshakeOutlivesRequestTimeout` (a handshake slower than
`timeout_ms` still merges) and `TestEnrichRecordsFirstFailureReason` (one failed
file names the error at both levels). New fixtures: `FAKE_LSP_INIT_DELAY`
delays `initialize`; `FAKE_LSP_MODE=crash` exits on `documentSymbol`.

### v4.15-name-arm-rarity — the name arm fires on prose, at a MEASURED bound (2026-10-13)

> **Trigger:** the re-land sweep over the dormant #449 loop PR. Its wave 17
> replaced the name arm's gate; this is that change, re-derived on today's code
> and re-measured rather than inherited.

**The defect, measured on main over all 84 labelled questions in
`docs/retrieval-label-set.md`:** the name arm fired on **ZERO** of them. It
required a query with no whitespace — a bare symbol name — and agents ask in
prose ("take the single-flight lock for embedding"), where the informative token
is a plain lowercase word (`lock`, `stamp`, `runes`). A shape gate rejects
exactly the tokens the arm exists for.

**What changed:** the gate is now RARITY IN THIS CORPUS — a token that appears
in many symbol names discriminates nothing; a rare one is the name the agent
typed. Two filters: a small function-word list (deliberately not "English",
because every word such a list omits is a real symbol name somewhere), then the
rarity bound. Both backends implement it, and the arm is fused in the same
`FuseRRF` as the vector and keyword arms.

**The bound is swept, not guessed.** With the shape gate as control (top-1
50/84, in-pool 73/84), on 10,885 elements:

| bound | arm fired | top-1 | in-pool |
|---|---|---|---|
| 2 | 31/84 | 49 | **80** |
| 5 | 48/84 | 44 | 80 |
| 21 | 77/84 | 36 | 80 |

The arm's **gain is bound-independent** — in-pool 73 → 80, it finds the answer
in seven questions neither the keyword nor the vector arm reaches — while its
**cost grows with the bound**: at 21 it fires on 77 of 84 questions and dilutes
the top of the fusion by 14. `elements/5000` (bound 2 here) keeps nearly all of
the gain for one point of top-1.

**Two mistakes this change made and corrected, both by measuring:**

1. The first rarity table counted TOKENS per distinct name (`GROUP BY name`),
   which sees only exact repeats (Results ×29) and calls `read` rare — while the
   LIKE it gates matches `read` as a SUBSTRING of 347 names. The table and the
   query must measure the same thing; the count is now substring containment.
2. A `bound := 5 // SWEEP` edit landed inside the COUNT function instead of the
   comparison, so every token's count capped at 6 and a four-way sweep read
   identical — a measurement that measured nothing. Fixed, and the sweep then
   showed the real trade-off above.

**Not re-landed:** #449's own `elements/500` (bound 21) — measured worse here,
and the threshold is a corpus property, so it ships as `elements/5000` with
`LEANKG_NAME_ARM_BOUND` to re-sweep per project.

**Cost:** the new arm takes **49ms** on a prose question where the keyword arm
it fuses with takes **327ms** on the same query — the gate is not the bottleneck.

**Verified:** `TestFindByNameTokenFiresOnProse` (a prose question with a rare
token reaches the arm and orders by specificity; a question of common words
does not fire it). Gate: 62 packages ok, `go vet` clean, `gofmt` clean.

### v4.15-retrieval-instrument — the bench got honest about what it measures (2026-10-13)

> **Trigger:** the same loop sweep as the entry above, one iteration later. The
> measurement instrument the rarity bound was derived from lived only on the
> dormant #449 branch, and it was wrong in ways that read as retrieval findings.

**Landed (#516):** `docs/retrieval-label-set.md` (84 questions, ground truth
read by hand from this repository's own elements) and `scripts/retrieval-bench.py`
— per-arm and fused scoring, so a bad fused answer says WHICH arm to fix.
`scripts/retrieval-labels-corpus2.json` was **not** landed: it names elements of
a different repository, so it is kept outside this one.

**The check the doc always claimed and nothing enforced:** a label whose element
the store does not hold measures the LABEL, not the fusion, and it is now
reported as **STALE** rather than as a retrieval miss. Building it found three
defects, each of which had made it silently useless — the element probe read the
wrong envelope key, it ran AFTER `s.close()`, and `--project` defaulted to `"."`,
the worktree the script lives in (a store with 0 elements). The check then found
the drift it exists for: `StandaloneDBPath` had moved to `internal/projectcfg`
and `ftsQuery` to `internal/store`. Both labels repaired.

**Landed (#517, open):** the bench stops on three ENVIRONMENT mistakes that read
as retrieval results — a dead server (a `readline()` at EOF spun forever, so a
server that never started printed nothing at all), a cold `--project`, and a
vector arm that never ran because the collection's stamp does not match the
provider (which reads as "the vector arm found nothing").

**Measured, on the indexed checkout** (`bge-small-en-v1.5-384`, depth 30):
vector 62/84 in-pool, keyword 17/84, fused 79/84, **0 stale**, 5 labels in
neither arm. `LEANKG_EMBED_MODEL` must be the CATALOG id, not the `.gguf` file
name the sidecar serves.

**Leak repaired (#518, merged):** #515 had added
`scripts/retrieval-labels-corpus2.json` to this PUBLIC repo although the session
that merged it had already concluded it must not be there. It is deleted, and
`retrieval-labels-*.json` is now ignored so the next harvested corpus cannot be
committed by accident. The corpus files are kept outside the repository. The blob remains in the public history of its ancestors;
rewriting that history is a separate, deliberate decision.

### v4.15-runner-throughput — the one runner slot stops queueing behind itself (2026-10-17)

> **Trigger:** every FreePeak repo looked stuck — LeanKG runs sitting `queued`
> for 40+ minutes, actions "hanging". The runner was not broken: it was online,
> `busy: true`, and cycling jobs normally.

**Diagnosis (measured, not inferred):** this repo has exactly ONE self-hosted
runner (`mac-m2pro-leankg`, labels `self-hosted,macOS,ARM64,leankg`, launchd
`actions.runner.FreePeak-LeanKG.mac-m2pro-leankg`) and **one slot**, while `ci.yml`
has four jobs per run. Nothing serialised runs, so each new push queued a
complete second run behind the live one: at 05:20 UTC on 2026-10-17, four runs
(39005159492, 39005153712, 39004248760, 39003423067 — 12 jobs, ~2.5 h at the
measured 12-15 min/job) sat behind one live 4-job run. Deltas between
`created_at` and the first job's `started_at` grew to **35 minutes** (run
39003423067) and the frontend job waited 38 minutes for its turn. GitHub reports
all of that as `queued`, which is exactly what a dead runner reports — hence the
"runner not triggering" reading.

**Fixed (this PR):** a workflow-level `concurrency` group keyed on
`github.workflow-github.ref` with `cancel-in-progress: true`, so a superseded
push is dropped instead of queued; `timeout-minutes` on all four jobs (20m
go-engine, 25m dual-engine, 25m frontend; `ttfv` already had 12m) so a wedged
job fails and frees the slot instead of holding the queue; and `setup-node`'s
`cache: npm` moved behind `runner.environment == 'github-hosted'`, matching what
`setup-go` already does in this file.

**Measured cost of that cache on this runner:** with `cache: npm`,
`setup-node` spent **3m40s-4m38s** per run restoring a 216 MB tarball at ~1 MB/s
(runs 38999592068, 39001709926, 39002635228, 39002760777) against a `npm ci`
that completes in **24 s** from the Mac's own `~/.npm`; the post-job save of the
same cache is what hung dsh-mux's runner (`dsh-mux/ci.yml` documents it). The
cache is unchanged for GitHub-hosted runners (fork PRs), through a second,
`if`-gated `setup-node` step.

**Guarded:** `scripts/ci_workflow_guards.py`, run beside the existing release
guards in the `go-engine` job (same throwaway venv, no second PyYAML install).
It asserts the concurrency group, a per-job cap on every job, and that no
`setup-node` step can enable the npm cache on the self-hosted runner — the three
invariants whose absence is invisible from GitHub's UI.

### v4.15-ci-guard-interpreter — the guard builds the interpreter it needs (2026-10-13)

> **Trigger:** #518 — a commit that deleted one unreferenced file — went red at
> "Release workflow guards" with `error: externally-managed-environment` (PEP 668).

The step's own comment said *"ubuntu runners ship PyYAML"*, but this job is
**self-hosted**: the runner's launchd PATH puts `/opt/homebrew/bin` first, so
`python3` is Homebrew 3.15, which has no PyYAML (3.14 and `/usr/local/bin` 3.12
do), and pip3 refuses to install into it — the fallback could never succeed, and
its failure read as "the guards found a violation" when nothing was wrong.

**Fixed (#519, merged):** the step builds a throwaway venv under `$RUNNER_TEMP`
with the one import, so it stops depending on what a given machine happens to
have on PATH. A reader running the script by hand gets the same instructions in
its docstring.

**Also this wave:** the sidecar test readiness bound is env-overridable
(`LEANKG_TEST_SIDECAR_TIMEOUT`, 120s on both test jobs) — same class and same fix
as #488 — after the fake sidecar deadlined at 15s on a runner shared with the
operator's own work while passing locally in 1.9-5.1s (#517).

### v4.15-prd-truth — the changelog knew what it was, and said so halfway

**Repaired in this commit:** four `### v4.15-*` headings had been replaced by a
bare line, so each body sat orphaned under the entry above it and the section
became ungreppable — `v4.15-fusion-weight` (whose title line was the whole
orphan) plus `v4.15-doctor-truth`, `v4.15-empty-matches` and
`v4.15-annotation-target`. Every heading restored; no body text changed.

### v4.15-fusion-weight — a caller-chosen fusion weight is validated, applied, and not over-claimed (2026-10-11)

> **Trigger:** the re-land sweep over the dormant #449 loop PR (wave 17), and the
> same class as #484: an argument the caller believes it set.

**Measured live on the 298-project self-host, every shape accepted and ignored:**

| `args.weight` | Answered | `retrieval.weight` |
|---|---|---|
| `3,1` | accepted | **absent** — ranking identical |
| `1,0` | accepted | **absent** |
| `0,0` | accepted | **absent** |
| `banana` | accepted | **absent** |
| `3` | accepted | **absent** |

`0,0` ranks nothing and `banana` is not a weight: both are *unreadable*, not
merely unapplied. `weight=0.0` and `weight=1.0` produced **byte-identical**
rankings.

**Three parts, each with its own guard:**

1. **Validated before the ladder**, beside the scope contract — because L3
   degrades to L2 without ever reading a weight, so validating inside the
   semantic rung would silently accept a typo on exactly the stores where it is
   hardest to notice. `"<vector>,<keyword>"`, two non-negative numbers, `0,0`
   refused, `1,0` documented as zero-weighting the keyword arm.
2. **Applied** through `WeightedHybridSearcher` — a *separate* interface, the
   house pattern (`ScopedHybridSearcher`), so no signature changes and a backend
   without it keeps the store default. `FuseRRFWeights` gained a `Keyword`
   slot and an `Explicit` flag: a zero means *unset* (weight 1; an unset caller
   weight takes the 3:1 `DefaultFuseWeights`) while an explicit zero means *off*,
   which is what makes `1,0` actually zero-weight the arm (its rows stay in the list with score 0 and sort last).
3. **Not over-claimed.** My own first version reported the weight
   unconditionally, and an **L0** answer ("no elements indexed") claimed
   `weight=3,1` — only L3 fuses two arms to scale. An answer naming a setting it
   did not apply is the same defect as #491's advice naming a flag that did not
   work.

**The 3:1 default was measured on SQLite only.** The sweeps behind it ran on the
SQLite engine, which has two lexical arms. PostgreSQL has up to three lexical
arms at weight 1 each (tsvector, trigram or ILIKE, and name), so a row ranked
first in all three ties vector rank 1 under the default (3 x 1/61 against 3/61
for vector rank 1). PostgreSQL retrieval quality with the new default has not
been benchmarked.

**A test that guarded nothing, corrected.** The first fixture used mirrored arms
(vector `a,b` / keyword `b,a`), which ties — it passed even with the
explicit-zero handling disabled. It also expected `alpha` to beat a key topping
both arms, which was wrong about RRF rather than about the weight. Disjoint arms
make scaling *and* zero-weighting observable, and the RED check now fails when the
handling is removed.

**Verified:** `TestQueryWeightIsValidated` (four malformed shapes refused, four
good ones accepted), `TestWeightIsNotClaimedByARungThatDoesNotUseIt`, and
`TestFusionWeightChangesTheRanking` (vector-heavy, keyword-heavy, `1,0` zero-weights,
`0,1` zero-weights, zero struct identical to unweighted). Gate: 62 packages ok,
`go vet` clean, `gofmt` clean.

### v4.15-doctor-truth — the diagnosis says "not indexed", not the syscall that noticed (2026-10-11)

> **Trigger:** the re-land sweep over the dormant #449 loop PR, wave 24.

**Measured live on this machine 2026-10-11, from a directory with source and no
store:**

```
$ leankg doctor
FAIL store: store: read-only open of missing store /tmp/nostore/.leankg/leankg.db:
  stat /tmp/nostore/.leankg/leankg.db: no such file or directory
```

The exit code (2) was already right. The **sentence** was not: it leaks the
storage layer into a user-facing diagnosis — `read-only open of missing store`
and a raw `stat` error — and never names the command that fixes it. A reader
learns that something under `.leankg` is absent, not that **the project has not
been indexed**.

**What changed:**

```
FAIL not indexed: no store at /path/.leankg/leankg.db
     run `leankg index .` in this project, then `leankg doctor` again
```

Any other store error keeps the original `FAIL store: …` line, so a genuine
storage fault is still reported as one.

**Verified:** `TestDoctorOnAnUnindexedProjectSaysWhatToRun` — exit 2, the
command named, and **neither** leak string present. RED first: the guard failed
on both counts against the old sentence. Gate: 62 packages ok, `go vet` clean,
`gofmt` clean.

### v4.15-empty-matches — an empty match set says why it is empty (2026-10-11)

> **Trigger:** the re-land sweep over the dormant #449 loop PR. Wave 22 fixed
> "null was two different claims"; the SHAPE half of that is already on main
> through a better generic fix, so this is the half that remained.

**Measured live on the 298-project self-host 2026-10-11, on a store with no
catalog:** `query action=ontology args.cmd=matches` answered `{"matches":[]}` —
an empty array with nothing said about it.

**An empty array has two meanings and they want opposite next steps:**

| Meaning | Next step |
|---|---|
| no catalog was ever imported | import one — the answer will not change until you do |
| a catalog is imported, nothing matched | look harder, or the corpus is what it is |

A reader that cannot tell them apart **looks harder at a corpus that has no
catalog to match against**.

**What changed:** an empty match set carries a `note` naming the cause and the
next step. A NON-empty set does not, so the note still distinguishes something.

**What was NOT re-landed, and why:** the shape half (nil → `[]`, never `null`)
is already guaranteed for **every** answer by `emptyLists` (RS-09), which is a
strictly better fix than normalising this one call site. The guard asserts both
layers where each is actually guaranteed — the engine returns the raw slice, the
envelope produces the array — so it does not claim the engine owns a
normalisation it does not.

**Verified:** `TestEmptyMatchesSaysWhyItIsEmpty`. RED first: reverting the note
fails it with "an empty matches answer carries no note". Gate: 62 packages ok,
`go vet` clean, `gofmt` clean.

### v4.15-annotation-target — an annotation cannot attach to an element the index does not have (2026-10-11)

> **Trigger:** the re-land sweep over the dormant #449 loop PR. Wave 16 of that
> loop drove every verb the product exposes; this is the instance it called the
> worst of the silent-write class.

**Measured live on the 298-project self-host against a store that HAS an index:**

```
leankg annotate "pkg/does-not-exist.go::Nope" --description ghost
  -> Created annotation for 'pkg/does-not-exist.go::Nope'      (exit 0)
```

and the row really landed — the annotation document held it, on an element
`code_elements` does not contain. `leankg link` had the same hole.

**Why this one is worse than a wrong answer.** An annotation is the one place a
human writes what the code does *not* say. Attached to a typo'd or renamed
identifier it is **unreachable**, not merely wrong: it never surfaces in a query
(the element is not in the graph), never appears in `search-annotations` unless
someone guesses to grep for it, and is never migrated when the element is
renamed.

**What changed:** `requireIndexedElement` refuses a `qualified_name` the index
does not contain, **before any write**, for both `annotate` and `link`.

- The refusal **names the index as the reason**, because a caller who only sees
  "not found" cannot tell a typo from a stale index — and those want opposite
  next steps (re-ask with the right name vs `leankg index`).
- It does **not** suggest a near-match: an annotation is cheap to redo and
  expensive to discover later, so refusing is the cheap side.
- An empty name is refused with the way to find one (`leankg query <name>`).

**Verified:** `TestAnnotateRefusesAnElementTheIndexDoesNotHave` — a real element
is accepted (no false refusal), a missing one is refused naming both the element
and the index, an empty one is refused, and **the refusal happens before the
write** (the store stays clean). Gate: 62 packages ok, `go vet` clean, `gofmt`
clean.



> **Trigger:** the re-land sweep over the dormant #449 loop PR. Six of its
> fixes are on main; this one was not, and it was still a live defect.

**Measured on main, live on the 298-project self-host, both shapes landing the
same empty row (sha256 of `""`):**

| Call | Answered | Stored |
|---|---|---|
| `import action=session command=lesson session_id=s summary="…"` | `{"deduped":false}` | `{"text":""}` |
| `import action=session command=lesson session_id=s` (no content) | `{"deduped":false}` | the same empty row |

The import schema advertises `summary` for this arm; `sessionWrite` read only
`text`. So a schema-shaped call was a **successful write of nothing**, and the
second such call reported `deduped: true` — a duplicate of nothing. The empty
hash is the dedup key, so the surface could not tell one blank from another.

**Both halves fixed:** `summary` feeds `text` for the lesson arm when `text` is
empty (both spellings land), and an **empty lesson is refused** with a message
that names the fix. The second half is the one that matters — a write that
cannot report itself empty is a write that cannot be wrong loudly, which is how
the field mismatch survived every earlier wave.

**Verified:** `TestSessionLessonRequiresContent` — `text=` works, `summary=`
works, no content is refused, whitespace-only is refused, and the store holds
exactly the two real lessons (an empty row would mean a half-fix). RED first:
reverting the fix fails the test with "an empty lesson was accepted". Gate: 62
packages ok, `go vet` clean, `gofmt` clean.



> **Trigger:** the write-only sweep. This is the third instance of one defect
> shape in two days, so it is worth naming as a class rather than a bug:
> **a write surface with no reader**. #470 fixed it for `reflect`, #507 for
> session `lessons`, and this for team `notes`.

**Measured before, live on the 298-project self-host:** `leankg note --target
leankg --content "…"` answered `Added note to 'leankg' (env: local)` and wrote
the row (`NOTE-8ac3…`, `knowledge_type=general`, `tags=note`). Then every
candidate reader missed:

| Reader | Result |
|---|---|
| `leankg note` (any list shape) | none — the verb had no read subcommand |
| `leankg service-context --service leankg` | `known_risks: null`, no notes |
| `leankg team-map` | `[]` |
| MCP | no notes action exists at all (agents cannot write one either) |
| `GET /api/v2/notes` (and `/knowledge`) | **404** — no such route |

**The readers were already written and never wired.** `orgknowledge.NotesFor`,
`AnnotationsForFeature` and `AnnotationsForEnvironment` are ports of Rust
`db::get_knowledge_by_element` / `_by_feature` / `_by_environment`, and all
three had **zero production callers** — their only callers were their own
tests. So the capability was paid for once and left unreachable.

**What changed:** `leankg note --target T` **without** `--content` lists the
notes anchored on that target, through `NotesFor` and the store reads that
already existed. No new store API, no new parsing path.

- **Read mode opens the store RO**, because a list must never need a writable
  store.
- **An empty list is named, not silent** (`No notes for 'x'`) — a mistyped
  target and a genuinely empty one must not look the same, which is the same
  lesson as #493's search hint.
- **The write path is untouched**: with `--content` the verb does exactly what
  it did before, so every existing caller and the Rust `note add` shape keep
  working.

**Deliberately not built:** no MCP action. Agents cannot write a note through
MCP today, so an MCP read would expose rows only a human CLI could have
created — a surface with no producer on that wire. Worth revisiting if notes
become an agent-facing write.

**Verified:** `TestNoteReadRoundTrip` (the reader is anchored: another
target's note does not leak in, and an unknown target is an honest empty) and
`TestNoteVerbListsWhenContentIsEmpty` (the CLI lists what it stored, and names
an empty list). RED first: the verb answered `note content is required` for
the list shape. Gate: 62 packages ok, `go vet` clean, `gofmt` clean.

### v4.15-lessons-readable — a recorded lesson is no longer write-only (2026-10-11)

> **Trigger:** the last unchecked AC in this document's memory design (line ~821):
> "retain → new session → recall injects the lesson". Verified live against the
> 298-project self-host, and the write half of that AC was worse than the
> wording: `import action=session command=lesson` wrote
> `.leankg/sessions/<sid>/lessons.json` and answered `{"deduped":false}`, and
> **no read surface in the binary could return it.**

**Measured before the fix** — three read paths, three misses:

| Read | Result |
|---|---|
| `query action=memory command=session_recall` | `count: 0` for every term tried |
| `query action=session command=canvas` | `refs: []` |
| `query action=session command=recall` | `session: node "" not found` |

The file was not orphaned either — it was read back **once**, inside
`session.addLesson`, purely to refuse a duplicate write. So a lesson was a
discard with a JSON wrapper: it cost a write, survived on disk, and could
never be heard from again. Same shape #470 fixed for reflect.

**What changed:**

- `session.Store.Lessons(sessionID)` returns the recorded lesson texts. It
  reuses `readJSON` on the file `addLesson` already writes, so there is no
  second parsing path and no second source of truth. A session with no
  lessons — or no session directory at all — reads as an **empty list, never
  an error**, because a fresh session asking "what did I learn here" must not
  be told off.
- `query action=session command=lessons` exposes it, answering
  `{command, session_id, lessons}`.
- The tool's `args` description now names the session read commands
  (`recall|canvas|lessons`). It previously said only `command/node_id
  (session)`, so an agent could not discover that `canvas` existed either —
  the new command would have been unfindable in the same way.

**Deliberately not built:** no text filter. A lesson list is per-session and
small, and a filter would mean threading a term through a signature that
carries only a session id. The caller filters.

**Verified:** `TestLessonsAreReadable` — write, dedupe the same text twice
into one row, read back the text intact, and an unknown session reads as empty
without erroring. Gate: 62 packages ok, `go vet` clean, `gofmt` clean.

### v4.15-bare-mcp-url — the client writers can no longer emit a stale `?project=` (2026-10-11)

**Trigger:** on this machine, `xdev mcps` showed leankg online while the Cursor and Claude-plugin configs of the same repo pointed at `http://localhost:9699/mcp?project=/workspace-other` — a Docker mount path that exists nowhere on the host. Every initialize failed with `unknown project "/workspace-other"` (FR-ZCP-02 fail-closed), so the clients reading those configs dropped leankg from their tool list while the same server answered the bare URL normally.

**Why the writers allowed it.** FR-ZCP-04 already says the emitted entry carries the bare URL, but that was prose only: `connect --http --url` and `install --http --url` passed `cfg.URL` straight through to every writer, so a caller carrying a query produced a query in the file.

**What landed:**

- **`bareURL` + `Config.mergedURL()`** (`cmd/leankg/connect.go`) strip query and fragment once, and all five writers go through it: `jsonEntry`'s three http branches, the Codex TOML line, and xdev's `url` key. Per-request project resolution (FR-ZCP-01: stdio cwd, HTTP roots/list) is what the suffix was standing in for, and an absolute path baked into a config is stale the moment the config leaves the machine that wrote it.
- **`healthURLFor` strips too**, on its own argument — that was the one place a stray query survived the first cut of this guard, landing inside `/health` as `...?project=x/health` and silently breaking xdev's auto-start probe.
- **`TestWriteClientHTTPURLHasNoQuery`** feeds `?project=/some/other/machine` to every client in `Clients()` and fails if any emitted config contains a `?`. The test's `testURL` is `http://localhost:9699` (no `/mcp`), so it also pins that no writer re-appends a path.


### v4.15-session-telemetry — what LeanKG did for your agents, measured on this machine (DS-01..DS-27) (2026-10-10)

**Trigger:** the self-host loop had no way to answer the only question that matters about a context engine — did the answer actually get used, and how much reading did it save. Everything shipped so far was validated on throwaway fixtures and ephemeral runs; the effort numbers were unverifiable. This wave builds the measurement layer and the surface that shows it, consent first.

- **Off by default.** `leankg telemetry status|enable|disable|purge|link|import-ab` gates every capture path behind `$LEANKG_HOME/telemetry.yaml`. No file, no queue, no transcript read until consent is given; `LEANKG_TELEMETRY=off|metadata` can only lower a level for one process. Levels: `off` (nothing), `metadata` (tool/action/command, outcome + reason, error code, rung/confidence/freshness, hits and named files, latency, pre/post-budget tokens, baseline and tokens saved, client name/version/session, argument keys + SHA-256), `bodies` (plus redacted, 16 KiB-capped arguments and response bodies). Redaction masks bearer tokens/JWTs, `sk-`/`ghp_`/`AKIA`/`xox*` keys, `password=`/`token=`/`secret=` values and PEM keys, and rewrites `$HOME` to `~` — before anything is queued.
- **One per-user ledger.** MCP, REST, Hindsight and ConnectRPC calls land in `$LEANKG_HOME/telemetry.db` (SQLite WAL, async batched so no call ever blocks), with a `telemetry.Store` interface that a PostgreSQL backend (DS-27) can adopt. Retention defaults to 30 days; `telemetry purge --before 30d|--all` deletes.
- **Honest numbers.** An outcome classifier labels each call, a file-read baseline estimates tokens saved, and the evidence page separates an **observational** panel (labelled confounded, not causal) from a **controlled A/B** panel (measured, from `leankg telemetry import-ab <dir>`) — no counterfactual figure is ever presented as measurement.
- **Session linking (separate grant, read-only).** Opt-in per client (Claude Code, xdev, omp, pi, opencode experimental; grok/codex/gemini experimental), it reads the calling agent's own transcript **in the dashboard process, never during a tool call**, stores only a redacted capped window around each call, and powers the session replay. Without a grant the replay shows the captured LeanKG calls, labelled as such.
- **`leankg dashboard`.** An embedded SPA (React 19, Vite, Tailwind 4, assistant-ui) on `127.0.0.1:9701` with overview, sessions + replay, failures with the guidance returned, tools with the rung mix, memory, evidence and settings. `--format text|json` keeps the previous usage tables (DS-20). Same-origin + per-session CSRF token on the consent POST; CSP, `X-Frame-Options: DENY`, `nosniff`, `no-referrer` on every response; remote mode requires a bearer on every route.

**Verified:** `go test ./...` (61 packages incl. sandbox-`HOME` telemetry tests), `go vet`, `-race` on the telemetry/sessionlink/dashboard/mcp/rest/rpc/memory packages, `CGO_ENABLED=0` build, `ui-dashboard` typecheck + 45 unit tests + production build, `make go-ui-dashboard-check`; parity tests prove byte-identical MCP/REST responses with capture off/on; a sandbox run with no consent creates no `telemetry*` file and opens no transcript path; capture overhead is within run-to-run noise at `metadata`. Post-merge live smoke on the owner machine (v4.15 + #462 + #463): a real MCP/REST session captured with exact correlation and rungs, every `/api/dashboard/v1` route 200, every SPA page rendered with no console errors, and `telemetry disable` + restart proven to write zero rows.

**Deferred, on the record:** DS-27 (PostgreSQL telemetry store); DS-00 (live per-client probe — Grok/Codex/Gemini adapters stay experimental); SLOC baseline fallback (an unreadable hit file counts as `none`, never a guess). SIGHUP consent reload (#475) and the reference memory hook (#474) were listed here after their own records landed further down the file; the injection route reports the ids it actually placed in `injected_ids` (#476), so the hook logs `injected=N ids=…` and the dashboard's "returned vs injected" figure finally has both halves.

### v4.14.0-retrieval-safety — the validation wave: safety, correctness, semantic quality, memory recall (RS-01..RS-26) (2026-10-08)

**Trigger:** an isolated end-to-end validation of v0.34.0 (241 scripted checks over MCP HTTP + stdio, REST, ConnectRPC, dashboard and a read-only reader, plus fault injection): 210 passed, 12 failed, 19 notes. Root causes, designs and per-item outcomes: [`plan-v4.14-retrieval-safety.md`](plan-v4.14-retrieval-safety.md) §7.

- **Safety.** File arguments are confined to the project through `os.Root` (`LEANKG_ERROR_PATH_OUTSIDE_PROJECT`; `/etc/hosts` was readable through `import read`, `query compress` and `query lsp`). `import repo|dir` accepts only the project root, and the store refuses a reconcile against any root other than the one it was built from (`LEANKG_ERROR_INDEX_ROOT_MISMATCH`, `leankg index --rebase-root`): a sibling import had wiped a 48-file index. `serve` defaults to `127.0.0.1:9699`, warns when MCP/REST leave loopback with no token, and MCP now honors DB-minted tokens.
- **Budget.** The MCP token budget shrinks answers (item text, then tail items) and never drops the primary list or the envelope; it used to delete `hits` from semantic answers and `content` from full reads, because its protected keys were the Rust engine's.
- **Correctness.** No ghost vectors (INNER JOIN + orphan sweep after index and embed); `memory rename` honors the advertised `new_path` (schema↔struct parity test); REST retain reports what it wrote; `import docs` and `leankg refresh` key docs project-relative instead of re-keying and deleting them; empty lists are `[]`.
- **Semantic quality.** Doc comments are part of element content; the embedded text is a `"<type> <name> — <file>"` document (`ChunkerVersion` 3 — run `leankg-embed full` once); SQLite L3 fuses vector and FTS5 ranks by RRF and prose questions reach it directly; camelCase names are searchable by their words; the local sidecar's model is fingerprinted from `/props`. On the same corpus and model: pinned semantic MRR 0.188 → 0.679; function/method share of semantic hits 1% → 72%; prose questions answered by L3 0/16 → all.
- **Memory.** One BM25 index (porter stemming, accent folding, query stopwords) over memory files and bank rows; retain cursors kept in the index; `query action=memory` can `view`/`snapshot`. With a query embedder, recall also fuses a dense arm (paraphrase recall top-3 2/8 → 7/8), admitting meaning-only matches above the calibrated noise floor.
- **"No answer" signal.** Each embed run calibrates the collection's noise floor from off-topic probes; L3 answers that do not beat it are marked `retrieval.confidence: "low"` (unrelated questions 14/15 flagged, on-topic 0/28).

**Verified:** `go test ./...` (default and `-tags tstree`), `go vet`, `make dual-engine` on pgvector 17; the validation harness against the new build: 244/244 pass. On the whole repository with independent query sets (40 random doc-comment paraphrases, 29 commit subjects): exact-element hit@10 8/40 → 37/40 (MRR 0.096 → 0.752); confirmed on two more repositories (xdev, onegw; 120 commit subjects each), where a test-file demotion keeps the ladder ahead of the old build on both implementation-only and all-files scoring. Upgrade rehearsed on a copy of the live self-host store (an `extractor_version` marker now re-extracts old stores once); the operator runbook is in the plan §7.

**Rejected (measured):** BGE query prefix (no gain on the fused rung); long-element chunking (three variants, each costing 0.07–0.13 code-question MRR for modest doc-tail gains the keyword arm already covers).

### v4.13.7-hindsight-semantics — the compat mount answers the way Hindsight does (FR-ZCP-14 K8) (2026-10-07)

**Trigger:** wiring Claude Code as a third client of the shared `omp` bank (beside omp and xdev) surfaced three places where `--hindsight-compat` diverged from the wire it claims to speak. On the live bank, 169 of 192 rows were untagged (xdev `global`-scoped retains) and a `tags:["project:leankg"], tags_match:"any"` recall returned **0** rows although a matching tagged row existed.

- **Untagged rows are global (Hindsight `engine/search/tags.py`).** `any` (the default) and `all` admit untagged rows beside the matching tagged ones; `any_strict`/`all_strict` exclude them; `exact` is tag-set equality, and an empty `exact` scope selects only untagged rows. The mount previously excluded untagged rows in every mode, so every `global`-scoped memory was invisible to a `per-project-tagged` client.
- **Filter before limit.** Recall ranked the top 64 rows and only then applied the tag filter, so a tagged row ranked below 64 untagged ones never surfaced. `memory.RecallFiltered` applies the eligibility filter before ranking and the page limit (Hindsight filters at the database level). Pinned by `TestHindsightCompatTagFilterBeforeLimit` (1 tagged row behind 80 higher-scoring rows).
- **K8 — document upsert + delete.** A retain item with a `document_id` now replaces that document's earlier rows (`update_mode:"replace"`, the Hindsight default); `"append"` keeps them. `DELETE /v1/default/banks/{bank}/documents/{document_id}` drops a document and answers `{success, document_id, memory_units_deleted}`; the auth gate treats every DELETE under a memory mount as a write. Rows carry `document_id` on list/recall/by-id so a client can reconcile. The JSONL rewrite is temp-file + rename under a per-process bank mutex, and unparseable lines are kept verbatim. Effect on omp: its full-session retains (`document_id = session id`) stop accumulating one copy of the transcript per retain.
- **Protocol text:** rule 6 named `command=lesson` under `action=memory`, where it errors; it now reads `import action=session command=lesson`.

**Verified:** `go test ./...`, `go vet`, `gofmt` clean; new/changed tests `TestHindsightCompatWire` (mode matrix), `TestHindsightCompatTagFilterBeforeLimit`, `TestHindsightCompatDocumentUpsertAndDelete`, `TestCompatMountWriteRoutesGated` (Viewer 403 on document delete).

**Remaining (FR-ZCP-14):** K2 first-class tags, K5 honest reflect, K7 recall ranking (token overlap, no index/decay/embeddings), K9 `connect --target xdev`.

### v4.13.6-sidecar-adopt — one failed embedder no longer takes the server down (2026-10-03)

**Trigger:** `xdev mcps` reporting `leankg unreachable` on the operator's own machine. xdev probes `GET /health` and, on a miss, launches the `autoStart` recipe from its config; the recipe was right, the binary was right, and the server still never came up.

**Reproduced by running the exact launch command by hand.** The MCP listener never bound: `embed provider: embed: sidecar "llama-server" exited during startup: exit status 1; stderr: … E srv start: couldn't bind HTTP server socket, hostname: 127.0.0.1, port 9101`. Two defects stacked:

- **`internal/embed/sidecar.go` spawned into an occupied port.** `LEANKG_EMBED_SIDECAR_PORT=9101` was chosen because the gateway holds the default 8080 — but an earlier `leankg serve` had left a `llama-server` on 9101 (parent pid 1: nothing ever reaped it, because the sidecar is spawned in its own process group). `StartSidecar` always spawned, llama-server always crashes on a busy port, so the port's owner became the one reason the engine could not start. `StartProvider` already had an attach path (`LEANKG_EMBED_BASE_URL`), but the *spawn* path had no equivalent — so the PRD's "attach-or-spawn" claim (§ embeddings) was half true.
- **`cmd/leankg` treated that crash as fatal.** `serve` called `log.Fatalf("embed provider: %v", perr)` on a query-time embedder that is an **option**: L1/L2, graph verbs, memory, REST and the dashboard all work without one, and `core.rungSemantic` already degrades L3 to L2 with a `retrieval.reason`. One unusable provider therefore removed the whole server — which is exactly what an MCP client reports as "unreachable", with the real cause trapped in a stderr tail nobody reads (xdev detaches auto-started servers to `/dev/null`).

**What landed:**

- **`StartSidecar` adopts a sidecar already serving the port** instead of spawning a rival into it. The probe asks the endpoint for one real embedding (`POST /v1/embeddings`, 3 s bound) rather than trusting the port, so a stranger on that port is still not adopted — it surfaces as the actionable startup error, now naming the port and both ways out (`LEANKG_EMBED_SIDECAR_PORT` / `LEANKG_EMBED_BASE_URL`). An adopted sidecar is **not** killed on `Shutdown`: it is not ours to kill, and the process-group kill exists for children we spawned.
- **`serve` degrades instead of dying.** Provider failure now logs `embed provider unavailable — serving without L3 semantic: …` and the listener binds — the same "unavailable-never-fatal" shape `refresh`/`rest/auto` use (`EmbedSkipped`, a reported skip rather than a failed run).

**Tests:** `TestStartSidecarAdoptsRunningSidecar` (a hand-started sidecar is adopted, used for real vectors, and survives our `Shutdown`), `TestStartSidecarSpawnsWhenPortStrangerHoldsIt` (a non-embedding listener is not adopted; the error names the port and both fixes), and `TestServeSurvivesUnusableEmbedProvider` — the real binary, `serve --embed-provider local`, two unusable-provider shapes (busy port, missing binary), each required to answer `/health` 200 within 30 s and to print the degrade notice. Verified to fail on the pre-fix code (`GET /health = 0 after 30s`).

**Verified live:** the fixed binary against the operator's real store — `/health` 200, MCP `initialize` + `tools/list` + `tools/call query action=semantic` answering `retrieval {"rung":"L3","reason":"vector similarity (cosine)"}` **through the adopted sidecar**, and the pre-existing llama-server still running after leankg exited. `make go-build`, `make go-vet`, `make go-test` green (both tag sets). Two local failures that first showed up here were **not** mine and not `origin/main`'s: a stray `/tmp/.leankg` store on this box (an earlier leankg run with `cwd=/tmp`) is a project-root marker above every `t.TempDir()` fixture, so `TestFindProjectRootWalksUp` and `TestFRZCP13SetupModePersistence` both fail with the store present and both pass with it moved aside — a machine-state hazard worth knowing before blaming a branch (CI, with a clean `/tmp`, has been green on `main` all along).

### v4.13.5-graph-seed-resolve — short-name graph verbs + dead-token REST unlock (2026-09-30)

### v4.13.5-graph-seed-resolve — short-name graph verbs + dead-token REST unlock (2026-09-30)

**Trigger:** live MCP matrix against the dogfood server. `query action=callers|callees|impact|path` with a bare function name (`ServeProjectDirs`) returned empty/`reachable:false` even though the element and its `calls` edges were indexed; REST `:9701` answered every route with 401 after leftover smoke-test tokens; `import action=read` / `query action=compress` with a project-relative path opened against the server cwd and ENOENT'd.

**What landed:**

- **`resolveGraphSeeds`** in `internal/core` — graph verbs run `FindExact` first and traverse on the shortest qualified_name (same ranking L1 already uses). A bare name shared by callable elements (e.g. `Store.X` and `PGStore.X`) resolves to all of them, and `callers` / `callees` walk every one and report `seeds` plus `sites` (`<file>:<line> <qn> <confidence>`). Bare names and full QNs both work; `resolved_query` / `resolved_to` echo the canonical form. Unknown seeds still surface `graph.ErrUnknownNode`.
- **Auth gate enablement** — `tokensConfigured` counts LIVE DB tokens only. Soft-revoked and expired rows no longer keep REST locked at 401; the documented ceiling shifts to "keep an env token if you must never run open".
- **`compressRead` path anchor** — relative paths join `projectDir` before open, matching the import repo/dir contract.

**Verified:** `go test ./internal/core ./internal/auth ./internal/graph -count=1` green (`TestGraphActionResolvesShortName`, `TestDeadDBTokensDoNotEnableGate`, `TestCompressReadAnchorsRelativePath`). Live MCP matrix after install+restart: callers=2, callees=5, impact hits=4, path reachable, LSP symbols via gopls, REST `/health` + `/api/v1/status` 200 without a bearer.

### v4.13.4-storage-maintenance — the disk space the engine was silently keeping (2026-09-30)

**Trigger:** an audit question — "does LeanKG reclaim the disk space its users spend on it, in both the MCP server and the agent memory?" The answer was *no, at either layer*, and it was not a small gap.

**Measured on this repo's own store before the fix:** `.leankg/leankg.db` = 210.8 MB with `PRAGMA freelist_count` = 23,115 pages (**90.3 MB, 42.8% dead**) and `PRAGMA auto_vacuum` = **0 (NONE)**. `auto_vacuum=NONE` means SQLite reuses freed pages internally but never returns them to the filesystem, so the file's high-water mark is permanent without a manual `VACUUM`. Alongside it: `leankg.db-wal` 412 KB and `memory/index.db-wal` 3.1 MB, with no `wal_checkpoint` anywhere in the tree.

**Why it was missing, and why the recorded reason was wrong.** `docs/prd.md` §"known gaps" claimed the Rust `gc.rs` vacuum scheduler was a "Go-native substitute, not a port" because "Go's runtime GC returns memory itself". That conflates **process RSS** with **store file size**: Go's GC returns the heap and has nothing to do with a 210 MB SQLite file. The scheduler (FR-V2-08, `LEANKG_VACUUM_INTERVAL_HOURS`, default 1h, `0` disables) was deleted with the Rust tree and never came back. `docs/mcp-tool-contract.md` meanwhile advertised "watch/vacuum status" on the `status` tool — a field the Go payload never had, so an agent could not even see the bloat.

**What landed:**

- **`internal/store/maintenance.go`** — `Space()` (a no-write `page_count`/`freelist_count` probe + `-wal` stat), `Checkpoint()` (`wal_checkpoint(TRUNCATE)`), `IncrementalVacuum(maxPages)` (bounded, so a live serving database caps how long the write lock is held), `Vacuum()` (whole-file), and `EnsureIncrementalVacuum()`. The last one is the load-bearing detail: SQLite adopts a new `auto_vacuum` mode only while a `VACUUM` rewrites the file, so the upgrade is `PRAGMA auto_vacuum=INCREMENTAL` **then** `VACUUM`, and the result is verified — either half alone is a silent no-op. It runs at most once per store, ever.
- **`internal/store/maintenance_pg.go`** — the same five methods on `*PGStore` so the loop is engine-agnostic: `Space` is `pg_database_size`, `Vacuum` issues `ANALYZE` (not `VACUUM`, which would fight the server's own autovacuum for locks), the rest are documented no-ops because autovacuum owns dead-tuple reclamation.
- **`internal/maintain`** — `Pass` (probe → header upgrade → bounded sweep → checkpoint), `Run` (ticker, first pass after 30 s so it never competes with startup writes), and `IntervalFromEnv` (`LEANKG_VACUUM_INTERVAL_HOURS`, default 1 h; `0`/`off`/`false` disables; an unparseable value falls back to the default so a typo cannot silently disable reclamation).
- **Wired into both long-lived roles** — `leankg serve` (RW only, after `memory.Open` so the FTS index is included) and `leankg writer`, which is the process that actually produces the garbage.
- **`internal/memory`** — `Compact()` and `Space()` for the FTS side index, same engine, same replace-on-write churn, previously never compacted.
- **`leankg vacuum [DIR] [--full] [--max-pages N] [--quiet]`** — the one-shot form for a CLI invocation, a cron entry, or right after `leankg gc`. The default is the bounded incremental pass (safe against a live reader); `--full` is the whole-file rewrite.
- **`status` reports a `space` block** (`size_bytes`, `free_bytes`, `live_bytes`, `wal_bytes`, `bloat_fraction`) — the field `docs/mcp-tool-contract.md` had been promising. The golden pins the keys; the byte counts are fixture-dependent and are redacted like the watermark.

**Verified end to end**, not only in tests: a real store built by `leankg index` and then mass-deleted showed 36,864 free bytes at `auto_vacuum=0`; `leankg vacuum` printed `reclaimed 32768 bytes (368640 -> 335872)`, left `freelist_count=0`, flipped the header to `auto_vacuum=2`, and kept all rows (`elements: 1 files: 1 freshness: fresh`). A second `leankg vacuum` reclaimed 0 (the upgrade is one-shot). `--full` and `--quiet` were both exercised, the memory FTS index was churned 50 rewrites and compacted (1.5 MB WAL → 0), and `LEANKG_VACUUM_INTERVAL_HOURS=0` was confirmed to start no loop. `go test ./... -count=1` green, `go vet ./...` clean, `gofmt` clean.

**Not in scope, and still true:** `internal/memory/banks.go` is append-only with no compaction (superseded JSONL entries accumulate indefinitely), and session offload (`internal/session`) has no retention. Those are logical-growth problems, not freelist problems — a vacuum cannot fix them, and pretending otherwise would be the same error as the note this section replaces.

### v4.13.3-agent-ux-protocol — agents can keep context and recover from empty hits (2026-09-30)

**Trigger:** deep review of what stops agents from using LeanKG correctly for discovery + session memory. The engine ladder, freshness, and hindsight memory path already work; the binding gaps were protocol text, silent zero-hit answers, and project-resolution wording that trained stdio agents wrong.

- **MCP protocol (serverInstructions + toolGuidance):** memory rules added (`session_recall` at start, `session_retain`/`lesson` at end); `project=` required only on multi-project HTTP; L3 names `leankg-embed run|full`; registry description states exactly 3 tools; zero-hit answers tell agents to follow `guidance` instead of falling back to bash.
- **FR-HEA-02 slice:** `withEmptyHint` on pinned/final L1/L2/L3 answers and L3→L2 degrade; empty `callers`/`callees`/`path` carry a next-step `guidance` string (resolve QN, then retry).
- **status.project_dir:** status echoes the resolved project directory so worktree/subdir sessions can see which tree the server answered.
- **Error Fix strings:** ProjectNotInitialized / UnknownProject point at `status.project_dir`; UnknownTool names the 3-tool surface; NoVectors names `leankg-embed run|full`.

**Verified:** `go test ./internal/core ./internal/mcp ./internal/errs -count=1` green (new `TestEmptyHitGuidance`, updated `TestServerAdvertisesAgentProtocol`, `TestStatusShape` asserts `project_dir`).

### v4.13.2-memory-flat-args — the advertised memory-write shape no longer loses content (2026-09-29)

**Trigger:** validating the PR #442 result from an actual xdev session (the one consumer that writes agent memory through the live MCP tool) instead of a curl harness. `leankg_import action=memory command=create` returned `{"command":"create","ok":true}` and wrote a **0-byte file**.

**Root cause:** the import tool's advertised input schema (`internal/mcp/server.go:173-180`) publishes the curation fields — `content`, `old`, `new`, `text`, `file`, `insert_line`, `payload`, `summary`, `session_id`, `node_id` — as **top-level** properties, but `core.ImportRequest` only carried `Action/Path/Command/Args` and `memoryWrite` read content exclusively from `req.Args`. An agent that followed the documented schema therefore got `ok:true` and an empty file: a silent memory loss. My earlier CLI-driven probes passed because they nested the fields under `args`, which is what hid it until a real session wrote memory.

- **Fix:** `ImportRequest` gains the flat fields the schema advertises, and `withFlatArgs` folds them into `Args` at the top of `Import` so one lookup path serves both call shapes. Anything already nested under `args` wins, so the more explicit shape is never silently overridden.
- **Tests:** `TestMemoryWriteFlatSchemaFieldsLandOnDisk` (create/add/str_replace flat, asserting the file content on disk) and `TestMemoryWriteArgsShapeStillWorksAndArgsWins`. The first was verified to fail on the pre-fix code with `file = "" , want "flat top-level content"`, and passes after.
- **Verified end to end** on a real stdio server driven with exactly the advertised shape (`content` at the top level): 26-byte file, `top-level content survives` on disk. `go test ./... -count=1` green, `go vet` clean, `gofmt` clean.

### v4.13.1-first-run — the install path a new user actually walks (2026-09-21)

**Trigger:** a first-run audit of the install + first-value path for a user who has neither a LeanKG checkout nor a configured agent. Three defects made that path fail outright or deliver half the product; a fourth left the memory layer structurally unreachable for every user who followed the documented commands.

- **The source installer was dead.** `scripts/install-go.sh` (the `make install-go` and `curl … | bash` path, README §Installation) still did `cd "$WORK/leankg/go"` — a directory the #403 module-root move deleted — so under `set -e` it aborted at the first build step, every time. It also wrote the build output to `$WORK`, the same path the clone occupied, which `go build` refuses once the clone is a directory. Both fixed (clone into `$WORK/src`, output into `$WORK/bin`), and its self-verification now runs `leankg version` instead of `doctor --project $(mktemp -d)`, which always printed `FAIL store: read-only open of missing store …` and was swallowed by `|| true` — a broken install looked like a clean one. No CI step covered the installer, which is how the stale `cd` survived the cutover.
- **The installer printed wrong next steps** (`leankg serve -http 127.0.0.1:9699 -rest … -memory`; the flags are `--http 127.0.0.1:9699 --rest 127.0.0.1:8080`) and omitted the client-wiring step entirely. The message is now the two-command path, in order, with the optional shared-server and embeddings notes marked optional.
- **Memory was unreachable through the documented install.** `install`/`connect` wrote the stdio argv `serve --stdio`, and `--memory` is the only switch that opens the memory layer (`cmd/leankg` builds `core.New` with a nil `*memory.Memory` otherwise), so every agent's first `import action=memory` returned the bare error `memory not initialized` and the README/PRD describe no way to fix it. The stdio argv is now `serve --stdio --memory`: one command wires the code graph AND the markdown memory layer (per-project `<project>/.leankg/memory`), which is what the product already claims to be. Guarded behaviorally by `TestStdioSpawnServesMCP`, which now drives a real memory write over the exact argv the client configs carry (it fails with `memory not initialized` if `--memory` is dropped again).
- **`leankg index` ended with a dead end.** The command printed a count line and nothing else, so the second half of getting value (wiring an agent) was undiscoverable from the terminal. It now prints the one next command.

**Verified:** `go test ./... -count=1` green (54 packages), `go vet ./...` clean, `gofmt` clean; installer executed end-to-end against a `file://` clone into a temp PREFIX and the resulting binary driven through `index` → `install --target claude-code` → JSON-RPC `initialize`/`tools/list`/`import action=memory` over stdio (memory write returns `{"command":"create","ok":true}`).

**Not in this change (next candidates, same theme):** Windows is absent from the release matrix (`linux`/`darwin` × `amd64`/`arm64` only), there is no Homebrew tap / npm / pip distribution, `leankg` with no args prints ~80 verbs to stderr and exits 2, `leankg doctor` before a first index prints a raw store error instead of "run `leankg index .`", the FR-ZCP-13 first-run prompt is asked and then discarded (`_ = mode`), and there is still no backfill of an existing agent memory (Claude Code transcripts, AGENTS.md/CLAUDE.md) into the memory layer.


### v4.13.0-memory-service — LeanKG IS the memory backend service (FR-ZCP-14) (2026-09-17)

**Trigger:** xdev (the harness) ran with `memory: hindsight` pointed at `leankg serve --hindsight-compat` and the pairing half-worked: retain, tag-scoped recall and injection were live, but three gaps made the service first-class only for writes. Recorded as K1–K10 in xdev's `docs/decisions/leankg-memory-backend.md`, whose §5 sequencing names K1/K3/K4/K6 as step 2 (after scoping). This change lands exactly that gate.

- **K6 — the compat mount was outside the write gate (security).** `auth.isWritePath` gated `POST /api/v1/memory/banks/{bank}/memories` but not its hindsight-compat alias `POST /v1/default/banks/{bank}/memories`, because the alias lives on the same REST listener under a prefix the gate did not know. With `LEANKG_TOKEN_*` set, a **Viewer could retain** through the alias what Contributor was required to write natively. Fixed by adding both memory prefixes to the write set — and by keying the last-segment rule on the **method**, because the new `GET …/memories` listing shares that path with retain. Pinned by `TestCompatMountWriteRoutesGated` (Viewer 403 on retain; 200 on ensure/recall/stats/list/by-id/reflect) and `TestCompatRetainAllowedForContributor` (the tightening does not lock out a legitimate writer).
- **K4 — `GET /v1/default/banks/{bank}/stats` did not exist.** The client's `/memory stats` calls it and printed **"server unreachable"** for a healthy server. Now answers `{bank, entries, bytes, banks, last_retain, root}` — the root field doubles as the single-writer anchor a deployment needs to debug two servers on one bank.
- **K3 — no read parity: `GET …/memories` (list, `?offset=&limit=`, newest-first, unpaged `total`) and `GET …/memories/{id}`.** `{id}` resolves the wire id first and the client's `document_id` second (exact id wins), and an unknown id is a **404**, not an empty 200 — a read-before-edit seam that answers 200-with-nothing is worse than no seam. Rows render through the same `hindsightRows` builder recall uses, so a read and a recall of the same row are byte-identical.
- **K1 — `serve --memory-global`** keeps the bank root in `~/.leankg/memory` instead of `<project>/.leankg/memory`, so one service can host the harness's memory for several projects. `Memory.Open(dir, global)` already supported it; only the wiring was missing. **Opt-in by design** — an existing deployment's banks never move underneath it — and the root is logged at startup because two servers on one root append to the same JSONL with no cross-process lock.
- **Read surface lives in `internal/memory/read.go`** (`Stats`/`ByID`/`List`/`Banks`), four methods over the JSONL the banks already are. `ponytail:` it re-reads and re-tokenizes per call with no index — the same ceiling `RecallBanks` has (xdev's K7), fine to ~10⁴ rows/bank; past that both want the FTS/L3 tier, not a per-route cache.

**Verified:** `go test ./...` (46 packages ok, 0 fail), `go vet ./internal/... ./cmd/...` clean, `gofmt` clean. New tests: `TestBankReadSurface` (stats/by-id/list/paging/torn line), `TestHindsightCompatReadSurface` (stats → list → by-id → recall row-shape equality → document_id → 404), `TestCompatMountWriteRoutesGated` + `TestCompatRetainAllowedForContributor` (auth). The §5.2 gate walk — `PUT` ensure → `POST` retain → `POST` recall → `POST` reflect → `GET` stats — answers 200 across the board where stats previously 404'd, and read-by-id answers where the route previously did not exist.

**Remaining from the gap list (tracked as FR-ZCP-14):** K2 (first-class `Entry.Tags` — tags still ride in `Metadata`, a client's private key name), K5 (honest `reflect` — still a `- ` digest, and it ignores the `tags`/`budget`/`max_tokens` the client already sends), K7 (recall ranking: no index, no freshness decay, no embedding tier), K8 (retain idempotency — `update_mode:"replace"` is documented as append, so a re-retain duplicates), K9 (`leankg connect|install --target xdev`, which needs a YAML writer beside the omp one).
### v4.12.2-hindsight-compat — omp's native memory can point at LeanKG (#414) (2026-09-14)

- **What landed:** `leankg serve --hindsight-compat` (REST listener, requires `--memory`) mounts the exact wire omp's `memory.backend:"hindsight"` client speaks — `PUT /v1/default/banks/{bank}` (ensure, always 200), `POST .../memories` (`items[]` with `content/timestamp/context/metadata/document_id/tags`), `POST .../memories/recall` → `{results:[{text,…}]}`, `POST .../reflect` → `{text}` digest. One file (`internal/rest/hindsight.go`) as an **additive alias** — the native `/api/v1/memory/*` surface is unchanged, and without the flag the compat routes 404 (pinned by test).
- **Why no upstream PR was needed:** `memory.backend` is a closed enum, but the `hindsight` arm takes `hindsight.apiUrl` — speaking the server side of that wire lights up auto-retain, `<memories>` injection and the memory tools with zero omp changes. The earlier "upstream `memory.backend:\"mcp\"` PR" path stays available but is no longer the only door.
- **Cursor trap (the #406 class, memory side):** the hindsight retain wire has no `retained_through_user_turn`, and `Memory.Retain` gates on `throughUserTurn <= bankCursor` — a cursorless 0 write would have been **silently dropped after the first batch**. New `memory.RetainRaw` shares Retain's id/source/timestamp/importance defaults but appends unconditionally; pinned by `TestRetainRawNoCursor`.
- **Mapping policy:** client tags ride in entry metadata and filter recall (`all`/`all_strict` require every tag, else intersection; page = 8, the OMP recall limit); `update_mode:"replace"` is treated as append (JSONL has no per-document revision — superseded by v4.13.7: replace upserts, documents DELETE is mounted); mental-models endpoints are deliberately not mounted — the wiring disables mental models client-side.
- **Verified:** in-process httptest suite (wire walk + 404-without-flag) and a LIVE probe replaying `hindsight/client.ts` call shapes byte-for-byte against a scratch `serve --hindsight-compat` — bank ensure, 2-item retain + second-batch retain, ranked tag-scoped recall, disjoint-tag exclusion, reflect digest: all PASS. Harness wiring: `memory.backend="hindsight"`, `hindsight.apiUrl=<rest>`, `hindsight.mentalModelsEnabled=false`.
- **Shipped as v0.34.0** (release PR #422, run `34871489633`): 4 platform tarballs, `latest` pointer correct, proxy origin resolves the tag, `go install github.com/FreePeak/LeanKG/cmd/leankg@v0.34.0` → `leankg 0.34.0`, zero `go/v0.34*` mirror tags (job retired in #415).

### v4.12.1-container-corpus — the demo image indexed what the `Dockerfile` says it excludes (#419) (2026-09-14)

**Trigger:** building the image to check the module-root cut for real — CI has no `docker` step, so `docker build` is the only gate the Render deploy has. #415 retargeted the build stage correctly (`COPY cmd/ ./cmd/`), but the demo stage became `COPY cmd/ internal/ /demo/engine/`, and BuildKit expands a trailing-slash source's **contents** into the destination: the two trees merged flat into `/demo/engine/{annot,astgrep,…,tstree,leankg}` instead of `/demo/engine/{cmd,internal}`.

| Consequence | Evidence (origin/main image vs. fixed) |
|---|---|
| `RUN rm -rf /demo/engine/internal/tstree` matched nothing | `test -d /demo/engine/internal` → absent; the grammars sat at `/demo/engine/tstree` |
| the ~60 MB of vendored tree-sitter grammars the stage comment excludes were shipped **and indexed** into the public demo store | baked graph `elements=4771 files=555` before, `4578/528` after — which is what the comment promises ("~530 files, ~4.6k elements") |
| dashboard clusters stopped reading like repository paths | `/api/graph/clusters`: `engine/annot`, `engine/astgrep`, … → `engine/cmd/leankg` |
| nothing failed | `docker build --target demo` exits 0 either way: a green build with the wrong corpus |

**Fix:** name each destination (`COPY cmd/ /demo/engine/cmd/`, `COPY internal /demo/engine/internal/`) and make the stage self-checking — `test -d /demo/engine/cmd/leankg && test -d /demo/engine/internal/store` ahead of the `rm`, so a re-flatten fails the build instead of shipping a different graph.

**Verified:** `docker build --target demo` passes the layout assertions with `tstree` gone; the full runtime image answers `/health` `{"ok":true}`, `/api/index/status` 4578 elements / 14889 relationships, `POST /api/query {"query":"authenticate"}` → `fresh` hits.


### v4.12.0-module-root — the engine IS the root module; the `go/` directory is gone (#403) (2026-09-14)

- **The one quiet cut landed:** `git mv go/* .` — `cmd/`, `internal/`, `benchmark/`, `testdata/`, `go.mod`/`go.sum` now sit at the repository root, and the module is `github.com/FreePeak/LeanKG` (196 files' imports rewritten). pkg.go.dev therefore serves the module at the canonical name, and the root `vX.Y.Z` release tags version it directly — so the `modtag` mirror job in `release.yml` is retired (REL-SHIP-03 superseded), and `go install github.com/FreePeak/LeanKG/cmd/leankg@latest` resolves from the next root-tagged cut.
- **Repointed in the same commit:** release-please `version-file`/`extra-files`, ci.yml path filters + tidy/build steps, Makefile targets (`bin/` output), Dockerfile stages, `.gitignore` negations (the global-gitignore `leankg` swallow trap keeps its guards: `!cmd/leankg/`, `!internal/rpc/leankg/`), `.gitattributes`, the kilo-ab harness, and the agent-context docs. `go/README.md` was folded into the root README — with go.mod at the root, that one readme serves both GitHub and pkg.go.dev.
- **Generated-code gotcha (pinned here so nobody rediscovers it):** the ConnectRPC `leankg.pb.go` embeds the module path inside the raw descriptor seed as a length-prefixed string. Textually rewriting the import path shrank that string by 3 bytes while the `/go` era lengths stayed — protobuf init then panicked (`slice bounds out of range [-1:]`) in every consumer. The cut fixes the go_package to the new path with corrected length prefixes. The `.proto` is not committed; regenerating it properly is follow-up work if the RPC surface ever changes again.
- **Shipped:** merged as #415 (squash `a7a02c6`); the first root-tagged release **v0.33.0** was cut deliberately via a `Release-As: 0.33.0` trailer commit (#417) because the squashed `refactor!` commit is filtered as non-user-facing by the simple release strategy. Verified after the cut: 4 platform tarballs on the release, **no** `go/v0.33.0` mirror tag (job retired), proxy `@v/list` carries `v0.33.0`, `go install github.com/FreePeak/LeanKG/cmd/leankg@v0.33.0` → `leankg 0.33.0`, pkg.go.dev serves the root module page, and a pristine clone of main builds clean (`cmd/leankg/VERSION` present — global-gitignore trap holds).

### v4.11.4-vector-reclaim — `gc` now reclaims vectors too (#411 closed); the loop's fixes shipped as v0.32.0 (2026-09-14)

- **#411 fixed:** `DeleteByFile` owns elements + edges, so vectors of deleted elements were permanent residue (`Orphans: 11` on this repo, forever). New `store.DeleteOrphanVectors` (both engines — PG walks the per-model stamped collections, skipping vanished tables; watermark bumps only when rows go, a no-op never touches it) wired into `leankg gc` as one repair printing both counts. Store regression test pins the setup→bug→reclaim sequence, live-row preservation, and the idempotence clauses. Live on this repo: `gc` reclaimed exactly the 11; the next `leankg-embed run` reports **`Orphans: 0`, Coverage 1.0**; `freshness: fresh` throughout.
- **The loop shipped:** release-please cut **v0.32.0** (waves #401→#410) with all four platform tarballs verified on the release — FR-SELF-04's "engine fixes ship via release-please" clause demonstrated end to end.

### v4.11.3-doctor-truth — the loop audits its own auditor (#406 closed)

**Trigger:** the live self-host's `doctor --deep` output itself — three permanently-wrong classifications (the #406 pair, plus the same T0 lie found on the portfolio **query** path while verifying the fix) and two inventory-refresh carry-ins of a class v4.10.0 had already fixed everywhere else (the `gc` verb from #401, and the writer daemon's flush path), caught by running the loop's own checks back against the fixes.

| Finding | Consequence | Fix |
|---|---|---|
| `index-freshness` derived the indexed side from `code_elements` (`IndexedFiles`) | a supported file that legitimately yields **zero elements** (ui-v2 configs, build-tag stubs, `calc.h` — 24 on this repo) reads as permanently "missing": a WARN no amount of re-indexing clears, training users to ignore the report | compare the disk walk against the **bookkeeping** table (`RecordedFiles`) — the source of truth for "the indexer has seen this file"; pinned by a zero-element regression case, verified live (PASS 808/808) and E2E on a throwaway project |
| fleet leg opened a **T0 manifest parent's** (never-indexed by design — children carry the stores) store and reported `UNREADABLE` | every portfolio parent registered via `register-project` dragged doctor --deep to WARN + exit 1 | the registry's own never-indexed shape (`LastIndexed==nil, elements=0, files=0`) classifies as `MANIFEST` — informational like MISSING; genuinely broken stores still WARN (both paths tested) |
| the portfolio **fan-out** opened each hot child and marked store-open failures `error` — a T0 manifest parent can never succeed | `portfolio` queries reported `games: error` + `projects_failed`, the same design-read-as-fault #406-2 fixed in doctor but on the answering surface | FanOut pre-classifies the registry's never-indexed-zero-counts shape as `not_indexed` with a `reason` and a distinct `projects_not_indexed` count; a registration claiming counts but missing its store stays a genuine `error` (the existing test pins that half) |
| `leankg gc` bumped the watermark without refreshing the inventory snapshot (#401 carry-in — the exact class v4.10.0 fixed for index/pull/summarize) | a just-gc'd project read `possibly_stale` until some later unrelated write | `cmdGC` calls `store.RefreshInventory` when rows went; E2E: index → delete callee → re-index → `gc` purges 1 → `status` **fresh** |
| the writer daemon's debounced flush ran `index.IndexDirWith` (bumping the watermark) with no inventory refresh | same class as the gc row above, but worse: the project the loop exists to keep current — this repo, under a live writer — read `possibly_stale` on every fleet sample, so the freshness WARN was structurally un-clearable | `flushIndex` helper: one index pass then `store.RefreshInventory`, the contract every other writer holds. Proven by `TestFlushRefreshesInventorySnapshot` and live: after the fixed writer + one stamp, `fleet: leankg current, FRESH`, check PASS |


No new capability; the point of M10 is that every surface — including the diagnostics surface — gets re-proved against this repo's real data, and "0-fail exit 1" noise is a defect class of its own. Live on this repo (wave binary + fixed writer restarted): `doctor --deep` = **9 pass, 2 warn, 0 fail**; `index-freshness` PASS (the 24 phantom "missing" → 0), `fleet` PASS rendering `games: MANIFEST` (not `UNREADABLE`) and `leankg: current, fresh`. The two remaining WARNs are **true statements**: `embedding-coverage` counts the honest over-context remainder (9025/9027 — items no shrink makes fit, reported not hidden), and `leankg-dir` names the live writer's held `watch.lock` with its PID — the designed single-flight report, correct exactly while a writer runs. Before this wave, both fleet staleness and the missing-file delta were lies no amount of re-indexing could clear.

### v4.11.2-selfhost-validated — the self-host ran on itself; every defect it found is fixed (2026-09-14)

**Trigger:** M10/S1 executed for real on this repository. The dynamic HTTP server came up over this checkout (`leankg serve --http 127.0.0.1:9699 --rest 127.0.0.1:9700 --ui 127.0.0.1:9701 --memory --embed-provider local`) with a pinned local embedder (`llama-server` serving `bge-small-en-v1.5` GGUF, 384-d). All five S1 gates passed; the run (and the first S3 step) then surfaced six real engine defects, each fixed with a failing-first test.

**S1 self-host — verified live, not inferred:**
- **Index:** this repo reconciled into sqlite (`9,025 elements`, `19,662 relationships`, `807 files`); `doctor --deep` → `orphaned-relationships PASS`, `duplicate-names PASS`, `migrations 14/14`.
- **Embed:** 8,989 vectors from the pinned catalog model; `ChunkerVersion 2`; the `Failed`/`Truncations`/`Coverage` report surfaced honestly (first pass: `Coverage 0.9984`, 14 over-context items counted, not fatal — after this wave's shrink-retry they embedded too: **Coverage 1.0**). Stamp `bge-small-en-v1.5-384|local|384|cosine|ea104dace…|2` written to `emb_stamp`.
- **Ladder:** L1 (`exact identifier match`), L2 (`FTS5 keyword match`), **L3 (`vector similarity (cosine)`)** all answered over REST `POST /api/v1/query` with `retrieval` provenance on the repo's own embeddings.
- **Memory:** `session/retain` → `written=2`; `session/recall` round-trips; **survives a full server restart** (read back after re-launch).
- **Health:** `/health` → `{"ok":true}` on MCP (9699), REST (9700), and UI (9701).

**Dogfood defects found and fixed (each pinned failing-first):**

| Finding | Consequence before the fix | Fix |
|---|---|---|
| `Run` clipped local-provider text at the general 8000-rune cap, but a 512-token GGUF embedder answers HTTP **500** (not truncate) beyond its context | One over-context element (`leankg-embed full` hit it immediately on this repo: an 845-token markdown/doc node) **aborted the whole pass** — a mass of good vectors lost to one bad item | local family embeds under `maxLocalTextChars = 1000` (~500 tokens at code density, measured 2.7 chars/token on real Go); `ChunkerVersion → 2` |
| A PROVIDER-level batch failure returned fatal (`embedFiles`), distinct from a validation failure | a single poison element killed the run even after the budget, because llama.cpp rejects >512 tokens rather than truncating | `embedFiles` retries a provider-failed batch **item by item**: the rejected item is counted in `Report.Failed` and left dirty, its siblings still commit; only an **all-failed** run aborts (dead provider is infra, not data) |
| `doctor --deep` orphan hint told users to purge leftovers with `leankg gc` — **a verb that did not exist** (it named the deliberately-dropped Rust `gc.rs`) | a mass deletion (v4.10.1) leaves dangling edges that incremental index never revisits, with no repair path | implemented `leankg gc` over a new `store.DeleteOrphanRelationships` (both engines; watermark bumps only when rows go) — purged 5,810 edges live, orphan check FAIL→PASS |
| `checkLeankgDir` warned on any `*.lock` file's mere **existence**; `embed.lock`/`watch.lock` are persistent kernel-released flocks | every successful embed left a permanent "stray lock file" WARN, and the hint to `cat <lock>` for a PID was a lie (the PID was never written) | check now probes **HELD** via `LOCK_EX|LOCK_NB` (idle token → PASS); embed/watch stamp the owning PID so the WARN names it |
| `TestSidecarExitsDuringStartup` hardcoded port `18080` | a dev ssh tunnel answering `/health` there made "the sidecar died" a silent **false pass** | use `freeTCPPort()` (the rest of the file already did); `TestLeankgDir` likewise rewritten to assert idle→PASS / held→WARN / released→PASS |
| Dense content still exceeded the 1000-rune budget (real Godot/TS: **523 tokens in 1000 runes**) — every item of the first portfolio child was rejected, and the all-failed guard misread that as "provider down" | `leankg-embed run games/the-survival` died 14/14 with status `failed` | `embedFiles`' per-item path now **halves and retries** (≤3 shrinks, successes counted in `Truncations`); the abort is reserved for a provider that fails at any size. Live: 132/132 embedded, Coverage 1.0 (64 via shrink); the repo's own 14 poison items embedded too → repo Coverage 1.0 |
| `leankg-embed <verb> <dir>` **silently ignored** the positional dir (Go's flag package stops at the first non-flag arg) and embedded the **cwd** store — the #370 index-root footgun reborn in the other binary | `run /abs/child` quietly wrote vectors into the wrong project | `bindPositional` binds the first positional to `--project` for all five verbs (explicit `--project` wins; >1 positional is a hard error); `cmd/leankg-embed/main_test.go` pins it |

**S3 first increment — verified on the loop's second real parent:** `games/` (6 nested repos, ~1.2k code files) registered as T0 with zero eager indexing (`elements=0`, store `missing`, portfolio answers `n/a` honestly); one child (`the-survival`) promoted to its own indexed+embedded store; a `portfolio` query over the live server attributed its hits to `the-survival` per-child with `freshness: fresh` — no restart at any step. Vanished fixture registrations pruned with `leankg projects --forget`. The relocation of the module to the repo root (pkg.go.dev root URL) is scoped and held as **#403** behind the parallel refactor waves.

**Test-layer policy (owner decision, codified in `AGENTS.md` + §6):** unit tests stay in-process and fast (no real provider/network/sleeps — `go test ./...` is the gate); anything making a real embed/LLM/PG call is an integration/e2e test gated on env (`LEANKG_TEST_PG_URL`, live sidecar) or its own job (`ttfv`); **benchmarks never run in CI**. The live self-host run above is the integration tier, executed by hand and recorded here, not a CI unit test.

### v4.11.1-ship-surface — the public surfaces: brand mark, README, the published module, the live deploy (2026-09-14)

**Trigger:** explicit user direction (redesign the favicon, update the README, publish the Go package, restore the tag badges, fix the Render deploy). This is the wave FR-SELF-01 named as its own gate — the pending deploy work is now landed, so S1's only remaining step is running the self-host.

**Brand mark** — `assets/icon.svg` and both favicons (`ui-v2/public/favicon.svg`, and the embedded copy `internal/web/embed/favicon.svg`) are redesigned. The old mark (dashed hexagon + solid hexagon + triangle + three nodes) collapsed into noise at 16 px. The new mark is a **"K" drawn as a resolved graph**: a stem and two arms (three edges) meeting at a hub node, terminals capped with nodes, on the dark-tile/cyan/amber palette the banner already uses. The favicon cut drops the hub disc and the edge gradient — a zero-width bounding box (`M22 14V50`, a pure vertical) painted with an `objectBoundingBox` gradient renders **nothing at all**, and that silent failure, not the composition, is what killed the first attempts; the shipping cut uses `gradientUnits="userSpaceOnUse"` (brand) and flat high-contrast strokes (favicon), rasterized and checked at 16/32/128 px.

**Published Go module** — a module in a subdirectory is versioned by a directory-prefixed tag, and only `vX.Y.Z` existed, so `github.com/FreePeak/LeanKG` had no release: `proxy.golang.org/…/@v/list` was empty and `pkg.go.dev/github.com/FreePeak/LeanKG/go` was a 404 (only a pseudo-version resolved). `release.yml` gains a `modtag` job that mirrors each release commit as `go/vX.Y.Z` (refusing to move a tag that already exists), and `go/v0.31.3` was cut by hand for the current release. Verified live: the proxy lists `v0.31.3` as `@latest`, pkg.go.dev serves the module page, and `go install github.com/FreePeak/LeanKG/cmd/leankg@latest` → `leankg 0.31.3`. The README's install section now leads with that command.

**Container + Render deploy** — the Render service (`srv-d75ncl7fte5s73e6ro40`, runtime `docker`, `./Dockerfile`) has been building against a Dockerfile that PR #377 deleted with the Rust tree, which is why the live demo answered `/health` and `/mcp` from a stale August image and 404'd everything else — including the dashboard the README advertises. Restored: a three-stage CGO-free [Dockerfile](../Dockerfile) (engine binaries → **demo graph baked at build time** from a slice of this repo → unprivileged runtime serving it `--read-only`), plus a `.dockerignore`. `serve --ui` gains a JSON `/health` route on the dashboard listener (`TestDashboardListenerServesHealthAndShell`) — the SPA fallback would have answered a health probe with `200 index.html` forever, so a check that only wants a 200 could not tell a serving dashboard from a broken one. Two container-only defects surfaced while verifying and are fixed: SQLite cannot open a **WAL** database read-only unless it may create the `-shm` sidecar (so the store directory must be owned by the runtime user — `COPY --chown`, otherwise every query fails `attempt to write a readonly database (1544)`), and the "dashboard bound to" warning printed an empty host for the `:PORT` bind shape a PaaS uses.

**README** — the tag badges PR #326 dropped are restored as rows for platform (macOS · Linux · Docker · Render) and wired clients (Claude Code · Cursor · Codex · Gemini CLI · OpenCode · omp — exactly `leankg connect`'s targets), joined by release / pkg.go.dev / CI / license and a Go / SQLite / Postgres / MCP-surface row. Every badge URL was fetched and checked for text, not assumed. Stale claims corrected: releases **do** ship (v0.31.1–0.31.3 with all four tarballs — the file the README named, `release-go.yml`, no longer exists), 40 language profiles (not 13 — `internal/langs.Default`), ontology procedural workflows + req↔code traceability implemented in the Go engine (the "not implemented yet" line predated the parity waves), and the previously dangling `Live Demo · Docs ·` link row now points at pkg.go.dev and the changelog.

**Verification:** new dashboard-listener test green (`go test ./cmd/leankg/ -run TestDashboardListenerServes…`), `gofmt` + `go vet` clean · container run as the non-root user serving the baked store: `/health` → `{"ok":true}`, `/` → embedded shell, `/favicon.svg` → 200, `/api/search` + `/api/graph/clusters` returning real elements (4,641 elements / 14,727 relationships baked in 2.3 s) · module proxy + pkg.go.dev + `go install` checks above · Render deploy verified live at <https://leankg.onrender.com>.

**Verified live after merge (PR #392 → `main` 4bb0246):** the Render service rebuilt from the restored Dockerfile and reports `live` — `dep-dajp5slg1s2s73cln2o0`, the first successful build after two consecutive `build_failed` deploys (the missing-Dockerfile state, caught by reading the deploy history rather than guessing). At <https://leankg.onrender.com>: `/` → 200 `text/html` embedded shell, `/health` → `{"ok":true}`, `/favicon.svg` → the new mark, `/assets/index-*.js` 1.08 MB + `.css` 23.7 KB → 200, and `/api/index/status` reporting the baked store (`/var/lib/leankg/demo`, ~4.6k elements / ~14.7k relationships — the corpus is this repo, so the exact counts move with every image build) with `/api/search` and `/api/graph/clusters` answering real elements. The dashboard's own data path is therefore proven over HTTP, not just in a container.

**Module landing page (PR #396):** `go/README.md` — the page pkg.go.dev renders for the module — was still the W1 slice note: PostgreSQL and ConnectRPC listed as deferred (both shipped), `internal/ports/` in a layout where no such package exists, "7 packages" against the tree's 54, a link to a document #377 had moved, and the Rust line still described as "released and in maintenance" two waves after it was deleted. Rewritten to the current surface, layout and ceilings, with each claim read back against the code and both `go install` lines run for real.

**Closed since:** FR-SELF-01's "`/health` on every listener" AC is now met on all four listeners — #463 gave the ConnectRPC (`--rpc`) mount the JSON health envelope the other three already returned. `docs/mcp-tool-contract.md` is now generated from the LIVE Go registry (#473): `TestToolContractDoc` renders it from `ListTools` and fails the build when the checked-in document drifts, so the Rust-era `set`/`get` table cannot come back.

### v4.11.0-selfhost-dogfood-loop — the plan, anchored: LeanKG serves itself first (2026-09-14)

**Trigger:** explicit user direction. The rewrite, the parity waves and the release pipeline are done (v4.10.x); the next move is not a feature but an **operating mode**: run the dynamic HTTP server as a persistent self-host over *this repository*, and use it to build LeanKG before scaling to the portfolio.

**Anchored as §3.10 (FR-SELF-01..04) and milestone M10:**

1. **S1 — bootstrap.** Gate: the in-flight refactor wave lands on `main` (the uncommitted Docker/Render deploy service, the `go/vX.Y.Z` module-tag mirror job, the `serve` `/health` liveness route). Then `leankg serve --http 127.0.0.1:9699 --rest 127.0.0.1:8080 --ui 127.0.0.1:8081 --memory` runs long-lived against this checkout; the repo is indexed, embedded with the pinned `LEANKG_EMBED_*` identity (ModelStamp-guarded, so L3 answers rather than degrades), and the memory layer is live (markdown + `session_retain`/`session_recall`).
2. **S2 — dogfood.** All further LeanKG development flows through the self-host: impact/callers before touching an exported symbol, tested-by/traceability before closing, recall when reopening a session. Every wrong, stale or empty answer the loop produces is an engine defect — fixed failing-test-first, then reindex-and-re-ask. "LeanKG first" means the tool earns its claims on its own codebase before anyone else's.
3. **S3 — scale.** When the loop is smooth, add **small parent directories with nested repos** to the same server (registry + `LEANKG_PROJECT_DIRS`, T0 manifest / T1 hot-set, cap 8, never eager). Measured guardrail stays in force: never bulk-index the `freepeak` portfolio root (99,574 files → multi-GB store); scale = repos added to the registry one at a time.
4. **S4 — keep building, fixing.** The loop is the end state, not a phase to exit: each indexing/embedding/memory wave on real code surfaces defects; the PRD status tracks the cycle.

No code changes ride this revision — it records the anchor and the gates.

### v4.10.1-hygiene-and-release — the post-cutover sweep, a smaller Go tree, and releases that actually ship binaries (2026-09-14)

**Trigger:** the Rust→Go cutover (f7624143, #370) left three kinds of debt behind: tracked build output, Rust-era scaffolding the rewrite no longer uses, and a release path that had never run.

**Repository hygiene** (~150 tracked files removed; `git ls-files` 1,131 → 913):

- **Tracked binaries/artifacts:** `bin/leankg-embed` (21 MB), `tmp-langs/` (29.8 MB Mach-O probe + fixtures), the 0-byte root `leankg`, `leankg-ui.png`, `test_minimal.html`, five `.DS_Store`, committed agent-session state (`.mimosa/`, `.pi/`).
- **Local config that was never meant to be shared:** `.config/opencode.json` (absolute host paths, a private LLM-proxy base URL, personal provider list), `leankg.yaml` (self-index config pointing `root: ./src` at the deleted Rust tree), `.devcontainer/` (rust image), `render.yaml`/`.dockerignore`/`entrypoint.sh` for a Dockerfile that no longer exists.
- **Superseded surfaces:** the old Sigma.js dashboard `ui/` and its `e2e/` spec (the engine embeds `ui-v2`, proven by `embed/ui-build.json`), Rust-era `benchmark/` results, `benchmarks/alamofire-30q/`, one-off scripts (`ship*`, `run_kilo_ab_*` later restored, `watch-leankg-build.sh`, 13 more), 12 generated RCA docs.
- **Kept deliberately:** `examples/` (20 dirs — 19 pinned by `extract_langexp2_test.go`, `go-api-service` is the CI TTFV fixture), the archived historical documents (removed later), and the vendored tree-sitter grammars. (`gitleaks.toml` was removed in the same sweep and no CI job runs a secret scanner — worth reinstating, since `.config/opencode.json` had committed absolute host paths and a private LLM-proxy base URL.)
- **Moved, not deleted:** `docs/go-rewrite-analysis.md` left the live docs, per the one-live-PRD convention (the archive was removed later).
- **Language statistics fixed:** GitHub reported the repo as C (94%) with Go at 4% because three generated tree-sitter `parser.c` files are 62 MB against 3.1 MB of Go. `.gitattributes` now marks `internal/tstree/**`, the embedded dashboard build and the indexing fixtures as generated/vendored, so linguist excludes them.
- **Git objects:** a leftover `refs/original/refs/heads/fix/p0-embed-resume-deadlock` backup ref from an unfinished `filter-branch` was still anchoring 5,154 Rust-era `target-linux/**` blobs (1.9 GB) as *reachable* in the local clone: `.git` was 613 MB against a 44 MB remote. Deleting that ref (its 5 only-there commits saved as patches first), expiring reflogs and `git gc --prune=now` took it to **48 MB with no history rewrite**. `origin/main`'s published history (branches + tags) now reaches **no** build binaries: a fresh clone is an 11.44 MiB pack, ~34% generated tree-sitter grammars and ~29% docs. The 48 MB of Mach-O/Go binaries survive only under `refs/pull/*`, which no force-push can rewrite — so a further purge of the ~0.72 MB of remaining historical residue (old `graph.json`, committed `.leankg` indexes) is measured as not worth rewriting public history for.
- **Git objects (second pass, 2026-09-14):** the residue above was then removed by a real history rewrite at the maintainer's request (`graph.json`, six `.leankg` index blobs, `.leankg_test`, `graph-test.html`, `graph-debug.html`, plus `tmp-langs/`, `bin/`, `src/embed/`, `ui/dist/` defensively). Outcome, measured rather than asserted: the 10 blobs were 8.31 MB raw / ~0.77 MB packed, and the delivered clone pack went 11.52 MiB -> 11.61 MiB (delta-compression noise swamped the removal) while GitHub's reported repo size stayed 11 MB. Cost: every SHA on `main` and all 172 tags changed, ~2 commits became empty and were dropped, and every clone/worktree had to re-sync. Recorded because the earlier entry in this section argued against exactly this rewrite on the same numbers, and the numbers held: a history purge is only worth running when the blobs are large relative to the pack, which these were not.

**Go restructure** (`go build`/`vet`/`test ./...` green, both tag sets):

- **Dead code deleted:** `internal/budget`'s `BudgetGuard` half — 256 lines of wall-clock/RSS/iteration aborts with zero call sites anywhere in the engine (the live `TokenBudget` half stays; MCP enforces it) — plus `go/CONTRACTS.md` (W1 fan-out scratch) and two never-called `setupcfg` exports (`MergeProjectRoots`, and the time-based `FreshnessLabel` that the seq-based derivation superseded) with their tests.
- **Duplicated logic collapsed:** index-freshness was derived twice (byte-identical in `core.freshness` and `doctor.fleetFreshness`) — now one `store.Freshness`; the savings percentage lived in four places inside `internal/compress` (three string-based `EstimateSavings` methods, two of them recomputing the heuristic with a literal `/ 4`, plus a `CompressionStats` variant that shadowed the shared function with a local of the same name) — now one `percentSaved` over the package's `CharsPerToken`, reached through `savingsPercent`; the Postgres DSN ladder was re-derived in two packages — now `projectcfg.PGURL`; and all **six** hand-rolled `sortedKeys` helpers (`convo`, `prdindex`, `export`, `store_metrics`, `budget`, `benchmark/ab`) became `slices.Sorted(maps.Keys(...))`, taking `budget`'s private insertion sort with them. Counters on the merged tree: `func sortedKeys` 0, `/ 4` in `compress` 0, `staleAfter`/`freshnessForEntry` 0 — the per-key staleness helpers went with the dead `setupcfg.FreshnessLabel`, leaving `store.Freshness` as the only freshness derivation in the engine.
- **Deliberately kept:** the three `truncateRunes` copies in `cmd/leankg`, `convo` and `embed` are rune-bounded and are *not* the same contract as `store.ClipUTF8`, which is byte-bounded — unifying them would change behavior, so only `embed`'s copy was made panic-safe (its `[]rune(s)[:n]` form relied on a guard two lines above at the single call site). `writeJSON` stays per-package: three near-identical 8-line HTTP helpers do not justify a new shared package.
- **Broken build tooling repaired:** `make go-ui-assets` copied from the deleted `src/embed` (Rust path) and is now a real `ui-v2` → `embed/` sync; `make go-build-tstree` / `go-test-tstree` were advertised in `help`/`.PHONY` but had no rules; the `go-bench` harness's `run_kilo_ab_*.sh` clients are restored.
- **Stale agent docs rewritten:** `CLAUDE.md` and `GEMINI.md` carried 340 lines of `cargo run -- init`, `src/lib.rs` and `src/mcp/tools.rs` instructions under a "historical" banner; both are now short, accurate pointers to `AGENTS.md`, which gained the release-pipeline facts and the `.gitignore`-traps note.

**Release pipeline** (`fix(ci)`, see §Release in `AGENTS.md`): `release-go.yml` was `workflow_dispatch`-only and had run **zero** times, so nothing had been released since v0.30.0. It is replaced by `.github/workflows/release.yml`: release-please cuts `vX.Y.Z` on a merged release PR, and the tag, GitHub Release and four `leankg-<goos>-<goarch>.tgz` assets happen in the **same run** — because a tag pushed with `GITHUB_TOKEN` cannot start a second workflow, which is exactly why v0.28.1/v0.29.0/v0.30.0 shipped with no assets (and v0.27.0 stayed a draft, invisible to the `releases/latest` that `leankg update` polls). Two configuration defects were caught by reading release-please's own source: `.release-please-manifest.json` carried a `$schema` key (its parser runs `Version.parse` over **every** value and throws) and keyed the version `"main"` where the lookup is by package path (`"."`); `cmd/leankg/VERSION` is bumped natively via `version-file` instead of a comment marker in a file that has no comment syntax. The release run gained a gate asserting tag == VERSION == the MCP `serverInfo` const, since `ci.yml` skips release-metadata commits.

**Verification (live, not inferred):** `gofmt` clean · `go build ./...`, `CGO_ENABLED=0 go build ./...`, `go build -tags tstree ./...` · `go vet` both tags · `go test ./... -count=1` green — including from a **pristine `git clone`** (the guard against the global-`gitignore` `leankg` pattern that once hid `cmd/leankg` from every pushed commit) · CLI smoke of the refactored paths (`leankg version` → `index` → `status` reporting `"freshness": "fresh"` through the new `store.Freshness` → `doctor` exit 0) · manifest/config resolution replayed against the installed release-please library.

The pipeline then released for real: **v0.31.1 and v0.31.2 were cut automatically by release-please on merges to `main` and each published with all four `leankg-<goos>-<goarch>.tgz` assets** (verified by downloading `leankg-darwin-arm64.tgz`, running it — `leankg 0.31.1`, `leankg-embed 0.31.1` — and matching the published SHA256 against the download). The first automated release, v0.31.0, shipped with **zero** assets, which is how two further defects were found and fixed: the action's outputs are `tag_name`/`version` (read out of the shipped bundle, not the docs), and `inputs.version` resolves empty inside a job-level `if`, so both silent-skipped the whole asset chain while reporting success. `publish` now asserts the four tarballs exist and refuses to move `releases/latest` backwards, and v0.31.0 has been backfilled with its binaries.

**Version math, for the record:** the `feat(go)!` cutover commit did **not** produce v1.0.0 — `bump-minor-pre-major: true` makes release-please treat a breaking change as a minor bump while the major is 0. The first 1.0.0 is therefore still a deliberate decision (`release-as` on a release PR), not an accident of the queue. **Proved the hard way in the #403 cut:** the simple strategy's releasable commit set excludes `chore`/`refactor`/`docs`-type commits, so a merged `refactor!`/`BREAKING CHANGE` squash opens **no** release PR at all ("No user facing commits found" in the version job) — when the cut rides such a commit, declare the version deliberately with an empty `Release-As: X.Y.Z` trailer commit (#417), which forces the release PR on the next push.

### v4.10.0-issue-scope-and-dogfood — the open issues implemented, then hardened against this repo's own data (2026-09-13)

> **Trigger:** PR #370 resolved the rewrite-scope issues (#365/#368/#369/#332); an issue-by-issue audit against the
> code — not the docs — left ~10 open. All of them are implemented here, and then the whole surface was run live
> against this repository's own index (real ONNX embeddings, both engines), because that is where the remaining
> defects were.

**Issues closed by this revision** (each verified on real data, not only by unit tests):

| Issue | Shipped | Measured evidence |
|---|---|---|
| #273 | PG keyword + hybrid retrieval: `fts tsvector` generated column over (name, qualified_name, **content**), GIN indexes, `ts_rank` L2 arm, reciprocal-rank fusion of vector+tsvector+trigram at L3, `orgknowledge` routed to the same arm (migration **12**, PG-only by design) | On this repo's own 11,327-element PG store: L2 answers `tsvector keyword match`; L3 answers `reciprocal-rank fusion rrf(vector+tsvector)` with one hit contributed by the keyword arm alone (`ranks={tsvector:1}`, `similarity=0`) — real fusion, not a label |
| #279 | Pinned model catalog (repo + 40-hex revision + dims + prefixes per row), `chunker_version`/`query_prefix`/`document_prefix` in the collection stamp (migration **15**, both engines), prefix application at the request layer, whole-identity compare on the READ path so chunker or prefix drift degrades instead of mixing vector spaces | Live on 9,250 real vectors: setting `chunker_version` 1→0 in the DB served `stamp mismatch: collection differs from the live provider (chunker_version 0, live revision ea104da…); degraded from L3; run leankg-embed full to rebuild` at L2, never mixed-model hits; restoring it returned cosine L3 |
| #275 | Session-memory adjacency over the 3-tool envelope: `session_retain` (write, with the `retained_through_user_turn` cursor) + `session_recall`/`memories` reads, the scope matrix (`per-project`, `global`, `per-project-tagged`), MCP schemas, REST routes, strict `ParseScope` | Live MCP round trip: retain 2 turns → `written=2`; re-retain at the same cursor → `skipped=2, written=0`; `<memories>` injection block returned |
| #276 | A/B harness hardening (`benchmark/ab/harness.go`): 40-hex pins with refusal-to-measure, ≥3 trials/arm enforced at aggregation, label-erased blind judging with an injectable seam, the 5 zvec-grep pitfalls reported in every run artifact, FR-HEA-01/03 ontology accounting | 14 hermetic harness tests + 5 alias-accounting tests; `abrun score` verified to fail a 2-trial arm by name |
| #280 | Time-to-first-value gate: cold-cache build+index+query budget asserted in `scripts/ttfv_smoke.sh`, `ttfv` CI job with an artifact | Measured: warm 4.9 s, `GOCACHE`-cold 17.8 s, fully cold **21.6 s** against a 300 s budget; the over-budget path exits 1 |
| #61 | Vendored `tree-sitter-perl` v2.0.0 (MIT) regenerated to **ABI 14** (every published release targets ABI 15, which the Go runtime rejects), behind `//go:build tstree` on every `.c`/`.h`; module/method/import kinds with `use_statement` module-field resolution | On 1,398 real Perl files: **99.2 % clean parses vs 42.8 %** before (791 files recovered). Live: `Inventory.pm::stock_count`, `MyApp::Inventory`, Moose/`namespace::autoclean` imports and a v5.38 `sub tally ($self, $items)` all indexed |
| #297 | graft's two-pass LLM-meaning pipeline: `file_summaries` checkpoint (migration **14**, model-pinned resume), pass 1 one-completion-per-file at temperature 0 behind a failure gate (5 consecutive → stop; terminal quota/auth → immediate), pass 2 JSON-validated node/relation synthesis with closed enums, markdown node files that preserve human notes, `leankg summarize`, opt-in post-index hook (default **off**) | 23 tests; the hook's default-off contract pinned so an index can never start spending tokens because a provider happens to be configured |
| #372 | Federation **receiver** (`POST /api/v2/graph/push` + `GET /api/v2/graph`, mounted per project through `rest.Handler`), Contributor+ to write, upsert-by-identity apply that never deletes unmentioned rows and carries local content forward (the wire has no content slot), provenance into metadata; `pull` now fetches **and applies**, degrading to the Rust connectivity probe against a server without the route | Live push→pull round trip between two projects: 2 elements/1 relationship applied, incoming fields won the conflict, local content and unmentioned rows survived, provenance re-stamped |
| #376 (with #277/#278) | Portfolio registry (migration **13**, sqlite `$LEANKG_PORTFOLIO_DB` or its own PG schema), register-on-index, T0 manifest / T1 hot-set fan-out running the **real** L0–L3 ladder inside each project with per-child attribution, `portfolio` query action, `register-project`/`projects` verbs, `doctor --deep` fleet leg with migration-drift vocabulary, `projects --forget`, `projects --prune [--apply]` | Live over MCP: one `--action portfolio` call returned the Perl symbol from one child at L1 and this repo's documents at L3 in a single merged answer |
| #73 | `leankg update [--check]`: Releases lookup, semver compare that never treats an unparseable version as equal, bounded download, archive verification (SHA-256 when published, else a content check that says so), atomic sibling-temp replace with `.old` rollback, `PermError` naming the exact `sudo` command, exit 1 when `--check` is behind | 33 tests; live end-to-end install replaced both binaries and the swapped binary ran; live `--check` reports the honest "no darwin-arm64 asset published yet" |

**Plus the earlier mis-scoped closures:** #274/#272 (single-flight already existed; the real remainder was per-file atomic replace, which #279 shipped), #286, #27, #371.

**Dogfood findings — every one a real defect, every one fixed with a failing-first test:**

| Finding | Consequence before the fix | Fix |
|---|---|---|
| `import {action:"repo", path:"."}` resolved **`.` against the server's cwd**, then the store-wide reconcile deleted what the walk missed | Cost this repository's own index **4,525 of 9,250 elements** during the dogfood (recovered from a pre-test copy with vectors intact) | Relative paths anchor at the project dir; a subtree root is **refused** instead of attempted; `index.Result.DeletedFiles` surfaces as `deleted_files` so a routine run cannot hide a sweep — `internal/core/importpath_test.go` shows `3 → 0` and `3 → 1` pre-fix |
| `leankg index . --source <tree>` walked the source against the project's store | Replaced the project's content with the source's **at identical counters** (1 element before, 1 after), so a count-only assertion passes on the bug | `sameIndexRoot` refuses the mismatch with the actionable alternative; `cmd/leankg/indexroot_test.go` asserts surviving **file paths** |
| Content clipped on byte boundaries: `prdindex.truncate` backed off to the first `RuneStart` (which stops on a lone lead byte) and `index.boundContent` did not back off at all | `invalid byte sequence for encoding "UTF8": 0xe2` aborted the **whole PostgreSQL batch** — found only by indexing this repo into PG; every source file was valid UTF-8, so a clip manufactured the byte | `store.ClipUTF8` (bounded valid-prefix loop) at all three sites, plus `store.ValidText` at **both** backends' write boundary so no producer can reintroduce the class and both engines store identical bytes; `internal/store/clip_test.go` sweeps every boundary |
| The PG keyword arm indexed identifiers only while sqlite's FTS5 covers content, and never degraded on an empty-but-successful tsvector result | Multi-word queries returned **0 hits on PG where sqlite returned 10** — silent engine-dependent amnesia | content added to the tsvector (weight B, matching migration 12's own comment), and an empty result now falls through to trigram → ILIKE |
| `portfolio` was missing from the tool-budget table, inheriting the 1000-token default | A two-project fan-out was truncated to its own summary — `children` and `hits` gone, `truncated=true` | `portfolio` gets the widest cap on the table (12000), with the reason recorded in the table |
| The inventory snapshot was refreshed only by the Engine's own write path | `leankg index`, `summarize`, `pull` and `leankg-embed` all left a healthy project reading **`possibly_stale`** until some later unrelated write | `store.RefreshInventory` (one function over `Backend`, both engines) called by every CLI writer — verified `possibly_stale → fresh` at Coverage 1.0 on the real repo |
| `var version = strings.TrimSpace(embeddedVersion)` — a non-constant initializer | `-X main.version=<tag>` was **silently ignored** for `cmd/leankg`: a dispatched v0.32.0 release would have shipped a binary reporting the VERSION file | constant initializer + `Version()` fallback; verified `9.9.9` stamped, `0.31.0` unstamped |
| `checkFleet` classified a **vanished checkout** as `UNREADABLE` | Any long-lived machine accumulates permanent doctor noise — and the test suite was writing the real `$HOME/.leankg/portfolio.db` (14 rows of deleted temp dirs, since pruned) | `Missing` is a distinct informational state (PASS + the `--forget` hint); CLI tests redirect the registry through `TestMain`, so `go test ./...` never touches user state |
| One-shot CLI verbs built their engine with a nil embedder | `leankg query --action semantic` could **never reach L3**, even with a provider running | `openEngine` attaches `embed.FromEnv()` (attach-only, so a CLI run cannot orphan a sidecar); L3 verified from the CLI on real vectors |
| `compress` with `args.cmd` and no payload returned a zero-count envelope | A caller could not distinguish "nothing to compress" from "payload in the wrong field" | accepts the output in `query` **or** `args.response`, and names both when neither is set |

**Migration ledger after this revision:** sqlite 1–11, 13–15; PostgreSQL 1–15. The gap is deliberate — migration 12 is
PG-only because sqlite has had FTS5 since migration 2 — and the store tests pin both ledgers' ordering and uniqueness.
The 6→15 upgrade ran live against this repo's real 53 MB store by starting the server on it.


### v4.9.2-adversarial-audit — silently-wrong results closed (2026-09-12)

> **Trigger:** an adversarial audit of the merged wave found surfaces that were *quietly* wrong rather than red.

**Fixed (each with a test):** flags after positionals (clap semantics) across 47 call sites — `env-conflicts w2 --env production` had reported an empty-service success, `refresh . --full` ran incremental, `query --kind impact foo` looked up the literal `--kind`, and surplus positionals are now rejected with `unexpected argument` (`run` keeps the raw parse deliberately; its child argv must not be re-parsed) · `push`/`pull` were advertised in help but missing from the dispatch switch · `/api/project/switch` refused switching *after* multi-project serving shipped, and now consults an injected **non-opening** resolver (`Router.Resolve` — no store open, no `Migrate`) returning success for a served project or a refusal naming `LEANKG_PROJECT_DIRS` + `?project=` (the old check passed on HTTP 200 because `failEnvelope` is also 200 — the new test asserts the payload) · **a viewer bearer could mint itself an admin token**; the requested role is clamped to the caller's role for non-writers · `refresh --full` labelled its embed step "incremental" · `setup --status` printed nothing on an empty workspace · FR-ZCP-13 gained the persistence test its AC had been claiming.

**Remainders recorded** (§6b "Known remainders and unverified seams"): PG migrations 010/011 unexecuted on Postgres · `gc.rs` as a Go-native substitute (idle-gated embedding dropped) · the `doc_indexer` doc→code join unported · 8/14 error codes unwired · `env_snapshots` cannot env-filter calls/schemas · `team` verb + `/api/teams` unported · embeddings single-flight + per-file atomic replace absent (#279).


### v4.9.1-parity-third-wave — project config + the FR-ZCP-13 first-run contract (2026-09-12)

> **Trigger:** the module audit's last two gaps: Rust's `leankg.yaml` project config (only the LSP block had been ported) and the first-run setup contract FR-ZCP-13 (setup choice, setup pipeline, auto-index gates).

**Delivered**
- **`internal/projectcfg`** — the full `ProjectConfig` shape + defaults (project/steer, indexer, mcp, documentation, microservice, auth, lsp, source, db), parse/absent postures, project-path resolution (nearest-config walk-up, `project.project_path` anchor, canonicalized), the `db:`/`auth:` walk-up readers, and the N1 read-modify-write migration helpers (existing keys — including unmodelled ones — win; missing keys are filled; idempotent).
- **Wired, not just landed**: `resolveProjectDir` consults the anchor; `pgURLFor` applies Rust's precedence (env > `db:` yaml > default) at the store call sites; `index` self-heals a missing `project_path` before deriving the schema; `serve`/`doctor`/`status` resolve their store through `FindProjectRoot`/`ResolveProjectRoot`; `status` publishes the effective config (with `mcp.auth_token` redacted); `doctor --deep` adds the config `project_path` as a schema-identity candidate and gains a `config` check (WARN unreadable, FAIL dangling anchor); each `LEANKG_PROJECT_DIRS` project honors its own anchor.
- **`internal/setupcfg` + `internal/setup` + `internal/indexgate`** — FR-ZCP-13 end to end: the auto/manual choice persisted at `<project>/.leankg/config.json` (unknown keys preserved), `leankg setup [--reset|--clone|--index|--embed|--status]` (repo resolution from `LEANKG_REPOS`/`LEANKG_PROJECT_DIRS`/`LEANKG_WORKSPACE_DIR`, cloning via `internal/sources`, the config template written through the preserving merge), and the auto-index decision table (`ReadOnly|Disabled|Fresh|NoGit|Index` + the `LEANKG_SKIP_FRESHNESS_CHECK` escape hatch) driven by the `mcp.auto_index_*` keys — with the question asked once on `index` (flags > `LEANKG_SETUP_MODE` > stored > TTY prompt > manual).

**Deliberate choices:** `status` keeps the store-watermark `freshness` definition the v4.4.3 contract already publishes (the Rust git-commit variant would be a second, conflicting definition); an explicit `leankg index` always indexes — the stored auto/manual choice does not gate `serve` auto-index, which the `mcp.*` settings and `LEANKG_SKIP_FRESHNESS_CHECK` switch off; setup stages run in-process through a `Stages` seam rather than re-exec'ing the binary.

### v4.9.0-parity-second-wave — the Rust internals nobody had ported (2026-09-12)

> **Trigger:** after v4.8.0 closed the recorded deferred ledger, a systematic audit of the Rust tree (every `src/*` module and all 73 CLI variants) found capabilities the ledger never listed. All are now ported from `f7624143^`.

**Delivered:** federation client (`push`/`pull`) · conversation mining (Claude/ChatGPT/Slack) · persisted usage metrics (`context_metrics`, `leankg metrics`, H10 buckets behind `leankg dashboard`) · org knowledge (incidents, team notes, env conflicts, service context, team map; store migration 010 + `/api/v2/*`) · PRD indexing (`FR/US/AC` → requirement entities + workflow edges; `leankg prd`, `prd-trace`) · remote sources (git+/GCS/local; `index|refresh --source`) · response token budget (`internal/budget`) · error catalog (`internal/errs`, FR-ZCP-12 T1).

**Fixes found while porting (Rust defects not reproduced):** mining dropped every `decided_about` edge but the last per file; the PRD id regex silently dropped `FR-ZCP-13`/`FR-GE-01`-shaped ids; `pull` was never a data pull and no server ever served the push route (recorded in #372).

**Not applicable / deliberate:** `gc.rs` (Rust-allocator `malloc_trim`/RSS workaround — Go's scavenger owns this); `setup --clone` pipeline (the `sources` package can serve each spec if it is wanted); Rust's `team`/`/api/teams` (the Go engine has membership + ownership in the auth subsystem, no teams table).

**Verification:** `gofmt` clean · build ×3 (default, `CGO_ENABLED=0`, `-tags tstree`) · `go vet` ×2 · `go test ./...` green under both tags · `go mod tidy` no-op · live CLI smokes for the new verbs.


### v4.8.0-full-parity — every deferred item implemented; nothing silently missing (2026-09-12)

> **Trigger:** user direction — "implement all the missing part, I want everything not missing anything", fanned out across subagents with the deleted Rust tree as the contract.

**Delivered (closed the whole v4.6.0/v4.7.0 deferred ledger, each ported from `f7624143^`)**
- **Dashboard API (#371)**: all 11 legacy `/api/*` endpoints on the `-ui` address (index status, search, query, query-graph, file, graph children/expand-service/clusters/report/service-topology, project switch), SPA fallback now JSON-404s `api/*`; verified live on every route.
- **Ontology**: procedural workflows (YAML loader/sync/marker), traceability (`trace`, `feature_flow`, `traceability_matrix`), concept search, safe-discover mega-graph path, ontology-guided downward traversal.
- **Compression**: the full Rust pipeline in `internal/compress` (8 reader modes, cargo-test/git-diff/shell command compressors, 7 response shapers, session cache, entropy, symbol map, LITM), reachable through the 3-tool envelope (`import{action:"read"}`, `query{action:"compress"}`) and the CLI.
- **LSP bridge**: project-configured server catalog + typed call-edge resolution + index-time enrichment, **gated on project config** so default indexing is unchanged; tag→catalog mapping spans every registry language.
- **Android/Gradle/Maven**: 14 specialist extractors with fixtures, wired through the shared walk/doctor gate.
- **Embeddings**: llama.cpp sidecar lifecycle (adopt-or-spawn, bounded health poll, process-group shutdown for a sidecar we spawned, actionable failure — never fake vectors) + `leankg-embed` wiring. A query-time embedder is **optional on every serving path**: `serve` logs `embed provider unavailable — serving without L3 semantic` and binds (v4.13.6), because L3 already degrades to L2 with a `retrieval.reason`. + `leankg-embed` wiring.
- **Languages**: registry 13 → **40** (all 27 remaining examples/ languages), objc/dart tree-sitter grammars vendored with objc message-send call edges and dart ctor/factory/enum elements.
- **Enterprise**: accounts/orgs/memberships/team_members/resource_ownership + `/api/v1/auth/*` (public bootstrap mounted outside the bearer gate); DB-backed tokens with expiry/revocation/scopes/last-used.
- **Multi-project serving**: `LEANKG_PROJECT_DIRS` with per-request `?project=` / MCP `project` routing; single-project behavior byte-identical when unset. **doctor --deep**: 8 fleet checks with Rust exit semantics.
- **Obsidian**: vault init/status, push (store→notes), pull (notes→Note elements, wiki-links, annotations), debounced watcher.
- **CLI parity**: `run`, `detect-clusters`, `report`, `gods`, `ctags`, `cost`, `migrate`, `audit export|verify`, `auth register|token …`, `export`, `pack`, `generate`, `annotate`, `link`, `search-annotations` (matches DESCRIPTION text only, and says so on a miss), `show-annotations`, `delete-annotation`, `note` (write with `--content`, list without it), `register`, `unregister`, `list`, `status-repo`, `tunnels`, `quality`, `reflect`, `refresh`, plus `query --action` passthrough.

**Security deviation from Rust (deliberate):** `/api/v1/auth/register` and `/login` no longer serialize `password_hash` — the Rust port returned the PBKDF2 verifier (salt + KDF params + digest) to the caller, which is credential material leaving the process; the field is now in-process only (`json:"-"`), pinned by a test. The Go engine also enforces the bearer middleware on `/api/v1/status`-class routes and requires a valid token for revoke, where Rust checked presence only.

**Fixed while integrating** (found by the wave, not by tests): `CGO_ENABLED=0 go build ./...` was broken by untagged vendored C sources (CI could not see it — a CGO-free tree build step is now in `ci.yml`); `/api/v1/auth/*` was behind the bearer gate (bootstrap deadlock); the dashboard listener's unauthenticated API now warns when bound beyond loopback; the marker-less language census never looked deeper than two levels (silent zero-file indexing); `leankg impact` double-called its handler (panic); MCP `serverInfo` version drift; the `leankg add`/`mcp-stdio` dead wiring.

**Audited, not assumed**: the per-verb disposition table (§6b) accounts for all 73 Rust CLI variants; the five capabilities that remain unimplemented are *new product milestones*, tracked as #372–#376.


### v4.7.1-merge-truth — CI-green fixes + honest ledger for the Go cutover (2026-09-11)

> **Trigger:** pre-merge audit of PR #370 — the one CI job gating the rewrite was red, and three shipped claims (dashboard done, install paths, tracked corpus) did not survive contact with the branch.

**Fixed**
- **ast-grep probe drops the deprecated `sg` alias** (`internal/astgrep`): `New()` resolves only `ast-grep`. The previous name-only probe of `sg` accepted util-linux's set-group command on Linux, so `query{action:"pattern"}` shelled out to a binary that prints no JSON and returned a hard error instead of the documented L2 degrade, while `internal/langs.astGrepPresent()` (the same name check) advertised a live ast-grep tier in `status`. `sg` is deprecated upstream and validating an alias would have cost a process spawn per probe — dropping it removes the whole impostor class without one. Regression tests: `TestNewIgnoresSgAlias` (rejects `sg` without executing it) + `TestAstGrepPresentIgnoresSgAlias` (tier stays dark).
- **Client wiring spawned a command that does not exist** (`cmd/leankg`): `connect` and `install --target` wrote `["mcp-stdio"]` (± `--project`) as the stdio entry, but the Go binary has no `mcp-stdio` subcommand — the real mode is `serve --stdio`. Every wired client (claude-code, cursor, codex, gemini, opencode, omp) spawned a process that died before answering. The tests pinned the broken string, so the suite could not see it; `TestStdioSpawnServesMCP` now builds the binary and drives the emitted argv over stdio (initialize → initialized → tools/list = `import`/`query`/`status`), so future wiring regressions fail loudly. Stdio entries stay projectless by default (FR-ZCP-04 URL contract); `--project` remains the explicit escape hatch.
- **SessionStart hook ran a verb that does not exist** (`cmd/leankg`): `install --register-cwd` wrote `leankg add $CLAUDE_PROJECT_DIR` into `~/.claude/settings.json`, and the Go binary has no `add` case — Claude Code would fail the hook every session. The Go attach-and-index equivalent is `index`, which the hook now runs as `index --hook` (creating-or-updating that project's store, incremental after the first run); `TestHookCommandRuns` executes the expanded hook through a shell — with a space in the project path — and requires the store it promises; the hook embeds the resolved exe (`CurrentCommand()`) and quotes the variable, so neither PATH nor spaces can silently no-op it.
- **Dangling gitlink**: `benchmark/corpora/docs` was committed as a submodule reference with no `.gitmodules` entry — `git submodule update --init` and `--recurse-submodules` clones failed (`fatal: No url found for submodule path 'benchmark/corpora/docs'` in CI's own post-job). Removed.
- **Install surface**: `scripts/release.sh` (drove the deleted `Cargo.toml`, referenced nowhere) removed; `scripts/install-go.sh` now clones over HTTPS instead of `git@github.com:` and prints the verified `install --target <client>` next step.
- **Version stamp**: MCP `serverInfo` reported the stale marker `0.31.0-go-w1`; it reports `0.31.0` again, with `internal/mcp/version_test.go` failing if it drifts from `cmd/leankg/VERSION`.

**Corrected claims**
- Parity ledger `web api+ui`: **DONE → PARTIAL**. `internal/web` embeds and serves the ui-v2 build, but the dashboard's `/api/*` contract (11 endpoints: index status, search, query, query-graph, graph clusters/report/children/expand-service/service-topology, file, project switch) is not ported — the SPA fallback answers those calls with `index.html`, so the dashboard renders without data. Port tracked in **#371**.
- README install/CLI/contributing sections rewritten to the Go surface: `cargo install`, the crates.io badge, and the Rust-era verbs (`init`, `update`, `path`, `explain`, `graph-query`, `embed --init`, `mcp-stdio`, `ontology sync`, `serve --port`) described binaries and subcommands this tree no longer contains.

### v4.7.0-lazy-languages — AST tiers + lazy per-codebase language activation (2026-09-11)

> **Trigger:** user direction: support the default language set **go, rust, ts, tsx, js, jsx, py, md, java, kotlin, swift, objective-c, flutter(dart)** via ast-grep + tree-sitter + optional LSP; everything idle/lazy — activate per opened codebase (nested repos each activate their own slice); LSP consulted against the queried directory at query time.

**Delivered:**
- `internal/langs` — 13-language registry: extensions (single-owner + `.h` header rule), repo markers (go.mod/Cargo.toml/package.json/tsconfig/pom.xml/build.gradle*/Package.swift/Podfile/pubspec.yaml/…), aliases (golang, txs, flutter, object-c…), LSP command candidates. `Activate(codebase)` walks bounded depth (nested roots + marker-less census supplement); `Deactivate` returns to idle; `Tiers()` reports per-language LIVE capability: `regex` (always), `tree-sitter` (build tag `tstree` only — default stays CGO-free), `ast-grep` (CLI on PATH), `lsp` (server binary resolves).
- `internal/tstree` — CGO tree-sitter tier behind `tstree`: bundled grammars for go/rust/ts/tsx/js/jsx/py/java/kotlin/swift, **wired into the indexer** (`tstree_seam.go`: tree-sitter first with real block end lines, regex fallback per language; objc/dart/md have no bundled grammar → regex+LSP gap, documented). CI compiles+tests the tag (tstree job runs before the default suite) + tidy guard.
- `internal/lsp` — lazy JSON-RPC/Content-Length client (stdlib framing): per (language, rootDir) pool, 5s startup bound, didOpen+documentSymbol (hierarchical+flat normalized, 1-based lines) + workspace/symbol, idle-TTL eviction.
- `internal/astgrep` — ast-grep CLI wrapper (argv-safe, ctx-bounded, `--json` parsing).
- Indexer: java/kotlin/swift/objc/dart regex extractors (+ per-language testdata fixtures); `IndexDirWith(reg)` routes through the registry (lazy) while `IndexDir` stays all-on compatible.
- Transports: `status`/`query{action:"languages"}` carry active languages + live tiers; `query{action:"lsp"}` runs server-backed workspace/document symbol lookups scoped to the queried directory (server spawned lazily, pooled, idle-evicted); `query{action:"pattern"}` runs ast-grep structural search and DEGRADES to L2 keywords when the CLI is absent.

**Verified:** live serve on a polyglot fixture activated go+dart (markers) and java (census supplement) with correct tier lists; registry tests incl. nested repos, aliases, idle semantics; dual-engine gate green.

### v4.6.0-go-full-parity — Go engine at full surface parity; Rust line removed (2026-09-10)

> **Trigger:** maintainer direction: "keep working until the Go code replaces 100% of the Rust code" — all waves landed, both engines live-verified, then the Rust tree deleted.

**Parity ledger (analysis §7 row-by-row):**

| Rust subsystem | LOC | Fate in Go | Status |
|---|---|---|---|
| db (Cozo+translator+sqlite) | 18.6k | `internal/store` — plain typed SQL, Backend interface, SQLite WAL + PostgreSQL/pgvector (schema-per-project, per-model vector tables + HNSW) | **DONE** (10/10 live-PG tests) |
| mcp transports + envelope | 16.4k | `internal/mcp` (official go-sdk, stdio+streamable HTTP) + `internal/rpc` (ConnectRPC gRPC/gRPC-Web/JSON) + `internal/rest` | **DONE** |
| graph/query traversal | 15.2k | `internal/graph` — Impact/ShortestPath/Callers/Callees/Context/Explain, wired as query actions | **DONE** (connection verbs; ontology-walk provenance = deferred, see below) |
| indexer extractor+call graph | 11k | `internal/index` + `internal/docindex` — **13 default languages** (go, rust, ts, tsx, js, jsx, py, md, java, kotlin, swift, objective-c, flutter/dart) with **lazy per-codebase activation** (`internal/langs`): nested repos activate their own slice; \`IndexDirWith(reg)\` routes extraction through the registry. Extraction tiers: regex (all 13, always), tree-sitter (`tstree` build tag, 10 grammars — objc/dart treesitter absent in the bundled set), ast-grep (\`query{action:"pattern"}\`, degrades to L2 when the CLI is absent), LSP (\`query{action:"lsp"}\`, server pooled per (lang,dir), idle-evicted, consulted at query time). Live-verified indexing all 13 + runtime activation. vs Rust's 43 grammars | **DONE for the 13 defaults; broader language list = future tree-sitter grammar additions** |
| embeddings | 8.2k | `internal/embed` + `cmd/leankg-embed` — Provider port (OpenAI-compatible = API + llama.cpp sidecar), **sidecar lifecycle management** (`embed.StartProvider`: spawn `LEANKG_EMBED_SIDECAR_CMD` (default `llama-server`), bounded `/health` readiness poll, **adopt-or-spawn** (v4.13.6: a sidecar already serving the port is adopted, probed for one real `/v1/embeddings` vector, and never killed on release — a busy port used to be a startup crash), process-group SIGTERM→SIGKILL shutdown on cancel/release for a sidecar we spawned; unset `LEANKG_EMBED_SIDECAR_ARGS` now serves the pinned bge-small-en-v1.5 GGUF (`-m ~/.leankg/models/bge-small-en-v1.5-f16.gguf` or `-hf CompendiumLabs/bge-small-en-v1.5-gguf:f16` self-download); absent sidecar fails actionably — never fake vectors), ModelStamp guards, NDJSON offsite | **DONE** |
| web api+ui | 5.8k | `internal/web` (go:embed ui build, SPA fallback) + `APIHandler` (all 11 legacy dashboard endpoints: index status, search, query, query-graph, file, graph children/expand-service/clusters/report/service-topology, project switch) + REST `/api/v1/*` | **DONE** — the `-ui` address mounts `/api/` ahead of the SPA; unknown `api/*` returns a JSON 404; verified live (every route JSON, SPA preserved). Port of `src/web/*` + `src/graph/{query,nl_query,clustering,provenance}.rs`; #371 closed |
| cli/connect/install | 2.2k+1.4k | `cmd/leankg` — serve/index/writer/doctor/connect/install for 6 clients, --register-cwd hooks | **DONE** |
| ontology | 4.0k | `internal/ontology` — concept catalog + element matching + kv persistence + **procedural workflows** (YAML loader/sync/marker), **traceability** (`trace`, `feature_flow`, `traceability_matrix`), concept search, safe-discover for mega-graphs, and the ontology-guided downward traversal; reachable via `import{action:"ontology"}` (dir = workflow sync) and `query{action:"ontology", args:{cmd: matches\|trace\|status\|concept_search\|feature_flow\|traceability}}` over MCP/REST/CLI | **DONE** |
| session offload | 0.9k | `internal/session` — offload/recall bit-for-bit + checksums, canvas, lesson dedup; reachable via `import{action:"session", command:offload|lesson}` + `query{action:"session"}` (canvas/recall) over MCP/REST/CLI, POST /api/v1/session/read; core + mcp + rest tests pin the round-trip | **DONE** |
| compress | 3.5k | `internal/compress` — reader modes (adaptive/full/map/signatures/diff/aggressive/entropy/lines), command compressors (cargo test, git diff, shell), response shapers (impact/call-graph/search/dependencies/context), session cache, symbol map, entropy, LITM; reachable through the envelope as `import{action:"read", args:{mode,lines,fresh}}` and `query{action:"compress", args:{cmd\|tool+response}}`, plus the CLI `query --compress` / `run --compress` paths | **DONE** |
| lsp bridge | 2.6k | `internal/lsp` — bridge over the query-time client: per-project `leankg.yaml` config (servers/workspace_root/timeout_ms), server catalog + capability tiers, typed call-edge resolution (`indexer.typed_resolve`, default off), and the index-time enrichment pass (`lsp.Enrich`) **gated on project config** so a codebase without an LSP block indexes exactly as before; tag→catalog mapping covers all registry languages | **DONE** |
| Android/Gradle/Maven extractors | ~9k | `internal/index` specialists — AndroidManifest (+ permissions/components), resources (string/color/style/dimen/bool/integer/array), Jetpack nav (XML + Kotlin DSL), fragment/leanback nav, Room, Hilt, WorkManager, resource refs/linking, Gradle (deps/module rels), Maven; wired through `SpecialistClaim`/`indexSpecialistFile`/`indexKotlinExtras` (walk + doctor agree on the same gate) | **DONE** |
| benchmark harness | 4.5k | `benchmark/ab` — Go benchmarks + **executed A/B REPORT.md** (fresh Rust 0.30.0 build from pre-removal commit vs v4.6.0: index parity 0.10s/0.10s, L1 53ms/50ms, 12.7× smaller binary; impact marked NOT COMPARABLE — seed granularity differs (Rust=file, Go=element QN) and the two arms disagree on the same chained corpus; in-process Rust cells 'not measured') | **DONE** |
| audit/doctor/auth | ~3.3k | audit ledger (hash-chained, tamper-verified) + RBAC middleware + **enterprise auth** (accounts/orgs/memberships/team_members/resource_ownership + `/api/v1/auth/*` handlers, public by design and mounted outside the bearer gate) + DB-backed tokens (expiry/revocation/scopes/last-used) + `doctor --deep` (8 checks, Rust exit semantics 0/1/2, `--format json`) + CLI `audit export\|verify`, `auth token …`, `migrate` | **DONE** |
| npm wrapper + manifest + release pipeline | — | removed with Rust; Go release engineering is now automatic: `.github/workflows/release.yml` runs release-please on every merge to `main`, and the merge of its release PR cuts `vX.Y.Z`, publishes the GitHub Release and attaches the 4-target `CGO_ENABLED=0` matrix **in that same run** (a `GITHUB_TOKEN`-pushed tag cannot trigger a follow-up workflow — the defect that left v0.28.1–v0.30.0 with zero assets). Version source of truth `cmd/leankg/VERSION`, declared as release-please's `version-file`; `internal/mcp/server.go` keeps the second copy in lockstep under a marker, guarded by `internal/mcp/version_test.go` and a CI gate on the release run itself. npm wrapper intentionally not revived (no Node runtime in the Go engine) | **DONE** (automatic on merge) `scripts/release_workflow_guards.py` runs as a CI step pinning the three invariants that were each broken once (no job may gate on `inputs.*`; publish must assert the asset count; `--latest` must stay conditional), so a re-introduced silent-skip fails CI instead of shipping an empty release. |
| language registry | — | `internal/langs` — **40 languages** (13 defaults + 27 expanded: c/cpp/csharp/php/ruby/scala/perl/lua/haskell/elixir/crystal/cuda/cypher/elm/erlang/fsharp/glsl/hlsl/nim/ocaml/sql+plsql+tsql/powershell/qsharp/solidity/systemverilog/verilog/zig), each with regex extractors + fixtures; every directory under `examples/` extracts non-zero elements | **DONE** |
| tree-sitter grammars | — | `internal/tstree` — bundled grammars incl. **objc (tree-sitter-objc 3.0.2, vendored C, tagged `tstree`) and dart (nielsenko 0.0.4, ABI-14)**; objc message-send call edges + dart constructor/factory/enum elements | **DONE** |
| multi-project serving | — | `internal/projects` — `LEANKG_PROJECT_DIRS` registry, lazy per-project store+engine, routing by dir path or name on REST `?project=`, MCP tool arg `project` (stdio + HTTP), ConnectRPC and the dashboard; unknown selectors are errors, never a silent fallback; single-project behavior byte-identical when unset | **DONE** |
| federation (client) | 0.1k | `internal/federation` — `leankg push`/`pull` ported as Rust had them (POST `/api/v2/graph/push` with `X-LeanKG-Token/-Engineer/-Env`; `pull` is a `/api/v2/status` connectivity probe). **Finding: no server — Rust's own Axum app included — ever served the push route**, so a real federation (receiver + auth + merge policy) remains a design task; tracked in #372 | **DONE** (client parity) |
| conversation mining | 0.7k | `internal/convo` — Claude/ChatGPT/Slack export parsers, classify (decision/preference/milestone/problem), topic + code-target extraction, `decided_about` edges; `leankg mine-conversations --format … --input …`. Fixes a Rust defect where all but the last `decided_about` edge per file path were dropped | **DONE** |
| persisted metrics | — | `context_metrics` ledger (migration 011, both backends) + `internal/metrics` — `leankg metrics` (since/tool/json/session/reset/retention/cleanup/seed) and the H10/FR-PLG-8 usage buckets behind `leankg dashboard`; recorded from the MCP dispatch like Rust (REST never recorded there either) | **DONE** |
| org knowledge | — | `internal/orgknowledge` + store migration 010 (incidents, knowledge_entries, service_metadata, env_snapshots) — incident CRUD/query, team notes/annotations, env-conflict detection, service-context aggregate, team map; CLI `incident\|note` (write with `--content`, list without it — a note used to be write-only: the row landed in `knowledge_entries` and no surface could return it)\`env-conflicts\|service-context\|team-map` and `/api/v2/{incidents,env/diff,service/context}` | **DONE** |
| PRD indexing | 0.3k | `internal/prdindex` — FR/US/AC extraction from a PRD document into requirement entities + knowledge rows + `implemented_by` edges to ontology workflows; `leankg prd` / `prd-trace` and `import{action:"prd"}` / `query{action:"prd"}`. Additive over Rust: AC lines are captured, and the id regex fix stops silently dropping `FR-ZCP-13`-shaped ids | **DONE** |
| remote sources | 1.3k | `internal/sources` — git+ (shallow branch clone, full-clone+checkout fallback for tags/SHAs, fetch/advance), GCS (paginated listing, size cap), local tree; `index --source` / `refresh --source` now work (the old `--source is not supported` refusal is gone), with `--ref-name` and the `--auth` > `GITLAB_TOKEN` > `GIT_TOKEN` chain | **DONE** |
| response token budget | 0.7k | `internal/budget` — per-action caps with the `_token_budget` marker, one-pass truncation, protected keys; applied on MCP responses. **Trimmed 2026-09-14:** Rust's `BudgetGuard` (wall-clock/RSS/iteration aborts, `getrusage` probes, `LEANKG_MAX_RSS_MB`) was ported but never wired to any call site — deleted rather than kept as a dead 256-line parallel surface (`TokenBudget`, the live half, is what `internal/mcp` enforces) | **DONE** (guard half removed as dead) |
| error catalog (FR-ZCP-12 T1) | 0.4k | `internal/errs` — 14 Rust entries with code + cause + runnable fix + doc anchor, rendered through the CLI/store/MCP/REST/auth paths (the audit test fails on drift) | **DONE** |
| obsidian | 0.7k | `internal/obsidian` — vault init/status, push (store→notes, Rust path/metadata/template parity), pull (notes→`Note` elements + `[[wiki-links]]` + frontmatter links + annotations), bounded debounced watcher; CLI `obsidian init\|push\|pull\|watch\|status` | **DONE** |
| CLI verbs (Rust parity) | — | `run` (+`--compress`), `detect-clusters`, `report`, `gods`, `ctags`, `cost`, `migrate`, `audit export\|verify`, `auth register\|token create/list/revoke`, `export`, `pack`, `generate`, `annotate`, `link`, `search-annotations`, `show-annotations`, `register`, `unregister`, `list`, `status-repo`, `tunnels`, `quality`, `reflect`, `refresh` — all wrapper-level ports of shipped Rust features | **DONE** |
| registry | 0.1k | `internal/registry` — global repo registry at `$HOME/.leankg/registry.json` (Rust schema/version parity, null-field semantics), register/unregister/list/status incl. live element counts | **DONE** |

**Validation:** `gofmt` clean · `go build ./...` + `CGO_ENABLED=0 go build ./...` + `go build -tags tstree ./...` green · `go vet` both tags clean · full `go test ./...` green under BOTH the default and `-tags tstree` builds · `go mod tidy` a no-op. Live-verified this wave: dashboard JSON on every route, multi-project routing (`?project=`), MCP tool-arg routing, `run --compress` exit-code propagation, `audit verify` on a tampered chain, `auth token create/list/revoke` with revocation enforced, `detect-clusters`/`report`/`gods`/`tokens`…, obsidian push/pull idempotency, doctor `--deep` exit codes 0/1/2.

**Remaining Rust-era capabilities, tracked as issues (never silently dropped):** federation push/pull (#372) · conversation mining (#373) · org knowledge surfaces: incidents, team notes, env conflicts (#374) · persisted usage metrics (#375) · FR-ZCP-09/10 portfolio registry + cross-schema queries + fleet doctor (#376). Each is a *new* product milestone rather than a port of live behavior; the per-verb disposition table below records the full audit. Live smoke both engines: SQLite (index→embed→L1/L2/L3→memory→MCP 3-tool registry→RPC) AND PostgreSQL :5433 (index→embed with vectors physically in `leankg_*` schema→L1/L3 pgvector→graph verbs→status backend=postgres). Benchmarks: IndexDir 100 files 0.73s, L1 137µs, L2 375µs, 1k×384 cosine scan 4.4ms (exact scan ceiling vs HNSW documented).

**Cutover state:** Rust source, Cargo config, cargo CI jobs, npm wrapper and manifest removed; Go CI job added; release automation landed 2026-09-14 (`release.yml`: release-please versioning + tag-triggered-equivalent binary publish in one run, replacing the manual-`workflow_dispatch`-only `release-go.yml`).

### v4.5.1-go-rewrite-w1 — Go engine W1 delivered: `go/` greenfield engine + leankg-embed (#368) + full-markdown memory (#369) (2026-09-10)

> **Trigger:** maintainer go-decision on the Rust→Go rewrite (#365 umbrella). This PR lands migration waves **W1 (core)** plus the two issue-scoped slices **#368 (embedding pipeline as an independent binary)** and **#369 (full-markdown memory)** — not full parity.

**Delivered** (`go/` module, ~7 packages, all `go test ./...` green + live-smoked):

| Slice | What landed |
|---|---|
| W1 store | SQLite WAL (`internal/store`): FTS5 L2 rung, float32-BLOB vectors + in-proc cosine (documented ceiling; sqlite-vec upgrade path), DB-resident `write_watermark` freshness (kills the C4 TOCTOU class), real PKs on `code_elements`/`relationships` (documented breaking fix) |
| W1 core | 3-tool envelope (`import`/`query`/`status`, legacy `set`/`get` as tool names rejected over the wire; action aliases live) + L0→L1→L2→L3 ladder with `retrieval{rung,reason}` + `freshness` on every answer |
| W1 indexer | regex extraction (go/rs/ts/tsx/js/jsx/py/md; documented ceiling until W2 tree-sitter), 3-signal change detection (size+mtime → SHA-256 confirm), calls/contains relationships |
| W1 transports | MCP stdio + streamable HTTP via official `modelcontextprotocol/go-sdk` v1.7.0; REST `/health`, `/api/v1/{status,query,import}` (stdlib net/http) |
| #368 | `cmd/leankg-embed` independent binary (`run`/`full`/`export`/`import`/`status`); shared `internal/embed` library; ModelStamp guard on EVERY vector writer — full+mismatch ⇒ clear+rebuild, **incremental+mismatch ⇒ hard fail with `leankg-embed full` directive** (flag-slip must not wipe a collection), first build stamps; NDJSON offsite export/import with dim-guard + resume; serving binary does zero inference (query-time embedding = HTTP client call, provider failure degrades to L2) |
| #369 | Full-markdown memory (`internal/memory`): `MEMORY.md`/`USER.md` bounded 2,200 bytes with **error-not-truncate** overflow + usage-% snapshot header; `topics/*.md` unbounded; Claude-Code file commands (`view/create/str_replace/insert/delete/rename`) with path-traversal + symlink-escape rejection; Hermes `add/replace/remove` with unique-substring semantics (ambiguous ⇒ error); FTS5 `index.db` re-indexed on every write; mnemopi JSONL banks adapter (wyhash64 byte-exact port of the Rust wyhash 0.5 crate, `retained_through_user_turn` cursor) |

**§9 decisions taken:** (1) tool rename `set`/`get` → `import`/`query` (breaking tool-name cutover; action aliases keep the verb namespace); (2) query-time embeddings provider-first — OpenAI-compatible API or llama.cpp sidecar share one HTTP shape; sidecar runtime itself is W6; (3) ui-v2 untouched (REST-compatible); (4) W1 scope = core + #368 + #369, NOT full parity. (5) project resolution: explicit `--project`/cwd first — roots/list stays available as a fallback but is not the only path (deprecated by SEP-2577 in the go-sdk); server-initiated roots/list lands when the HTTP surface needs remote resolution.

**Waves remaining:** W2 (tree-sitter indexer), W4 (pgvector), W5 (ConnectRPC + hindsight memory e2e), W6 (local model runtime), W7 (parity fixtures + cutover). Tracker rows: FR-GO-W1, FR-GO-EMBED, FR-GO-MEM.


### v4.5.0-go-rewrite-analysis — Deep Rust→Go feasibility study (2026-09-10)

> **Trigger:** user direction to evaluate replacing the Rust implementation with a Go engine: a lightweight agent-memory MCP server (just 3 tools — import/query/status), easy coding-tool integration, REST + RPC transports, layered storage (index → embedding), query ladder exact → fuzzy → semantic, SQLite default + PostgreSQL/pgvector, local (default) + API-provider embeddings, real writer/reader separation, and a comprehensive markdown analysis as the deliverable.

**Delivered:** `docs/go-rewrite-analysis.md` — full-source feasibility study (5 parallel deep-dive passes over mcp/db/indexer+graph/embeddings+memory/ops-CI plus first-hand verification of every load-bearing claim). Contents: measured inventory (168k LOC across 323 files, 3 tools / 83 verbs / 114 CLI verbs / 176 MB binary / 662 MB self-index), root-caused cons (Datalog translator tax, Cozo single-writer + FFI-abort class #286, per-process freshness/L1 cache races, unwired BLAKE3 content hash, sqlite L2 fuzzy asymmetry, sync-PG + block_in_place, surface sprawl), an honest pros list, a shipped-vs-vision gap table (≈90% of the stated target is already shipped and live-verified), and a Go target architecture: plain-SQL dual store (modernc sqlite WAL + pgx/pgvector), DB-resident freshness watermarks replacing TTL caches, MCP + REST + ConnectRPC from one core, providers-first embeddings with llama.cpp-sidecar default, 7-wave migration plan, risks, and 4 open questions for the user.

**Status:** analysis only — no code changes landed. The Rust line (v0.30.0) stays released and in maintenance; the Go rewrite proceeds on user go/no-go and answers to §9 questions. Open questions: (1) sidecar vs in-process local ONNX, (2) rename `set`/`get` → `import`/`query` with aliases, (3) keep ui-v2 as-is, (4) timeline appetite (weeks core vs full parity).

### v4.4.3-dual-engine-verified — CI pipeline healed + Postgres path fixed + verified on both engines (2026-09-09)

> **Trigger:** user report that CI was failing on GitHub, then a dual-engine (sqlite + Postgres) verification sweep.

**CI pipeline healed (3 stacked semantic-release defects):** #336 idempotent bumps (release-PR merge re-entering create-pr treated already-at-target as a fatal throw); #337 event-race fix (merging any PR fired push+pull_request runs sharing one concurrency group — they cancelled each other; groups now per-event, release mode only for `release/*` head branches); #339 semantic-release now bumps the npm wrapper (auto release PRs pass the parity gate). Verified end-to-end: merge → auto release PR → CI green → merge → tag published automatically. **v0.28.0 (#335) and v0.28.1 (#338) shipped this way.**

**Storage platform:** #326 sqlite is the default and only CI-tested engine — Docker/Postgres triggers removed (Dockerfiles, compose files, docker-* scripts, Makefile docker targets, install.sh docker subcommand); PG service containers dropped from all workflows (also fixed the week-long perf-gate red: the scale harness still asserted the pre-#283 one-tool registry). Postgres remains an explicit `LEANKG_DB_ENGINE=postgres` opt-in and was re-verified live on pgvector/pg18.

**Postgres path fixed:** #342 restored `006_audit_log` to the PG MIGRATIONS array (dropped by the v4.4.0 sweep — fresh PG installs had no audit ledger: recording silently disabled, export/verify failing); #341 temporal_query uses `!regex_matches` (the `not` spelling parsed on sqlite but the PG translator has no top-level `not`); #343 integration suites updated to the 3-tool surface + bounded temporal_query API (they did not compile since #331 — CI runs `--lib` only, so this escaped CI).

**Stale-surface cleanup:** no_legacy_terms guard resized (cozo is the live engine; FORBIDDEN = datadog only), hidden dirs + vendor/ + nested node_modules skipped in its walk, Makefile dead docker targets removed, ui-v2/CLAUDE.md/SKILL.md Docker-era guidance rewritten, 10+ RocksDB comments modernized.

**Dual-engine live verification (same binary):** sqlite — get 7 hits, temporal_query 57,473 (bounded), audit chain 2 entries; PG — temporal_query 32ms/9, get green, audit chain intact (1 entry recorded + verified), migration 006 applies on fresh db; full PG integration suite 49/49 suites, 3,222 tests.

### v4.4.2-harden-and-validate — 8 PRs merged, live-validated (2026-09-08)

### v4.4.2-harden-and-validate — 8 PRs merged, live-validated (2026-09-08)

> **Trigger:** fanout review of the 8 open fix PRs (scouts caught 4 blockers pre-merge), then one-by-one merge with post-merge live validation on the sqlite server.

**Merged (each CI 6/6 green, reviewed):** #298 router L1-first (#290) — identifier queries answer from L1 exact before ANN; #301 embedder+rerank per-process cache (#292) — router latency 14-31s → 2.3s warm; #313 token budget post-truncation accounting (#300); #305 panic hook + durable crash log (#286 diagnostics); #312 sqlite audit ledger with review-blocker fixes (#309); #307 fuzzy ranking — test demotion, exact>substring, specificity (#293/#294) + hydration QN single-quote escaping (cozo 0.7.6 rejects \" in double-quoted strings); #304 vendor excludes (#291) — minified/embed assets skipped at collection; #311 stale-element sweep — incremental sync removes elements for files that dropped out of the collection set; #315 embeddings-feature test build green (1527/0) (#302); #314/#316 bench deltas.

**Live-validated on this repo (sqlite, `:9799`):** 578 files, 10,202 elements, 12,984 vectors (vendor-free); `create_hnsw_index` → rung=exact, real symbol; router latency 6.07s cold → 2.31s warm; audit ledger recording enabled.

**Still open (all closed since):** #308-followup + #309-followup + #300-followup landed in the v4.4.3 window; #302 closed via #315.

### v4.4.1-three-tools-live — live-tested SQLite server + Datalog repairs (2026-09-07, PR #284)

> **Trigger:** live 3-tool SQLite MCP server testing on this repo (index + embed + router queries on `:9799`) surfaced five Datalog/dispatch gaps between the PG-shaped code paths and raw Cozo.

**Fixes (PR #284, `fix/sqlite-l3-hydration`):**

| Bug | Fix |
|-----|-----|
| rmcp dispatch arm still resolved the one-tool envelope — `set`/`get`/`status` refused on stdio while JSON-RPC worked | single `resolve_3tool` resolver on both arms; legacy `leankg_context` envelope kept as back-compat; `action`/`verb` aliases |
| `import_relations` wrapped rows in an extra bracket layer → every import failed `Fixed rule head arity mismatch` | single bracket layer (`?[] <- [rows]`) |
| Cozo `:insert` rejects duplicate keys — full re-embeds replaying existing QNs died | upsert via `:put rel {cols}` (parity with PG `INSERT .. ON CONFLICT`); regression test `import_relations_upserts_duplicate_keys` |
| `fuzzy_find_elements` script had no relation reference (unparseable) + case-sensitive pattern | proper `:= *code_elements{...}` + lowercased pattern |
| short-positional rule application `*rel[col]` invalid on raw Cozo for multi-column relations | attribute form `*rel{col}` (doctor probes, embed counts) |
| L3 ANN hydration (`elements_by_qualified_names` / `find_element_by_key` / `find_element_by_name_col`) was PG-only | Datalog ports on `SqliteBackend` |
| `embed_control` sub-command (`on|off|status`) collided with the routing `action` key — `set {action:"embed"}` silently returned status | routing priority: control capabilities keep their payload `action`; friendly `embed` alias arms the builder |

**Open bugs filed:** #286 (server exit code 1, no panic trace, during concurrent embed+queries — suspected FFI abort), #287 (fuzzy pattern not regex-escaped), #288 (audit remaining short-positional rule applications).

**Live validation (this repo, sqlite):** index 581 files; full embed 9522/9522 vectors (`total_vectors` 9522, storage_engine sqlite); router ladder L1 exact / L2 fuzzy / L3 `hnsw+ontology-traverse` runs end-to-end with graceful below-confidence-floor degradation; ANN distance sanity 0.25 (relevant) vs 0.43 (random).

### v4.4.0-three-tools-dual-backend — 3-tool surface + SQLite dual-backend (2026-09-06)

> **Trigger:** user decision evolving the one-tool envelope into a **3-tool surface** — `set` (import repo / nested dir of repos), `get` (query with multiple layers via the L0–L3 ladder), `status` (health/inventory) — plus **dual-backend storage**: PostgreSQL *and* SQLite (vector-capable), with **SQLite as the session default**.

> **Design (D-2026-09-06-1):** the verb namespace survives as the *action* namespace inside each tool — `set {action}`, `get {action?}` (omitted = NL router), `status`. Legacy verb names remain valid as actions (zero-loss migration). Envelope resolution order is preserved: (tool, action) → effective capability resolved **before** read-only gate / write-lock / RBAC / audit.
>
> **Design (D-2026-09-06-2):** SQLite lands by resurrecting the pre-v0.20 CozoDB layer on the `storage-sqlite` engine (`cozo = 0.7.6`, feature-gated). All 216 Datalog call sites run natively on cozo-sqlite — zero translation — and HNSW vectors come from CozoDB's own `::hnsw` (cosine, dim 384). One SQLite file per project (`<project>/.leankg/leankg.db`) preserves per-project isolation. Selection: `LEANKG_DB_ENGINE=sqlite|postgres`, **default sqlite**; `LEANKG_PG_URL` opts back into PG.

**Product actions this revision:**

| # | ID | Focus | Intent | Status |
|--:|----|-------|--------|--------|
| 1 | `FR-3T-01` | **P0** | Registry: exactly 3 tools (`set`/`get`/`status`); per-tool action namespaces; legacy verbs as actions (aliases) | **IN_PROGRESS** |
| 2 | `FR-3T-02` | **P0** | SQLite backend: cozo-sqlite engine, per-project `.leankg/leankg.db`, HNSW vectors, audit ledger, migrations | **IN_PROGRESS** |
| 3 | `FR-3T-03` | **P0** | Session default: SQLite engaged when `LEANKG_DB_ENGINE=sqlite` or `LEANKG_PG_URL` unset; `leankg migrate`/`index`/serve run on SQLite | **IN_PROGRESS** |
| 4 | `FR-3T-04` | **P1** | Live validation: this repo indexed into SQLite, 3-tool smoke (search/status/router), persistence across restart | **NOT_DONE** |

### v4.3.1-one-tool-envelope — Hard one-tool cutover (2026-09-05)

> **Trigger:** user decision superseding the T3 budget path — hard-delete every registered tool except `leankg_context`; all capabilities ride it as verbs. Envelope = `{verb: "<capability>", ...args}`; omitting `verb` uses the natural-language router. The verb namespace IS the legacy tool namespace (all docs/hints naming a tool remain valid as verb references). Envelope resolution happens **before** read-only gate / write-lock serialization / audit recording, so verb-scoped security decisions cannot be bypassed by hiding a write verb inside a read-named envelope (audit records the effective capability).

**Product actions this revision:**

| # | ID | Focus | Intent | Status |
|--:|----|-------|--------|--------|
| 1 | `FR-ZCP-03` | **P0** | End-state enforced: registry = exactly 1 tool (`leankg_context`); `resolve_envelope` unwraps/hard-refuses; legacy names are gone, not deprecated (catalog error names the verb mechanism) | **DONE** |
| 2 | `FR-ZCP-12` | **P1** | T3 re-scoped: "≤ 12 + full opt-in" replaced by the CI-enforced one-tool invariant (`list_tools().len() == 1` + verb-catalog membership lint); T2 unchanged | folded |

### v4.3.0-one-tool-ladder — Single router + capability degradation ladder + first-run setup contract (2026-09-04)

> **Trigger:** user direction (2026-09-04): "turn LeanKG into 1 tool that fits every scenario — if there are no embedding vectors, use exact or fuzzy search," plus first-run setup requirements (auto init/index/embed choice, simple repo add). Two-scout ground-truth audit (search handlers + DB capabilities): a 4-tier retrieval ladder already exists inside separate tools — exact/regex (`search_code`, `translate.rs` regex/LIKE), ontology keyword (`safe_discover.rs:104-211`), pgvector ANN + rerank + traverse (`retrieval/pipeline.rs:272-293`), graph BFS — but only `semantic_search` degrades silently (`handler.rs:1918-2001`); `kg_semantic_context` hard-errors without vectors (`:3975-4036`); no tool exposes machine-readable capabilities; and the `QueryOrchestrator` (intent parser + hot-path cache, `orchestrator/mod.rs:26-46`) is **built but never registered as an MCP tool** (zero references under `src/mcp`) — FR-ZCP-03 has a seed implementation waiting for registration. Schema has zero FTS primitives (no tsvector/GIN/pg_trgm, `schema.sql`); pgvector supports exact-distance fallback (plain `ORDER BY vec <-> $1`, `translate.rs:2133-2168`).

> **Decision (D-2026-09-04-4):** one tool, many rungs. `leankg_context` (FR-ZCP-03) probes per-project capabilities once per request (< 10 ms: `state.has_any` limit-1 vector probe, `::relations` HNSW check, `index_inventory.total_vectors`) and routes each query down the best rung the data supports: **L3** vectors → ANN + rerank + traverse; **L2** no vectors → FTS/trigram fuzzy + ontology concepts; **L1** no index → exact identifier/regex + suggestions; **L0** cold → guidance + auto-index kick (FR-ZCP-02). Every response carries `retrieval: {rung, reason}` + `freshness`; the ladder never errors — capability loss degrades ranking, not availability. The attach side gets the same treatment (FR-ZCP-13): one auto/manual setup question, `leankg add` for coverage growth.

**Product actions this revision:**

| # | ID | Focus | Intent | Status |
|--:|----|-------|--------|--------|
| 1 | `FR-ZCP-03` | **P0** | Rewritten as the ladder router: capability probe + L0–L3 rungs + `retrieval` provenance block; registers the unregistered `orchestrate` parser | **NOT_DONE** |
| 2 | `FR-ZCP-13` | **P1** | First-run setup contract: one auto/manual question (init + index + embed vs manual) persisted in `.leankg/config.json`; one-command repo registration (Go verb: `leankg index <path>`; the designed Rust name `leankg add` is superseded); embeddings are a preference, never a prerequisite | **NOT_DONE** |
| 3 | `FR-ZCP-05` | folded | Bridge tier spec: `pg_trgm` GIN + `text_pattern_ops` prefixes as the L2 fuzzy baseline before FTS lands | folded |

### v4.2.0-simplicity-first — Measured-simplicity contract for a young product (2026-09-04)

> **Trigger:** three-track research sprint (2026-09-04, three parallel scouts). **(1) Repo friction audit (file:line):** **76/73 MCP tools** exact-count CI-pinned (`src/mcp/tools.rs:1156-1160`, already pruned 87→76) vs the winning 1–2-tool norm (zg = 1 default + 6 full; context7 = 2; serena ≈ 48); **103 CLI verbs** (61 top-level + 42 nested, `src/cli/mod.rs`); **116 distinct `LEANKG_*` env-var names** (88 runtime in `src/`, 28 script-only, 1 docs-only; only ~5 first-run relevant); a **10-step / 8-decision** first-value walkthrough (README Get Started) vs Supabase's published "under 2 minutes"; error copy without remediation (`Unauthorized` — which env sets the token? `server.rs:3372-3374`; `Unknown tool` with no nearest-match hint, `handler.rs:299`); README claims "85+ tools" (README.md:170,179) vs the code-verified 76. **(2) Competitor mechanics (live-fetched URLs):** zg's 1-tool default + try-it tour + docs that match shipped behavior; context7's OAuth one-liner; Desktop Commander's fuzzy-match error feedback; gitleaks' zero-config default rules. **(3) Onboarding playbooks (URLs verified):** Supabase/Convex publish wall-clock TTFV numbers; Stripe's error objects carry `code` + `doc_url` (~200-code catalog); clig.dev: suggest the next command, never dead-end, <100 ms first feedback; Vercel's "zero configuration" is a script-verifiable per-framework claim; Stack Overflow 2025: 46% of developers actively distrust AI-tool accuracy — LeanKG's consumers are verification-hungry agents.

> **Decision (D-2026-09-04-3):** simplicity is a **measured contract, not a vibe** — every simplicity claim must be a number a CI job can verify (tool-count budget, TTFV wall-clock, error-catalog coverage, claim-to-script mapping). Tiered cheap-first: **T1** error/config/claim honesty (docs-and-strings cheap — ship immediately), **T2** published CI-timed TTFV (the number itself wins mindshare — zg publishes none), **T3** CI-pinned default-tool budget riding FR-ZCP-03's router. The audit's *unclaimed* hotspots (env-var surface, error-copy contract, docs split-brain, semantic-path default-off UX) are absorbed here; already-claimed ones stay in their FRs.

**Product actions this revision:**

| # | ID | Focus | Intent | Status |
|--:|----|-------|--------|--------|
| 1 | `FR-ZCP-12` | **P1** | Measured-simplicity contract, three tiers: T1 error catalog (stable code + cause + runnable fix + doc anchor, 100% CI-linted) + single copy-paste config block + claim hygiene; T2 CI-timed published TTFV ≤ 5 min; T3 CI-pinned default-tool budget (≤ 12 default, tier-tagged) riding FR-ZCP-03 | **NOT_DONE** |
| 2 | — | folded | §1.1 zg row extended; §2.6 new problem line (unclaimed friction, quantified); §3.4 AC additions; §4/§5/§6 anchored on audit numbers | folded |

### v4.1.1-omp-embed-ground-truth — OMP memory + zvec-grep embedding audits (2026-09-04)

> **Trigger:** two file:line audits (2026-09-04). **(1) OMP memory backend** — installed packages with full TS source (`@oh-my-pi/pi-coding-agent`, `@oh-my-pi/pi-mnemopi` v18.0.7): `memory.backend` is a **closed 4-value enum** (`off|local|hindsight|mnemopi`, settings-schema.ts:2932-2952, resolve.ts:16-25) with **no pluggable MCP/URL backend**; hindsight is the remote-HTTP precedent (`hindsight.apiUrl` → `POST /v1/default/banks/{bank_id}/memories` + `/recall` + `/reflect`, hindsight/client.ts:274-340). Mnemopi bank = `<basename(cwd)>-<wyhash36(abs cwd)>` ≤64 chars, derived from **cwd only, never git root** (stability contract #2412, mnemopi/config.ts:168-186); scoping `global|per-project|per-project-tagged` (default per-project; tagged = project write bank + [project, shared] recall); retain every N user turns (default 4) on `agent_end` with a `retained_through_user_turn` integer cursor — **not prefix-hash**; recall injected once on first turn as a `<memories>` block in developer instructions (state.ts:472-490, 914-922; injectionTokenLimit 5000). OMP's MCP client answers server-to-client `roots/list` with `file://<cwd>` (mcp/client.ts:59-64) — the standards-based cwd channel. **(2) zvec-grep v0.2.1 (main@d756cc7)**: every model catalog entry carries HF repo + **40-hex commit revision** (catalog.ts); the embedding schema `{provider, model, dimension, metric}` lives in the workspace manifest with a **hard mixed-model guard** (mismatch → `EMBEDDING_SCHEMA_CHANGE_REQUIRES_REBUILD`, service/zvec-grep.ts:1622+); positional chunk ids `sha256(fileId \0 chunkIndex)`; size+mtime fast-path → SHA-256 content-hash diff; per-hit query-time `fresh|possibly_stale`; hourly reconciliation; single-flight per root (JobScheduler + `{pid, hostname, instanceToken}` lease file).


### v4.1.0-portfolio-scale — Ground-truth storage audit + portfolio scale (2026-09-04)

> **Trigger:** the empty-glass → 1 repo → parent-of-3 → parent-of-100 stress test (2026-09-04 session) plus a file:line ground-truth audit of the storage/resolution model. Headline corrections to v4.0.0 assumptions: storage is **already one PG database with schema-per-project** (`leankg_p_<hex(canonical project root)>` via `project_identity_keys_in`, `src/db/backend.rs:2613-2675`; per-connection `search_path` pinning `:904-908`; all 6 migrations run **per schema** with per-schema ledgers, `src/db/pg/migrations.rs:36-57`/`:83-116`; HNSW per schema) — **not** DB-per-project; no one-DB+`project_id` consolidation is needed. The real 100-repo gaps: **no project registry** (project list is implicit — `.leankg` walks + `LEANKG_PROJECT_DIRS`, `src/mcp/server.rs:1062-1116`) and **zero cross-schema query capability** (only `current_schema()`-scoped UNION ALL, `translate.rs:3217-3224`). Further verified corrections: no `X-LeanKG-Project` header exists in code (v4.0.0 §3.1 wrongly listed it); unresolved projects **silently fall back to the server-default schema** (`server.rs:2987-2989`) — wrong-project data with no error; `LEANKG_AUTO_ATTACH` does not exist; `ensure_project_indexed` runs **awaited inline in the request path** (`server.rs:2579-2694` — blocking, errors swallowed, no freshness flag); the HTTP `initialize` handler returns a static result and never reads client params (`server.rs:3542-3552`); the watcher is single-project-per-process (`server.rs:1585-1596`/`:2015-2026`); recall/diary memory is **JSONL files under `<project>/.leankg/`**, not PG (only `knowledge_entries` is per-schema PG).

> **Decision (D-2026-09-04-1):** the repo is the unit of scope; **a portfolio (a directory of repos) is a scope, never a project**. Growth path: empty DB = registry (attach = one catalog INSERT); 1 repo = nearest-marker resolution (keep the `find_leankg_for_path` walk); parent-of-N cwd with no repo marker = **portfolio scope** with T0 manifest inventory (zero eager indexing, per-child freshness); parent-of-100 = hot-set cap + LRU detach-to-cold, one indexer slot, T0/T1/T2 tiers, cross-schema portfolio queries over the registry, federated portfolio memory. Project identity stays **canonical-path-derived**; any future re-key (e.g. git-remote) MUST follow the `schema_candidates_for_path` preferred+legacy adoption pattern (`backend.rs:2528-2540`, `:2928-2948`) — no dual-write, no row migration.

**Product actions this revision:**

| # | ID | Focus | Intent | Status |
|--:|----|-------|--------|--------|
| 1 | `FR-ZCP-11` | **P1** | Embedding correctness ported from zvec-grep: pinned model catalog (commit revision + query/document prefixes), model-stamped vectors + hard rebuild guard, chunker-version coupling, 3-signal change detection, per-file atomic replace + truncation accounting, watcher reconciliation, single-flight indexing | **IN_PROGRESS** — parts 1+2 DONE (#351: pinned revisions + per-collection stamp + embed-path guard; #353: query-side degrade guard in semantic_search + entry-point coverage in run/build_index_parallel; AC amended: stamp mismatch degrades to L2 with reason instead of erroring). 3-signal change detection: chunker_version coupled into content_hash_for (CHUNKER_VERSION folded into every hash — a bump invalidates all hashes → full re-embed; #355). part-2 compile fixes under the embeddings feature: #355) |
| 2 | `FR-ZCP-01` | **P0** | §3.1 HTTP resolution corrected: server-initiated MCP `roots/list` (answers `file://<cwd>`) replaces the dropped `clientInfo.workingDirectory` proposal — no harness sends the latter (OMP initialize params verified) | folded |
| 3 | `FR-ZCP-07` | **P1** | §3.5 rewritten on installed-source ground truth: mnemopi-compatible bank naming/scoping/`retained_through_user_turn` cursor/recall contract + hindsight-shaped HTTP memory API as upstream-evidence artifact | folded |

**v4.1.0's action #3 said "`initialize` must read `workingDirectory`" — superseded:** no harness transmits `workingDirectory` on initialize; the standards-based cwd channel is the server-to-client `roots/list` request.

**Product actions this revision:**

| # | ID | Focus | Intent | Status |
|--:|----|-------|--------|--------|
| 1 | `FR-ZCP-09` | **P1** | Project registry + portfolio scope (T0 manifest inventory, per-child freshness) + cross-schema portfolio queries + federated portfolio memory; one indexer slot, hot-set cap, LRU detach-to-cold | **NOT_DONE** |
| 2 | `FR-ZCP-10` | **P2** | Per-schema migration fleet reconciliation + `doctor --deep` drift check across all project schemas | **NOT_DONE** |
| 3 | — | correction | §2/§3.1/§3.2/§4 rewritten on verified file:line ground truth (escape hatch = `?project=` only; silent fallback killed in FR-ZCP-02; background-only indexing; `initialize` must read `workingDirectory`) | folded |

**Portfolio stages this revision answers:**

| Stage | Behavior |
|---|---|
| Empty DB | Registry, not an error: first connection with auto-attach inserts one catalog row keyed by canonical project root, `freshness: cold`, serves empty results, background index |
| 1 repo | Nearest repo marker (`.leankg`/`.git`) wins; existing pipeline unchanged |
| Parent of 3 | cwd has no repo marker → portfolio scope: depth-limited manifest scan (seconds, no tree-sitter); cross-repo questions answered from manifests + `service_calls` + env configs; full graph per child only on first touching query |
| Parent of 100 | Never eager-index: attach = one row; hot-set cap (~8 fully-indexed children) + LRU detach-to-cold (archive, never destroy); single indexer slot; ambiguous portfolio queries degrade to candidate repos + per-child freshness, never block |

### v4.0.0-zero-config-projects — Unified doc set + zero-config project resolution (2026-09-03)

> **Trigger:** Two 2026-09-03 sources: the zvec-grep audit (search-layer discipline: 1 default tool, freshness contract, one-command install) and the OMP memory-integration draft (LeanKG wired into OMP via MCP; per-project `?project=` routing is the top ergonomic failure). Cross-checked against the mnemopi / Mnemosyne memory backend (oh-my-pi): **banks derived automatically from the working directory** — `per-project` scoping derives a project bank from the cwd basename + stable hash of the absolute path; `per-project-tagged` adds a shared global bank. No URL parameters, no path pinning, no init step in the agent's workflow.

> **Decision (D-2026-09-03-1):** Kill the explicit `?project=` contract. LeanKG resolves the project **from the request context automatically** — exactly how mnemopi derives banks and how zg accepts a bare workspace `root`. The agent never passes a project path; the server maps connection → project via (1) the OMP/OpenCode harness cwd (stdio: process cwd; HTTP: registered harness sessions), (2) a client-declared working directory on the MCP `initialize` handshake, (3) first-touch auto-attach of the nearest `.leankg`/repo root with **lazy indexing** on first query, (4) explicit URL `?project=` retained only as an escape hatch for remote/multi-tenant deployments.

**Product actions this revision:**

| # | ID | Focus | Intent | Status |
|--:|----|-------|--------|--------|
| 1 | `FR-ZCP-01` | **P0** | Contextual project resolution: connection→project mapping (cwd / initialize workingDirectory / registered session), zero URL params | **NOT_DONE** |
| 2 | `FR-ZCP-02` | **P0** | Lazy auto-attach + auto-index: first query in an unindexed repo attaches and indexes in background; queries serve stale-or-empty with freshness flag instead of failing "not initialized" | **NOT_DONE** |
| 3 | `FR-ZCP-03` | **P0** | Default toolset: one intent-expressing router tool; full catalog behind `full` opt-in (merges `FR-ZG-01`) | **NOT_DONE** |
| 4 | `FR-ZCP-04` | **P1** | `leankg install --target` agent wiring incl. URL **without** `?project=` (merges `FR-ZG-04`) | **DONE** (opencode + omp writers, projectless URL contract — no ?project= by default; --register-cwd hook; six-client integration suite) |
| 5 | `FR-ZCP-05` | **P1** | Postgres FTS ranking + RRF fusion (merges `FR-ZG-02`) | **NOT_DONE** |
| 6 | `FR-ZCP-06` | **P1** | Freshness contract in every index-backed response (merges `FR-ZG-03`) | **DONE** (#347) |
| 7 | `FR-ZCP-07` | **P1** | OMP memory-backend adjacency: recall/retain MCP surface (`session_retain`, auto-recall injection) so LeanKG can act as harness memory alongside code-graph memory (extends `FR-SMA-04`) | **IN_PROGRESS** — slice 1 DONE (#357: mnemopi-compatible bank naming via wyhash36 + canonicalize, scoping matrix, session_retain/session_recall with retained_through_user_turn cursor, memory_get/update/forget/invalidate mirrors, file-backed JSONL banks; outstanding: hindsight-shaped HTTP API, OMP end-to-end injection AC) |
| 8 | `FR-ZCP-08` | **P2** | Cross-tool harness hardening (merges `FR-ZG-05`) | **DONE** (pinned 40-hex corpus SHAs + repos.lock.yaml, prompt_version + prompt SHA-256 per row, >=3-trials gate, judge-blind 0-6 rubric scorer `score.py` with shuffled labels, zg pitfalls checklist computed in the report: leakage/like-for-like/stochasticity/tool-access smoke) |

> **Doc restructure this revision:** all prior docs (66 entries: analyses, reports, plans, PRD v3.8.x history, design/ERD, benchmarks) moved out of the live docs (the archive was removed later). This document is the **one** comprehension document; [`docs/prd-task-tracker.md`](prd-task-tracker.md) is the **one** tracker (done / in-progress / todo). Section numbering below is fresh and self-contained.

---

## 1. Mission

**Stop Burning Tokens. Start Coding Lean.** LeanKG is the **persistent code-graph + org-memory substrate** for AI coding agents: semantic search + structural graph (impact, traceability, incidents) + session memory, exposed over MCP — with **zero configuration at the point of use**: an agent opens a repository and the memory is simply there.

**Positioning (2026-09-03, harness-era):** do not compete with harness-native Glob/Grep/LSP on raw search; zg (1.4k★) validates that flat hybrid retrieval is becoming commoditized. LeanKG's durable moat is the graph and the memory: impact radius, FR→workflow→code traceability, incidents, env conflicts, service graphs, cross-session lessons. Steal competitors' *discipline* (surface minimalism, freshness honesty, eval rigor, zero-config attach), not their *product*.

### 1.1 What we steal, and from whom

| Source | What they teach | LeanKG adoption |
|---|---|---|
| [zvec-grep](https://github.com/zvec-ai/zvec-grep) | One default MCP tool with intent-expressing params; `fresh`/`possibly_stale` on every response; `zg install --target`; `root`-based workspace addressing; every error carries a stable code + doc URL + runnable fix; try-it-yourself tour and a short numbered CLI (8 commands) whose docs verifiably match shipped behavior | `FR-ZCP-03..06`, `FR-ZCP-08`, `FR-ZCP-12` |
| [OMP mnemopi + Hindsight backends](https://github.com/can1357/oh-my-pi) (installed-source audit, 2026-09-04) | Closed `memory.backend` enum (`off\|local\|hindsight\|mnemopi`, no pluggable MCP backend); hindsight = remote HTTP banks (`POST /banks/{id}/memories` + `/recall`, `hindsight.apiUrl`); mnemopi banks = `<basename(cwd)>-<wyhash36(cwd)>` ≤64 chars, **cwd only, never git root** (stability contract #2412); 3-mode scoping (`per-project` default; tagged = project write bank + [project, shared] recall); retain every N user turns (default 4) with a `retained_through_user_turn` cursor — **not prefix-hash**; recall injected once on first turn as a `<memories>` block (injectionTokenLimit 5000); OMP's MCP client answers `roots/list` with `file://<cwd>` | `FR-ZCP-01` (roots/list channel), `FR-ZCP-07` (bank/scoping/cursor/injection contract) |
| Harness-native primitives | Glob/Grep/LSP win raw search; don't fight them | positioning §1 |

### 1.2 Explicit non-goals

- Competing on raw file-chunk search speed with harness-native tools or zg.
- Becoming a chat-persona memory (Mem0/Tencent style); code-graph memory + org memory only.
- Forking OMP's closed `memory.backend` enum — integration is via MCP, never a fork (OMP draft §3).
- Multimodal/PDF/image ingest; managed-rg reimplementation; desktop GUI.

---

## 2. Problem Statement

1. **Context blindness** — agents re-read the same files every session; no memory of impact radius, traceability, or prior insights.
2. **Configuration friction (this revision's P0)** — LeanKG today requires the agent (or its config) to pass an explicit `?project=` path that must match an **initialized** index (`src/mcp/server.rs:636` `resolve_project_db_path`; `find_leankg_for_path` at `:588`). Mismatch → "not initialized" → the agent gives up and greps. Every harness integration draft spends its hardest section on this. mnemopi and zg both demonstrate the alternative: **the working directory is the identity.** Ground truth (2026-09-04 audit) makes it worse: an unrecognized project does **not** fail — it **silently falls back to the server-default schema** (`server.rs:2987-2989`), serving wrong-project data with no error; `LEANKG_AUTO_ATTACH` does not exist, so a repo without `.leankg` is never attached; and resolution re-walks the filesystem on every request with no connection cache.
3. **First-use latency** — `leankg index ./src` takes minutes on large repos; requiring it before first query is a dead-end for lazy adoption.
4. **Tool sprawl** — ~76 MCP tools inflate agent triage; v3.8.5 live audit found 50% failing.
5. **No freshness honesty** — responses carry no staleness signal; agents cannot distinguish current from drifted data.
6. **Simplicity debt beyond config (this revision)** — what the friction audit quantified: **76/73 MCP tools** (exact-count CI-pinned, `src/mcp/tools.rs:1156-1160`) vs the 1–2-tool norm (zg=1, context7=2); **103 CLI verbs**; **116 `LEANKG_*` env-var names** with only ~5 first-run relevant; a 10-step/8-decision first-value path vs Supabase's published "under 2 minutes"; error copy that fails "what went wrong + how do I fix it" (`Unauthorized` `server.rs:3372-3374`; `Unknown tool` `handler.rs:299`); README claims ("85+ tools") diverging from the code-verified count. FR-ZCP-12 turns these into measured contracts.

---

## 3. Functional Requirements

### 3.1 Zero-Config Project Resolution (FR-ZCP-01/02/13) — **P0, this revision's core**

**Narrative.** Like mnemopi's banks and zg's `root`: the project is derived from context, never typed by the user. The connection IS the scope.

**FR-ZCP-01 — Contextual project resolution (Must Have, P0)**

> **Decision 2026-11-18: clause 2 (HTTP `roots/list`, step 2 below) is DROPPED.** The HTTP handler is stateless and `roots/list` is deprecated as of protocol 2026-07-28. A projectless HTTP call to a multi-project server is refused with `LEANKG_ERROR_MISSING_PARAM` and the client sends `project` as a tool argument. Clause 1 (stdio process cwd) stands; clause 3 (cwd-to-project registration table) is still open. Full rationale: `docs/mcp-multi-project-scoping.md` section 4.

- Resolution order (first match wins):
  0. **Nearest repo marker wins**: walk up from the request cwd to the nearest `.leankg`/repo root (existing `find_leankg_for_path`, `server.rs:588-605`); that root IS the project. A cwd **outside** any repo marker (a container/workspace parent) resolves to the **portfolio scope**, never to a project (FR-ZCP-09).
  1. **stdio MCP**: process cwd → clause 0.
  2. **HTTP MCP**: harness-registered session mapping (see below) → server-initiated **`roots/list`** (standard MCP server-to-client request — OMP's client answers `file://<cwd>`, `pi-coding-agent/src/mcp/client.ts:59-64` and `manager.ts:#getRoots`; OpenCode does the same; LeanKG MUST ask once at initialize and re-ask on cwd-change capability) → legacy `?project=` (compat, deprecated) → loopback client IP + recent attach table. ~~clientInfo.workingDirectory~~ — **dropped in v4.1.1**: no harness sends it (OMP's initialize params carry only `protocolVersion`/`capabilities`/`clientInfo.name`, client.ts:99-105); `roots/list` is the standards-based equivalent.
- Project identity = **canonical project root** (existing `project_identity_keys_in`, `src/db/backend.rs:2613-2675`; schema `leankg_p_<hex>`, `:2543-2560`) — never a raw cwd hash, so opening a repo from any subdirectory, or after opening its parent portfolio, reuses the same schema. A future re-key (e.g. git-remote identity) MUST use the `schema_candidates_for_path` preferred+legacy adoption pattern (`:2528-2540`, `:2928-2948`) — no dual-write, no row migration.
- Harness session mapping: server keeps a registration table (`cwd → project`) populated by (a) `leankg install --target` writing per-repo MCP config that includes a one-time `register` call, or (b) OMP/OpenCode `session_start` hook calling `leankg_register(cwd)`. **The user never edits URLs.**
- Resolution is **cached per connection** (today there is none — every request re-walks the FS, `:637-661`); invalidation on cwd-change notification (stdio) or re-initialize.
- AC: a fresh agent session with zero config in a new repo gets correct KG answers for that repo; a second repo in the same server gets its own scope; a repo opened after its parent portfolio was opened reuses the existing schema (no re-index); no URL editing anywhere in the flow.

**FR-ZCP-02 — Lazy auto-attach + background first index (Must Have, P0)**

- First query against an unindexed repo: attach immediately (= one registry row once FR-ZCP-09 lands; today a de-facto `.leankg` init), answer from what exists (empty/stale + `freshness: cold`), and kick off **background** indexing (existing watcher + incremental indexer; see FR-ZCP-06).
- **Kill the silent fallback**: an unresolved project MUST error with "unknown project" (or auto-attach per `LEANKG_AUTO_ATTACH`), never route to the server-default schema (`server.rs:2987-2989` does this today — wrong-project data, no error).
- **Never block a query on indexing**: today `ensure_project_indexed` runs awaited inline in the request (`server.rs:2579-2694`, errors swallowed, no flag); move it fully background and surface state via `freshness`.
- Never fail a query with "not initialized" — degrade gracefully (`freshness: cold|possibly_stale|fresh`) and serve zero-verbosity results rather than errors.
- Indexing status surfaces via `mcp_status` and the router tool's preamble (no polling tool needed by default).
- Respect `LEANKG_AUTO_ATTACH=0` opt-out (indexing nothing by default in read-only/shared deployments); default ON for local single-user. This flag does not exist yet — it is introduced by this FR.
- Watcher lifecycle: the watcher is single-project-per-process today (`server.rs:1585-1596`/`:2015-2026`); multi-project attach requires per-project watcher tasks bounded by the same one-indexer-slot budget as FR-ZCP-09.
- AC: `rm -rf .leankg && query "where is auth handled?"` → immediate non-error response + background index completes within existing SLA; second query hits the graph; a query naming a never-seen repo never returns another repo's data.

**FR-ZCP-13 — First-run setup contract (Should Have, P1; registration verb `leankg add` superseded by `leankg index` in the Go engine)**

- **One question, asked once.** The first time a user touches a repo with no `.leankg` config (install wizard, first `leankg` CLI call, or the router's L0 response), LeanKG asks exactly one question: **auto or manual?** Auto = init + index + embed (catalog default model) proceed unattended (index/embed always background); manual = `init` only, with `index`/`embed` as explicit commands. The choice persists in `.leankg/config.json` (`{"setup": "auto"|"manual", "embed": bool}`) and governs every later attach; `--auto`/`--manual` flags and `LEANKG_SETUP_MODE` override per invocation for scripts/CI. No silent re-prompting; `leankg setup --reset` re-asks. Behaviour today: only `leankg index` reads the stored choice, so it switches nothing off; `serve` auto-index is switched off by the `mcp.*` settings and `LEANKG_SKIP_FRESHNESS_CHECK`.
- **Embeddings are a preference, not a prerequisite.** Choosing auto-with-embed on a non-`--features` build (or a machine without the model cache) stores the preference and serves L2/L1 results (the ladder, FR-ZCP-03) while `embed` is pending or unavailable — the answer changes what is *eventually* indexed, never whether queries work.
- **Registration verb (Go engine: `leankg index <path>`; the designed-but-unbuilt Rust name `leankg add <path> [--embed]` is superseded)** — the one-command way to grow coverage: registers the repo (registry row once FR-ZCP-09 lands; store creation today), applies the persisted setup choice (or the flag), returns immediately with status-shaped per-project output. `leankg index .` inside a portfolio parent registers children without indexing them (T0 manifests, FR-ZCP-09). `leankg status` lists everything added with freshness + rung.
- **Zero dead ends**: `install --target` (FR-ZCP-04) prints the `add`/`index` commands in its output; the L0 router response names the exact next command; error strings carry runnable fixes (FR-ZCP-12 T1).
- AC: fresh machine + fresh repo → one auto/manual answer → queries work during indexing (`freshness: cold`, L0/L1) → embeddings arrive later with no further user action; `leankg index ../other-repo` from an indexed repo returns < 2 s and other-repo appears in `leankg status` with its own schema; `serve` auto-index is switched off by the `mcp.*` settings and `LEANKG_SKIP_FRESHNESS_CHECK`, not by manual mode.

### 3.2 Default Toolset (FR-ZCP-03) — **P0**

- One default tool (`leankg_context` — router) whose parameters express intent (`semantic`, `lexical`, `impact`, `graph`, `files`). The router classifies intent **itself** — the existing `QueryOrchestrator` (`src/orchestrator/mod.rs:26-110`, never wired to MCP) covers only 5 file-centric intents (context/impact/dependencies/search/doc) and is demoted to one rung's executor, not the ladder's brain.
- Portfolio-aware (rides FR-ZCP-09): a query resolved to portfolio scope routes to a child when unambiguous, else answers from T0 manifests with per-child freshness — the router is the single surface for both project and portfolio answers.
- **Capability probe + degradation ladder (router = the ladder executor):** the rungs already exist as per-tool honest hints — `embeddings_index_available` gating (`handler.rs:4417-4421`, applied `:1934-1935`), `vectors_missing_hint` pointing at `search_code` (`:4800-4811`), low-confidence empty-page fallback with `rejected_reason` (`:4866-4886`) — but no single tool executes them server-side. The router consolidates them: it probes per-project capabilities in < 10 ms (`state.has_any` limit-1 probe `src/embeddings/state.rs:373-381`; HNSW presence via `::relations` `src/db/pg/translate.rs:3209-3227`; `index_inventory.total_vectors`) and runs the best rung the data supports:
  - **L3 — vector rung** (vectors present): pgvector ANN (`ORDER BY vec <-> $1`) + cross-encoder rerank + BFS traversal — today's `semantic_search` dual path.
  - **L2 — keyword rung** (no vectors): FTS + trigram/prefix fuzzy (FR-ZCP-05 bridge tier) fused with ontology concepts (`safe_discover.rs:104-211`) — never a bare `ILIKE` dead end.
  - **L1 — exact rung** (no/cold index): exact identifier + regex over existing graph remnants + nearest-match suggestions.
  - **L0 — cold rung** (nothing indexed): guidance + background index kick (FR-ZCP-02), `freshness: cold`, non-error.
  - Every response carries `retrieval: {rung, reason}` beside the `freshness` flag (FR-ZCP-06); capability loss downgrades **ranking, never availability** — the `kg_semantic_context` hard error today (`handler.rs:3975-4036`) is the pattern to delete.
- **Single source of recommendations:** tool-hint copy moves into the router — today `safe_discover.rs:105-113` still recommends the **pruned** `find_function`/`query_file` (claim rot exactly of the kind FR-ZCP-12 T1 lints), and `search_code`'s stale `recommended_tools` copy duplicates fallback logic. After FR-ZCP-03, exactly one component owns "what to try next"; every other tool references it.
- **Hard one-tool envelope (v4.3.1 end-state, DONE):** the registry exposes exactly one tool; every capability rides `{verb}` (legacy tool names are the verb namespace — existing hints stay valid); envelope unwrapped before the read-only gate, write-lock, and audit; unknown tool/verb hard-refuses with a catalog error naming the verb mechanism.
- AC: fresh-session probes resolve via the router with ≤1 tool call for intent + ≤1 follow-up for detail.
- AC (ladder): deleting a project's vectors and re-asking the same query returns L2-ranked results with `retrieval: {rung: "keyword"}` — never an error; with no index at all the response is L0 guidance + a started background index, still non-error.

### 3.3 Search Discipline (FR-ZCP-05/06) — **P1**

**FR-ZCP-05 — Postgres FTS + RRF fusion (Should Have, P1)**

- `tsvector` + GIN on `code_elements(name, qualified_name)` + `knowledge_entries(title, content)`; `websearch_to_tsquery`; RRF-fused with vector scores in `semantic_search`'s dual path (single parameterized `k`); substring/`ILIKE` only as exact escape hatch.
- **Bridge tier (no FTS required)**: `pg_trgm` GIN on `code_elements(name, qualified_name)` + b-tree `text_pattern_ops` prefixes give L2 fuzzy/prefix matching before FTS ships; trigram similarity powers "did you mean" suggestions; `websearch_to_tsquery` upgrades L2 to ranked FTS when FR-ZCP-05 lands — the ladder (FR-ZCP-03) targets the best tier available per schema.
- AC: lexical anchor queries rank real identifiers above noise; no F1 regression on the cross-tool suite.

**FR-ZCP-06 — Freshness contract (Should Have, P1)**

- Every index-backed response carries `freshness: fresh|possibly_stale|cold`; `cold` = attached but not yet indexed (FR-ZCP-02 state).
- Background reconciliation (watcher-maintained; burst-limit fix already in `src/mcp/watcher.rs`) flips the flag; **heavy work never shares the request transaction** (lesson of the pre-PG v3.8.4 LOCK-poison incident).
- AC: forced drift → next response says `possibly_stale` and self-heals without blocking the query.

### 3.4 Agent Onboarding (FR-ZCP-04) — **P1**

**Narrative.** Onboarding is one command per harness, writing that harness's own config format, with **no project path in the emitted URL** — FR-ZCP-01's contextual resolution (stdio process cwd; HTTP `roots/list`) makes `?project=` unnecessary in the happy path, and shipping it by default is the dead-end this FR exists to kill. Implementation extends the existing `connect` writers (`src/connect/`) with the two missing targets; `install --target` is the global-config surface, `connect <client>` stays as its alias.

**Command.** `leankg install --target claude-code|cursor|codex|gemini|opencode|omp [--http --url URL] [--project PATH] [--register-cwd]` (Go flags; the Rust `--remote`/`--remove` do not exist)

**Per-target config writers** (entry name `leankg`; merge-or-replace that key only, atomic tmp+rename write, never clobber siblings; parse errors abort with the file path — existing `connect` semantics):

| Target | File | Entry shape | Status |
|--------|------|-------------|--------|
| `claude-code` | `~/.claude.json` | `mcpServers.leankg` — stdio `{command,args}` (no `type` key); http `{type:"http",url}` | exists |
| `cursor` | `~/.cursor/mcp.json` | `mcpServers.leankg` — `{command,args}` | exists |
| `codex` | `~/.codex/config.toml` | `[mcp_servers.leankg]` table via `toml_edit` (comments/order preserved) | exists |
| `gemini` | `~/.gemini/settings.json` | `mcpServers.leankg` | exists |
| `opencode` | `~/.config/opencode/opencode.json` | `mcp.leankg` — `{type:"local",command:[…],enabled:true}` / `{type:"remote",url,enabled:true}` | **new writer** |
| `omp` | `~/.omp/agent/mcp.json` | `mcpServers.leankg` — `{type:"stdio",command,args,enabled:true}` / `{type:"http",url,enabled:true}` | **new writer** |

**URL contract.** Default stdio entry: `<current exe> serve --stdio` — **no `--project` flag** (server resolves from process cwd, FR-ZCP-01 clause 1). `--http --url URL` emits the bare URL (e.g. `http://localhost:9699/mcp`) — no `?project=` suffix (server-initiated `roots/list` resolution; the Go `--remote` and `--docker` flags do not exist — Docker was a Rust-line exception with a container-mount table, and the Go engine has no Docker mode). `--project PATH` remains the explicit escape hatch and is the only way a `--project` flag gets emitted.

**`--register-cwd`.** Writes an async Claude Code SessionStart hook with matcher `startup|resume`, running `<exe> index --hook "$CLAUDE_PROJECT_DIR"` (exe resolved via `CurrentCommand()`; the variable quoted for the shell). Re-running install replaces a previously generated `index "$CLAUDE_PROJECT_DIR"` entry instead of adding a second one. Real effect: attaches-and-indexes the project (`index` creates-or-updates that project's store, incremental after the first run; `--hook` gates it: no-op only when the HEAD tree exceeds `LEANKG_HOOK_MAX_FILES` (the manual `leankg index <dir>` is printed instead) or another index of the store is running; a directory without its own `.git` or with no commits is scanned from the filesystem as usual; hook embedding only attaches to an already running local provider and skips when more than `LEANKG_HOOK_MAX_EMBED` (default 500) elements need vectors, printing the manual `leankg index <dir>` instead). The Rust-era `leankg add` verb has no Go case. It does **not** write a cwd→project table: the persistent session-registration table is FR-ZCP-01 clause 3, explicitly out of scope here. Clients with no hook mechanism get a printed note naming the manual command (zero dead ends).

**Zero dead ends.** `install` output always prints the next step: if the cwd project is unindexed, print `leankg index <cwd>`; always print "restart the client". The `import` tool's repo action is the tool-form of the same registration.

**Env hygiene (FR-ZCP-12 T1).** The `LEANKG_*` inventory is documented in one table, generated from source and CI-pinned — the table itself is the single source of truth for the count (a hand-typed total here would be exactly the unverifiable claim this AC polices; the last manual figure, "116 = 88+28+1", summed to 117 and matched no derivation). The happy path requires **zero** env vars beyond the one hard prerequisite (`LEANKG_PG_URL`). Every "zero-config"/"no-setup" sentence in README/docs names the script or CI job that executes it literally.

**Config-block parity.** `install`/`connect` emit **exactly one JSON (or TOML) block** per client (the Rust `mcp_install` verb is not in the Go toolset), byte-identical to the docs snippet — snapshot-tested per target.

- AC: fresh clone → `leankg install --target omp` → open omp in a repo → tools work, correct project, zero manual URL edits; no emitted config contains `?project=` outside the documented Docker exception; re-run is idempotent (entry replaced, siblings byte-identical); `--remove` deletes only the `leankg` key; snapshot tests pin each target's exact block.

### 3.5 Memory-Backend Adjacency (FR-ZCP-07) — **P1**

LeanKG as harness memory **via MCP** (no fork of OMP's closed `memory.backend` enum — verified v4.1.1: the enum `off|local|hindsight|mnemopi` is a closed switch, `pi-coding-agent/src/memory-backend/resolve.ts:16-25`, with no URL/adapter setting). Dual integration target:

1. **Mimic the mnemopi MCP surface** so LeanKG can stand in for `mnemopi mcp` (stdio, 22 tools, per-request `bank` arg falling back to `MNEMOPI_MCP_BANK`, `pi-mnemopi/src/mcp-tools.ts:284-395, 425-427`). LeanKG already serves MCP over HTTP; it exposes a compatible subset and honors the same conventions:
   - **Bank naming**: `sanitize(basename(cwd)) + "-" + wyhash36(abs cwd)`, ≤64 chars, `[A-Za-z0-9_-]` (`mnemopi/config.ts:176-186, 253-263`) — **derived from cwd only, never the git root** (upstream bug #2412: git-root resolution fragmented banks when a `.git` appears/disappears). LeanKG's canonical-root project identity (FR-ZCP-01) is the stable superset; the bank alias is computed for compatibility.
   - **Scoping matrix** (`computeMnemopiBankScope`, `mnemopi/config.ts:128-161`): `global` (write+read shared) / `per-project` default (write+read project) / `per-project-tagged` (write project, read [project, shared] merged + deduped). Cross-project recall is never implicit. Store `cwd` in memory metadata — it is load-bearing for OMP's legacy-bank rescue scan.
   - **Retain contract**: incremental transcript text in `[role: user]\n…\n[user:end]` framing (only user/assistant plain-text turns), one row per batch with `source="coding-agent-transcript"`, importance 0.65, metadata `{session_id, source_id: "<sessionId>-<ms>", message_count, retained_through_user_turn, cwd}` — LeanKG MUST persist and honor the **`retained_through_user_turn` integer cursor** (idempotency: re-retain with the same cursor is a no-op; sessions resume without re-retaining). Retain cadence belongs to the harness (default every 4 user turns on `agent_end`); LeanKG never re-frames or re-chunks what it is told to retain.
   - **Recall/injection contract**: ranked `{id, content, source, timestamp, score}` list — OMP renders it as the `<memories>` block appended to developer instructions on the first turn, capped by `recallLimit` (8) and `injectionTokenLimit` (5000 tokens), query composed from the prompt + last 3 turns truncated to 4000 chars (`mnemopi/state.ts:472-490, 914-922`). LeanKG's `session_retain` (FR-SMA-04) + `get_overview_context(recall=true)` + ranked-lesson read path (FR-SMA-01..03) are the implementation; the AC below is the mnemopi-parity gate.
   - **Redaction**: memory written before write-side redaction is masked on read (`Snapshot`, `View`, `Search`, recall) and in the index rebuilt on open (`indexVersion` 3); files on disk are not rewritten. A `str_replace` whose `old_str` includes a redacted span will not match the raw file.
   - Tool names LeanKG exposes for stand-in use: `session_retain`, `session_recall` (mnemopi-shaped args: `query`, `limit`, `bank`), plus id-stable `memory_get`/`memory_update`/`memory_forget`/`memory_invalidate` mirrors of `mnemopi_get/update/forget/invalidate`.
2. **Hindsight-shaped HTTP memory API** (evidence base for an upstream OMP proposal): hindsight proves the harness can use a **remote HTTP memory** (`hindsight.apiUrl` → `POST /v1/default/banks/{bank_id}/memories` + `/memories/recall` + `/reflect`, `hindsight/client.ts:274-340`; real `project:<name>` retain/recall tags in `per-project-tagged`, `hindsight/bank.ts:30, 95-103`). LeanKG exposes `POST /api/v1/memory/{bank}/retain|recall|reflect` on its existing axum server with mnemopi-identical payload semantics; with that artifact, propose upstream `memory.backend: "mcp"` + URL setting (the `MemoryBackend` interface is already backend-agnostic and non-throwing, `memory-backend/types.ts:80-166`) — upstream PR, not a fork (§1.2 non-goal). **SHIPPED 2026-09-14 (#414):** `leankg serve --hindsight-compat` mounts the client's byte-exact wire (`PUT /v1/default/banks/{bank}`; `.../memories` accepting `items[]` with `content/timestamp/context/metadata/document_id/tags`; `.../memories/recall` → `{results:[{text,…}]}`; `.../reflect` → `{text}` digest), so native memory points at LeanKG **without the upstream PR**: `memory.backend="hindsight"` + `hindsight.apiUrl` + `mentalModelsEnabled=false`. Retain bypasses the user-turn cursor via `memory.RetainRaw` (the hindsight wire has no cursor — `Retain(…,0)` would silently drop every write after the first); tags round-trip through entry metadata with `all`/`any` filtering; `update_mode:"replace"` is treated as append. Verified live against the shipped omp client call shapes.

**Service surface (v4.13.0, FR-ZCP-14).** The compat mount is a *service* only once it is readable and gated, not just writable. `GET /v1/default/banks/{bank}/stats` answers `{bank, entries, bytes, banks, last_retain, root}` (its absence made the client print "server unreachable" for a healthy server); `GET .../memories?offset=&limit=` lists newest-first with the unpaged `total`; `GET .../memories/{id}` resolves the wire id then the client's `document_id` and **404s** on an unknown id — a read-before-edit seam that answers 200-with-nothing is worse than no seam. Rows render through the same builder recall uses, so a read and a recall of one row are byte-identical. `serve --memory-global` hosts the bank root in `~/.leankg/memory`, making one process the memory service for several projects (opt-in: moving the root on a live deployment leaves its banks behind). Both memory prefixes now sit inside `auth`'s write gate — the compat alias previously let a Viewer retain what Contributor was required to write natively — with the last-segment rule keyed on the method, since `GET …/memories` (list) shares that path with `POST …/memories` (retain). `ponytail:` the read surface re-scans the bank JSONL per call, the same unindexed ceiling recall has (K7); past ~10⁴ rows/bank both want the FTS/L3 tier, not a per-route cache.

- AC (mnemopi parity): an OMP session configured with LeanKG's memory endpoint retains at the same cadence boundaries and recalls the lesson on the next session's first turn inside a `<memories>`-equivalent envelope, with the turn cursor preventing duplicate retention after resume; deleting the project bank never leaves the harness's cursor claiming rows that no longer exist (cursor + rows agree).
- AC (regression): retain → new session → recall injects the lesson. **Met** — the retain half by `memory.RecallFiltered` + the bank path (#479 broke the newer-row tie), the lesson half by `session.Lessons` + `command=lessons` (v4.15-lessons-readable; before that a lesson was write-only, measurable as `count:0` from every read surface). Re-verified live on the 298-project self-host 2026-10-11.

### 3.6 Benchmark Rigor (FR-ZCP-08) — **P2**

- Harden `benchmarks/cross_tool/` (existing 7-repo WITH/WITHOUT harness): pinned repo SHAs + prompt versions, ≥3 trials/arm with variance, judge-blind scorer; adopt the zg pitfalls checklist (leakage / like-for-like / stochasticity / tool-access smoke).

### 3.7 Portfolio Scale (FR-ZCP-09/10) — **P1/P2, org-scale moat**

**Narrative.** The empty glass → 1 repo → parent of 3 → parent of 100 progression (2026-09-04 stress test). Storage is already one PG database with schema-per-project — the missing pieces are a registry, a portfolio scope, and cross-schema reads.

**FR-ZCP-09 — Project registry + portfolio scope + cross-schema queries (Should Have, P1)**

- **Registry table** (`public.leankg_projects`): one row per attached project (canonical root, schema name, freshness tier, last-indexed, indexer state). Attach = INSERT; detach = archive. Today the project list is implicit (`.leankg` walks + `LEANKG_PROJECT_DIRS`, `server.rs:1062-1116`) — the registry becomes the project SoT.
- **Portfolio scope**: a cwd with no repo marker resolves to the portfolio, never a project. Portfolio behavior: depth-limited manifest scan (T0 — seconds, no tree-sitter), per-child freshness from the registry, cross-repo questions answered from manifests + `service_calls` + env configs. Zero eager indexing of children; a full index is strictly earned by the first touching query.
- **Index tiers**: T0 manifest inventory / T1 declarations-only shallow graph / T2 full graph + embeddings. Budget: **one background indexer slot** (same bounded-jobs discipline as the repo build rules), queue ordered by recency; hot-set cap (~8 fully-indexed children) with **LRU detach-to-cold** — detach archives graph data and keeps the registry row; an earned index is never silently destroyed.
- **Cross-schema portfolio queries**: schema-qualified UNION ALL / dynamic SQL over the registry on a catalog connection (no cross-schema capability exists today — only `current_schema()`-scoped UNION ALL, `translate.rs:3217-3224`). Cap fan-out (`max_repos_per_query`); ambiguous portfolio queries degrade to candidate repos + per-child freshness, never block.
- **Memory federation**: per-repo recall/diary banks (JSONL files under each `<project>/.leankg/` — file-based, verified) + one portfolio bank; recall merges both, writes never mix scopes (mirrors mnemopi `per-project-tagged`; folds in FR-SMA-05's git-common-dir worktree sharing).
- **Search-path hardening**: unqualified tables currently fall through to `public` (cross-tenant leak vector if DDL is ever shared); portfolio/catalog connections must qualify schemas explicitly.

- AC: attach 100 repos → registry has 100 rows, zero indexing started; one touching query indexes exactly one child in the background; a portfolio query returns candidates with per-child freshness < 500 ms; detach keeps cold data restorable.

**FR-ZCP-10 — Migration fleet reconciliation (Could Have, P2)**

- All 6 migrations run **per project-schema** with per-schema ledgers (`src/db/pg/migrations.rs:36-57`, `:83-116`) — nothing checks fleet-wide drift. Add a reconciliation pass + `doctor --deep` check: every registered schema at the latest migration version, per-schema HNSW/collection state consistent (`reconcile_vector_dim` semantics, `migrations.rs:124-159`), orphan schemas (registry row without schema or vice versa) reported.
- AC: `doctor --deep --format json` lists per-schema migration versions and flags any drift; a drifted schema is repairable with one command.

### 3.8 Embedding Correctness (FR-ZCP-11) — **P1, ported from zvec-grep**

**Narrative.** zvec-grep (v0.2.1, main@d756cc7) runs local embedding models while keeping vector data **provably correct** — the property LeanKG's embed pipeline currently lacks a guard for: nothing records which model produced a given vector set, so a model upgrade silently poisons the HNSW space. Port zg's machinery onto LeanKG's existing per-model collections (`src/embeddings/registry.rs:4` — collections already split per model; `state.rs:1-21` — content-hash staleness already exists).

**FR-ZCP-11 — Local-embedding vector correctness (Should Have, P1)**

- **Pinned model catalog** (zg: every entry = HF repo + 40-hex commit `revision` + dims + dtype + pooling + normalize + query/document prefixes, `src/engine/models/catalog.ts`): LeanKG's `EmbeddingModelEntry` gains `revision` (commit pin, not semver) and `query_prefix`/`document_prefix` (E5/nomic-style models need paired prefixes; one-sided prefixing silently degrades recall). Same reference ⇒ same vectors for a given release. Unknown id = hard error (today's `set_embed_model` already refuses unknown ids — keep).
- **Model schema stored with the vectors + hard mixed-model guard** (zg: `{provider, model, dimension, metric}` in the workspace manifest; mismatch → `EMBEDDING_SCHEMA_CHANGE_REQUIRES_REBUILD`, `service/zvec-grep.ts:1622+`; dimension-only checks are insufficient): persist the full stamp `{model_id, revision, dimensions, distance, provider}` per schema (a per-schema `leankg_meta` row beside the collections) and **refuse query/append on mismatch** with an explicit `leankg embed --rebuild --model <id>` remediation hint. Current `set_embed_model` runtime switch persists only `model_id` (`.leankg/embed-model.json`) — extend to validate the stored stamp before any embed/search against that collection.
- **Positional chunk keys, chunker-version coupling** (zg: `makeEntityId = sha256(fileId + "\0" + chunkIndex)` — content-independent keys, so content edits change vectors, never keys; chunker change is treated like model change: explicit rebuild): LeanKG's `embedding_state` is keyed by `qualified_name` (already positional/stable — keep); add a `chunker_version` to the model stamp; re-extraction schema change ⇒ mark collection `requires_rebuild` like a model change, never mix chunk generations under one ANN index.
- **Three-signal file change detection** (zg: size+mtime fast-path skip → SHA-256 content-hash confirm; per-hit query-time `fresh|possibly_stale` = `indexedTime >= mtime` OR rehash matches): the indexer's staleness marking (`mark_stale_if_changed`, `state.rs:218+`) gains the hash-confirm fallback so git-checkout mtime churn does not spuriously re-embed, and touches do not fake freshness (rides FR-ZCP-06's per-response flag).
- **Per-file atomic replace + truncation accounting + batch validation** (zg: mark dirty → delete-by-file → batch upsert → single optimize; `truncated_fragment_count` per file surfaced in status; every embedding batch validated for count/dimension/finiteness at the model boundary): `embed` processes per file; over-long inputs are counted and surfaced via `mcp_status` instead of silently truncated; imported vectors (`embed --import`) are validated against the active model's dims before entering the collection.
- **Watcher-miss insurance** (zg: hourly full reconciliation + sleep/wake resume checks + watcher-burst compaction with forced full reconcile beyond a path budget; `.gitignore` edit triggers directory rescan): schedule a periodic reconcile probe on the FR-ZCP-02 background indexer; watcher-burst handling reuses the existing burst-limit fix (`src/mcp/watcher.rs`).
- **Single-flight indexing** (zg: `JobScheduler.activeByRoot` coalescing + cross-process `{pid, hostname, instanceToken}` lease file with heartbeat/stale-PID adoption): one index/embed job per project root; concurrent MCP queries attach to the running job instead of duplicating it (FR-ZCP-02's background indexer + FR-ZCP-09's one-indexer-slot budget).
- AC: flipping the model stamp in a project's DB without re-embedding → next `semantic_search` errors with the rebuild hint (never mixed-model results); `touch`-ing a file without content change → rehash confirms fresh, zero re-embed; truncation counter appears in `mcp_status` after indexing a file with an over-budget chunk; two concurrent `embed` runs on one project → one runs, one coalesces.

### 3.9 Measured Simplicity (FR-ZCP-12) — **P1, young-product adoption contract**

**Narrative.** LeanKG is young; adoption is won by products that are simple *and measurably* simple. The friction audit (2026-09-04) put numbers on the debt: **76/73 MCP tools** (exact-count CI-pinned, `src/mcp/tools.rs:1156-1160` — two pruning rounds already went 87→76, so the momentum exists), **103 CLI verbs** (`src/cli/mod.rs`), **116 `LEANKG_*` env names** (~5 first-run relevant), a **10-step / 8-decision** first-value walkthrough, error copy that fails the two-question rule (`Unauthorized`, `Unknown tool`), and a README saying "85+ tools" while the registry pins 76. Competitors set the bar: zg = 1 default tool (6 full) + freshness + install; context7 = 2 tools; Supabase publishes "under 2 minutes"; Stripe ships ~200 error codes each with `code` + `doc_url`; clig.dev: suggest the next command, never dead-end. Per the 2025 Stack Overflow survey, 46% of developers actively distrust AI-tool accuracy — LeanKG's consumers are verification-hungry agents that reward deterministic, low-friction surfaces.

**FR-ZCP-12 — Measured-simplicity contract (Should Have, P1)** — three tiers, ordered cheap-first:

- **T1 — Error & config honesty (cheap; ship first).** Every user-facing CLI + MCP error carries a **stable code, a human cause clause, and a runnable fix** naming the concrete command/flag/env var, plus a doc anchor — Stripe's `code`+`doc_url` model; clig.dev's "what went wrong + how do I fix it". Immediate victims from the audit: `Unauthorized` (say which env/flag sets the token), `Unknown tool` (suggest the nearest match + the `full` catalog hint), low-confidence empty pages (link the fallback tool). CI lints: error variants enumerated from source vs a catalog (100% coverage); fix-clause lint on every error string (allowlist shrinks, never grows). Config surface: one copy-paste JSON block per client (FR-ZCP-04), docs snippet byte-identical to generated (snapshot test); every "zero-config" claim maps to a named script/CI job that runs it literally (Vercel pattern) — unverified claims get deleted, not footnoted.
- **T2 — Published, CI-timed time-to-first-value.** The happy path (`install → leankg init → leankg mcp-http → one JSON config block → first useful query`) is measured in CI on a fresh cold environment and the number is **published** in README + quickstart. Target: **first useful MCP query ≤ 5 minutes** (embeddings stay out of the promise; Supabase's "under 2 minutes" and Convex's 7-step one-command path are the reference bar; zg publishes no TTFV number at all — publishing one wins mindshare). If measurement says worse, the PRD number changes, not the test.
- **T3 — CI-pinned one-tool invariant (v4.3.1 re-scope; the ≤ 12 budget + `full` opt-in is superseded by the hard cutover).** CI enforces `ToolRegistry::list_tools().len() == 1` and verb-catalog membership for every capability; the single tool description documents the verb mechanism. Audit/read-only/write-lock decisions resolve the effective capability from the envelope **before** any gate.
- AC-T1: 100% of error variants resolve to a catalog entry with doc anchor; every error string contains cause + runnable fix; docs config block == generated block (CI snapshot); zero unverifiable zero-config claims.
- AC-T2: CI times the cold happy path end-to-end; README publishes the measured number; a regression above 5 min fails the gate.
- AC-T3 (v4.3.1): registry length == 1 (CI-enforced); every legacy capability resolvable as a verb (catalog lint); unknown names refused with `LEANKG_ERROR_UNKNOWN_TOOL` naming the nearest verb; audit records the effective capability.


**Behaviour change (CX-46, decision D7):** every HTTP JSON transport answers a failed call with the status from one table, `httpx.StatusFor`: `LEANKG_ERROR_UNAUTHORIZED` 401, `LEANKG_ERROR_PERMISSION_DENIED` 403, every other error 400, a cancelled call 499. The web API (`--ui`) answered 200 with `success: false` on every error; it now answers those statuses and keeps the `{success, data, error}` envelope, adding `code` for catalog errors. The ui-v2 fetch wrapper already throws on a non-2xx and reads `error` from the body, so the displayed message is unchanged. The auth gate denial moves from plain text to the `{error, code}` JSON body. A malformed `rest/auto` body moves from plain text to JSON.

**Behaviour change (CX-47, decision D4):** the query token budget lives in core (`core.QueryAnswer`), so REST, ConnectRPC, the web API and MCP cap an over-budget answer at the same table cap and attach the same `_token_budget` marker. Before, only MCP capped. `args.token_budget` (a positive whole number, or a decimal string on the proto wire) sets the caller's own cap on every transport. The MCP `tools/list` schema is unchanged. Large REST, web and ConnectRPC query answers now shrink to the table cap, and a ConnectRPC `MemoryRead` is capped at the memory cap, as MCP already was. Import is still capped in MCP only.

**Behaviour change (CX-44, typed action args):** every query and import action decodes its args once, at the registry, into the struct that names the keys it reads. An arg key the action does not read, or a value of the wrong type, is refused with `LEANKG_ERROR_INVALID_PARAM` naming the key; before, it was ignored or silently read as zero. Numeric and `true`/`false` strings are still accepted, because the proto wire carries every arg as a string. Graph verbs share one struct (`depth`, `to`), so a `depth` sent to `callers` is accepted and ignored. Flat curation fields fold into args only for `memory` and `session`. `command` is the sub-command key on `ontology` and `portfolio`; `cmd` is a deprecated alias that still works and adds a `deprecated` note to the answer. A `command` sent to `ontology` was ignored before and now selects the sub-command.

**Behaviour change (CX-45, Options, Close and surfaced store errors):** `core.New(st, core.Options{...})` replaces the constructor and the three post-construction setters. `Engine.Close` shuts down the LSP pool, which is created once on the first lsp query. A failing store read is an error: an L0 "no elements indexed" answer now means zero elements, and a failing L1 or L2 read ends the ladder with its error instead of falling through to a miss. `status` names a failed `space` or `last_embed_run` read in `space_error` or `last_embed_run_error` instead of omitting the field; `healthy` is unchanged.

### 3.10 Self-host dogfood loop (FR-SELF-01..04) — **P0, the operating plan (v4.11.0)**

**Narrative.** Everything shipped so far was validated against throwaway fixtures and ephemeral dogfood runs. From this revision the operating mode inverts: LeanKG's own repository is served by a long-lived dynamic HTTP front door — one binary, MCP streamable HTTP (`/mcp`) + REST (`/api/*`) + the embedded dashboard, with per-connection project resolution (`?project=` / nearest-`.leankg` walk / `LEANKG_PROJECT_DIRS`) — continuously indexed, embedded with a pinned provider, and memorizing. That self-host then becomes *the* tool used to build LeanKG. The stages are a ladder: each gates on the previous one reporting clean.

**FR-SELF-01 — Bootstrap the self-host (P0; gate **satisfied 2026-09-14 by v4.11.1**)**
- The deploy wave this gate waited on has landed: [Dockerfile](../Dockerfile) + the Render service (rebuilt from the Go image), the `go/vX.Y.Z` module-tag mirror in `release.yml`, and the `serve` `/health` liveness route on the dashboard listener. Run: `leankg serve --http 127.0.0.1:9699 --rest 127.0.0.1:8080 --ui 127.0.0.1:8081 --memory` against this checkout (sqlite store in `.leankg/`).
- Index this repo (`leankg index .`), embed with the pinned identity (`leankg-embed run`; `LEANKG_EMBED_*` ModelStamp-guarded — L3 must answer with `retrieval` provenance, not degrade), and turn memory on: the markdown layer + `session_retain`/`session_recall`.
- AC: `/health` on every listener; `status` shows `fresh` coverage for this repo; L1/L2/L3 verified live on its own elements; retain→recall round-trip survives a server restart; `doctor --deep` clean.

**FR-SELF-02 — Build LeanKG with LeanKG (P0, continuous once S1 is up)**
- Every subsequent change to this repo is informed by the self-host *before* it is made: `impact`/`callers` blast radius before touching an exported symbol, `get_tested_by`/traceability before closing an issue, `session_recall` when reopening a session, `explain`/path queries during RCA.
- Every wrong, stale or empty answer the loop produces is an engine defect: filed as an issue, fixed failing-test-first against this repo's real data, then re-indexed and re-asked ("LeanKG first").
- AC: PR descriptions cite graph evidence (impact/callers output) for exported-symbol changes; dogfood findings enter the tracker with the same rigor as unit-test failures; no regressions attributed to missing graph context.

**FR-SELF-03 — Scale to nested-repo parents (P1; gate: S1 + S2 running smoothly)**
- Add small parent directories with nested repos to the same server, one at a time: single-repo leaves first (measured per-project stores: 0.6–17 MB), then a 2–3-repo parent via the portfolio registry (register-on-index, T0 manifest, T1 hot-set fan-out, `LEANKG_PORTFOLIO_MAX_REPOS` = 8, zero eager indexing). Scale up only while `doctor --deep` and per-child freshness stay honest.
- **Hard guard (measured 2026-09-11):** never bulk-index the `freepeak` portfolio root (99,574 files — a multi-GB, 30–60 min job); scaling means repos entering the registry one by one, never one recursive walk.
- AC: portfolio queries answer with per-child attribution and honest freshness; adding a repo costs one `register-project`/`index`, no restart; memory banks stay per-project scoped.

**FR-SELF-04 — Keep building, keep fixing (P0, the end state)**
- The steady state after S1–S3: every indexing/embedding/memory wave on real code surfaces defects; defects are fixed in the engine, never worked around per-caller; release-please keeps shipping; this PRD's status tracks the cycle.
- AC: dogfood-found issue rate stays > 0 while the fix rate keeps pace; no milestone regresses; the self-host is up whenever development happens.

---

## 4. Architecture (HLD Summary)

| Layer | Today | Zero-config delta |
|---|---|---|
| Transport | axum HTTP MCP (`/mcp`) + stdio; Bearer + DB token store; `?project=` routing | Resolution layer **in front of** routing (FR-ZCP-01); `?project=` demoted to escape hatch |
| Storage | PostgreSQL + pgvector, **one database, schema-per-project** (`leankg_p_<hex(canonical root)>`; per-connection `search_path` pin, per-schema migrations + HNSW) | Registry table + portfolio scope + cross-schema portfolio queries (FR-ZCP-09); fleet reconciliation (FR-ZCP-10) |
| Indexing/embeddings | tree-sitter graph + optional embeddings (`--features embeddings`), incremental watcher — single-project-per-process, inline `ensure_project_indexed`; per-model collections exist but **no model stamp/guard** on the vectors | Lazy auto-attach + **background** first index (FR-ZCP-02); tiers T0/T1/T2 + one indexer slot + hot-set LRU (FR-ZCP-09); pinned catalog + model-stamped vectors + rebuild guard + single-flight (FR-ZCP-11) |
| Tools | Was 76/73 raw tools exact-count CI-pinned; v4.3.1 hard cutover → **1 tool** (`leankg_context`) with ~76 capabilities as verbs | One-tool envelope (FR-ZCP-03 end-state); published TTFV (FR-ZCP-12 T2); error code+fix catalog (FR-ZCP-12 T1, DONE); portfolio-scoped answers from T0 manifests |
| Memory | RecallStore = **JSONL files** under `<project>/.leankg/` (read path complete; write path dead — v3.8.8 audit); `knowledge_entries` per-schema PG | `session_retain` + auto-recall live (FR-ZCP-07, rides FR-SMA-01..04); portfolio memory federation (FR-ZCP-09) |

**Trust boundaries:** loopback-only HTTP by default; Bearer auth independent of embedding egress — but note (v4.5.0 correction): **remote embedding now exists** (`LEANKG_EMBED_PROVIDER=openai`, `src/embeddings/provider.rs` `OpenAiCompatibleProvider`, usable without the `embeddings` feature; catalog: Qwen3-Embedding-4B / jina-v3 / gemini-embedding-2|001). Setting it ships embedding input blobs (element names + doc lines, not raw source bodies — `text_blob.rs`) to a third-party API; it is an explicit opt-in and the stale "no remote embedding" claim is hereby corrected.

---

## 5. Milestones

| Milestone | Scope | Gate |
|---|---|---|
| **M1 — Zero-config attach** | FR-ZCP-01, FR-ZCP-02, FR-ZCP-13 | New repo, zero config → correct answers; no "not initialized" failures; one setup question (auto/manual), asked once; the registration verb (Go: `leankg index`) returns instantly with status |
| **M2 — One-tool surface** | FR-ZCP-03 (+04) | Default set = 1 router tool; ladder degrades L3→L0 with `retrieval` provenance and zero hard errors; v3.8.5 probe suite passes; `install --target` writes project-less URLs |
| **M3 — Honest search** | FR-ZCP-05, FR-ZCP-06 | FTS ranking + freshness in every response; no F1 regression |
| **M4 — Harness memory** | FR-ZCP-07 (rides FR-SMA-01..04) | retain → recall round-trip works in OMP + OpenCode sessions; mnemopi-compatible bank/cursor contract verified against OMP session resume |
| **M5 — Defensible evidence** | FR-ZCP-08 | Pinned, ≥3-trial, judge-blind cross-tool report published |
| **M6 — Org-scale portfolio** | FR-ZCP-09, FR-ZCP-10 | 100-repo parent: registry rows ≠ indexed repos; portfolio queries answer from manifests; no eager indexing; `doctor --deep` reports fleet drift |
| **M7 — Embedding correctness** | FR-ZCP-11 | Model-stamp mismatch → explicit rebuild error, never mixed-model results; rehash-confirms-fresh; truncation accounting in `mcp_status` |
| **M8 — Measured simplicity** | FR-ZCP-12 (T1 immediately; T2/T3 after M1/M2) | Error catalog 100% + fix clauses CI-linted; README publishes the CI-timed TTFV; default-tool budget CI-enforced |
| **M9 — Three tools + dual backend** | FR-3T-01..04 | 3-tool registry (`import`/`query`/`status`) + SQLite default with PG opt-in; this repo indexed live and L1/L2/L3 answered over MCP HTTP (v4.6.0–v4.10.x waves) |
| **M10 — Self-host dogfood loop** | FR-SELF-01..04 | Persistent dynamic HTTP server (MCP + REST + dashboard) over **this repo**, index+embed+memory green; development flows through the self-host; then small nested-repo parents added one at a time (never the portfolio root); the loop is the steady state |

Order: M1 → M2 → M3 → M4 → M5 → M6 → M7 → M8, with M8's T1 tier (error/config honesty) pulled forward immediately — it is docs-and-strings-cheap and multiplies every later milestone's adoption. M1 and M2 are the adoption blockers; M3/M4 are quality gates; M5 is evidence; M6 is the org-scale moat; M7 hardens the embedding layer that M6's tiers depend on; M8 keeps the young product honest about its friction. M9 (3-tool surface + dual backend) closed by the Go rewrite itself; **M10 is the current milestone** — every feature claim from M1–M9 is re-proved against the live self-host before anything scales past this repository.

### 5.1 M10 runbook (the anchored next actions, in order)

1. ~~Wait for the refactor waves to land~~ — **done in v4.11.1** (Docker/Render deploy service, `go/vX.Y.Z` module-tag mirror, `serve --ui` `/health`). Pull rebase-clean `main` before touching anything.
2. **S1 — bootstrap the self-host** (this checkout, sqlite engine) — **DONE v4.11.2; the corrected commands as actually run:**
   ```bash
   # one-time: brew install llama.cpp (the pinned GGUF self-downloads on first embed — no manual fetch)
   llama-server -m ~/.leankg/models/bge-small-en-v1.5-f16.gguf --embeddings --host 127.0.0.1 --port 8085 -c 8192   # or: leankg-embed spawns this itself when LEANKG_EMBED_SIDECAR_ARGS is unset
   go build ./... && ./bin/leankg index . --auto     # this repo -> ~/.leankg/leankg.db
   env LEANKG_EMBED_PROVIDER=local LEANKG_EMBED_BASE_URL=http://127.0.0.1:8085/v1 \
       LEANKG_EMBED_MODEL=bge-small-en-v1.5-384 bin/leankg-embed full .
   bin/leankg serve --http 127.0.0.1:9699 --rest 127.0.0.1:9700 --ui 127.0.0.1:9701 --memory --embed-provider local --hindsight-compat --project .
   ```
   Ports 9700/9701, not 8080/8081: the live onegw gateway owns 8080 (pre-flight `lsof -iTCP -sTCP:LISTEN` first) — including for the sidecar: `--embed-provider local` **without** `LEANKG_EMBED_BASE_URL` spawns the pinned-GGUF llama-server on :8080 (default `LEANKG_EMBED_SIDECAR_ARGS`; v0.35.0-dev+ — before that it spawned a model-less `llama-server` and crash-looped) and serve crash-loops when the port is taken. With it, serve ATTACHes the running sidecar — a serve process never orphans a spawned one.
   `--hindsight-compat` (#414, v0.34.0+) additionally serves omp's Hindsight wire on the REST listener, so the harness's native agent memory points here: `memory.backend: hindsight` + `hindsight.apiUrl: http://127.0.0.1:9700` + `hindsight.mentalModelsEnabled: false` in `~/.omp/agent/config.yml` (e2e-proven 2026-09-14: a real `omp -p` session retained `zebra-cantaloupe-42` through the mount into bank `omp`, and a fresh session reproduced it from the recall injection).
   `--memory-global` (v4.13.0+) keeps that bank root in `~/.leankg/memory` instead of `<project>/.leankg/memory`, so one serve process is the memory service for several projects — opt-in, because moving the root on an existing deployment leaves its banks behind. The compat read surface is `GET .../stats` (entry/byte/bank counts, last retain, root), `GET .../memories?offset=&limit=` (newest-first, unpaged `total`), and `GET .../memories/{id}` (wire id, then `document_id`; unknown id is a 404). Two servers on one root append to the same JSONL with no cross-process lock — the startup line names the root for exactly that reason.
   Verify (all ✅ 2026-09-14): `/health` → `{"ok":true}` ×3; L1/L2/L3 with `retrieval` provenance (L3 = cosine on 8,989 real vectors); retain→recall survives restart; `doctor --deep` 0-fail after the wave's gc run.
3. **S2 — work through it**: impact/callers before exported-symbol edits, tested-by before closes, recall at session open; wrong answers become engine defects (failing test first), fixed in the root module, then re-index and re-ask.
4. **S3 — scale carefully**: add small nested-repo parents one at a time via the registry / `LEANKG_PROJECT_DIRS` (hot-set cap 8, zero eager indexing). **Never** index the `freepeak` root (99,574 files).
5. **S4 — loop**: build, fix, release via release-please; keep this PRD + tracker as the status ledger each cycle.

---

### Search quality and compact relation answers (2026-12-27)

Acceptance:

- A question of two or more plain words takes the hybrid rung even when it names a path or a call; no ontology score switches a rung off.
- `query --action callers|callees|impact --compress` answers without a server in under 150 ms, one line per result, never merges same-named symbols, and marks uncertain edges.
- MCP `tools/list` stays within 5,000 bytes; a default MCP query answer drops the echoed request, default values and empty fields, and keeps every field that signals a doubt.
- A vector or ontology import leaves a clean project `fresh`.

## 6. Non-Functional Requirements

| Metric | Target |
|---|---|
| Project resolution overhead | < 5 ms per connection (cached) |
| First-query-on-unindexed-repo | Non-error response < 500 ms; background index per existing SLA |
| Router capability probe | < 10 ms per request (limit-1 probe + catalog reads; cached per connection between cwd changes) |
| Ladder degradation | Same query returns non-error results at every rung L0–L3; `retrieval: {rung, reason}` on 100% of index-backed responses; zero "not initialized"/no-vector hard errors in the default toolset |
| Default toolset surface | **1 tool** (`leankg_context`) — hard cutover, CI-enforced; capabilities ride the `{verb}` envelope |
| One-tool envelope (T3, v4.3.1) | `list_tools().len() == 1` CI-enforced; envelope resolved before RO-gate/write-lock/audit; unknown verb → catalog refusal with nearest-verb fix |
| Storage | PostgreSQL + pgvector only — one database, schema-per-project; the registry is the project SoT |
| MCP HTTP | loopback by default; Bearer + DB-backed access-token store |
| Portfolio attach (T0) | One registry INSERT + depth-limited manifest scan; zero eager indexing |
| Portfolio query (unindexed children) | Candidate repos + per-child freshness < 500 ms; fan-out capped (`max_repos_per_query`) |
| Model-stamp integrity | 100% of vector collections carry `{model_id, revision, dimensions, distance, provider}`; mismatch → explicit rebuild error on query/append, never mixed-model results |
| Embedding batch validation | 100% of embed/import batches validated (count, dimension, finiteness); truncations counted and surfaced via `mcp_status` |
| Single-flight indexing | ≤1 active index/embed job per project root; concurrent requests coalesce |
| Error contract (T1) | 100% of CLI+MCP error variants: stable code + cause clause + runnable fix + doc anchor; CI lints every string; allowlisted exceptions shrink, never grow |
| Time-to-first-value (T2) | Cold happy path (install → init → serve → one JSON config block → first useful query) ≤ 5 min, CI-timed on a fresh environment, number published in README |
| Claim hygiene (T1) | Every "zero-config"-class README/docs claim maps to a named script or CI job that executes it literally; claims without a passing script are deleted |
| Setup friction (FR-ZCP-13) | Exactly one auto/manual question per user, persisted; the registration verb (Go: `leankg index`) returns < 2 s; `serve` auto-index is switched off by the `mcp.*` settings and `LEANKG_SKIP_FRESHNESS_CHECK`, not by manual mode |
| Test layering (v4.11.2 contract) | Unit tests in-process + fast (no real provider/network/sleeps; `go test ./...` is the whole gate, 300 s CI budget); real embed/LLM/PG calls live in env-gated integration/e2e (`LEANKG_TEST_PG_URL`, live sidecar, `ttfv` job); **benchmarks never run in CI** |

## 6b. Rust CLI parity — per-verb disposition

Audit of all 73 variants of the Rust `CLICommand` enum against the Go surface. `C` = covered by an existing Go surface · `I` = implemented in this wave · `D` = deliberate drop (with rationale).

| Rust verb | Disposition |
|---|---|
| Version, Status, Serve, Web, Dashboard, ApiServe, McpStdio, McpHttp, Index, Add, Init, Impact, Embed, IndexDocs, Refresh(C+I), Query, SemanticContext, Ontology, Trace, FindByDomain, CheckConsistency, LspResolve, Doctor, Status, Watch, Setup(register half) | **C/I** — `version`, `status`, `serve`(-stdio/-http/-rest/-ui/-rpc), `index`, `impact`, `run`, `leankg-embed`, `query` (+`--action` passthrough for path/explain/callers/callees/context/pattern/lsp/compress/read), ontology actions (matches/trace/status/concept_search/feature_flow/traceability), `doctor [--deep]`, `writer`, `refresh` |
| GraphQuery, Path, Explain, Gods, Report, DetectClusters, Tunnels, Quality, Reflect, Ctags, Cost, Audit, Migrate, Auth, ApiKey, Export, Pack, Generate, Annotate, Link, SearchAnnotations, ShowAnnotations, Register, Unregister, List, StatusRepo, Obsidian, Run | **I** — this wave (see ledger rows above) |
| LspInstall, LspList | **D** — install hints deliberately unported (documented in `internal/lsp/registry.go`); resolution/query-time LSP is live |
| SmokeTest, Benchmark, ToolBench, AbTest, BenchmarkUnified | **D** — harnesses live in Go tests + `benchmark/ab` + `scripts/` |
| Metrics, Dashboard(usage half) | **I** — `context_metrics` ledger (migration 011) + `internal/metrics`: `leankg metrics` (since/tool/json/session/reset/retention/cleanup/seed) and the H10 usage buckets behind `leankg dashboard`; recorded from the MCP dispatch as Rust did |
| Update | **D** — self-update ships again: `leankg update` resolves `releases/latest`, verifies the `leankg-<goos>-<goarch>.tgz` asset and installs both binaries; `.github/workflows/release.yml` publishes them automatically |
| Proc | **D** — dev process management (Leankg/Vite), out of the engine's scope |
| MineConversations | **I** — `internal/convo` + `leankg mine-conversations` (Claude/ChatGPT/Slack; fixes the Rust edge-loss defect) |
| Incident, Note, EnvConflicts, Team | **I** — `internal/orgknowledge` + `incident\|note\|env-conflicts\|service-context\|team-map` verbs and `/api/v2/*`; `team` = the team-map read (membership/ownership live in the auth subsystem — no teams table by design) |
| Push, Pull | **I** (client parity) — `internal/federation`; note Rust's `pull` was only a `/api/v2/status` probe and **no server ever served `/api/v2/graph/push`**, so the receiver/merge policy is still a design task: #372 |
| Prs | **D** — PR-impact analysis is a separate product backlog item, never part of the engine rewrite |
| gc.rs | **D** — Rust-allocator workaround (`malloc_trim`, RSS polling for glibc); Go's scavenger returns memory itself, so there is nothing to port |
| budget.rs, mcp/token_budget.rs, errors.rs | **I** — `internal/budget` (per-action caps, `_token_budget` marker, RSS guard) and `internal/errs` (14-entry catalog, FR-ZCP-12 T1) wired through MCP/CLI/REST/auth |
| cost_estimate / ctags_export / prd_indexer / sources / setup(clone) | **I/C** — `leankg cost`, `leankg ctags`, `internal/prdindex` (+ `prd\|prd-trace`), `internal/sources` (`index\|refresh --source`); the `setup --clone` pipeline itself is **D** (its per-repo clone spec is servable by `internal/sources` if wanted) |

### Known remainders and unverified seams (truthful record)

Everything below is *known*, with its consequence stated — none of it is a silent gap.

| Item | State / consequence |
|---|---|
| PG migrations 008 (tokens), 009 (enterprise auth) | **Executed** on throwaway PostgreSQL clusters during the wave (their agents' reports). |
| PG migrations 008–011 (tokens, enterprise auth, org knowledge, context metrics) | **Executed on PostgreSQL 18.6** (throwaway local cluster): all 17 gated PG tests green — round-trips for tokens (expiry/revocation/lifecycle), accounts/orgs/memberships/ownership, incidents/knowledge_entries/service_metadata/env_snapshots (arrays, nullable BIGINTs, jsonb metadata), metrics ledger, plus `Migrate` idempotency and schema isolation. Re-run anywhere with a PG server: `LEANKG_TEST_PG_URL=… go test ./internal/store/ ./internal/auth/ ./internal/orgknowledge/ ./internal/metrics/` |
| `gc.rs` (Rust `MemoryGuard`) | **Partly ported — and the original note was wrong about why.** Rust polled RSS and called `malloc_trim` per MCP request plus an idle-triggered vacuum scheduler. `malloc_trim` still has no Go analogue (Go's runtime GC returns the *heap*, a different thing entirely), but the vacuum scheduler is now `internal/maintain`: an hourly pass over `store.Backend` (`EnsureIncrementalVacuum` → bounded `IncrementalVacuum` → `Checkpoint`) started by `leankg serve` and `leankg writer`, with `LEANKG_VACUUM_INTERVAL_HOURS` (default 1, `0` disables) restored as the interval. The *idle-gated embedding* behaviour (`embeddings/control.rs`) still has no Go counterpart — recorded as dropped, not forgotten. |
| doc→code join (`doc_indexer` references/`documented_by` edges, `paths.go`, dir elements, 512K cap) | **Unported**: `internal/docindex` covers the doc walk and sections only, so import-hygiene questions that relied on doc→code edges return empty. |
| Error catalog wiring | 6 of 14 catalog entries are wired into call sites; the rest have no Go emission point yet (the drift-audit test logs the uncovered set rather than hiding it). |
| `env_snapshots` | Go stand-in for Rust's env-scoped `code_elements` (Go elements are keyed on `qualified_name`, single-env). Consequence: `calls`/`called_by`/`schemas` cannot be env-filtered. |
| `leankg team` verb + `/api/teams` routes | Unported (membership/ownership live in the auth subsystem; the `team-map` read exists). |
| Agent notes authority | `knowledge_entries` (migration 010) carries **scoped org facts** (per element/feature/environment, queryable); the markdown memory layer (#369: `MEMORY.md`/`USER.md`/`topics/`) remains the **agent-facing** substrate. Two substrates by design, one purpose each — not interchangeable. |
| Embeddings single-flight | Still absent: concurrent `leankg-embed` runs are not serialized (a second writer interleaves with the first). Per-file atomic replace and truncation accounting **did** land with #279 (writes are grouped per file in one transaction, so a crash cannot leave half a file's vectors). |
| `tmp-langs/` (29 MB probe dir, committed by an earlier session in `c4f55a5f`) | Left in place deliberately (not this wave's artifact): a cleanup candidate for the maintainer. |

### Environment inventory (build/runtime)

| Variable | Default | Meaning |
|---|---|---|
| `LEANKG_DB_ENGINE` | `sqlite` | storage engine (`sqlite` \| `postgres`) |
| `LEANKG_DB_PATH` | — | SQLite store file path override (default: the shared `$LEANKG_HOME/leankg.db`, else `~/.leankg/leankg.db`); set to make the project directory optional (FR-P2) |
| `LEANKG_STORE_LAYOUT` | `shared` | `project` restores the per-repository `<project>/.leankg/leankg.db` layout |
| `LEANKG_PG_URL` | — | PostgreSQL DSN (libpq params incl. `sslmode`/`sslrootcert` ride the URL) |
| `LEANKG_PROJECT_DIRS` | — | comma-separated project dirs to serve (multi-project routing) |
| `LEANKG_PROJECT` | cwd | project dir for `query`/`impact` when `--project` is absent |
| `LEANKG_TOKEN_ADMIN` / `_CONTRIBUTOR` / `_VIEWER` | — | static bearer fallback (DB tokens take precedence) |
| `LEANKG_EMBED_PROVIDER` | `local` | `local` \| `openai` \| `deterministic` |
| `LEANKG_EMBED_BASE_URL` | — | attach to a running OpenAI-compatible endpoint (with `local`, skips the sidecar) |
| `LEANKG_EMBED_API_KEY` | — | bearer for the embedding provider |
| `LEANKG_EMBED_MODEL` / `_DIMS` / `_REVISION` | `local` / `384` / `local:<model>` | ModelStamp identity; a revision change invalidates the collection. `embeddinggemma-2` is a catalog row (google/embeddinggemma-2 @ `914f7f8`, 768-d, query `task: code retrieval \| query: `, document `title: none \| text: `) served by llama.cpp >= b11454 with the BF16 GGUF; Matryoshka `_DIMS` 512/256/128 serves a truncated, re-normalized vector (`TruncateNormalize`, stamp dims = the truncated width); any other `_DIMS` for a catalog row fails at construction |
| `LEANKG_EMBED_SIDECAR_CMD` / `_ARGS` / `_PORT` / `_READY_SECS` | `llama-server` / pinned bge-small GGUF + `--embeddings` / `8080` / `120` | sidecar adopt-or-spawn (v4.13.6: a sidecar already answering `/v1/embeddings` on `_PORT` is adopted, not duplicated, and survives `release`) + bounded readiness; unset `_ARGS` serves `-m ~/.leankg/models/bge-small-en-v1.5-f16.gguf` when present, else `-hf CompendiumLabs/bge-small-en-v1.5-gguf:f16` (self-downloads) |
| `LEANKG_HF_BUCKET` / `_MODEL_DIR` / `_WORK_DIR` / `_JOB_FLAVOR` / `_JOB_TIMEOUT` (+ `HF_TOKEN`) | — / `""` / `leankg` / `l4x1` / `30m` | read only by `scripts/hf-embed.sh` (EmbeddingGemma 2 bulk on a Hugging Face Job), never by the binaries; placeholders in `.env.example`; the session hook never starts a job |
| `LEANKG_CACHE_MAX_TOKENS` | `500000` | compression session-cache budget |
| `LEANKG_MAX_CACHE_ELEMENTS` | `50000` | mega-graph threshold (ontology-first discovery path) |
| `LEANKG_PORTFOLIO_DB` | `$HOME/.leankg/portfolio.db` | fleet registry location (sqlite); the suite redirects it so tests never write user state |
| `LEANKG_PORTFOLIO_MAX_REPOS` | `8` | hot-set cap for a portfolio fan-out; re-read per fan-out, so it is a serving knob |
| `LEANKG_LLM_BASE_URL` / `_API_KEY` / `_MODEL` | — | the #297 summarize pass (OpenAI-compatible `/chat/completions`, temperature pinned 0) |
| `LEANKG_SUMMARIZE_AFTER_INDEX` | off | opt-in post-index LLM pass; default off so indexing can never spend tokens unprompted |
| `LEANKG_UPDATE_MAX_MB` | `128` | `leankg update` download ceiling; over-cap is an error, never a truncation |
| `GITHUB_TOKEN` | — | raises the `leankg update` API rate limit; absence only warns (anonymous calls work) |
| `PATH` | — | ast-grep / LSP server / sidecar discovery |

### FR-P2 — Project directory optional (DB from config/env)

- The project directory is **no longer required** for the server to run. When configured, the server opens a standalone SQLite store whose path comes from configuration, not from `<cwd>/.leankg/leankg.db`.
- **Precedence** (db path, high → low):
  1. `LEANKG_DB_PATH` environment variable.
  2. `db.standalone_db_path` key in `leankg.yaml` (see `DBConfig` in `internal/projectcfg`).
- **Serving**: `leankg serve --db <path>` (CLI flag, equivalent to env). When the flag/env is set, project-resolution sidecars (auto-index, setup pipeline, leankg.yaml anchor resolution) are skipped — the server has no checkout in this path (FR-P2-3).
- **Importing**: users import data themselves via `leankg import ./` (indexes cwd with full absolute path as an indexable/embeddable target; embedding only fires if an embedding provider is configured — `LEANKG_EMBED_PROVIDER` / sidecar). The MCP `import` tool description guides agents to use `action=dir` with `path="."` to scope import to the current directory.

---

## 7. Historical Record

Superseded documents (PRD v2.0 to v3.8.9, the earlier task tracker, design, ERD and audit notes) are no longer kept in the tree. The findings that still apply are folded into this PRD:

- **OMP memory-backend + zvec-grep embedding audits (2026-09-04, installed-source @ `node_modules/@oh-my-pi/*`, zvec-grep main@d756cc7):** findings folded into this PRD (§3.1, §3.5, §3.8); full citations inline
- **Simplicity research sprint (2026-09-04, three parallel scouts):** repo friction audit (file:line — 76/73 tools, 103 CLI verbs, 116 env names, 10-step walkthrough, error-copy gaps); competitor mechanics (zg, context7, serena, Desktop Commander, gitleaks — live-fetched URLs); onboarding playbooks (Supabase/Convex TTFV, Stripe error codes, clig.dev, Vercel, Stack Overflow 2025) → findings folded into §2.6, §3.9 (FR-ZCP-12), §5 M8, §6
- **One-tool ladder + setup-contract design (2026-09-04, two scouts):** retrieval-engine inventory (exact/regex, ontology keyword, pgvector ANN+rerank, graph BFS) with capability probes (`state.has_any`, `::relations`, `index_inventory`), the unregistered `orchestrate` parser, and the zero-FTS schema audit → folded into §3.1 (FR-ZCP-13), §3.2 (ladder), §3.3 (bridge tier)
- **Rust→Go rewrite feasibility study (2026-09-10):** 168k-LOC audit with pros/cons, shipped-vs-vision gap table (target ≈90% already live), Go target architecture (WAL sqlite + PG/pgvector, watermark freshness, MCP/REST/ConnectRPC from one core, provider-first embeddings), 7-wave migration plan, evidence index
- **FR-TYPE-02 (2026-09-21, removed 2026-10-16):** the `internal/judge` abstraction (Server + Local backends over the Jev-compatible state+questions wire, `FromEnv` selection, unavailable-never-fatal) and its one call site (`convo.ClassifyWithJudge`) were deleted with the Laya/Jev integration: nothing outside tests ever built a judge via `judge.FromEnv`, so the package, its `LEANKG_JUDGE_*` env surface and its demo paths were dead code. The deterministic keyword classifier (`convo.Classify`) is unaffected and remains the only classification path.
*Last updated: 2026-10-22 (the data-hygiene wave: seven defects, found by measuring the live self-host's own stores, ledgers and registry rather than by reading the docs, each on its own branch and PR, each with a regression test that fails on `main` and passes on its branch. #564 the memory layer's content identity — a bank row had none, so the dedupe could never fire and one recall returned the same sentence 72 times — plus the bank-row delete the MCP surface never had, the compaction of the routed projects' memory indexes, and the stale vector collection; #566 the scheduled maintenance pass, which ran hourly over all 42 served projects and reclaimed ZERO bytes because every step of it was gated on a threshold that never fired or reachable only from a verb nobody runs; #567 the store's page size, because a vector row owned a whole 4 KiB page (16 % of the store was unused page space), with a lossless opt-in rewrite to 8 KiB; #568 the registry, which pruned itself only by hand, and the store whose recorded index root had moved, now reported instead of silently counted as present; #570 the telemetry ledger, which had never been purged once; #571 the store that never reconciled with the tree it indexed, and a freshness signal that compared two counters inside the same database and so called a store 59 % behind HEAD "fresh"; #565 the markdown index, where every heading stored its descendants' bodies and the index held 4.27× its source. The wave's own measurement correction is inside the v4.19-scheduled-reclaim-real section: the FTS index was 73,728 B, not 9.4 MB, and what the compaction reclaims is 6,152,192 B of merged segment space with every keyword row intact. Tier 0 hygiene on the machine: the dead `fleet_symbols` table dropped from `~/.leankg/portfolio.db` (6,955,008 → 344,064 B), the out-of-scope `~/.claude` derived store removed, and three out-of-scope registry rows forgotten. Rejected with its measured reason: an external-content FTS5 index — FTS5's `unicode61` tokenizer does not split camelCase, so the identifier-term expansion `ftsContent` writes would be dropped, a real retrieval regression for a code search engine. No age-based deletion was introduced anywhere. The codebase version stamped above now matches the shipped release: v0.35.3 carries the wave's seven fixes and the two follow-ups (#573, #574), and the release notes carry them — release-please cannot classify their subjects, so the cut was declared with a `Release-As` trailer, the pattern AGENTS.md documents.)*