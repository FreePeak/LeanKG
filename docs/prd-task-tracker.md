# LeanKG Task Tracker

**Last synced:** 2026-10-22 — the data-hygiene wave. Seven defects, found by measuring the live self-host's own stores, ledgers and registry rather than by reading the docs, each on its own branch and its own PR, each with a regression test that fails on `main` and passes on its branch. (1) The scheduled maintenance pass ran hourly over all 42 served projects and reclaimed ZERO bytes: every step of it was gated on a threshold that never fired or was reachable only from a verb nobody runs — the 1 MiB reclaim floor every store's freelist sat below, a keep list the writer never passed, `context_metrics` prunable only by hand, a keyword index no code ever compacted, an append-only `embed_runs` ledger with a run stuck `running` for weeks, and a pass that logged only on failure. (2) A vector row owned a whole 4 KiB page: 16 % of the leankg store was unused page space, and a new store now takes an 8 KiB page with a lossless opt-in rewrite. (3) The memory layer had no stable identity for a bank row, so the dedupe could never fire (one recall returned the same sentence 72 times) and 88 % of rows had no document id for the rewrite path to select; the MCP surface had no bank-row delete at all; the routed projects' memory indexes were never compacted. (4) The telemetry ledger had never been purged once. (5) The registry pruned itself only by hand, and a store whose recorded index root had moved counted as present. (6) A heading stored its descendants' bodies, so the markdown index held 4.27× its source. (7) The store never reconciled with the tree it indexed, and freshness compared two counters inside the same database, so every store reported `fresh` while one was 59 % behind HEAD. The stale `**Codebase Version:**` in `docs/prd.md` (0.35.0 while `cmd/leankg/VERSION` was 0.35.2) is corrected here. The wave's seven PRs: #564 (memory lifecycle), #565 (markdown sections), #566 (the scheduled pass does its job), #567 (the store's page size), #568 (the registry's automatic prune), #570 (the telemetry ledger), #571 (reconcile with HEAD). **The version stamped in `docs/prd.md` now matches the shipped release: v0.35.3 carries the wave's seven fixes and the two follow-ups (#573, #574), whose subjects release-please cannot classify — so the cut was declared with a `Release-As` trailer (the pattern AGENTS.md documents) and their changelog entries were added by hand.**Previous syncs:** v4.11.4 vector-reclaim (#411 `gc` orphan-vector reclaim); v4.11.3 doctor-truth (#409, closes #406 — index-freshness bookkeeping source, T0 MANIFEST/not_indexed on fleet + fan-out, inventory refresh on gc + writer); v4.11.2 waves one+two (S1 five gates green; 6 defects); v4.11.1 ship-surface; v4.11.0 loop anchored.
**SoT pairing:** narrative + ACs live in [`docs/prd.md`](prd.md); statuses live here.
**Status legend:** `IN_PROGRESS` (being worked now) · `TODO` (backlog, ordered) · `DONE` (implemented + verified) · `BLOCKED` (needs external input) · `WONT_DO` (explicitly cancelled).

---

## Summary

| Status | Count |
|--------|------:|
| IN_PROGRESS | The archive-inventory count says 3; measured from the rows below on 2026-10-11 the live open items are **2 ID rows (FR-SELF-02, FR-SELF-03)** and **3 milestones (M9, M10, M-GO)**. FR-TYPE-01 and FR-P2 were here until this pass, when both were re-verified and closed
| TODO | 36 (9 live + 26 carry-forward + FR-SELF-04). FR-GO-DASH #371 was counted here AND its row was already **DONE** (#478); the double count is gone |
| DONE | 10 archive-inventory items (FR-SELF-01: self-host bootstrapped + all five S1 gates verified live, v4.11.2) — see the measured row counts below, which are larger. Plus the 2026-10-21 nine-defect fix wave, whose 9 items are counted in their own section below, not in this archive-inventory accounting, and the 2026-10-22 data-hygiene wave, whose 7 items are counted the same way |
| Open work | 41 (36 archived-inventory + 3 Go-rewrite slices — `#370` MERGED, so these are now landed rather than pending + FR-SELF-04; FR-SELF-01 DONE, FR-SELF-02/03 IN_PROGRESS). FR-GO-DASH is not open (#478). Relocation of the Go module to the repo root is tracked as #403 (held). The 2026-10-21 nine-defect fix wave is NOT in this count: it is 9 new items, each with its own PR, and they are counted in their own section. The 2026-10-22 data-hygiene wave is NOT in this count either: it is 7 more new items, each with its own PR, counted in their own sections |

**Read the counts above with their basis, or they mislead.** The `IN_PROGRESS`/`TODO`/`DONE`/`Open work` numbers are the pre-rewrite tracker's **archive-inventory accounting** (the 40 open IDs migrated below), not a count of the rows in this file. Measured from the rows here on 2026-10-11:

- **Milestones: 10 DONE (M1–M9, M-GO), 1 IN_PROGRESS (M10 — the dogfood loop's own steady state, which is the loop, not a backlog).** M1 and M2 closed this pass: their clauses were each re-verified against the built binary (stdio cwd resolution, the claude-code SessionStart hook, `LEANKG_DB_PATH` from index through serve) rather than trusted from the text. M1 closed this pass: its three clauses plus the cwd/fail-closed thread were each re-verified against the built binary rather than trusted from the text.
- **ID rows: 32 carry a DONE token, 2 carry IN_PROGRESS (FR-SELF-02, FR-SELF-03), 0 TODO — and 34 carry NO status token at all.** Those 34 are prose rows whose status is implied by the sentence (`FR-ZCP-01` "Clause 2 … DONE", `FR-GO-W1` "W1 DONE"), so no regex can count them and this bullet does not pretend to. FR-TYPE-01 and FR-P2 were on the open list with everything they claim already implemented and verified — nothing had gone back to check; both closed on evidence (#502, #482). The remaining open work is the carry-forward section (`Could`-priority rows) plus those untokened section tables.

There is no single command for this: the file carries **three table shapes** (the master table, whose status is the last column; the carry-forward section, whose status is the fifth of five; and section tables with no status column at all), so the counts above were taken per section. The point stands anyway — **the live rows, not this block, are the source of truth**, and a count that cannot be reproduced from them should not be quoted.

Two defects this block used to carry, both corrected above: it counted **FR-GO-DASH** as open in two places while its own row had been **DONE** since #478, and it called **`#370` pending** after that PR merged 2026-09-14. A count nobody can reproduce is a count nobody should trust.

**Inventory note (ID-level accounting):** the archived tracker holds **40 open inventory items** (35 master-table `NOT_DONE`/`PENDING`/`PARTIAL`/`OPEN` IDs + 5 `FR-HEA-*` section-table rows). All 40 are accounted for below: FR IDs appear as named rows; each paired `US-*` tracks with its FR (the archive itself pairs them `US-X / FR-X` as one work item); `FR-ZG-01..05` + `US-ZG-01..05` + `FR-B05` are superseded inside the live `FR-ZCP-*` rows (Supersedes column); `FR-HEA-05` is DONE (v4.0.0 §1 cutover). `FR-ZCP-09/10/11/12/13` are **new in v4.1.x–v4.3.0** (no archive IDs). Row-level open work = 1 IN_PROGRESS + 9 live + 26 carry-forward = 36. (The 26 carry-forward rows cover 35 archived open IDs: 3 rows pair multiple US stories with their FR; the inventory not…

| Milestone | Live items | Carry-forward items | Status |
|---|---|---|---|
| M1 — Zero-config attach | 3 | — | **DONE** (all clauses verified live 2026-10-11: clause 1 stdio `serve --stdio` resolves the project from the process cwd with no argument — `leankg serve (stdio) project=/tmp/m1probe engine=sqlite`; clause 2 roots/list DROPPED 2026-11-18 (was DONE 87e18287, Rust line; see FR-ZCP-01); clause 3 registration — `install --target claude-code --register-cwd` writes a `SessionStart` hook running `leankg index "$CLAUDE_PROJECT_DIR"`, so the project registers itself when the session starts; FR-ZCP-02 DONE 0aba41ad+d9ccd8b5; FR-ZCP-13 DONE b251046c; the cwd clause DONE #490/#491/#501 — `auto-config` takes `cwd` and fails CLOSED (409 + the fix) when it is outside the served project, `?project=` now routes on the MCP listener too, and a bare call still fails closed) |
| FR-P2 | Project directory becomes optional — the store lives at a configurable path (config file/env); `leankg import ./` indexes cwd; MCP import tool guides agents on cwd import | — | **DONE** (#482 path half + verified 2026-10-11): `LEANKG_DB_PATH` / `--db` / `db.standalone_db_path` all open the same store; live: `LEANKG_DB_PATH=<tmp>/s.db leankg index .` wrote a 72 MB standalone db, `serve --db <tmp>/s.db` answered query SearchVectors with 2 L1 hits from that store, and MCP `import {action:dir, path:"."}` against the same listener indexed 1021 files / 10972 elements into it. The import tool description names `action=dir path="."` as the cwd-import form (FR-P2). |
| Dirty-tree signal | `status` and `query` answers say when indexable files differ from HEAD (`worktree`), and mark hits in changed files (`file_changed`) | — | **DONE** (branch `feat/dirty-tree-signal`): `internal/core/worktree.go`, `internal/core/worktree_test.go` |
| Shared SQLite default | One store at `$LEANKG_HOME/leankg.db` for every project, isolated by `project_id`; migration 21 rebuilds keyed tables and scopes reads/writes; `LEANKG_STORE_LAYOUT=project` preserves the per-repository layout | — | **DONE** (branch `feat/global-store`): migration 21 (`internal/store/schema_tenant.go`), tenant-scoped statements, `internal/store/shared_store_test.go` proves two projects coexist without cross-reads |
| M2 — One-tool surface | 2 | — | **DONE** (FR-ZCP-03 router+ladder DONE 4231d256; **v4.3.1 hard cutover DONE** — registry 1 tool + verb envelope; FR-ZCP-04 install --target DONE 1873c132 #363: opencode+omp writers, install --target, --register-cwd) |
| M3 — Honest search | 2 | FR-HEA-02, FR-HEA-04 | **DONE** (FR-ZCP-06 freshness contract #347 — plus the writer-path snapshot refresh #297/#376/#279 needed to make it truthful; FR-ZCP-05 bridge tier + the PG `tsvector`/GIN/RRF remainder #273, verified live on this repo's PG store) |
| M4 — Harness memory | 1 | FR-SMA-01..03, FR-SM-04/05, US-SM-02 | **DONE** (surface DONE #357: mnemopi bank naming/scoping/cursor, session_retain/recall + memory_* verbs; hindsight-wire compat mount DONE #414; **the OMP end-to-end injection AC is VERIFIED LIVE** 2026-10-11: `~/.omp/agent/config.yml` carries `memory.backend: hindsight` / `apiUrl: http://127.0.0.1:9700`, and that listener — running `--memory --hindsight-compat` — answers the whole wire omp speaks on the omp bank it actually uses: `GET /v1/default/banks/omp/stats` → `{"bank":"omp","entries":234,"bytes":494305,"banks":8}`; `POST /v1/default/banks/omp/memories/recall` → tagged rows with `document_id`/`mentioned_at`; `POST /v1/default/banks/omp/reflect` → a digest string; the same four routes also answer for the `default` bank. The hook half is #474's `examples/hooks/leankg-memory`, whose listener now logs `injected=N ids=…` from the body's `injected_ids` (#476).) |
| M5 — Defensible evidence | 1 | — | **DONE** (FR-ZCP-08 harness #276: 40-hex pins with refusal-to-measure, ≥3 trials/arm at aggregation, label-erased blind judging, computed zg-pitfalls report; FR-HEA-01 alias accounting + FR-HEA-03 mega-graph banner/guard folded in) |
| M6 — Org-scale portfolio | 2 | — | **DONE** (FR-ZCP-09 registry + T0/T1 fan-out + `register-project`/`projects` verbs; FR-ZCP-10 fleet drift leg in `doctor --deep` — #376) |
| M7 — Embedding correctness | 1 | — | **DONE** (FR-ZCP-11 closed by #279: pinned catalog with 40-hex revisions and query/document prefixes, whole-identity `ModelStamp` incl. `chunker_version`, hard rebuild guard on both write paths **and** the read path, 3-signal detection, per-file atomic replace + truncation accounting, watcher reconciliation. Remaining: single-flight indexing — see §6b remainders) |
| M8 — Measured simplicity | 1 | — | **DONE** (FR-ZCP-12 T1 error catalog c5b4b991; T2 TTFV gate #280 — measured 21.6 s cold against a 300 s budget in CI; T3 superseded by v4.3.1's CI-enforced one-tool invariant) |
| M9 — Three tools + dual backend | 4 | — | **DONE** (FR-3T-01/02/03 DONE; FR-3T-04 live validation re-run 2026-10-11 on this repo at **1022 files / 10802 elements** — the recorded 581/9522 was the smaller store of v4.3.x — through the live MCP: L1 `rung=L1 exact identifier match` (2 hits), L2 `rung=L2 FTS5 keyword match` (10), L3 `rung=L3 reciprocal-rank fusion rrf(vector+fts5)` (10); PR #284 merged) |
| M10 — Self-host dogfood loop | 4 | — | **IN_PROGRESS** (FR-SELF-01 **DONE** v4.11.2; FR-SELF-02 running — 14 defects fixed across #401/#405/#409/#411-wave + v4.13.6-sidecar-adopt, v0.32.0 shipped the first four, doctor 10-pass/0-fail/`Orphans: 0`; FR-SELF-03 running — `games/` T0 + three embedded children, fan-out spans 3 stores; FR-SELF-04 is the steady state — see §M10 below) |
| M-GO — Go engine rewrite (#365) | 3 | — | **DONE** (re-verified 2026-10-11: every wave and every ported surface is present and building; nothing left open. FR-GO-W1 core DONE — `feat/go-rewrite` no longer exists because #370 merged it into main; FR-GO-EMBED DONE: `leankg-embed` binary + stamp guards + NDJSON; FR-GO-MEM DONE: full-markdown memory + banks adapter; v4.6.0 ALL waves landed (W2 watcher/writer, W4 pgvector, W5 ConnectRPC+auth, session, graph verbs, goldens, benchmarks) with the executed Rust-vs-Go A/B REPORT at `benchmark/ab/REPORT.md`; the Rust tree is gone — `1a2d04b` "Rust removed" on main, no `Cargo.toml`, the only `.rs` left is a test fixture. The v4.8.0 ledger it deferred to is closed: the ported Rust-only surfaces all work today, live — `gods`, `prd` (re-indexed 43 requirements into the store), `prd-trace`, `obsidian`, `pack`, `pull`/`push`, `mine-conversations`, `metrics` — and the three build shapes still compile: default, `CGO_ENABLED=0`, `-tags tstree`) |
| FR-GO-LANGS | Lazy language wave (v4.7.0): 13-language registry + tstree/astgrep/lsp tiers + java/kotlin/swift/objc/dart extractors | **DONE** on feat/go-rewrite (objc/dart tree-sitter grammar gap documented) |
| FR-GO-DASH | #371: port the ui-v2 dashboard data API — legacy `/api/*` (11 endpoints) or rebuild ui-v2 against `/api/v1/*`; today the SPA fallback answers those calls with `index.html`, so the embedded dashboard loads no data | 2026-09-11 | **DONE** (#478): the premise was stale — `internal/web.APIHandler` mounts all 11 legacy routes on the `--ui` listener ahead of the SPA fallback, verified live on 2026-10-11 (every route returns JSON data), and `TestUIV2LegacyRoutesServeData` now guards it: a 200 must carry a JSON content type, so the SPA shell answering data calls fails the build |
| FR-GO-PARITY | v4.8.0 full-parity wave: dashboard API, ontology workflows/traceability, compression, LSP bridge (config-gated enrich), Android/Gradle/Maven specialists, embedding sidecar lifecycle, 40-language registry + objc/dart grammars, enterprise auth + token lifecycle, multi-project serving + doctor --deep, obsidian, Rust CLI verb set | 2026-09-12 | **DONE** — full gate green (build/vet/test ×2 tags, CGO=0 tree build in CI, tidy no-op); live-verified dashboard/multi-project/MCP routing/run/audit/auth/doctor |
| FR-GO-371 | Dashboard legacy `/api/*` (11 endpoints) | 2026-09-12 | **DONE** — #371 closed with live route evidence |
| FR-GO-372 | Federation push/pull shared-server sync | 2026-09-13 | **DONE** — receiver mounted (`POST /api/v2/graph/push` + `GET /api/v2/graph`, Contributor+ to write, upsert-by-identity apply that never deletes unmentioned rows and carries local content forward); `pull` now fetches **and applies**, degrading to the Rust connectivity probe against a server without the route. Live push→pull round trip verified (#372 closed) |
| FR-GO-373 | Conversation mining (US-MP-03) | 2026-09-12 | **DONE** — `internal/convo` + `mine-conversations`; #373 closed (also fixes a Rust edge-loss defect) |
| FR-GO-374 | Org knowledge surfaces (incidents/notes/env-conflicts) | 2026-09-12 | **DONE** — `internal/orgknowledge` + migration 010 + CLI verbs + `/api/v2/*`; #374 closed |
| FR-GO-375 | Persisted usage metrics + `leankg metrics` | 2026-09-12 | **DONE** — `context_metrics` (migration 011) + `metrics`/`dashboard` verbs; #375 closed |
| FR-GO-376 | FR-ZCP-09/10 registry portfolio + cross-schema + fleet doctor | 2026-09-13 | **DONE** — migration 13 registry (sqlite `$LEANKG_PORTFOLIO_DB` or its own PG schema), register-on-index, T0 manifest + T1 hot-set fan-out running the real L0–L3 ladder per project with attribution, `portfolio` action, two verbs, `doctor --deep` fleet leg, `projects --forget` (#376; #277/#278 remainders closed with it) |
| Unmilestoned (P3) | — | FR-B16, FR-B51, FR-SURF-06, US-SURF-05, US-GF-10, US-GF-12, FR-EMBED-R4, FR-SMA-05/06, US-SMA-05/06, FR-ZG-06 | TODO |

---

## hub-incremental-sync - a hub stays in step with its repositories (2026-12-27, branch feat/hub-incremental-sync)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| HUB-01 | A rejected push or pull exits 1 with the reason on stderr | **DONE** | `cmd/leankg/federation.go`. Test `cmd/leankg/federation_test.go`. |
| HUB-02 | Push is batched under the 1 MiB cap, sends changed files only and removes what was deleted locally from the same source | **DONE** | `internal/federation/sync.go`, `internal/store/elements.go` (`DeleteRows`). Tests `internal/federation/sync_test.go`, `cmd/leankg/push_project_test.go`. `TestPGDeleteRows` needs `LEANKG_TEST_PG_URL`. |
| HUB-03 | A signed git webhook fast-forwards a registered project's checkout and reindexes it | **DONE** | `internal/webhook`, `internal/sources/fastforward.go`, `cmd/leankg/webhook.go`. Tests `internal/webhook/webhook_test.go`, `internal/sources/fastforward_test.go`, `cmd/leankg/webhook_test.go`. |
| HUB-SEC | Security review fixes for the webhook, federation, memory forget and telemetry | **DONE** | `internal/index`, `internal/federation`, `internal/sources`, `internal/telemetry`, `cmd/leankg/{webhook,federation}.go`. PostgreSQL paths not verified. |
| HUB-SEC-02 | A pushed repository chooses no store and reaches nothing outside its checkout | **DONE** | `internal/setupcfg`, `internal/pathguard`, `internal/projectcfg`, `internal/index/lock.go`. Tests `cmd/leankg/{webhook_repoconfig,sharedserve,repolink}_test.go`. PostgreSQL not verified. |

## In Progress

| ID | Title | Started | Notes |
|----|-------|---------|-------|
| FR-ZCP-01 | Contextual project resolution — connection→project mapping (cwd / session registration); `?project=` demoted to escape hatch | 2026-09-03 | **DECISION 2026-11-18: clause 2 (HTTP `roots/list`) DROPPED; FR-ZCP-01 stays IN_PROGRESS** (clauses 1 and 3 not both met, see below). Why: the HTTP handler is stateless (`internal/mcp/server.go:284`, `StreamableHTTPOptions{Stateless: true}`), so a server-to-client roots probe has no channel to ride, and `roots/list` is deprecated as of protocol 2026-07-28. Interim contract for a projectless HTTP call (no `project` argument, no `?project=`) on a server with more than one registered project: refused before any engine runs with `LEANKG_ERROR_MISSING_PARAM` ("this server serves multiple projects (LEANKG_PROJECT_DIRS), so a tool call must name one. Fix: add \"project\" …"), enforced in `internal/mcp/server.go:126-141` (`engineFor`) and pinned by `TestUnscopedMCPServerStillFailsClosed` (`cmd/leankg/mcpscope_test.go:61`). A single-project server answers a projectless call (`server.go:134`). An unknown `?project=` is a 404 (`cmd/leankg/multiproject.go:46-49`). Clause 1 DONE: stdio with no `--project` serves the process cwd (`cmd/leankg/main.go:372-375`), pinned by `TestScopedMCPServerAnswersWithoutAProject`. Clause 3 NOT DONE: `--register-cwd` writes a SessionStart hook that runs `index --hook` (attach and index only), and `auto-config` checks cwd against the served project (`internal/rest/auto/auto.go`); no server-side cwd-to-project registration table exists, so the server cannot route a projectless HTTP call by cwd. Still missing: the cwd-to-project table, its population at register time, and its per-connection lookup in `engineFor`. Earlier history: clause 2 was DONE 2026-09-04 in the Rust line, commit 87e18287: probe rides the initialize SSE response as a second `event: message` frame, answer via POST /mcp with Mcp-Session-Id (mechanism chosen because LeanKG's custom axum dispatcher has no server-to-client channel; streamable-HTTP spec allows request frames in POST response bodies — matches OMP's TS-SDK client behavior); per-connection SessionRootCache; capability-gated (roots object) + list_changed invalidation; 24 tests. **RE-DECISION NEEDED 2026-10-20 (v4.15-mcp-project-scoping)** — clause 2 was DONE in the RUST line and was NOT ported to the Go engine (`grep -rn 'roots/list\|ListRoots' internal/ cmd/` → no implementation; commit 87e18287 is not in this repository's history), while the v4.15-bare-mcp-url wave made every client writer emit a projectless bare URL because that resolution was supposed to make the suffix unnecessary — so on the 286-project self-host every projectless call is refused (the reported xdev failure). Clause 2 also rides MCP `roots/list`, which is DEPRECATED as of protocol 2026-07-28 (SEP-2577; go-sdk mcp/server.go, mcp/client.go — functional for at least twelve months), so it cannot simply be ported. Interim contract landed 2026-10-20: the multi-project tool schema REQUIRES `project`, stdio answers for its own project again (clause 1 was defeated at the routing layer by the multi-project fail-closed rule), the unknown-project error is bounded, and the unscoped HTTP surface still fails closed. Remaining clauses: stdio cwd (clause 1 — now working again), session registration table (clause 3, partially via leankg install --register-cwd follow-up). Resolution order + cache design in prd.md §3.1; verified anchors: `find_leankg_for_path` `src/mcp/server.rs:588-605`, `resolve_project_db_path` `:637-661`, silent default-schema fallback `:2987-2989` (KILLED by FR-ZCP-02), no `X-LeanKG-Project` header in `src/`, identity = canonical root via `project_identity_keys_in` `src/db/backend.rs:2613-2675` |
| FR-GO-W1 | Go engine core (W1 of #365): SQLite WAL store + FTS5 + watermark freshness, 3-tool envelope (import/query/status), L0-L3 ladder with provenance, regex indexer + 3-signal detection, MCP (go-sdk) + REST | 2026-09-10 | **W1 DONE** on feat/go-rewrite — 7 packages, go test ./... green, live-smoked (index→embed→serve→L1/L2/L3→memory→MCP tools/list==3). Remaining: W2 tree-sitter, W4 pgvector, W5 ConnectRPC, W7 cutover (see go/README.md) |
| FR-GO-EMBED | #368: embedding pipeline as independent binary — internal/embed shared library, ModelStamp guard on every vector writer, cmd/leankg-embed run/full/export/import/status, NDJSON offsite flow | 2026-09-10 | **DONE** on feat/go-rewrite — stamp guards pinned by tests (fresh-store stamps; incremental-mismatch HARD-FAILS with `leankg-embed full` directive, vectors untouched; full clears+rebuilds); provider port (OpenAI-compatible/llama-sidecar shape + deterministic); serving binary does zero inference |
| FR-TYPE-01 | Type-safe match scores: typed MatchLevel + ScoreLevel (internal/ontology) + Noul L3 gate (internal/core): skip rungSemantic when ontology confidence < MinConfidence (0.3). One guard before the semantic rung; happy path untouched. | 2026-09-18 | **DONE** (#502) — gate was already wired in the ladder (conf in (0, MinConfidence) holds L3 back); the acceptance was only unit-testing ScoreLevel boundaries under a name that claimed to exercise Query. Replaced with TestL3GateSkipsSemanticOnLowOntologyConfidence (seeds an ontology node so conf=0.25, wires a counting embedder, proves EmbedQuery is never called and rung ≠ L3) and TestL3GateAllowsSemanticWhenConfidenceIsZero (conf==0 still takes L3 — the no-ontology happy path). ScoreLevel boundaries stay as TestScoreLevelBoundaries. |
| FR-TYPE-02 | Judge abstraction (`internal/judge`: Server + Local backends, `FromEnv`) + one call site (convo `ClassifyWithJudge`) + `docs/judge-use-cases.md` + `docs/diagrams/laya-judge.html` | 2026-09-21 | **REMOVED 2026-10-16** — was **DONE** (#434) but had no production caller: nothing outside tests built a judge via `judge.FromEnv`, so the package, the `convo.ClassifyWithJudge` path and the whole `LEANKG_JUDGE_*` env surface were dead code. Deleted with the Laya/Jev integration. `convo.Classify` (keyword classifier) is untouched. |
| FR-GO-MEM | #369: full-markdown memory — MEMORY.md/USER.md bounded 2200B error-not-truncate, topics/, Claude-Code file commands + traversal rejection, Hermes substring sugar, FTS5 reindex-on-write, mnemopi banks adapter (wyhash64 port) | 2026-09-10 | **DONE** on feat/go-rewrite — 11 tests incl. exact snapshot-header pin, symlink escape, overflow, ambiguous match, cursor resume, zero-match filter; hindsight HTTP endpoints landed in internal/rest |
| FIX-WAVE-2026-10-21 | Nine defects found by re-measuring the shipped binary and the live self-host — the dashboard verb's two flag sets, the read that migrated, the pre-017 stamp read, the constant `healthy`, the maintenance verbs that created the store they reported on, the self-host's scan root, CI's `paths-ignore` and empty ruleset, the suite that inherited the ambient embed env, and the wildcard-bound listeners | 2026-10-21 | **DONE 2026-10-21 — 9 fixes, one PR each, all merged.** #552 (scan root), #553 (CI release gate), #554 (dashboard flags), #555 (status health), #556 (writer verbs), #557 (pre-017 stamp), #558 (loopback binds), #559 (test hermeticity), #560 (a read does not migrate) — each with a regression test that fails on `main` and passes on its branch. The per-defect rows live in the sections each fix inserted; this row is the wave's index |
| FIX-WAVE-2026-10-22 | Seven defects found by measuring the live self-host's own stores, ledgers and registry — the scheduled maintenance pass that ran hourly and reclaimed nothing, the vector row that owned a whole page, the memory row with no stable identity, the telemetry ledger that was never purged, the registry that pruned itself only by hand, the heading that stored its descendants' bodies, and the store that never reconciled with the tree it indexed | 2026-10-22 | **DONE — 7 fixes, one PR each, all merged.** #564 (memory lifecycle), #565 (markdown sections), #566 (the scheduled pass does its job), #567 (the store's page size), #568 (the registry's automatic prune), #570 (the telemetry ledger), #571 (reconcile with HEAD) — each with a regression test that fails on `main` and passes on its branch. The per-defect rows live in the sections each fix inserted; this row is the wave's index |


## agent-memory-write - an agent saves, corrects and drops central memories (2026-12-27, branch feat/agent-memory-write)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| CAM-21 | `remember` / `forget` / `supersede` as file-backed notes, synced as a second source; Vietnamese `đ` and NFD folding; cross-process bank lock (a writer waits at most 2 s, so a stuck holder cannot hang a session start) | **DONE** (not merged) | `internal/ccmemory/notes_test.go`, `internal/core/memory_write_test.go`, `internal/memory/fold_test.go`, `internal/memory/banklock_test.go` |

## central-agent-memory - Claude Code memories shared across repositories (2026-11-27, branch docs/central-agent-memory)

Plan, decisions and task breakdown: [`docs/plan-central-agent-memory.md`](plan-central-agent-memory.md) (section 12). Implemented in PRs #619, #620 and #621; CAM-00 is DONE with item (a) not fully verified (see its row).

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| CAM-00 | Confirm three Claude Code facts on a real install (worktree memory directory, frontmatter keys, `SessionStart` stdout visible to the model) | **DONE** (#618) | Plan §12 (CAM-00); module `cc-source`, `cc-hook`; (a) not fully verified: no worktree session had a memory directory; ProjectKey tries the main-root slug first then the directory's own slug. (b) and (c) verified; A3 verified 2026-11-27, A2 supported, A6 open |
| CAM-01 | Tracker rows and PRD requirement entry for the wave | **DONE** (#618) | Plan §12 (CAM-01); module all; `go test ./internal/archtest/ -count=1` |
| CAM-02 | Export the Claude Code projects root and slug | **DONE** (#619) | Plan §12 (CAM-02); module `cc-source` |
| CAM-03 | Move the frontmatter splitter and link extractor to a leaf package | **DONE** (#619) | Plan §12 (CAM-03); module `cc-source` |
| CAM-04 | Parse and discover memory documents | **DONE** (#619) | Plan §12 (CAM-04); module `cc-source` |
| CAM-05 | Project key, bank names and document ids | **DONE** (#619) | Plan §12 (CAM-05); module `cc-source` |
| CAM-06 | Deny-list inside `memory.Redact` | **DONE** (#619) | Plan §12 (CAM-06); module `mem-scrub` |
| CAM-07 | Batch document delete | **DONE** (#619) | Plan §12 (CAM-07); module `mem-bank-ops` |
| CAM-08 | Injection over explicit banks with a filter and a budget | **DONE** (#619) | Plan §12 (CAM-08); module `mem-bank-ops` |
| CAM-09 | Sync plan (pure diff) | **DONE** (#619) | Plan §12 (CAM-09); module `cc-sync` |
| CAM-10 | Sync apply against a real memory root | **DONE** (#619) | Plan §12 (CAM-10); module `cc-sync` |
| CAM-11 | `leankg memory sync` | **DONE** (#619) | Plan §12 (CAM-11); module `cc-sync` |
| CAM-20 | `leankg memory migrate` (one verified, idempotent, non-destructive run) | **DONE** (#619) | Plan §12 (CAM-20); module `cc-sync` |
| CAM-12 | Scoped recall function | **DONE** (#620) | Plan §12 (CAM-12); module `agent-recall` |
| CAM-13 | `agent_recall` in the core dispatcher | **DONE** (#620) | Plan §12 (CAM-13); module `agent-recall` |
| CAM-14 | MCP routing, schema text and serve wiring | **DONE** (#620) | Plan §12 (CAM-14); module `agent-recall` |
| CAM-15 | `leankg memory recall` | **DONE** (#620) | Plan §12 (CAM-15); module `agent-recall` |
| CAM-16 | `leankg memory hook` | **DONE** (#621) | Plan §12 (CAM-16); module `cc-hook` |
| CAM-17 | Hook registration (`install --target claude-code --register-memory`) | **DONE** (#621) | Plan §12 (CAM-17); module `cc-hook` |
| CAM-18 | Telemetry from the CLI paths | **DONE** (#621) | Plan §12 (CAM-18); module `cc-hook` |
| CAM-19 | Reference documentation and full gate | **DONE** (#621) | Plan §12 (CAM-19); module all |

## hosted-multi-tenant - one cell serves many orgs, each seeing only its own projects (2026-11-25, PRs #610, #611, #613, #614)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-HOST-01 | Hosted cell serves many orgs: org-bound tokens see only their org's projects; another org's project answers like an unknown one; every request names its project; routed stores read-only, home store writable; `serve --hosted` refusals | **DONE** (#610, #611) | `cmd/leankg/hosted.go:18-40` (`checkHostedFlags`, `hostedGateError`); `cmd/leankg/orgisolation_test.go` asserts: `checkIsolationMatrix` (`:182-220`) requires a project registered to another org to answer byte-identical to a nonexistent project, with no other org's name in the refusal; `TestOrgIsolationMatrixOverREST` (`:224`) and `TestOrgIsolationMatrixOverMCP` (`:249`) run that matrix; `TestRevokedOrgTokenIsRejected` (`:282`) expects 401 and `unauthorized`; `TestHostedRefusesOrgTokenWithoutProject` (`:323`) expects 400 and `LEANKG_ERROR_MISSING_PARAM` without a project; `TestProjectAdminIsolation` (`:344`) expects 403 for contributor and viewer registration, 409 for a second org claiming a project, and 404 after DELETE; `internal/errs/errs.go:146-149` |
| FR-HOST-02 | Runtime project registration via POST/DELETE `/api/v1/projects` with ownership claims, restored at startup | **DONE** (#610, #611) | `cmd/leankg/projectadmin.go:18-41`; `cmd/leankg/main.go:620-621`; `internal/projects/projects.go:221-258` (`Restore`) |
| FR-HOST-03 | Bounded open projects with idle eviction (`LEANKG_HOSTED_MAX_OPEN_PROJECTS`, default 64 hosted only); per-project PG pool cap (`LEANKG_PG_POOL_SIZE`, default 2) | **DONE** (#611) | `internal/projects/projects.go:84-107`; `internal/store/store_pg_pool.go:15` (`DefaultPGPoolSize = 2`) |
| FR-HOST-04 | Secrets redacted before embedding; git credentials in the child environment only; `leankg connect --token-env` env-var Authorization header | **DONE** (#610: commits `ac475fa43c`, `a8451a4613`, `5cded47120`, `1d152f998a`, `1b62c8953b`) | `internal/embed/run.go:167`; `internal/sources/git.go:118-120,269`; `cmd/leankg/connect.go:53-59,196` |
| FR-HOST-05 | Hosted error hygiene: no host paths in project errors; REST 401 hint names the token; REST `/health` public on hosted listeners; typed `LEANKG_ERROR_ROUTED_READ_ONLY` | **DONE** (#614) | `internal/auth/auth.go:190-194`; `cmd/leankg/helpers.go:61`; `internal/errs/errs.go:146-149` |
| FR-HOST-06 | Release assets include SHA256SUMS | **DONE** (#613, first in v0.37.2) | `.github/workflows/release.yml:158-175` |

Releases: v0.37.0 (2026-11-24), v0.37.1 (2026-11-24), v0.37.2 (2026-11-25, latest). Verified with `gh pr view` and `gh release list`.

**Open items (not blocking; none is a regression):**

- The embedding provider defaults to `local` (`cmd/leankg-embed/main.go:90`). A hosted deployment should set `LEANKG_EMBED_PROVIDER` explicitly (`.env.example:13`).
- `leankg index <dir> --source` is refused only when the resolved source tree is not the store's project root. `runIndex` calls `sameIndexRoot` and returns `refusing to index ... into the store of ...` when the roots differ and the check returns no error (`cmd/leankg/helpers.go:371-372`). When the roots match, the run proceeds. The refused run leaves the project's elements in place (`cmd/leankg/indexroot_test.go:61-115`, `TestIndexSourceDoesNotSweepProject`). Hosted ingestion uses `leankg refresh --project <dir> --source <url> --ref-name <sha>` (`cmd/leankg/main.go:199`).
- `refresh` embeds in the same run: its `Start` hook is `embedStartFromEnv()` (`cmd/leankg/refreshverb.go:42`, `cmd/leankg/helpers.go:290`).
- `GITLAB_TOKEN` takes precedence over `GIT_TOKEN` in `sourceAuth` (`cmd/leankg/main.go:1170-1177`).
- **Resolved:** `session_recall` reads `args.query` and falls back to the top-level `query` (`internal/core/actions.go:855-861`; test `internal/core/session_recall_args_test.go` `TestSessionRecallHonoursArgsQuery`).

## v4.18-test-env-hermeticity — the suite's result must not depend on the operator's shell (2026-10-21, branch `fix/test-env-hermeticity`)

**Why:** the embed provider is configured entirely by the `LEANKG_EMBED_*`
environment, and every reader treats an empty value as "not configured" — so
an unset variable IS the neutral baseline. A test that inherited the
operator's exported values was asserting about that machine, not about the
code: four tests failed under the plausible ambient configuration and passed
with it cleared.

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-ENV-01 | A shared helper names the embed baseline and how to neutralise it | **DONE** | `internal/embed/embedtest/embedtest.go` — `Vars` (the eleven `LEANKG_EMBED_*` names), `HostileEnv` (the plausible operator configuration), `Clear(t)` (one test), `UnsetProcess()` (one test binary) |
| FR-ENV-02 | The `cmd/leankg` test binary starts from an unconfigured embed environment | **DONE** | `cmd/leankg/clihelpers_test.go:28` — `embedtest.UnsetProcess()` is the first statement of `TestMain`, so the binary and every CLI child it spawns start from the same baseline whatever the shell exported |
| FR-ENV-03 | The `internal/refresh` test binary starts from an unconfigured embed environment | **DONE** | `internal/refresh/embedenv_test.go:15` — a new `TestMain` calls `embedtest.UnsetProcess()` then `os.Exit(m.Run())` (the package had no `TestMain` before) |
| FR-ENV-04 | `internal/refresh`'s `isolateEnv` states the WHOLE embed baseline, not half of it | **DONE** | `internal/refresh/refresh_test.go:35` — it now sets `LEANKG_EMBED_PROVIDER`, `_BASE_URL`, `_MODEL`, `_DIMS`, `_REVISION` and `_API_KEY`; before, the ambient model and width won and the stamped collection was not the one the test asserted about (`refresh_test.go:117`) |
| FR-ENV-05 | The three `cmd/leankg` tests state the variables their subject depends on | **DONE** | `cmd/leankg/index_embed_test.go:182` (`LEANKG_EMBED_MODEL=""` — the 4-wide fixture), `cmd/leankg/standalonepath_test.go:91-92` (`LEANKG_EMBED_MODEL=""`, `LEANKG_EMBED_DIMS=""` — the deterministic collection), `cmd/leankg/wiring_test.go:305-312` (the spawned `serve` child gets `LEANKG_EMBED_BASE_URL=""` and `LEANKG_EMBED_MODEL=""`, so it faces the broken sidecar under test and not the operator's running one) |
| FR-ENV-06 | A guard fails the build when the suite's result depends on the environment | **DONE** | `embedtest.RunInHostileEnv` re-runs the matching tests in a CHILD process whose embed environment IS `HostileEnv`; the child is marked so the package's `TestMain` does not wipe the hostile environment before the test runs (otherwise the guard asserts nothing). Guards: `internal/embed/envhermetic_test.go:18`, `cmd/leankg/embedenv_test.go:25`, `internal/refresh/embedenv_test.go:33` — each named `TestSuiteIsGreenUnderAnExportedEmbedEnv` |
| FR-ENV-07 | The suite is green both with the embed environment cleared and with it set to the hostile values | **DONE** | `go test ./internal/embed/ ./internal/refresh/ ./cmd/leankg/ -count=1` green under `LEANKG_EMBED_PROVIDER=local LEANKG_EMBED_MODEL=embeddinggemma-2 LEANKG_EMBED_BASE_URL=http://127.0.0.1:9103/v1 LEANKG_EMBED_DIMS=512` AND under `env -u` for all four. `go build -p=2 ./...`, `go vet ./...` and `gofmt -l cmd/leankg internal/embed internal/refresh` clean |

## v4.17 — scheduled reclaim: the store cleans itself up (2026-10-20, branch `feat/v4.17-scheduled-reclaim`)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-STORAGE-01 | Abandoned embedding collections are reclaimed on a schedule | **DONE** | The L3 rung searches ONE collection — the one under the embedder's model id (core.rungSemantic) — and `ClearVectors` was only ever called for the CURRENT model on drift (internal/embed/run.go:224), so a collection under any other model id was never searched and never dropped. Measured on the self-host: 2 dead collections in the leankg store (18,438 vectors + 18,438 state rows, 27 MB) and 1 in onegw (2,971 vectors). `store.Backend.DeleteStaleStamps(keep)` drops the vectors, the state rows and the stamp row of every collection not in `keep`; `maintain.Sweep` calls it with the embedder's model id; an EMPTY keep set is a no-op (a process that cannot name the live collection must not delete it). SQLite + Postgres implementations, 5 store tests + 5 maintain tests |
| FR-STORAGE-02 | The reclaim pass is a FLEET, not one store | **DONE** | The maintenance pass ran on the DEFAULT project's store only. A serving process fronts every `LEANKG_PROJECT_DIRS` project (286 on the self-host) and the routed projects accumulated orphans with nothing reclaiming them. `maintain.RunFleet` sweeps the server's project plus every routed project, each opened for the pass and closed again, and only when its store already exists on disk (opening a missing one would CREATE it and its schema for a project nobody indexed). Live: a three-project server swept all three (`maintain: swept … 1 stale collection(s)` per project) |
| FR-STORAGE-03 | The sweep is part of the maintenance pass, and it runs BEFORE the vacuum | **DONE** | The sweep returns rows to SQLite's freelist; the vacuum hands the freelist to the filesystem. The other order reclaims the space an interval late, and the vacuum decision reads a FRESH space probe (a store whose freelist was empty before the sweep may hold megabytes after it). `leankg vacuum` now reports what it swept; `leankg gc --keep-model ID` exposes the same purge to an operator with no server in front of the store |
| FR-STORAGE-04 | The reclaim gap was invisible because nothing measured it | **DONE** | 2.9 GB of LeanKG footprint on the self-host, itemized: a 1.2 GB bulk index of the portfolio root that NOTHING could reach (not in `LEANKG_PROJECT_DIRS`; the server rejects it by absolute path; its embed run had failed 46,927 times so it held 0 vectors), 538 MB of stale binary copies, a 117 MB manual backup, 27 MB of dead collections, plus stray legacy stores. Freed 1.84 GB — total 3,482 MB → 1,639 MB. The retention audit that produced those numbers is the substance of this row: telemetry sweep (30d window, 0 rows older), hourly maintenance pass, `gc`, `vacuum`, `projects --prune` (43 → 14 registrations) all verified WORKING; the gaps were G1 dead collections, G2 no store-size cap, G3 registry keeps stale counts for a live dir with a deleted store (by design, portfolioreg.go:429-431), G4 no cleanup of stray artifacts, G5 no fleet disk budget, G6 `leankg-embed run` needs `LEANKG_EMBED_BASE_URL` (the sidecar's :8080 collides with a served project) |
| FR-STORAGE-05 | **INCIDENT — the first fleet run dropped three projects' only collection (30,680 vectors)** | **DONE (fixed) — repair in progress** | The keep set is the server's embedder model id, but a PROJECT may be on another model: `svc-a`, `svc-b` and `svc-c` were embedded under `local` (the old default) while the server reports `embeddinggemma-2`, so the sweep saw "a collection outside the keep set" and dropped the store's ONLY collection. Those projects' L3 was already degraded — but the vectors were their searchable content, and the operator needs them (or a re-embed) either way. **Rule now: drop a stale collection only when the store HAS the keep collection; a store that has not caught up with the current model is BEHIND, not STALE.** Pinned by `TestDeleteStaleStampsKeepsACollectionTheStoreDoesNotHaveTheKeepFor` + `TestPassKeepsACollectionWhenTheKeepOneIsAbsent` — the E2E that should have caught it seeded the keep collection in every fixture and passed for the wrong reason; the fleet was the first place the gap showed. **Repair:** the three projects are being re-embedded under `embeddinggemma-2` through the home-Mac tunnel (the local llama.cpp is too old for `gemma-embedding2`, so the tunnel is the only path — ~114 vectors/min, ~3 h for the largest). That repair also fixes their L3, which the sweep did not: their collection was never searchable by the server before either. The fixed binary is live; its first fleet pass reclaimed 16.8 MB from `svc-a` and dropped nothing. **Closed 2026-10-20 (#541):** the re-embed finished — all three projects carry a collection under `embeddinggemma-2` (22,164 / 5,333 / 3,291 vectors) and their L3 is live again — so the next fleet pass found the OLD collections stale and reclaimed them: 22,064 + 5,332 + 3,284 vectors, the same 30,680 rows the incident dropped, now dead under an id nothing queries. Every store in the 285-project fleet now carries exactly ONE collection (the live one), and the live collection survived in all three — the BEHIND-not-STALE guard did not fire, because the stores had caught up by then |

**Left alone on purpose:** the `leankg writer` gets the orphan sweep and the vacuum but NOT the stale-collection purge — it has no query embedder, so it cannot name the live collection, and dropping a collection is not recoverable while leaving one behind only costs disk.


## v4.18-serve-bind-loopback — a wildcard bind is refused, not warned about (2026-10-21, branch `fix/serve-bind-loopback`)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-SERVE-01 | A non-loopback MCP/REST/ConnectRPC bind is REFUSED when no auth token is configured | **DONE** | `internal/servebind.Check` (the policy, mirroring `internal/dashboard.CheckListen`) + `cmd/leankg/main.go` applies it to all three listeners BEFORE any socket binds. The error names both fixes: bind `127.0.0.1`, or `leankg auth token create` / `LEANKG_TOKEN_ADMIN`. The old `warnIfExposed` (warn, then bind anyway) is gone |
| FR-SERVE-02 | The ConnectRPC listener had NO exposure check at all | **DONE** | It was never in the warning path. It is now covered by the same pre-flight check as MCP and REST — `TestServeBindRefusesExposedRPCAndMCP` refuses `--rpc :PORT` and `--http :PORT` with the same message |
| FR-SERVE-03 | The UI listener stays public (the Render demo serves `--read-only --ui :${PORT}`) | **DONE (deliberate exception)** | The demo path is unchanged: the UI listener keeps its loud warning, not a refusal. The refusal covers only the three data listeners |
| FR-SERVE-04 | Loopback REST keeps working — the omp memory backend depends on `http://127.0.0.1:9700` | **DONE** | `TestServeBindAcceptsLoopbackREST` starts the REST listener on `127.0.0.1` with no token and it comes up. The default MCP bind stays `127.0.0.1:9699` |
| FR-SERVE-05 | The shipped commands are loopback-correct | **DONE** | `AGENTS.md` (CLI table + self-host runbook), `README.md`, `scripts/install-go.sh` and the xdev autoStart recipe now show/bind `127.0.0.1` instead of the wildcard `:9699` / `:8080` / `:9700` |

**Why:** with the auth gate off, every caller resolves to Admin, so a wildcard bind put the project graph, the file reader and the memory write path on the LAN — measured 2026-10-21, a LAN POST to the REST listener answered `{"written":1}`. The old code logged that risk and bound anyway; a warning is not a control.

**Verified:** `go build -p=2 ./...`, `go vet ./...`, `gofmt` clean, `go test ./cmd/leankg/ ./internal/servebind/ -count=1` green. The regression test fails on `origin/main` (the pre-fix server binds the wildcard and answers) and passes on this branch (it refuses with the fix named).

## v4.15 — session telemetry, efficiency metrics and the web dashboard (2026-10-10, branch `feat/v4.15-dashboard`)

Design, decisions and gates: [`plan-dashboard.md`](plan-dashboard.md). Capture and transcript reading are off until the owner consents.

| ID | Phase | Title | Status |
|----|-------|-------|--------|
| DS-00 | P0 | Live client probe: clientInfo names + session-id env per agent | TODO — needs one live call per agent on the owner machine |
| DS-01 | P0 | Telemetry config + consent (off by default, per-client transcript grant, `leankg telemetry`) | DONE |
| DS-02 | P0 | Redaction, caps, retention, purge | DONE |
| DS-03 | P1 | Per-user telemetry.db + async batched writer (never blocks a call) | DONE |
| DS-04 | P1 | MCP capture middleware (every method, both transports) | DONE |
| DS-05 | P1 | Client + session identity (stdio env, HTTP headers) | DONE |
| DS-06 | P1 | Outcome classifier (ok / low-conf / degraded / zero-hit / cold / stale / error / refused / timeout) | DONE |
| DS-07 | P1 | Honest tokens: pre/post budget, file-read baseline, tokens saved | DONE |
| DS-08 | P1 | REST, Hindsight and ConnectRPC capture | DONE |
| DS-09 | P1 | Memory events + real recall scores + replaced count | DONE |
| DS-10 | P2 | sessionlink framework: read-only, consent-gated, lazy linking | DONE |
| DS-11 | P2 | Claude Code transcript adapter | DONE |
| DS-12 | P2 | pi-family adapter (pi, omp, xdev) | DONE |
| DS-13 | P2 | opencode adapter (SQLite, read-only) | DONE |
| DS-14 | P2 | Grok CLI adapter (experimental until probed) | DONE (experimental) |
| DS-15 | P2 | Codex + Gemini CLI adapters (experimental) | DONE (experimental) |
| DS-16 | P2 | Session outcome metrics | DONE |
| DS-17 | P2 | Context-use signals (used hits, fallback, re-query) | DONE |
| DS-18 | P2 | Turns/time saved: observational panel + controlled A/B import | DONE |
| DS-19 | P2 | Memory effectiveness metrics | DONE |
| DS-20 | P3 | `leankg dashboard` web mode (loopback, opens browser; `--format` keeps text) | DONE |
| DS-21 | P3 | `/api/dashboard/v1` read API + consent | DONE |
| DS-22 | P3 | `ui-dashboard/` SPA (React 19, Vite, Tailwind 4, shadcn, assistant-ui) | DONE |
| DS-23 | P3 | Session replay on assistant-ui (read-only external store) | DONE |
| DS-24 | P3 | Consent UX (first-run screen + Settings) | DONE |
| DS-25 | P3 | Build + embed (`make go-ui-dashboard`) | DONE |
| DS-26 | P4 | Ask-about-my-metrics chat | DEFERRED — needs an LLM provider decision |
| DS-27 | P4 | PostgreSQL telemetry store | DEFERRED |

## v4.18-no-migrate-on-read — a read must not rewrite the store it reads (2026-10-21, branch `fix/no-migrate-on-read`)

| item | status | evidence |
|---|---|---|
| A read migrated the store it read | **MEASURED** | `Config.open` (`internal/projects/projects.go`) called `st.Migrate()` after opening a ROUTED project's store — so a read-intent query rewrote the schema of a store that was behind, in the read path |
| A read CREATED a project that was never indexed | **MEASURED** | opening a missing store read-write creates it: the engine's probe left the file behind after a read, and a read-write open with no schema answered `no such table: code_elements` — a broken store, materialised by a question |
| The per-request intent cannot reach the open | **MEASURED** | `Router.Open` opens with the SERVER context and caches one handle per project dir; the HTTP MCP surface serves reads AND writes over that same handle |
| The router follows the rule the codebase already had | **DONE** | `store.Exists` + `store.SQLitePath` (`internal/store/existence.go`, new) — a `stat` for sqlite, a read-only probe for postgres, never a write; the same rule `maintenanceStoreExists` applies to the maintenance fleet |
| A project with no store is refused, not created | **DONE** | `Config.open` refuses: *"project alpha is not indexed: no store at …/.leankg/leankg.db — run `leankg index …` to create it"*; nothing is left behind — no store, no schema, no `.leankg/` directory |
| The write path owns the schema | **DONE** | `Engine.Import` migrates the store it is about to write to, for the store-writing actions (`docs`, `prd`, `repo`, `dir`, `ontology`); the memory actions write markdown files and the compress read reads, so neither migrates; a read-only store is left alone and the write reports the refusal itself |
| PostgreSQL covered | **DONE** | `(*PGStore).Mode()` — the PostgreSQL twin of `(*Store).Mode`, so the read-only check covers both backends |
| The regression tests | **DONE** | `internal/projects/read_does_not_migrate_test.go` (a read leaves `schema_migrations` untouched on a genuine pre-017 store; a project with no store is refused and leaves nothing behind) and `internal/core/import_migrates_test.go` (an import migrates the store it writes to). All three fail before the change and pass after it |

**Why:** the schema is the writer's to maintain. A reader that migrates on open makes the drift invisible, creates stores for projects nobody indexed, and makes the fleet doctor's verdict depend on who looked first.

## v4.14 — retrieval + safety fix wave (2026-10-08, branch `fix/v4.14-retrieval-safety`)

Root causes, designs, tests and PR order: [`plan-v4.14-retrieval-safety.md`](plan-v4.14-retrieval-safety.md). P0 ships first and independently; RS-10/11/14 ship together (one `leankg-embed full`).

| ID | Phase | Title | Status |
|----|-------|-------|--------|
| RS-01 | P0 | Confine every path-taking argument (`import read`, `query compress`, `query lsp`, `import docs/prd/ontology`, dashboard) via `os.Root` | DONE |
| RS-02 | P0 | Refuse non-project index roots; persist `index_root` tripwire; propagate request cancellation | DONE |
| RS-03 | P0 | Loopback default for `--http`; warn on non-loopback + ungated MCP/REST | DONE |
| RS-04 | P0 | Shape-aware token budget — never drop the primary payload or envelope keys; one cap per shape | DONE |
| RS-05 | P1 | No ghost vectors: INNER JOIN on both backends + orphan sweep after index/embed runs | DONE |
| RS-06 | P1 | `memory rename` honors top-level `new_path`; schema↔struct parity test | DONE |
| RS-07 | P1 | Native REST retain reports written/skipped; absent cursor = no gate | DONE |
| RS-08 | P1 | `import docs` anchors relative paths to the project | DONE |
| RS-09 | P1 | Empty lists are `[]`, never `null` (shape test) | DONE |
| RS-10 | P2 | Leading doc comments become part of element content | DONE |
| RS-11 | P2 | Embedding document = kind + name + path + content; one builder for run/full/NDJSON; `ChunkerVersion` 3 | DONE |
| RS-12 | P2 | SQLite hybrid L3 via `FuseRRF`; prose queries route to hybrid | DONE |
| RS-13 | P2 | Identifier-split `terms` column in both FTS backends | DONE |
| RS-14 | P2 | Fingerprint the served local model from llama-server `/props`; budget from `n_ctx` | DONE |
| RS-15 | P2 | Query truncation; `query_embedder.reachable` in status; correct degrade guidance | DONE |
| RS-16 | P2 | BGE query instruction prefix (eval-gated) | REJECTED — no gain on the fused rung (MRR 0.722 → 0.711) |
| RS-17 | P2 | Long-element chunking (deferred, eval-gated) | REJECTED — three chunking variants each cut code-question MRR 0.07–0.13 |
| RS-18 | P3 | One BM25 memory index (files + bank rows, `porter unicode61 remove_diacritics 2`) | DONE |
| RS-19 | P3 | Dense memory recall fused by RRF (deferred) | DONE — dense arm fused by RRF above the calibrated noise floor; paraphrase recall 2/8 → 7/8 |
| RS-20 | P3 | Retain cursors stored in the memory index (no full JSONL scans) | DONE |
| RS-21 | P3 | MCP `query action=memory` view/snapshot; and the ConnectRPC `MemoryRead` answering the same vocabulary (session_recall/memories were MCP-only, so a second-wire client could not run the agent protocol's "recall at session start" command) | **DONE** (#494: RPC routes through the same dispatcher as MCP/CLI; a side effect is a superfluous-WriteHeader warning in an existing RPC test disappeared — the old path double-wrote the header) |
| RS-22 | P4 | Delete dead `ToolAliases` / `ResolveEnvelope` | DONE — aliases stay retired; refusal names the replacement |
| RS-23 | P4 | Project-relative paths in errors and payloads | DONE |
| RS-24 | P4 | Dashboard `/api/query` honors `params.limit` | DONE |
| RS-25 | P4 | `status.embedding_coverage` | DONE |
| RS-26 | P4 | Document that `memory create` overwrites | DONE |

## v4.19.1-reconcile-refreshes-the-inventory — a reconciled store is not a stale one (2026-10-22, branch fix/reconcile-heal-inventory)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-RI-01 | A reconcile makes the store's summary match the store | **DONE** | Freshness is DERIVED: `internal/store/backend.go:319-336` compares the inventory's seq with the write watermark, and a delete advances that watermark (`DeleteByFile` and `DeleteFileRecord` both call `BumpWatermark()`). So the v4.19 reconcile made the two projects it touched report **`possibly_stale`** — the signal said "the tree may have moved" about a store that had just been made to MATCH the tree, and the doctor's hint was "re-index the stale projects". `internal/maintain/reconcile.go` now makes the store's summary match the store (`healInventory`): the inventory is refreshed whenever it is behind the watermark — because this pass deleted content, or because an earlier pass did. The refresh is CONDITIONAL, because every content-writing path refreshes the inventory already (the CLI index, the core import, the watcher, the embedder, `gc`), so the hourly pass does not write to every store every hour; and it heals the two live projects the wave's first pass left saying `possibly_stale`. Tests `TestReconcileKeepsTheStoreFresh` — FAIL on `origin/main` ("the store reports \"possibly_stale\" after the reconcile, want \"fresh\""), PASS with the fix; `TestReconcileHealsAnInventoryLeftBehind` — FAIL on `origin/main` ("the pass must heal the inventory it left behind"), PASS with the fix. |
| FR-RI-02 | The inventory's counts follow the store | **DONE** | The inventory is the store's own summary of what it holds, so a reconcile that removed content must leave the summary matching the store. Test `TestReconcileRefreshesTheInventoryCounts` — FAIL on `origin/main` ("the inventory says 2 elements, the store holds 1"), PASS with the fix. |

## v4.19-reconcile-with-head — the store mirrors the tree, and the payload says so (2026-10-21, branch fix/reconcile-with-head)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-REC-01 | The hourly fleet pass reconciles the store with the project's HEAD | **DONE** | `internal/maintain/reconcile.go` — `ReconcileHead` removes the store content of the paths HEAD no longer contains. It reuses the index's own delete step (`index.DeleteFiles`, extracted from the index run) instead of a second copy of the delete logic. Wired into the fleet pass (`internal/maintain/maintain.go`), before the reclaim pass, so the space the deleted rows leave behind is returned in the same pass. |
| FR-REC-02 | The delete is provably scoped to git-indexed stores | **DONE** | Three conditions, all required: (1) the store's recorded index root is a git repository with a READABLE HEAD — an unborn or unreadable HEAD deletes nothing; (2) the stored `code_files.content_hash` for that path starts with `git:` — the marker the git-object index writes, so a filesystem-scanned store (SHA-256 hashes) can NEVER be pruned against a tree it knows nothing about; (3) the path is ABSENT from HEAD — a path HEAD contains is never deleted, whatever mode it has. Pinned by `internal/maintain/reconcile_test.go`: `TestReconcileHeadRemovesPathDeletedFromHead` (the path's elements, relationships AND vectors are gone), `TestReconcileHeadKeepsPathStillInHead`, `TestReconcileHeadLeavesFilesystemStoreAlone` (a store whose hashes are SHA-256 is not touched even when pointed at a git repo whose HEAD lacks the path), `TestReconcileHeadNoRepositoryDeletesNothing`, `TestReconcileHeadUnbornHEADDeletesNothing`. |
| FR-REC-03 | The fleet pass actually does it (wiring, not just the helper) | **DONE** | `internal/maintain/fleet_reconcile_test.go` — `TestFleetPassReconcilesStoreWithHEAD` drives `RunFleet` itself: a file deleted and committed, then the hourly pass runs, and the stale elements are gone. Verified to FAIL on `origin/main` (the pass leaves them) and to PASS on this branch. |
| FR-REC-04 | The payload tells the truth about the tree | **DONE** | `internal/store/headstate.go` records the git commit id the store was indexed from (namespace `index`, key `head` — the same kv table the index uses for its root marker) and compares it with the current HEAD. `status` gains **`head_sync`**: `match` | `stale` | `unknown` (`unknown` = not git-indexed, head id never recorded, or HEAD unreadable — never a freshness claim that was not proven). Pinned by `internal/core/headstate_test.go`: `TestStatusHeadSyncTellsTheTreeMoved` (match right after indexing → stale after a commit deletes a file → match after re-indexing) and `TestStatusHeadSyncUnknownWithoutGit`. |
| FR-REC-05 | The recorded id and the stored content describe one tree | **DONE** | The index lists the blobs of the commit HEAD names AT THAT MOMENT (`gitobj.HeadSnapshot`) and records that commit — so a HEAD that moves mid-run cannot make the store claim a commit it never read. `internal/index/index.go` records the id at the end of a successful run; a filesystem-scanned store records the EMPTY id (it was not built from a git tree, and claiming one would be a lie the reconcile would act on). |
| FR-REC-06 | The existing freshness semantics are untouched | **DONE** | `store.Freshness` is not modified: `fresh`/`possibly_stale`/`cold` keep their exact meaning (the doctor and the fleet read them), and `head_sync` is a NEW field beside them. An UNCHANGED head id is not rewritten (`store.SetHead` compares first), so a no-op index run does not bump the write watermark and turn a fresh store `possibly_stale`. |
| FR-REC-07 | Gates | **DONE** | `go build -p=2 ./...`, `go vet ./internal/maintain/ ./internal/core/ ./internal/index/ ./internal/store/ ./internal/gitobj/`, `gofmt -l cmd internal` empty, `go test ./internal/maintain/ ./internal/core/ ./internal/index/ ./internal/store/ ./internal/gitobj/ -count=1` green. |

**Why:** a store is a copy of a tree, and nothing kept the copy honest —
1,397 paths and 13,006 elements of one project (59 %) had been deleted from
its repository 5.3 days earlier and were still being served, while every
store in scope reported `freshness: fresh`. Freshness could not say
otherwise: it compares two counters inside the SAME database, so it can
prove the store has not been written since the inventory snapshot, and never
that the tree has not moved.

**The safety gate is the point.** A wrong delete destroys live,
still-queried content, so the reconcile deletes a path only when the
recorded root is a git repository with a readable HEAD, the stored content
hash for that path starts with `git:` (the git-object index's marker), and
the path is absent from HEAD. A store that was not git-indexed records a
SHA-256 hash instead, so **it can never be touched by this pass**.

## v4.18-stamp-pre017 — the L3 rung names the read error instead of a collection that was never missing (2026-10-21, branch fix/stamp-pre017)

**Why:** a store that has not run migration 017 made every stamp read die
with `no such column: text_cap`, and `core.rungSemantic` swallowed that
error into "no vector collection for model X" — naming a cause that was
false about a store holding 2314 vectors, and sending the operator to
rebuild a collection that was there all along.

| item | status | evidence |
|------|--------|----------|
| Stamp read on a pre-017 store | DONE | `internal/store/stamp_pre017_test.go` — `TestStampReadsPre017Store` (real pre-017 fixture: the engine's own migration DDL up to 015, 017 NOT applied; reads back with `text_cap` 0 and the identity intact) and `TestStampAfterMigratingPre017Store` (the migration still turns the store normal: legacy row "cap never recorded", a fresh write records its cap) |
| Stamp write on a pre-017 store | DONE | `TestWriteStampOnPre017Store` — the upsert carries only the columns the schema has, so the write does not die with "no such column" either |
| PostgreSQL twin | DONE | `internal/store/stamp_pre017_pg_test.go` — `TestPGStampReadsPre017Store` / `TestPGStampAfterMigratingPre017Store` against a real pre-017 PG schema (migrations to 016), gated on `LEANKG_TEST_PG_URL` like the other PG tests |
| Degrade reason separates "unreadable" from "missing" | DONE | `internal/core/l3stampreason_test.go` — `TestL3DegradeReasonNamesUnreadableStamp` (the reason names the read error and does NOT claim a missing collection) and `TestL3DegradeReasonStillSaysNoVectorCollection` (a collection that genuinely does not exist still says "no vector collection") |
| Read shape follows the schema | DONE | `internal/store/vectors.go` + `internal/store/store_pg.go` — the optional columns are probed per call (`pragma_table_info` / `pg_attribute`); an absent one is projected as its documented default (`text_cap` 0 = "cap never recorded"), so the row shape never changes with the schema version |
| Gates | DONE | `go build -p=2 ./...`, `go vet ./...`, `gofmt` clean, `go test ./internal/store/ ./internal/core/ -count=1` green (embed env cleared) |
| Fail-on-main proof | DONE | each new test fails on `origin/main` — the store tests with the defect's own `no such column: text_cap`, the core test with the false reason `"no vector collection for model deterministic-4; degraded from L3"` — and passes on this branch |

## M10 — self-host dogfood loop (v4.11.0, the operating plan)

| ID | Title | Priority | Status | Gate / exit criteria |
|----|-------|----------|--------|----------------------|
| FR-SELF-01 | Bootstrap the self-host: dynamic `leankg serve --http :9699 --rest :9700 --ui :9701 --memory --embed-provider local` over this repo (9700/9701 — the live onegw gateway owns 8080); index + embed (pinned `LEANKG_EMBED_*` identity) + memory live | **P0** | **DONE 2026-09-14 (v4.11.2)** — sidecar: `llama-server` bge-small-en-v1.5 f16 GGUF @ 127.0.0.1:8085; store: 9,025 elements / 19,662 edges / 8,989 vectors (coverage 0.9984, chunker-v2 stamp `ea104dace…`); gates verified live: `/health` ×3, L1/L2/L3 with provenance (L3 = cosine on real vectors), retain→recall survives restart, `doctor --deep` 0-fail after the wave's `leankg gc` run | exit criteria all met — evidence in [§v4.11.2](prd.md#v4112-selfhost-validated--the-self-host-ran-on-itself-every-defect-it-found-is-fixed-2026-09-14) |
| FR-SELF-02 | Build LeanKG with LeanKG: every exported-symbol change informed by `impact`/`callers`, every close by tested-by/traceability, every session-open by `session_recall`; wrong answers filed as engine defects, fixed failing-test-first against this repo's data, re-indexed, re-asked | **P0** | **IN_PROGRESS 2026-09-14** — running since v4.11.2; cumulative output: 12 engine defects found by the loop and fixed failing-first (#401 embed budget/shrink-seed + poison-item fallback + `gc` verb + held-lock probe + test hermeticity; #405 shrink-retry + embed-verb positional; #409/#406 three honest classifications + two inventory-refresh carry-ins; #411 vector reclaim — `gc` now reclaims orphaned vectors, closing the residue its own report surfaced). v0.32.0 shipped the first three waves. **2026-10-03 (v4.13.6-sidecar-adopt): 13th+14th — one unusable query embedder no longer kills the server** (`StartSidecar` adopts a sidecar already serving its port instead of spawning a rival into it; `serve` degrades to no-L3 instead of `log.Fatal`, found because `xdev mcps` reported `leankg unreachable` while the recipe was correct — see prd.md v4.13.6). |
| FR-SELF-03 | Scale to nested-repo parents: add small parents one repo at a time via registry + `LEANKG_PROJECT_DIRS` (T0 manifest, T1 hot-set cap 8, zero eager indexing). Hard guard: never bulk-index the `freepeak` root (99,574 files, multi-GB store) | P1 | **IN_PROGRESS 2026-09-14** — verified: `games/` registered T0 (zero eager; classified `MANIFEST`/`not_indexed` honestly per #409); children `the-survival` (132/132, Godot profile) + `sketchpocalypse` (244/244, TS profile) embedded Coverage 1.0; portfolio fan-out attributes per child with no restart; stale fixture registrations pruned via `projects --forget`. Next: one child at a time (retrogames, then the bigger repos only while fleet stays honest) |
| FR-SELF-04 | Keep building, keep fixing: the loop is the end state — every wave surfaces defects, engine fixes ship via release-please, this PRD + tracker stay the status ledger | **P0** | TODO (steady state after S1–S3) | Dogfood-found defect rate > 0 with fix rate keeping pace; no milestone regresses; self-host up whenever development happens |

The deploy/brand/module surface FR-SELF-01 was gated on shipped as `REL-SHIP-01..04` (§Done).

## v4.19-scheduled-reclaim-real — the hourly pass does its job, and says so (2026-10-21, branch fix/scheduled-reclaim-real)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-SR-01 | The reclaim floor is the caller's, and the built-in one is gone | **DONE** | `internal/maintain/maintain.go`: `minFreeBytes = 1 << 20` deleted; `Options.MinFreeBytes` is now 0 = reclaim whenever there is a freelist, negative = never. Live measurement: every store's freelist sat below the old floor (leankg: 745,472 B against 1,048,576 B), so the hourly pass freed 0 bytes fleet-wide. Test `TestPassReclaimsAFreelistBelowTheOldOneMegabyteFloor` — FAIL on `origin/main` ("the pass skipped a 90112-byte freelist"), PASS on this branch. |
| FR-SR-02 | The scheduled pass prunes the append-only ledgers | **DONE** | `context_metrics` (6,166 rows live, ~167/day, `is_deleted` never set anywhere) is pruned through the existing `CleanupMetrics` window (`internal/metrics.DefaultRetentionDays`); `embed_runs` (36 rows, id 21 stuck `running`) is trimmed by the new `Backend.PruneEmbedRuns`, which closes stuck runs out and never deletes the newest row (it names the live collection). The one-shot `leankg vacuum` does not prune — it stays a space-reclaim tool. Test `TestRunFleetPrunesTheOldMetricRows` — FAIL on `origin/main` ("the fleet never pruned the metric ledger: 2 rows remain"), PASS on this branch. |
| FR-SR-03 | The writer passes a keep set, derived per pass | **DONE** | `cmd/leankg/wire.go` passes `Options.KeepModelIDsFunc`, which asks `store.CurrentModelID` (the newest embed run's model) at every pass — a keep set frozen at start-up would delete the collection a re-embed had just created. Tests `TestSweepDropsTheStaleCollectionWithTheKeepFunc`, `TestCurrentModelIDNamesTheNewestRun`. |
| FR-SR-04 | The keyword index is compacted on a slow cadence | **DONE** | `Backend.CompactFTS` (SQLite: `INSERT INTO elements_fts(elements_fts) VALUES('optimize')`; PostgreSQL: a no-op, because its keyword rung is a GIN-indexed `tsvector` column, not a segment list). The repo carried **zero** optimize/merge/rebuild calls; the FTS tables hold **43,370,176 B — 31 % of the 138,678,272 B store** — and the segment structures inside them (`elements_fts_data` + `elements_fts_idx`) held 16,728,064 B, which one compaction merges down to 10,575,872 B (**6,152,192 B reclaimed**) with every keyword row intact (11,584 → 11,584). Tests `TestSweepCompactsTheKeywordIndex`, `TestCompactFTSKeepsEveryRow`, `TestCompactFTSRefusesAReadOnlyHandle`. |
| FR-SR-05 | A pass that does nothing says so | **DONE** | `RunFleet` logs bytes reclaimed, metric rows pruned, embed-run rows pruned, stuck runs closed and indexes compacted — on the first pass and then on a low cadence. Before, `RunFleet` logged only on failure, which is why a sweep that did nothing ran for weeks unnoticed. Test `TestRunFleetLogsWhatThePassDid` — FAIL on `origin/main` ("the fleet never logged what the pass did"), PASS on this branch. |

## v4.18-status-health-signal — healthy is derived, not asserted (2026-10-21, branch fix/status-health-signal)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-STAT-01 | `status.healthy` is derived from the reads the payload publishes, not asserted | **DONE** | `internal/core/core.go` assigned `"healthy": true` as a constant — the only assignment in non-test code. The rule now: healthy is true iff every read that feeds a published field succeeded. The inventory counts already fail the whole call when unreadable, so the embeddings layer (the one read that could still degrade a delivered payload) decides it. A store whose `emb_stamp` listing fails is NOT healthy. |
| FR-STAT-02 | A failed embeddings read is NAMED in the payload, not swallowed into an empty list | **DONE** | `embeddingsState()` swallowed a failed `Stamps()` read and returned `[]map[string]any{}`, so the payload said "no embeddings configured" while the store held thousands of vectors. The error is returned now; the payload carries `embeddings_error` with the cause, and the `embeddings` list is published as null (unknown) rather than an empty array — an empty ARRAY still means "read succeeded, nothing embedded". A per-model vector-count failure is reported the same way (the countable models are still published, the failed one is named). |
| FR-STAT-03 | Provider reachability is a SEPARATE fact and never folds into `healthy` | **DONE** | `query_embedder.reachable` (with its own `error`) stays independent: an unreachable query provider degrades the L3 rung, it does not make the store unreadable. Pinned by `TestStatusProviderUnreachableIsNotUnhealthy`. |
| FR-STAT-04 | A healthy payload is unchanged | **DONE** | Same fields, same `healthy: true`, no `embeddings_error` key on a healthy store; the golden status payload (`testdata/golden/status.json`) still matches byte-for-byte and `go test ./internal/golden/` is green. |
| FR-STAT-05 | Regression test that fails on the pre-fix code | **DONE** | `internal/core/statushealth_test.go`: `TestStatusUnhealthyWhenEmbeddingsReadFails` (verified to FAIL with `origin/main`'s `internal/core/core.go` in place, PASS after), `TestStatusHealthyStoreReportsHealthy`, `TestStatusHealthyStoreWithoutEmbeddings`, `TestStatusProviderUnreachableIsNotUnhealthy`. `go build -p=2 ./...` and `go vet ./...` clean; `go test ./internal/core/ ./internal/mcp/ -count=1` green with the embed env cleared. |

**Why:** a health field that is a constant reports FALSE HEALTH — it says the
store is fine in exactly the situation where the operator most needs to know
it is not, and the swallowed read turned "the embeddings layer is
unreadable" into "there are no embeddings", which is a different fact.

## Done — 2026-09-04 implementation sprint (v4.3.0 wave 1–3)

| ID | Title | Evidence |
|----|-------|----------|
| FR-ZCP-02 | Lazy auto-attach + background first index; silent fallback killed; `freshness: cold` | 0aba41ad + d9ccd8b5 — 13 fr_zcp02 tests; auto-attach default-ON, LEANKG_AUTO_ATTACH=0 opt-out, inline ensure_project_indexed removed from request path, mcp_status carries indexing state. **The silent fallback was still alive in the SELECTOR (2026-10-20, v4.16-project-selector-fail-closed)**: a project name that matched nothing was canonicalized against the server's cwd and the ancestor walk climbed to the cwd — which on the 286-project self-host IS a registered project — so it answered from there. Measured live: `{"project":"totally-not-a-real-project-xyz"}` → the leankg project's status (11,246 elements), `?project=<bogus name>` → HTTP 200. The ancestor walk is for PATHS only now; a name matches a basename or errors; the old test had passed because the test process's cwd was not a registered project |
| FR-ZCP-03 | `leankg_context` capability router with L0–L3 degradation ladder | 4231d256 + a86a771c (kick wiring) — src/mcp/router.rs 1142 lines, 23 unit tests; Tier markers on all 77 tool descriptions; safe_discover de-rotted; kg_semantic_context no-vector degrade |
| FR-ZCP-05 (bridge tier) | pg_trgm fuzzy baseline for the L2 rung | 7d902461 + 3a68d571 — migration 007, fuzzy_find_elements/suggest_element_names seams, trgm_available probe, live tests on throwaway DBs |
| FR-ZCP-12 (T1) | Error catalog + claim hygiene | c5b4b991 + 8c5b9cce — src/errors.rs 14 codes, 43 migrated sites, 4-test CI lint (coverage + dead-entry + completeness, enforcement proven), README tool-count fix |
| FR-ZCP-13 | First-run setup contract + `leankg add` | b251046c — src/setup_config.rs (10 tests), precedence flag>env>stored>TTY-prompt>manual-default, detached background index <2s return, status --json, setup --reset |
| FR-ZCP-01 (clause 2) | Server-initiated roots/list HTTP resolution | **DROPPED 2026-11-18** — was 87e18287 in the Rust line, never ported to Go; HTTP handler is stateless, roots/list deprecated (see In Progress note) |

## v4.19-memory-lifecycle — a memory row the agent cannot delete, and a dedupe that can never fire (2026-10-21, branch fix/memory-lifecycle)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-MEM-01 | A bank row gets a stable content identity, and the write path collapses the duplicates | **DONE** | The dedupe keyed on the row id could never fire (the id is minted per write) and 666 of the 756 live rows had no `document_id` for the rewrite path to select. A row written without a client document id now carries the sha256 of its normalized body as the `document_id` fallback, and the write path drops the rows that identity supersedes before it appends. Client-owned rows (an explicit `metadata.document_id`) are exempt — their replace/append contract is the client's, and a chunked document keeps every chunk. `internal/memory/contentid_test.go` (verified to FAIL on `origin/main`: the bank held 3 rows after 3 retains of one body). |
| FR-MEM-02 | The MCP surface can delete a bank row | **DONE** | The only delete in the system was the REST route, so an MCP client — the primary surface for the omp memory backend — could never remove a memory row. `import action=memory command=delete_document` now removes the rows of one document and answers with the count, resolved through the one bank-resolution path (`memory.WriteBank`). `internal/mcp/delete_document_test.go` (verified to FAIL on `origin/main`: "unknown memory command \"delete_document\""). |
| FR-MEM-03 | Compaction rewrites the bank JSONL | **DONE** | `Compact()` touched only the FTS side tables, so the duplicates stayed in the file that is the source of truth (~88.6 KB/day, ~45 rows/day). The compaction now rewrites every bank file with the duplicate rows collapsed — crash-safely (temp file + rename), with unparseable lines kept verbatim and the index re-derived from the rewritten file. `internal/memory/compaction_test.go` (verified to FAIL on `origin/main`: the bank still held 3 rows after the compaction). |
| FR-MEM-04 | The memory sweep reaches every routed project | **DONE** | The fleet set `Mem` only for the default project, so the routed projects' memory indexes were never compacted (measured: `xdev/.leankg/memory/index.db` at 4 KB plus a 124.8 KB WAL, untouched for a week). The fleet builder now opens the memory layer of every routed project that HAS one; a project without one is skipped, because opening the layer creates the tree. `cmd/leankg/fleetmemory_test.go` (verified to FAIL on `origin/main`: the fleet had no memory layer for a routed project). |
| FR-MEM-05 | The stale memory vector collection is swept | **DONE** | `dense.go` keys vectors by model, so a collection under a model id nobody queries any more was never collected: 427 vectors (655,872 B) under `local|bge-small-en-v1.5-f16.gguf|local|384` next to the live collection's 690 rows (1,413,120 B). The sweep mirrors the store-side stale-stamp sweep — the collections that are not live go, and with no live collection known nothing is dropped at all. `internal/memory/lifecycle_test.go` (verified to FAIL on `origin/main`: the stale collection still held 2 vectors). |

## v4.18-cmd-verb-surface — a verb that opens a store read-write creates one, so it must ask first (2026-10-21, branch fix/cmd-verb-surface)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-VERB-01 | `metrics` refuses a project that has NO store, and creates none | **DONE** | Opening a missing store read-write CREATES it, so `leankg metrics` materialised `<dir>/.leankg/` for a project nobody indexed. It now asks `maintenanceStoreExists` (the CLI's shared guard, `cmd/leankg/main.go:719`) first and refuses with doctor's shape: `FAIL not indexed: no store at <path> (project <dir>)` + the `leankg index .` fix, exit 2, on stderr. The verb still opens read-write — `--reset`/`--cleanup`/`--seed` write, and `Migrate` must be able to add the telemetry ledger table (migration 011) to a store created before it. |
| FR-VERB-02 | `dashboard --format text\|json` refuses a project that has NO store, and creates none | **DONE** | Same guard, same refusal. The text/JSON mode reads the project store, so it requires one; the WEB dashboard serves the telemetry ledger from `$HOME` and never opens a project store, so it is untouched — the guard sits AFTER the web-mode routing. |
| FR-VERB-03 | `migrate --project <dir>` refuses a project that has NO store, and creates none | **DONE** | Same guard; the refusal names `leankg index .` as the command that creates the store and applies every migration, so `leankg migrate` then reports them up to date. `TestMigrateCLI` now seeds the state it means to test — "a store whose migration ledger is empty", what a project indexed by an older leankg looks like — because `migrate` no longer creates the store itself. |
| FR-VERB-04 | The refusal is a DIAGNOSIS, not a payload | **DONE** | The message goes to stderr (these verbs print their payload on stdout — a metrics summary, a dashboard table, a migrate result are all stdout contracts) and stdout stays EMPTY, so a JSON consumer never sees a half-written document. Exit code 2, doctor's FAIL code. |
| FR-VERB-05 | One guard, not two — the shared one | **DONE** | The check reuses `maintenanceStoreExists`, the definition the maintenance fleet already uses, so the fleet and the verbs can never disagree about a project. Two resolutions it does not model are answered alongside it: a standalone store (FR-P2 — `LEANKG_DB_PATH` / `leankg.yaml db.standalone_db_path`) is the configured FILE, and the postgres DSN a verb opens is the PROJECT's (`projectcfg.PGURL`) — the shared guard probes with the environment alone. A postgres probe that fails for any reason OTHER than a missing schema is not a verdict about the project, so the verb proceeds and its own open reports the real error. |
| FR-VERB-06 | Regression test that fails on the pre-fix code | **DONE** | `cmd/leankg/verbstoreguard_test.go`: `TestWriterVerbsRefuseAnUnindexedProject` (four verbs against a store-less project: exit 2, "not indexed" on stderr, empty stdout, and NO `<dir>/.leankg` afterwards — verified to FAIL on `origin/main`, where each exited 0 and left a store behind) and `TestWriterVerbsStillRunOnAnIndexedProject` (a project that HAS a store keeps working, so a guard that refused everything cannot pass the test above). `go build -p=2 ./...` and `go vet ./...` clean; `go test ./cmd/leankg/ -count=1` green with the embed env cleared. |
| FR-VERB-07 | The repo-wide blast radius, recorded | **DONE** | The portfolio registry holds a row for `<scratch>` (name `tmp`), so a writer sweep materialised `<scratch>/.leankg` — and that ONE stray directory breaks the whole repo test suite, because `internal/projectcfg.FindProjectRoot` walks up and latches onto the first ancestor owning a `.leankg` entry or a `leankg.yaml` (`mkdir -p <scratch>/.leankg` → `FAIL internal/projectcfg`; `rm -rf` → ok). A read verb cannot cause that; three write-ish verbs could. |

**Why:** a verb that opens a store read-write creates one when it is
missing, so "I only wanted to LOOK" is not a state the verb can reach — the
side effect is the store's existence, and a stray `.leankg` in an ancestor
re-points every project-root resolution below it, which is how one
directory broke the entire test suite.

## Todo — live v4.1.x–v4.3.0 items (ordered)

| ID | Title | Priority | Milestone | Supersedes |
|----|-------|----------|-----------|------------|
| FR-ZCP-04 | `leankg install --target opencode\|claude\|codex\|cursor\|omp` — project-less URLs + `--register-cwd` hook — scope: extends existing `connect` writers with opencode+omp targets; `--register-cwd` = session-start hook running `leankg add <cwd>` (persistent cwd→project table stays FR-ZCP-01 clause 3, out of scope); Docker `?project=` is the documented exception; env inventory table + byte-identical config-block snapshot tests per PRD §3.4 | P1 | M2 | FR-ZG-04, US-ZG-04 — **DONE** (opencode + omp writers, projectless URL contract, --register-cwd via install --target/connect; integration suite covers all six clients) |
| FR-FIRST-02 | Memory curation writes honour the advertised tool schema: `ImportRequest` carries the flat `content/old/new/text/file/insert_line/payload/summary/session_id/node_id` fields and folds them into `args` (`args` wins on conflict). Before, a schema-shaped `create` returned `ok:true` and wrote a 0-byte file — silent agent-memory loss, found by validating from a live xdev session | P0 | M4 | FR-ZCP-07, FR-ZCP-14 | | **DONE** — flat fields folded in `core.ImportRequest.withFlatArgs()`, called on the single import entry point `Engine.Import`; verified live 2026-10-10: a schema-shaped `create` with top-level `content` wrote 39 real bytes, not 0 |
| FR-FIRST-01 | First-run path a new user actually walks: `scripts/install-go.sh` works again (stale `cd $WORK/leankg/go` from #403 killed it; output dir collision with the clone), self-verification no longer a swallowed `doctor` FAIL, correct next-steps text, and the stdio client wiring carries `--memory` so the documented two-command install delivers the graph AND the memory layer (`index` prints its next step) | P0 | M2 | FR-ZCP-04, FR-ZCP-13 | | **DONE** — `scripts/install-go.sh` rewritten on the root checkout: clone under `$WORK/src`, build into `$WORK/bin` (no dir collision), `set -euo pipefail` so self-verification aborts instead of swallowing a failure; stdio wiring carries `--memory` unconditionally (`cmd/leankg/connect.go:153`) |
| FR-ZCP-06 | Freshness contract: `freshness: fresh\|possibly_stale\|cold` on every index-backed response; reconciliation off the query path | P1 | M3 | FR-ZG-03, US-ZG-03 — **DONE** (#347: 30s TTL cache off the query path, write-invalidated; is_index_backed_tool covers 38 graph-reading verbs) |
| FR-ZCP-07 | Memory-backend adjacency: mnemopi-compatible bank naming (`<basename>-<wyhash36(cwd)>`, cwd-only), 3-mode scoping, `retained_through_user_turn` cursor, `session_retain`/`session_recall` + `<memories>`-equivalent injection; hindsight-shaped HTTP memory API as upstream `memory.backend: "mcp"` evidence | P1 | M4 | FR-SMA-04, US-SMA-04, US-SM-02 — **DONE** (#357 slice 1; #275 closed the rest: `session_retain` write with the cursor over MCP/REST/CLI, `session_recall` + `memories` injection reads, the scope matrix with strict `ParseScope`, three routes; verified live: `written=2` then `skipped=2, written=0` on re-retain); **Hindsight-wire compat mount DONE** (#414: `serve --hindsight-compat` serves omp's literal client routes — bank PUT, `items[]` retain via `RetainRaw` (cursorless), tag-filtered recall → `{results:[{text}]}`, reflect digest; live-probed against the shipped `hindsight/client.ts` shapes) |
| FR-ZCP-08 | Cross-tool harness hardening: pinned SHAs/prompts, ≥3 trials/arm, judge-blind scorer, zg pitfalls checklist | P2 | M5 | FR-ZG-05, US-ZG-05, FR-B05 — **DONE** (lock-file SHAs, prompt_version+SHA, >=3-trials gate, judge-blind score.py, computed pitfalls checklist) |
| FR-ZCP-14 | Memory-backend SERVICE hardening (the LeanKG-as-harness-memory gap list from xdev's `docs/decisions/leankg-memory-backend.md`, items K1/K3/K4/K6): `--memory-global` bank root, the compat read surface (`GET .../stats`, `GET .../memories`, `GET .../memories/{id}`), and the compat mount folded into the auth write gate | P1 | M4 | FR-ZCP-07, FR-SMA-04 — **DONE** (every K item has now landed with a PR: K1 global root #463, K3 read-by-id/list + K4 stats 404 + K6 auth hole in v4.13.0-memory-service (#414 carries the mount those three ride on; the gaps closed in the v4.13.0 wave 2026-09-17), K8 retain idempotency v4.13.7 (2026-10-07) (`document_id` upsert + documents DELETE + Hindsight `tags_match` semantics with filter-before-limit), K5 honest reflect #470, K2 first-class tags #472, K7 recall ranking #479, K9 xdev connect target #467; the M4 milestone row was closed on that evidence 2026-10-11). Previously **IN_PROGRESS** — K5 honest reflect is DONE (#470) and K2 first-class tags is DONE (#472): session_retain takes a tags field (list or one comma-separated string) persisted on the row, the MCP schema advertises it, and REST /api/v1/memory/session/retain accepts it: a reflection is now mirrored into the memory tree through the layer's own write path, so recall can rank it (it was previously a private diary in .leankg/reflections)) | — **K9 DONE (#467, corrected in #468, labelled in #469): `ClientXdev` target writes `$XDEV_AGENT_DIR/mcp.yml` (YAML, read-modify-write, siblings preserved) with an autoStart block limited to xdev's own `AutoStartConfig` fields — command/args/cwd/env/healthUrl/healthTimeoutSec, all of which xdev reads; pidFile is declared by xdev but not yet read by it, so it is written ready and labelled as such rather than claimed as a fix

| FR-ZCP-09 | Project registry (`public.leankg_projects`) + portfolio scope (T0 manifest inventory, per-child freshness) + cross-schema portfolio queries + memory federation; one indexer slot, hot-set cap, LRU detach-to-cold | **P1** | M6 | **DONE** #376 — Go registry in migration 13 (the sqlite/PG-sibling equivalent of the PG table), hot-set cap `LEANKG_PORTFOLIO_MAX_REPOS` (8) with serving-only detach, per-child RO handles, real ladder per project (no duplicated retrieval path) |
| FR-ZCP-10 | Per-schema migration fleet reconciliation + `doctor --deep` drift check (per-schema ledgers today, nothing fleet-wide) | P2 | M6 | **DONE** #376 — `fleet` leg in `Defaults()`: per-project ledger vs the embedded list (behind/ahead), freshness, totals; a vanished checkout is `MISSING` (informational + the `--forget` hint), not a store failure |
| FR-ZCP-11 | Embedding correctness ported from zvec-grep: pinned model catalog (commit revision + query/document prefixes), model-stamped vectors + hard rebuild guard, chunker-version coupling, 3-signal change detection, per-file atomic replace + truncation accounting, watcher reconciliation, single-flight indexing | **P1** | M7 | FR-EMBED-R4 (supersedes the aspirational perf-only goal with a correctness contract) — **DONE except single-flight** (#279): catalog pinned with revisions/prefixes/dims, `chunker_version` + prefixes in the stamp (migration 15, both engines), whole-identity compare on the read path so drift degrades with the rebuild hint, watcher reconciliation. Single-flight remains open (§6b) |
| FR-ZCP-05 (remainder) | Postgres FTS: `tsvector` + GIN, `websearch_to_tsquery`, RRF fusion in `semantic_search` — the L2 rung's FTS half beyond the landed trgm bridge | P1 | M3 | **DONE** #273 — migration 12 generated `fts` over (name, qualified_name, content) with GIN, `ts_rank` L2 with trigram→ILIKE degrade, RRF fusion of the three arms at L3; verified live on this repo's 11,327-element PG store (`rrf(vector+tsvector)`) |
| FR-3T-01 | Registry: exactly 3 tools — `set` (import repo / nested dir of repos), `get` (query, multi-layer L0–L3 ladder + legacy actions), `status` (health/inventory/freshness); legacy verbs remain valid as per-tool actions | **P0** | M9 | Supersedes FR-ZCP-03 one-tool end-state (verb namespace preserved as actions) |
| FR-3T-02 | SQLite storage backend: cozo-sqlite engine (storage-sqlite feature), per-project `.leankg/leankg.db`, HNSW vectors (cosine dim 384), audit ledger on Cozo relations, migrations standalone | **P0** | M9 | — |
| FR-3T-03 | Session default: SQLite engaged when `LEANKG_DB_ENGINE=sqlite` or `LEANKG_PG_URL` unset; migrate/index/serve run on SQLite; PG reachable via `LEANKG_PG_URL` | **P0** | M9 | — |
| FR-3T-04 | Live validation: this repo indexed into SQLite; 3-tool smoke (search/status/router) over MCP HTTP; persistence across restart | **P1** | M9 | DONE 2026-09-07 (581 files / 9522 vectors; L1/L2/L3 verified live; follow-up bugs #286 crash-on-concurrent-embed, #287 fuzzy regex escaping, #288 positional-rule audit) |
| FR-ZCP-12 (remainder) | Measured-simplicity T2 (CI-timed published TTFV ≤ 5 min) — T1 error catalog DONE; T3 superseded by v4.3.1's CI-enforced one-tool invariant (landed) | P1 | M8 | **DONE** #280 — `scripts/ttfv_smoke.sh` + the `ttfv` CI job with a cold-cache artifact; README publishes the measured number |

## v4.19-telemetry-retention — the ledger must be swept, and it must shrink (2026-10-21, branch fix/telemetry-retention)

| Item | Status | Evidence |
|------|--------|----------|
| The retention sweeper runs for a ledger that exists, whatever the capture level is | **DONE** | `TestOpenWithCaptureOffStillSweepsAnExistingLedger` (internal/telemetry/retention_regression_test.go) — fails on the pre-fix code with "Open returned Nop for an existing ledger: no retention sweeper is installed", passes after; the expired row is gone and the fresh one is kept |
| A failed sweep is surfaced, not discarded | **DONE** | `TestRetentionSweepErrorIsRecorded` — fails on the pre-fix code with "the sweep failure was dropped: no \"last_error\" row in meta"; the error is logged and written to the ledger's `meta` table under `last_error` |
| The purge reclaims the A/B runs with the same retention window | **DONE** | `TestPurgeRemovesExpiredABRuns` — fails on the pre-fix code with "the expired A/B run survived the purge"; `DELETE FROM ab_runs WHERE imported_at < ?` |
| A new ledger is created with incremental auto-vacuum, and a purge gives the freed pages back | **DONE** | `TestPurgeReclaimsPagesAndTruncatesTheWAL` — fails on the pre-fix code with "auto_vacuum = 0, want 2 (INCREMENTAL)"; after the purge the page count drops, `freelist_count` is 0 and the `-wal` file is 0 bytes |
| An existing ledger can be converted to incremental auto-vacuum, with consent | **DONE** | `telemetry.EnableIncrementalVacuum(path)` (internal/telemetry/sqlite.go) — opt-in: it rewrites the file (`PRAGMA auto_vacuum=INCREMENTAL; VACUUM;`), so it is never run automatically on a live ledger. A CLI verb for it belongs to cmd/leankg and is left to the caller |

## v4.18-dashboard-flags — one flag set for the dashboard verb (2026-10-21, branch fix/dashboard-flags)

| Item | Status | Evidence |
|------|--------|----------|
| `leankg dashboard --addr 127.0.0.1:9701 --no-open --format text` exits 0 and prints the usage tables | **DONE** | `TestDashboardAcceptsTheWebFlagsWithTheFormatFlag` (cmd/leankg/dashboard_flags_test.go) — fails on the pre-fix code with the measured `flag provided but not defined: -addr` (exit 2), passes after |
| The dashboard verb has ONE flag set, and the mode comes from the parsed values | **DONE** | `parseDashboardFlags` declares `-addr`/`-no-open`/`-allow-remote`/`-token`/`-project`/`-since`/`-format` together; `cmdDashboard` switches on the named `dashboardModeWeb`/`dashboardModeTables`; `dashboardWantsText` (the argv scan) deleted — pinned by `TestParseDashboardFlagsDecidesTheModeFromTheParsedValues` and `TestParseDashboardFlagsReadsTheWebFlagsTheTablesModeAlsoDeclares` |
| `--format json` reaches the table path and emits the JSON payload | **DONE** | `TestDashboardFormatJSONEmitsJSON` (cmd/leankg/dashboard_flags_test.go) — exit 0, stdout parses as JSON with `totals`/`by_tool`/`by_day`/`by_project`/`patterns`, and no web-server banner |
| A bare `leankg dashboard` still reaches the WEB path (DS-20) | **DONE** | `TestBareDashboardTakesTheWebPath` — the parsed flags of a bare invocation are the web mode with the default addr; asserted on the PARSED values, never by running the verb (the web path binds a port, opens a browser and serves until a signal) |
| The web mode keeps its refusals | **DONE** | `dashboard.CheckListen` untouched: a non-loopback listen still needs `--allow-remote` + `--token` (`TestRunDashboardWebRefusesNonLoopbackWithoutAllowRemote`, `TestRunDashboardWebRemoteNeedsToken`); the browser is still opened only without `--no-open` (`TestRunDashboardWebNoOpenSkipsBrowser`) |
| The regression test binds no port and opens no browser | **DONE** | the test runs the tables mode under a 60s timeout and asserts the web-server banner is ABSENT from stdout — the server never started, so nothing was bound and no browser was opened |

**Why:** the verb's contract was published in two flag sets that contradicted each other, and the mode was chosen by scanning argv — so the invocation both `AGENTS.md:53` and `docs/plan-dashboard.md:330` document could not run, and its usage listed only half the verb's flags.

## Todo — carry-forward from archive (original IDs preserved)

| ID | Title (from archive) | Priority | Archive PRD § | Live mapping |
|----|----------------------|----------|---------------|--------------|
| US-SMA-01 / US-SMA-02 / US-SMA-03 | Stories paired with FR-SMA-01..03 (write path / decay / feedback) | P2 | 3.32 | Close via FR-SMA-01..03 |
| FR-HEA-01 | `kg_ontology_status` alias accounting self-consistent — `nodes_missing_aliases ≤ sum(domain_entity_counts)` invariant; backfill or fix formula | **P1** | 5.36 | **DONE** #276 — 5 accounting tests in `internal/ontology` pin the invariant, YAML+seed alias totals, the orphanless-gap negative control, code-ref accounting and orphan-free procedural nodes |
| FR-HEA-02 | Empty / below-floor search answers carry structured next-step guidance (no bare dead ends) | **P1** | 5.36 | **DONE** v4.13.3 — `withEmptyHint` on L1/L2/L3 + empty callers/callees/path guidance |
| FR-HEA-04 | Per-tool `tokio::time::timeout` floors below the 30s client budget; structured timeout response; local-PG / materialised-view docs | **P1** | 5.36 | Extends FR-ZCP-06 (M3) |
| FR-HEA-03 | Mega-graph 50k full-scan banner + guarded-tool list in `get_architecture` / `mcp_status` output | P2 | 5.36 | **DONE** #276 — `ontology.MegaGraphBanner` merges into `status` (byte-identical below the cap) and the four full-table ontology cmds refuse with the paginated escape hatch named, matching Rust's `Ok(refusal)` |
| FR-HEA-05 | README lead + §1 + agent-surface docs lead with org-memory substrate positioning | P1 | 5.36 | **DONE by this revision** — v4.0.0 prd.md §1 is the cutover |
| FR-SMA-01 | `report_query_outcome` / `agent_diary_write` / `add_knowledge` push into `RecallStore::push_dedup` (outcome-weighted rank seed); module doc corrected | P2 | 5.37 | Prerequisite of FR-ZCP-07 (M4) |
| FR-SMA-02 | `Lesson.created_at` + recency decay in `recall_for_overview` scoring (≈30-day half-life) | P2 | 5.37 | Prerequisite of FR-ZCP-07 (M4) |
| FR-SMA-03 | `report_query_outcome` lesson_id: useful bumps / dead_end decays / corrected rewrites | P2 | 5.37 | Prerequisite of FR-ZCP-07 (M4) |
| FR-SMA-04 | `session_retain(project, session_id, transcript)` — idempotent `documentId=session_id`, chunking, Stop-hook recipe | P2 | 5.37 | Landed inside FR-ZCP-07 (M4) |
| FR-SM-04 | Ranked lessons index from outcomes/diary/knowledge with dedup — write path never wired; rework as FR-SMA-01 | P2 | 5.32 | Closes via FR-SMA-01 |
| FR-SM-05 | Opt-in `get_overview_context` enrichment with top-K lessons — read path exists, default OFF, A/B unmeasured | P2 | 5.32 | Closes via FR-SMA-01..03 + FR-ZCP-07 |
| US-SM-02 | Auto-recall lessons/diary at session start (closes US-GE-05) | P2 | 3.28 | Closes via FR-SMA-01..04 + FR-ZCP-07 |
| FR-B16 | Runtime trace ingestion (Could) | P2 | 5.10 | None — direct TODO (unmilestoned) |
| FR-B51 | Optional openCypher→Cozo subset (Could) | P2 | 5.10 | None — direct TODO (unmilestoned) |
| FR-SURF-06 | Mega-safe `get_doc_structure`/tree; optional merge format tree\|list after safety | P3 | 5.18 | None — direct TODO (unmilestoned) |
| US-SURF-05 | Optional unify get_doc_tree + get_doc_structure (mega-safe first) | P3 | 3.16 | Closes via FR-SURF-06 |
| US-GF-10 | Expand language extractors toward Graphify breadth (Vue/Svelte done; Scala/Lua/Zig/shell/AppX open) | P3 | 3.10 | None — direct TODO (unmilestoned) |
| US-GF-12 | Live SQL / Postgres schema introspection into the same graph | P3 | 3.10 | None — direct TODO (unmilestoned) |
| FR-EMBED-R4 | (aspirational) Cold functions-only < 20 min on ~371k elements on reference M2 Pro 10c | P3 | 5.12 | Superseded by FR-ZCP-11 (correctness contract first; perf target rides M7's rebuild paths) |
| FR-SMA-06 | Secret redaction before diary/lesson writes; truncation markers on injected lessons | P3 | 5.37 | **DONE** (#489: redaction half #487 + truncation-marker half). Verified live: every memory write now funnels through `writeMemoryFile` (plus the bank stream), which applies `telemetry.Redact`, so a fake `sk-…`/JWT pasted into a lesson is stored as `[REDACTED]`. Before the fix the file wrote verbatim (measured on the self-host). `TestMemoryWriteRedactsSecrets` (create/append/insert/add), `TestSessionRetainRedactsSecrets` (the transcript bank), `TestMemoryReadsUntouched` (a read never rewrites a file).The marker half (#489): the injection block now closes with `<!-- 22 more memories hidden by the injection budget of 8 entries / 5000 tokens -->`, and the inject route reports `total` (how many rows the recall FOUND) beside `count`/`injected_ids`, so "the block shows 8" no longer reads as "there are 8". Measured before: 30 rows retained, 8 injected, block silent about the other 22. |
| US-SMA-05 | Worktree sessions share one memory scope | P3 | 3.32 | Closes via FR-SMA-05 |
| US-SMA-06 | Memory writes never leak tokens; injection budgets auditable | P3 | 3.32 | Closes via FR-SMA-06 |
| FR-ZG-06 | Second in-catalog embedding model (Model2Vec-class) + model-switch/rebuild docs | P3 | 5.38 | None — direct TODO (unmilestoned) |
| US-ZG-06 | Quick constrained-hardware indexes without the ONNX stack | P3 | 3.33 | Closes via FR-ZG-06 |

## v4.19-registry-auto-prune — the registry forgets nothing on its own, and a store whose root moved is reported (2026-10-21, branch `fix/registry-auto-prune`)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-REG-01 | The fleet registry must prune itself, without a human at a terminal | **DONE** | `internal/portfolioreg/sweep.go` — `AutoSweep` forgets the rows whose project directory is gone. Measured on the live registry before the fix: `portfolioreg.Prune` and `portfolioreg.Forget` had exactly ONE caller each (`cmd/leankg/portfolio.go:119` and `:139`, both manual verbs), so dead rows accumulated forever (the T0 manifest records "84 of 108 registered rows had a deleted directory", 2026-10-11). The sweep removes **registry rows only, never a file**, keeps every row whose directory is still live, and is a no-op on a healthy registry |
| FR-REG-02 | "The store is present" must mean the store belongs HERE, not just that a file exists | **DONE** | `CheckStore` opens a project's store READ-ONLY and reports `ok` / `no_store` / `unreadable` / `root_mismatch`. The old probe (`portfolioreg.go:408-430`) was ENOENT-only, so a store recording a different index root counted as present. Measured: `<other-repo>/backend/svc-e/.leankg/leankg.db` (14.3 MB) records the root `<other-repo>/group-p6/svc-d`, which is GONE, and `internal/index/index.go:185-206` refuses to walk a store from a different root, so it can never be repaired. The sweep REPORTS the mismatch — the store file and the row both survive |
| FR-REG-03 | The rule for a registry row with no store must be explicit | **DONE** | A row's life is bound to the project **DIRECTORY**, not to the store: a registered project whose directory is still live keeps its row even with no store (registered, never indexed — a legitimate state, and the live registry's `games` row is exactly that), and a row whose directory is gone goes. The rule was implicit in the manual `Prune` verb only; nothing automatic applied it |

**Why:** the registry is the server-side list of what a deployment serves.
A row that outlives its project keeps a dead project in the fleet's
answers; a store that records a root nobody has any more is unrepairable
dead weight that nothing could see. Both were invisible because the only
thing that ever touched the registry was a human.

**The caller is wired.** The sweep rides the SAME tick as the store
maintenance in the serve path (`cmd/leankg/main.go`) — the fleet-target
callback runs once per pass — so the registry is swept as often as the
fleet is maintained, with no second ticker, and it is quiet on a healthy
registry.

**Verified:** `go build -p=2 ./...`, `go vet ./cmd/leankg/ ./internal/portfolioreg/`,
`gofmt` clean, `go test ./cmd/leankg/ ./internal/portfolioreg/ -count=1`
green. Each
regression test fails on `origin/main` (`22dd194`, the sweep API does not
exist there) and passes on this branch. The root-mismatch test plants its
root through `index.RebaseRoot` — the indexer's own writer — so a rename
of the root key fails the test rather than silently blinding the check.
The caller's own tests pin that the sweep forgets a vanished project,
keeps a live one, and that the serve path actually CALLS the sweep inside
the maintenance tick.

**Measured on the live registry** (run against a COPY of
`~/.leankg/portfolio.db`; the live file was never opened for write):
`removed=0 kept=9 no_store=1 unreadable=0 root_mismatch=0`, with the one
`no_store` row being `games` — a live directory with real content and no
`.leankg` store, i.e. registered and never indexed. The sweep reports it
and keeps it, and removes nothing: a healthy registry is untouched.

## v4.18-ci-release-gate — the release commit that shipped untested, and the gate that could not have stopped it (2026-10-21, branch `fix/ci-release-gate`)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-CI-01 | A push to `main` must never be path-filtered away from CI | **DONE** | `.github/workflows/ci.yml` — the `push: branches: [main]` trigger lost its `paths-ignore`. Measured on the v0.35.0 release commit `24e8dbb`: it changed exactly the four files the filter listed, and it has **no** CI run (`actions/runs?head_sha=24e8dbb` returns the `Release` run only) — the release shipped untested |
| FR-CI-02 | A failed (or absent) CI run must block a merge | **DONE** | Ruleset `20681464` now carries a `required_status_checks` rule with the four CI job contexts, read off a real run (`39468558804`, commit `3074f22d`): `Dual Engine (sqlite + live pgvector)`, `Go Engine (build + vet + test)`, `Cold TTFV Gate (Go, < 300s)`, `Frontend (ui-v2 e2e + dashboard unit)`. `deletion`, `non_fast_forward`, `creation` and the squash-only `pull_request` rule are unchanged; `strict_required_status_checks_policy` is off (the PR head must be tested, not rebased) |
| FR-CI-03 | The invariant must be enforced by CI, not by a comment | **DONE** | `scripts/ci_workflow_guards.py` gained two checks — the push-to-main path filter must not cover a release metadata file, and the four required contexts must still be job names — and runs in the `Go Engine` job. Proved by breaking it: re-adding `paths-ignore` → exit 1 with one line per file; renaming a job → exit 1 on the missing context; restored → exit 0. The three pre-existing invariants still pass |

**Why:** the untested release was not an accident — the trigger filtered it out on purpose and the ruleset had no status checks to notice; both halves are now closed, and the second half is pinned by a guard so the next edit has to argue with CI.

## Done

| ID | Title | Evidence |
|----|-------|----------|
| DOC-ARCHIVE-01 | Move all 66 historical docs to `docs/archive/`; README + AGENTS.md links updated | `docs/` then contained only `prd.md` + `prd-task-tracker.md`; the archive was removed later |
| OMP-ENABLE-01 | LeanKG MCP enabled in OMP `~/.omp/agent/mcp.json` (draft FR-OMP-01) | OMP draft §6 Phase 0, 2026-09-03 |
| FR-HEA-05 | Positioning cutover — docs lead with org-memory substrate | v4.0.0 `docs/prd.md` §1 |
| REL-SHIP-01 | Go container deploy restored: three-stage CGO-free `Dockerfile` (engine binaries → demo graph baked at build time → unprivileged runtime serving it `--read-only`) + `.dockerignore` | `docker run --user leankg` → `/health` `{"ok":true}`, `/` embedded shell, `/favicon.svg` 200, `/api/search` + `/api/graph/clusters` answering the baked store (534 files, 4,641 elements, 14,727 relationships) |
| REL-SHIP-02 | `serve --ui` JSON `/health` route, so the dashboard listener's health probe cannot be satisfied by the SPA fallback's `200 index.html` | `go test ./cmd/leankg/ -run TestDashboardListenerServesHealthAndShell` green |
| REL-SHIP-03 | Go module published from a subdirectory (`go/`): mirror job and directory-prefixed tags — SUPERSEDED by #403 (module moved to repo root, mirror job retired; the root tag now versions the module, `go install github.com/FreePeak/LeanKG/cmd/leankg@latest` resolves) | Historical evidence: proxy.golang.org/…/@v/list → `go/v0.31.3` mirror, `pkg.go.dev` module page 200 |
| REL-SHIP-04 | Brand mark redesigned as a graph-"K" (stem + two arms + hub) across `assets/icon.svg` and both favicons; README regained its platform/client tag badges and lost its stale claims (releases shipping, 40 language profiles, ontology procedural layer + traceability implemented, dead `release-go.yml` reference) | Mark rasterized and read at 16/32/128 px; all nine badge URLs fetched and their text checked |
| REL-SHIP-05 | The deploy verified **live**, not just in a container: Render rebuilt from the restored Dockerfile after two consecutive `build_failed` deploys | `dep-dajp5slg1s2s73cln2o0` → `live`; <https://leankg.onrender.com> `/` 200 shell, `/health` `{"ok":true}`, `/favicon.svg` the new mark, `/api/index/status` → ~4.6k elements / ~14.7k relationships (rebuilt from the tree each image build, so the counts move), `/api/search` + `/api/graph/clusters` answering |
| REL-SHIP-06 | `go/README.md` (the pkg.go.dev module page) rewritten — it was the W1 slice note: shipped backends listed as deferred, a nonexistent `internal/ports/`, "7 packages" against 54, a moved doc link, Rust described as still maintained | Every claim read back against the code; both `go install` lines run for real |
| REL-SHIP-07 | Module root cut (#403): `git mv go/* .`, imports `github.com/FreePeak/LeanKG/go` → `github.com/FreePeak/LeanKG` (196 files), release/CI/Makefile/Dockerfile/.gitignore/.gitattributes/docs repointed; ttfv subshell `cd "$REPO_ROOT/go"` caught red by CI and fixed | Suite + tstree + tidy + guards green at root (PR #415); pristine-clone build of main clean; first root-tagged release **v0.33.0**: 4 tarballs, no `go/v` mirror tag, proxy + `go install @v0.33.0` + pkg.go.dev verified |
| REL-SHIP-08 | Demo corpus repaired (#419): each `COPY` names its destination so the `rm -rf /demo/engine/internal/tstree` exclusion works again, and the stage now asserts the layout before indexing | `docker build --target demo` → `cmd_layout_OK`, `internal_layout_OK`, `tstree_excluded_OK`; baked graph `4578` elements / `528` files (was `4771`/`555`); runtime image `/health` `{"ok":true}`, `/api/index/status` 4578 / 14889, `POST /api/query` → `fresh` hits, clusters read `engine/cmd/leankg` |
| REL-SHIP-09 | v0.34.0 cut for #414 (feat commit → release PR opened automatically, no `Release-As` needed this time); release-merge CI parked in `action_required` again → `gh run rerun` | run 34871489633 success; 4 tarballs, `latest` = v0.34.0, proxy `.info` origin resolves tag→`68e9de9`, `go install …@v0.34.0` → `leankg 0.34.0`, zero `go/v0.34*` mirror tags |
*Last updated: 2026-09-30 (v4.13.3 agent-ux-protocol: memory protocol + empty-hit guidance + status.project_dir)*


## v4.19-store-page-size — a vector row no longer owns a whole page (2026-10-21, branch fix/store-page-size)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-PS-01 | A NEW store is created with the 8 KiB page | **DONE** | `internal/store/store.go`: a store that does not exist yet takes `PRAGMA page_size = 8192` before the journal mode (SQLite keeps the page size in the file header, and switching into WAL writes that header — so the order is the whole trick). Measured with dbstat on the live leankg store: 11,429 vector rows of 2,048 B, one per 4 KiB page, 22,256,720 bytes (16 % of the 138,678,272-byte store) of unused page space. Test `TestNewStoreUsesTheLargerPageSize` — FAIL on `origin/main` ("a new store has page_size 4096, want 8192"), PASS on this branch. |
| FR-PS-02 | An EXISTING store keeps its page size | **DONE** | SQLite adopts a new page size only while a VACUUM rewrites the file, and rewriting a live store's file layout is the operator's decision. `internal/store/store.go` only sets the page size for a file that does not exist yet (or is an empty placeholder). Test `TestExistingStoreKeepsItsPageSize` — an existing 4096-byte store stays at 4096 even after the auto-vacuum header upgrade's VACUUM. |
| FR-PS-03 | The upgrade is opt-in and LOSSLESS | **DONE** | `leankg vacuum --page-size N` (`cmd/leankg/vacuumverb.go`) runs `store.UpgradePageSize`: `PRAGMA journal_mode = DELETE` → `PRAGMA page_size = N` → `VACUUM` → `PRAGMA journal_mode = WAL` (a WAL database cannot change its page size at all), and it counts the vector rows before and after — a rewrite that lost a vector fails instead of reporting success. Measured on a 300-vector store: 1,236,992 bytes at 4 KiB against 835,584 bytes at 8 KiB (−32.4 %), every vector byte-identical. Tests `TestUpgradePageSizePreservesEveryVector` (hash of every vector byte, before and after), `TestUpgradePageSizeRefusesAnImpossibleSize`. |
| FR-PS-04 | The vector format and the engine are untouched | **DONE** | The blob format is unchanged and `sqlite-vec` is NOT adopted: it would invalidate every existing vector and force a full re-embed. No vector is deleted by any path in this change. |

## v4.18-scan-root-scope — the served fleet must be the projects LeanKG owns (2026-10-21, branch `fix/scan-root-narrow`)

| item | status | evidence |
|---|---|---|
| The live scope was wrong | **MEASURED** | `<launcher-wrapper>` computed `SCAN_ROOT="${LEANKG_SCAN_ROOT:-<workspace>}"` and the plist set no `LEANKG_SCAN_ROOT` → 287 repos under `<workspace>`, **231 of them `other-repo`** (out of scope since 2026-10-13; `other-repo` is served by other-kg) |
| The scan root is versioned in the repo | **DONE** | `scripts/leankg-serve-wrapper.sh` + `scripts/leankg-scan-repos.sh` — `LEANKG_SCAN_ROOT` names the root and there is no default (42 repos under the root in use); the wrapper `exec`s `leankg serve --http 127.0.0.1:9699 --rest 127.0.0.1:9700 --memory --embed-provider local --hindsight-compat` |
| The rule is checked, not asserted | **DONE** | `scripts/test-scan-root.sh` (`make scan-root-check`): fake `HOME`, one repo inside the root and one outside, stub `leankg` binary → `SCAN-ROOT OK`. Widening the default back to `$HOME/work` in a copy makes it **fail** on the out-of-scope repo |
| The docs taught the old scope | **DONE** | `docs/architecture-flow.md` (fleet diagram, runbook, file listing), `docs/mcp-multi-project-scoping.md` (fact row + scope note; the 286 counts kept as the measurement of the defect), the PRD's wildcard-bind examples, and the shared-server hint `scripts/install-go.sh` prints |
| The live files | **OPEN (operator)** | `~/.local/bin/leankg-serve-wrapper` and the plist's `LEANKG_SCAN_ROOT` are installed by the operator; this PR ships the repo-side definition only |
| `AGENTS.md` CLI table | **REPORTED** | still shows the wildcard `--http :9699 --rest :8080` and the wrapper's `--rest :9700`; owned by the loopback-bind change, not edited here |

**Why:** every repo in `LEANKG_PROJECT_DIRS` is a project the server will answer for, so the served fleet is an answer surface — its boundary has to be a reviewed, versioned default with a test, not a shell default that lives outside the repository.

## v4.19-markdown-sections — a heading stores its own text, not its descendants' (2026-10-21, branch fix/markdown-sections)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-MD-01 | A heading stores its own text, never its descendants' bodies | **DONE** | `internal/index/extract.go`: a section now ends at the next heading of the SAME or a HIGHER level (`mdSectionEnds`), and each heading's stored text is its own lines plus its descendants' TITLES (`markdownContent`, `mdKeepLines`). The document's top-level heading keeps the whole document, so document-level summarization keeps working. Measured live: 4,566 `doc` elements held 14,545,212 of 20,234,194 content bytes (71.9 %) for 3,407,965 B of markdown on disk — 4.27×, worst file 14.9×. Test `TestMarkdownSectionsDoNotStoreDescendantBodies` — FAIL on `origin/main` ("stored bytes = 1627 (source 403, pre-fix 1627)"), PASS on this branch. |
| FR-MD-02 | Repeated heading titles get distinct qualified names | **DONE** | Two headings with the same text in one file shared the qualified name `<rel>::<heading>`, and the store's UNIQUE index on `qualified_name` silently dropped one of them — the file would hold fewer elements than it has headings. `mdUniqueNames` now suffixes repeats, mirroring the doc indexer's own slug disambiguation. Test `TestMarkdownRepeatedHeadingsGetDistinctNames` — FAIL on `origin/main` ("duplicate qualified name \"doc.md::Notes\": the store would drop one of them"), PASS on this branch. |
| FR-MD-03 | The element COUNT and the key scheme are unchanged | **DONE** | The change is a content-shape fix, not a re-keying: one element per heading, as before. The residual collision with the doc indexer (`internal/docindex` writes the same `file_path` under `<rel>#<slug>`) is reported in the PR body and left to the parent — `internal/docindex` is not this branch's file. |

## git-history-followup — git rows stay out of default search; git imports serialize (2026-11-08, branch fix/git-history-followup)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-GIT-01 | Default search hides git history rows unless `args.include_git` is true | **DONE** | `internal/core/core.go:2250` (`searchKeep`) is the one predicate every search rung uses (`core.go:963`, `:1127`, `:1884`). Tests `TestSearchHidesGitHistoryRowsUnlessOptedIn`, `TestSemanticHidesGitHistoryVectors` (`internal/core/githistory_visibility_test.go`). History, cochange and churn are unaffected. Open limit: fuzzy reads 3x limit (min 50, `core.go:2294`), so git rows can make results come back short. |
| FR-GIT-02 | Concurrent git imports on one store serialize and honour cancellation | **DONE** | `internal/core/githistory.go` (`gitImportSlot`, `gitImport`): a per-store single-slot semaphore; a waiter returns `ctx.Err()` when its context ends. Test `TestConcurrentGitImportsSerializeOnOneStore` (`internal/core/githistory_test.go`). Open limit: in-process only, not cross-process. |

## self-ontology — LeanKG describes itself (2026-11-08, branch feat/leankg-ontology)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-SELF-05 | The repository ships an ontology of its own surfaces, loadable with `import {action: "ontology"}` | **DONE** (branch `feat/leankg-ontology`, unmerged) | `ontology/concepts.yaml` (19 concepts), `ontology/workflows.yaml` (5 workflows, 15 steps, 17 failure modes). Test `TestRepoOntologyLoads` (`internal/ontology/repo_ontology_test.go`) loads both through the real loaders and fails on a missing code_refs/entry_points/docs path. Scratch import on a throwaway store: `concepts 19, workflows 5`; `concept_search` "git history" matches Git history, "search ladder" matches Search ladder. Open limit: import is explicit, no boot or file-change sync (`internal/ontology/sync.go` `SyncForProject` has no caller). |

## graph-accuracy — callers answer per call site; the Go extractor reads the AST (2026-11-20, branch integration/leankg-accuracy)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-GRAPH-01 | callers and callees list every call site with a use line as `<file>:<line> <caller_qn> <confidence>` (plus ` seed=<qn> via=<rel_type>` across seeds or for non-call relations), production first, capped at 50 or `limit`; `rel_type` and `scope` filter; `callers` capped at 200 with `callers_truncated` | **DONE** | `internal/core/actions.go` (`graphCallSites`, `siteLines`, `productionFirst`). Tests `internal/core/graphsites_test.go`, golden `internal/core/testdata/golden/actions/query_callers.json`. |
| FR-GRAPH-02 | Bare names walk every callable they match; `pkg.Name`, `pkg.Type.Method` and `dir/file.go::Name` seeds resolve; unknown seeds answer `resolved: false` with `did_you_mean` | **DONE** | `internal/core/core.go` (`resolveGraphSeeds`, `seedAliases`). Tests `internal/core/graphseed_test.go`. Open limit: `Type.Method` without a package does not resolve. |
| FR-GRAPH-03 | Interface method specs are `method` elements flagged `interface_spec`; a caller walk on a spec also walks its implementers | **DONE** | `internal/index/crosspkg.go`, `internal/graph/specseeds.go` (`ExpandSpecSeeds`). Tests `internal/graph/specseeds_test.go`, `internal/core/graphspec_test.go`. |
| FR-GRAPH-04 | Go files are extracted by the `go/parser` AST tier: constants, variables, types, exact ranges, call-site lines, cross-package edges (0.8 / 0.4 / 0.3), `package` elements with `imports` edges | **DONE** | `internal/index/goast.go`, `internal/index/crosspkg.go`, `internal/index/packages.go`. Tests `internal/index/goast_test.go`, `goast_cross_test.go`, `goast_calls_test.go`, `packages_test.go`. |
| FR-GRAPH-05 | The index keeps stored counts equal to `status`: same-named elements get `name (n)`, orphan edges are swept | **DONE** | `internal/index/index.go` (orphan sweep next to `DeleteOrphanVectors`), `internal/index/extract.go` (`uniqueQNs`). Test `internal/index/count_parity_test.go`. |

## work-2026-12-27 — hub security, memory recall, search, dashboard and index robustness (2026-12-27, branch feat/lightweight-agent-hub)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| HUB-SEC-03 | A listening server refuses to start when repository files name a store or a root outside the repository, unless `LEANKG_TRUST_REPO=1`; secret files with a language code in the name are refused | **DONE** | Commits `0b98aff`, `f8adfc8`, `f003b7b`; merge `fda1224`. |
| MEM-RECALL-01 | Memory recall answers within half a second on a 12 MB bank and does not wait for an embedding provider; `embed: false` stops the provider | **DONE** | Commits `621bbb2`, `f22a622`, `c0ca8d6`; merge `52b4420`. |
| SEARCH-WORDS-01 | Queries of several words rank by how many of the words an element holds; guessed names fall back to real ones; no embeddings | **DONE** | Commits `1209769`, `a5c1920`, `e0fd846`; merge `c062aa7`. |
| SEARCH-HOOK-01 | Opt-in hook for Claude Code, `leankg hook search`, adds one line after a search; live session checked, benefit not shown yet | **DONE** (live session checked; benefit not shown yet) | Commits `0ffc189`, `26250b6`, `fa277cb`; merge `6713f5f`. |
| UI-ONE-WEB | One dashboard app for usage, sessions, code map, failures and knowledge, served by `leankg dashboard` and `leankg serve --ui`; ui-v2 removed | **IN PROGRESS** (third review fixed: the ledger remembers stores with accounts, merge `1fcec5e`; browser check open) | Commits `8d74393`, `2e14678`, `3d808af`; merges `9a4a89a`, `a395198`. |
| INDEX-ROBUST-01 | Line directives no longer crash the index; a file that cannot be extracted is skipped and counted | **DONE** | Commit `5ee5f51`; merge `63d1b9a`. |
| FRESHNESS-02 | An answer that names a file with uncommitted changes is `possibly_stale`; short commit ids of letters only are found | **DONE** | Commits `05d9347`, `0d5cca1`; merge `fca3846`. |
| ANSWER-QUALITY-01 | Relation answers: standard library imports resolve, long files keep all calls, compact search output, source line per call site, depth and scope, up to three symbols of one name answered at once, `complete` only when nothing is open | **DONE** | Commits `5ee5f51`, `4e16781`, `66c3ab3`, `ef0810e`, `3a3ebb3`, `ca8c499`, `5ceb95e`, `38a7c5a`, `f6c6106`, `f84f955`, `dd41f63`; merge `74a7dd9`. go/types, 2 samples of 60 functions: precision 1.000, wrong `complete` 0. Open: static recall 180 of 184 on the second sample, interface dispatch 14 of 32. |
| DASH-REVIEW-01 | Dashboard: switching recording off stops every process at the next call, a comparison is bounded and alone, one login gate for the usage ledger of a home | **DONE** | Commits `16c5a16`, `783cbcc`, `287c891`, `1a82a40`, `61822ad`, `c9f4473`, `78af677`, `1cb44d4`, `67d0dea`, `8e302f1`, `a675ffd`, `040dcdc`; merge `a8ec81f`. |
| INDEX-SPEED-01 | A first index of golang/go (10,327 files) takes about one minute; a killed run continues to the same content | **DONE** | Commits `a7cebf7`, `d903621`, `3e480b7`, `9ac051b`; merge `d212b9a`. 840 s to 55-68 s with 1,063,426 edges. Open: an incremental run in `src/net` loses about 1,000 edges; memory 376 MB. |
| ANSWER-QUALITY-02 | Calls that leave the repository are named, files left out of the index break `complete`, receivers from range loops resolve, Go files up to 8 MiB are indexed | **DONE** | merge `6544b7b`. golang/go, 60 functions: precision 705 of 705, direct callers 682 to 699 of 784, wrong `complete` 1 to 0. Open: calls through an interface 6 of 147. |
| QUERY-SPEED-01 | Look-ups on golang/go answer without reading whole files | **DONE** | Merges `2ff8bda`, `dfdb220`, `605260c`. Callers of io.ReadAll 2.1 to 0.32 s of CPU, impact of `src/io/io.go` 8.7 to 0.63 s; 687 queries without a difference. |
| BENCH-CLEAN-01 | One benchmark folder with the current sets and a leak check in CI; older suites removed | **DONE** | Commits `631c296`, `0253417`, `20f0fe0`. |
| INDEX-SPEED-02 | An incremental index equals a fresh one | **DONE** | Merge `ce86b7d`. |
| ANSWER-EXTERNAL-01 | Callers in uncommitted files are found or named | **DONE** | Merges `d4bcb13`, `dcea404`. 113 answers: wrong without a hint 8 to 0. |
| GO-PARSE-01 | Go files that a parser rejects keep their readable part and are listed | **DONE** | Merge `98aa9f1`. |
| STORE-COMPACT-01 | Names, edges and texts are stored once, as numbers and one packed text a file | **DONE** | Merges `8a0ea40`, `ed48f71`. golang/go 751 to 169 MB, opencode 602 to 117 MB, 687 queries without a difference. Open: first index 416 MB of memory (target 256). |
| STORE-FILE-01 | Relations are packed per file, an edit rewrites one row | **IN PROGRESS** (branch `perf/file-store`) | golang/go 113 MB; relations written for one edited file 744 to 24 KB at the median. Open: deleting a file 4.1 s of CPU (target 2). |
| TS-RELATIONS-01 | TypeScript and JavaScript callers and callees from a scope and import resolver; 88 small framework projects guard them | **DONE** | Merges `4cede8d`, `46930c2`. opencode, 60 functions: callers precision 94.9, recall 94.1. Framework table: false `complete` 27 to 0 of 263. Open: index memory 267 to 283 MB, template files are named but not read. |
| GO-PROGRAMS-01 | Go relations stay inside one program and one build; tracked source in `build` and `dist` is indexed | **DONE** | Merge `de1ae44`. 527,000 relations fewer on golang/go; answers for 60 functions 0.756 to 0.918 against the type checker with no real caller lost. Open: 78 of 500 static callers are missed. |
| MOBILE-TIER-01 | Tree-sitter tier (build tag `tstree`) for Java, Kotlin, Swift, Objective-C and Dart; cut and unread files are listed | **DONE** (not in the default build) | Merge `afe6adb`. Open: calls find the right method only by name, so many callers are missed. |
| EMBED-OPTIN-01 | Embeddings and model servers start only when asked for | **DONE** | Merge `7953083`. Test `cmd/leankg/embedoptin_test.go`. |

## embed-config-gate — `"embed": false` turns automatic embedding off (2026-12-27, branch fix/embed-config-gate)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-EMBED-GATE | `config.json` `embed` gates index, hook, refresh, setup pipeline and auto-config; an empty backlog spawns no sidecar | **DONE** (branch `fix/embed-config-gate`, unmerged) | `internal/setupcfg/setupcfg.go` (`EmbedOffBy`), `internal/refresh/refresh.go` (`EmbedStage`), `internal/embed/idle.go`. Tests `cmd/leankg/index_embedoff_test.go`. |

## harness-index — which rule, skill, agent or command covers X, across harnesses (2026-12-27, branch feat/lightweight-agent-hub)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-HARNESS-01 | `leankg harness sync\|list\|search` and `query action=memory command=harness_search` index the allow-listed harness files of Claude Code, opencode, Antigravity and `~/.agents`, one row per file or per identical copy | **DONE** (branch `feat/lightweight-agent-hub`, unmerged; plugin files not indexed) | `internal/harnessdocs/` (`sources.go` is the allow-list), `internal/core/harness_search.go`, `cmd/leankg/harnessverbs.go`. Tests `internal/harnessdocs/*_test.go`, `internal/core/harness_search_test.go`, `internal/mcp/harness_search_test.go`, `cmd/leankg/harnessverbs_test.go`. Guide `docs/harness-index.md` |

## auto-index-lock - one index run per store (2026-12-27, branch fix/auto-index-lock)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-LOCK-01 | Every writer of a project's graph takes one lock; start-up auto-index skips without waiting and re-checks freshness under it | **DONE** (branch `fix/auto-index-lock`, unmerged) | `internal/index/lock.go`, `cmd/leankg/setup_serve.go`. Tests `TestAutoIndexSkipsWhileIndexLockHeld`, `TestConcurrentAutoIndexMatchesSingleRun`, `TestAutoIndexSkipsAStoreThatMirrorsHead`, `TestDecideHeadSync`, and one `indexlock_test.go` each in core, maintain, watch and refresh. `gc` and `vacuum` wait for it before sweeping (`TestSweepVerbsRefuseWhileTheIndexLockIsHeld`). |
| FR-LOCK-02 | Nothing but MCP frames on stdout under `--stdio` | **DONE** | `runIndex` takes its summary writer (`cmd/leankg/helpers.go`). Test `TestStdioStartOnStaleStoreWritesOnlyJSONRPCToStdout`. |
| FR-LOCK-04 | An unfinished index run, a first one included, is not fresh and is resumed | **DONE** | Mark set and cleared in `internal/index/index.go`, read by `store.Freshness` and the auto-index gate. Tests `TestAutoIndexResumesAnInterruptedFirstIndex`, `TestCompletedNonGitIndexIsFresh`, `TestDecideIncomplete`. |
| FR-LOCK-03 | Two projects write the shared store at once without `SQLITE_BUSY` | **DONE** | `_txlock=immediate` in `internal/store/store.go`. Test `TestTwoProjectsWriteTheSharedStoreConcurrently`. |

## hub-merge - the interactions of the hub slices (2026-12-27, branch feat/lightweight-agent-hub)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-HUB-MERGE-01 | The embed stage runs outside the index lock; a received push and its commit run inside it | **DONE** (unmerged) | `cmd/leankg/main.go`, `internal/federation/server.go`. Tests `TestIndexReleasesIndexLockBeforeEmbed`, `TestFederationWritesTakeTheIndexLock`, `TestWebhookUpdateWaitsForTheIndexLock` |
| FR-HUB-MERGE-02 | A held bank lock cannot hang a session start; harness rows are masked by the central deny-list under `LEANKG_HOME`; memory commands leave harness banks alone | **DONE** (unmerged) | `internal/memory/banklock.go`, `internal/harnessdocs/sync.go`. Tests `TestBankWritersGiveUpOnAHeldLock`, `TestHarnessSyncMasksWithTheCentralDenyListUnderLeanKGHome`, `TestHarnessBanksSurviveMemoryMaintenanceAndWrites` |

## release-regressions - found against v0.43.0 before release (2026-12-27, branch loop/locks)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-REG-01 | A project that cannot be written is still locked and indexed; a server does not exit while the memory index is busy; rows of an older writer stay searchable; the summarize pass runs outside the index lock; `--model=path` changes are seen; an ignored `"embed": false` is reported where it embeds | **DONE** (unmerged) | `internal/index/lock.go`, `internal/memory/prepare.go`, `internal/memory/search.go`, `cmd/leankg/helpers.go`, `internal/embed/idle.go`, `internal/refresh/refresh.go`. Tests `TestLockReadOnlyProject`, `TestOpenServingDoesNotWaitForTheIndex`, `TestSearchReadsRowsOfAnOlderWriter`, `TestIndexSummarizesWithoutTheIndexLock` |

## search-quality - compact, trustworthy relation answers (2026-12-27, branch loop/search-quality)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-SEARCH-QUALITY-01 | A sentence with a path or call reaches semantic search; a weak ontology match disables no stage; callers resolve by receiver and list every implementer; `query --compress` for callers, callees, impact; smaller MCP surface and answers; imports leave the index fresh; lock errors reported as they are | **DONE** (unmerged) | `internal/core/relations.go`, `cmd/leankg/query_compact.go`, `internal/mcp/trim.go`. Tests `TestIsProse`, `TestWeakOntologyMatchKeepsSemantic`, `TestCallersResolveByReceiver`, `TestCallersListEveryImplementer`, `TestQueryCompactRelations`, `TestToolListStaysSmall`, `TestImportLeavesTheIndexFresh` |

## concurrent-first-start - servers that start together on a new store (2026-12-27, branch feat/lightweight-agent-hub)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-START-01 | Concurrent first starts all open and migrate one store; a start with nothing pending takes no write lock | **DONE** (unmerged) | `internal/store/store.go`. Tests `internal/store/migrate_race_test.go`, `internal/store/migrate_concurrent_test.go`. PostgreSQL migration unchanged. |
| FR-START-02 | A first start on an empty home auto-indexes once; `mcp.auto_index_on_start: false` still switches it off | **DONE** (unmerged) | `cmd/leankg/main.go`. Test `cmd/leankg/firststart_test.go`. |

## store-file-modes - the store is its owner's alone (2026-12-27, branch feat/lightweight-agent-hub)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-STORE-MODE-01 | New databases are `0600` in `0700` directories; existing ones are tightened only in LeanKG's own home, never by a reader; a new telemetry ledger survives concurrent first opens | **DONE** (unmerged) | `internal/leankghome/database.go`. Tests `filemode_test.go` per package, `internal/index/lockmode_test.go`, `internal/leankghome/database_test.go`. |

## hub-files - a shared server serves no secrets and runs no repository tool (2026-12-27, branch feat/lightweight-agent-hub)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-HUBFILE-01 | A shared server serves no secret file, keeps callers inside their project grants and memory banks, keeps a memory tree's links inside it, and runs no repository tool | **DONE** | `internal/index/secretfile.go`, `internal/memory/confine.go`, `internal/core/memorybanks.go`, `internal/setupcfg/setupcfg.go`. Tests `internal/core/{secretread,patternsecret,repoexec,repoexec_serve}_test.go`, `internal/memory/confine_test.go`, `internal/rest/shared_memory_test.go`, `internal/web/api_file_{secret,grant}_test.go`, `internal/docindex/secretfile_test.go`. PostgreSQL not verified. |

## hub-auth - a hub token, account or web page gains nothing beyond what it was given (2026-12-27, branch feat/lightweight-agent-hub)

| ID | Title | Status | Evidence |
|----|-------|--------|----------|
| FR-HUB-AUTH-01 | A token, account or web page cannot widen what it was given on a shared server, and a stalled body cannot hold a connection | **DONE** | `internal/auth`, `internal/httpx/browser.go`, `internal/httpx/deadline.go`, `cmd/leankg/auth.go`. Tests `internal/auth/hub_security_test.go`, `cmd/leankg/auth_hub_test.go`, `auth_browser_test.go`, `auth_body_test.go`, `auth_admin_test.go` |

## Repo hygiene (non-PRD)

| Item | Detail |
|------|--------|
| Dependabot backlog | 22 vulnerabilities flagged on default branch (14 high, 7 moderate, 1 low) as of 2026-09-05 — https://github.com/FreePeak/LeanKG/security/dependabot; PR #264 remediated the Cargo-side set, the remainder are npm/ui-v2-side; not tied to a FR |
| Pre-existing integration-test hangs | `test_mcp_index`, `test_mcp_index_docs` (tests/mcp_tools_full_tests.rs) and `handle_reuse_tests::index_tool_keeps_shared_handle` (tests/mcp_tests.rs) hang at baseline HEAD too (verified via clean worktree 2026-09-05) — full-index-in-test family; CI gates on `cargo test --lib` so they never block CI; separate fix (TempDir-seeded rewrite or `#[ignore]`) queued outside the cutover |


