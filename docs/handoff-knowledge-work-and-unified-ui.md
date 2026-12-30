# Handoff: knowledge-work review and unified UI work

Date: 2026-11-29. Written so a fresh session or a person can continue after the PRs below are reviewed and merged. Companion artifact: the interactive plan in docs/diagrams/leankg-knowledge-work-and-unified-ui-plan.html (same PR). Its Status tab is a snapshot from before the PRs were opened; this file is the current state.

## 1. What this work is

Two analyses, both done read-only by an advisor with file:line evidence, then implemented in slices (one PR each, TDD, verified locally).

- Plan A: review of an external strategy report (Antigravity "Knowledge Work" vs LeanKG). Most of the report was stale or over-scoped: the markdown row collision it called P0 was already fixed by CX-10 (#585); non-git folders already index from disk; goldmark is not a dependency and not needed. Four small slices were worth doing.
- Plan B: one centralized, Vercel-deployable UI for the LeanKG dashboard and removal of the duplicated old UIs. Decision: a static Vite SPA in ui/ (a rename of ui-v2) that the browser points at a user-supplied LeanKG server (runtime Connect page, pasted bearer token, exact-origin CORS allowlist). Rejected: Next.js, a Vercel proxy/rewrite, any new MCP tool, REST login, OAuth or cookies.

## 2. PR status and merge order

All PRs are open against FreePeak/LeanKG, none merged at the time of writing. Check CI before merging (#644 and #645 had checks still pending when this was written).

| PR | Slice | Base | Notes |
|---|---|---|---|
| 640 | HTML plan playground and this handoff | main | docs only |
| 641 | A-S1: session_recall and memories honour args.query | main | fix at internal/core/actions.go (querySessionMemory) |
| 642 | A-S3: leankg install --target antigravity | main | config ~/.gemini/config/mcp_config.json per the official Antigravity docs; --token-env refused |
| 643 | A-S4: documents edges from markdown links to indexed files | main | extractorVersion 20 to 21 (stores re-extract .md); make dual-engine NOT run locally |
| 644 | B-S1: rename ui-v2 to ui | main | CI job name "Frontend (ui-v2 e2e + dashboard unit)" intentionally unchanged (required check pinned in scripts/ci_workflow_guards.py) |
| 645 | B-S2: exact-origin CORS allowlist (LEANKG_UI_ORIGINS) | main | outermost wrapper on the serve --ui and dashboard listeners |
| 646 | A-S2: close stale doc claims | 641's branch (fix/session-recall-args-query) | stacked on 641 |
| 647 | B-S7: remove dead UI code | 644's branch (refactor/ui-rename) | stacked on 644; embed 1736 KB to 1092 KB |

Order: 641 then retarget 646 to main; 644 then retarget 647 to main; 640, 642, 643, 645 are independent. After merging a base PR, GitHub may retarget the stacked PR automatically; check its base before merging. 644 and 647 both touch the embedded assets (internal/web/embed): if a drift gate fails after a rebase, run make go-ui-assets and commit the refreshed embed.

## 3. Remaining work (not started or cancelled)

Do these as new stacked or fresh PRs after 644 and 647 are merged (branch from the latest origin default branch).

1. B-S8, Vercel config (cancelled mid-flight). Intended content: ui/vercel.json (framework vite, installCommand npm ci, buildCommand npm run build, outputDirectory dist, ignoreCommand "git diff --quiet HEAD^ HEAD ./" where exit 0 skips the build, headers: CSP with worker-src 'self' blob: because ForceAtlas2 runs in a blob worker, connect-src 'self' https: http://127.0.0.1:* http://localhost:*, nosniff, X-Frame-Options DENY, Referrer-Policy no-referrer; /assets/(.*) immutable cache; NO rewrites because the app uses HashRouter), engines.node 22.x in ui/package.json, a vitest test ui/test/unit/vercel-config.test.ts asserting those, and a README "Deploy to Vercel" section (Root Directory ui, Git integration so no deploy token lives in the repo, optional public VITE_LEANKG_API_URL scoped to Production only, backend operator sets LEANKG_UI_ORIGINS to the exact production origin and puts TLS in front). The ui/.env.example file was dropped because the permission settings deny that path; document the variable in the README instead. The partial work may still exist uncommitted in the local worktree .worktrees/feat/ui-vercel-config. Known problem at the last run: make go-ui-assets-check failed with "embed is stale vs a fresh ui build"; the cause was not confirmed (suspect: the engines edit to ui/package.json is an input to the embed provenance hash). Diagnose by reading the Makefile recipe before changing anything; if the edited file is an input, refresh with make go-ui-assets and commit the embed in the same commit. Verified against official Vercel docs: vercel.json keys and ignoreCommand semantics, Vite on Vercel, Node version pinning via engines.
2. B-S3, merge telemetry into ui/ (cancelled, nothing landed). COPY the ui-dashboard sources into ui/ keeping the relative layout so "@/" imports need no rewrite (src/pages, src/api, src/replay, src/fixtures, src/components/{ui,charts}, src/lib/{format,options,outcome,provenance}, tests); add the @ alias to vite, tsconfig and vitest config; merge src/lib/utils.ts (keep both cn and generateId); rename colliding graph CSS tokens to graph-*; add the missing deps at the same versions as ui-dashboard; routes: #/ is the graph explorer (deep links /?path=&project=&skipGraph=&expand= must keep working), telemetry keeps its paths (#/sessions ...) and the overview moves to #/overview; React.lazy both feature roots; port the 6 ui-dashboard vitest files. ui-dashboard/ and internal/dashboard stay untouched in this slice.
3. B-S4, connection layer and module gating. src/api/http.ts (extend the dashboard requestJSON with base URL, bearer header, the 60 s timeout, ApiError{status,code}), src/api/connection.ts (baseUrl from VITE_LEANKG_API_URL or same origin; token in sessionStorage by default, localStorage only with "remember", never in a URL), a Connect page, module gating by probing GET /api/index/status (graph) and GET /api/dashboard/v1/consent (telemetry): 200 JSON shows the module, 401 goes to Connect, 404 or HTML or network error hides the module. Consent writes stay same-origin only (read-only when hosted). Reuse setBackendBaseUrl/getBackendBaseUrl in ui/src/services/backend-client.ts (kept for this reason). First failing test: http.test.ts "sends Authorization: Bearer <t> to <base>/api/index/status and never puts the token in the URL". Note: the embedded UI sends no Authorization header today, so it stops working once the HTTP auth gate is on; this slice fixes that too.
4. B-S5, one embed for both listeners. internal/web/embed becomes the only SPA handler (security headers, CSP with worker-src blob:, any path with a file extension returns 404); leankg dashboard receives it via dashboard.Options.UI passed from cmd so internal/dashboard does not import internal/web; delete internal/dashboard/embed.go and internal/dashboard/embed/; replace the old embed tests. Acceptance: GET / from leankg dashboard returns the same index.html as serve --ui; CGO_ENABLED=0 build, vet and test green.
5. B-S6, delete ui-dashboard/. Gate: the parity checklist below is fully ticked and S5 shipped in a tagged release. Remove ui-dashboard/, the Makefile dashboard targets and .PHONY entries, the ci.yml dashboard cache line and the "Dashboard unit tests" and "Dashboard embed drift gate" steps, the archtest skip-list entry, comment and doc mentions. After deletion rg "ui-dashboard" must hit only docs/archive. MUST NOT delete: internal/web (CLI verbs use it), internal/web/embed, the internal/dashboard API/consent/linker/browser code, leankg dashboard (including --format table mode), the /api/graph/children route and golden files, ui/e2e and playwright.embedded.config.ts, the Dockerfile demo stage, internal/telemetry/report, and the CI job name above.
6. Plan A leftovers: S5 (frontmatter as element metadata) only if someone needs to filter ADRs by status. FR-ZCP-01 clause 3 is marked superseded (HTTP handler is stateless, no cwd identity); reopen only with a design for client-supplied identity.

Parity checklist for deleting ui-dashboard (tick in the S3/S4 PRs against the unified build). Telemetry: consent-first redirect once per tab; overview with since window and capture banner; session filters; session detail and transcript replay; failures by group; tools; memory (bank, since); evidence; consent POST (same-origin, CSRF); fixtures (?fixtures, VITE_FIXTURES=1); mobile nav; error boundary and loading states; light/dark via prefers-color-scheme. Graph (must survive S3): Force/Tree/Circles layouts; mega-graph skip and "Load graph anyway"; service topology; double-click expand, paging, breadcrumbs; file tree, node/edge filters, focus depth; cluster legend; code panel including the 403 message; header search; Query FAB (NL and Advanced); status bar; project switch, ?project=, 403 on a withheld project; graph report; ?path / ?skipGraph / ?expand. (The ops panels were removed in 647 because they called routes the UI listener never served.)

## 4. Decisions already made (do not re-litigate)

- Static Vite SPA, HashRouter, runtime connection to the user's server; no proxy, no Next.js, no new MCP tool (MCP stays at exactly 4 tools), no REST login, no cookies.
- Auth for the hosted UI is a pasted bearer token minted with leankg auth token create --role viewer [--scopes project:<name>]; no secrets in the bundle; VITE_* values are public.
- CORS: exact origins only from LEANKG_UI_ORIGINS, never "*", never Allow-Credentials; empty means behaviour identical to before.
- ui/ is the home (rename of ui-v2); keep the ui-dashboard file layout when moving it; keep the CI job name; drop Google Fonts (done in 647).
- Telemetry API stays on leankg dashboard (per-user ledger, own trust model); hosted SaaS cells are out of scope (leankg-saas lists a web UI as a non-goal).
- Not doing: goldmark rewrite, source_mode / indexing uncommitted files in git repos (breaks blob-ID change detection and head_sync honesty), PDF/DOCX/CSV parsers, gdrive/s3 connectors, Knowledge Workspace UI and DS-26, new orgknowledge types, Antigravity/Cursor memory sync, an Antigravity SKILL.md, leankg-saas expansion.

## 5. Known caveats and loose ends

- 643: a link to a file indexed after its markdown was extracted gets no edge until the .md changes; import docs alone yields no code edges (refresh runs index first); internal/obsidian/obsidian.go has its own DocumentsRel constant, left alone; make dual-engine was not run locally (CI runs it).
- 641: queryMemorySearch (internal/core/actions.go) has the opposite precedence (top-level query first, then args.query). Reported, not changed.
- 642: leankg install has no --token-env flag, so the refusal is covered by unit tests only. docs/prd.md and docs/getting-started.md target lists were updated in the PR.
- 644/647: the embedded Playwright e2e passed in the 647 run (11 passed); npm run lint already fails on the base (not part of CI).
- 645: no dedicated test for the leankg dashboard listener wiring (only serve --ui).
- Risks for the hosted UI: a Vercel (HTTPS) page calling a loopback backend triggers Chrome's Local Network Access prompt and mixed-content limits, so the embedded UI is the local path and Vercel is for TLS backends; CSP must keep worker-src blob:; theme token collisions when merging CSS (S3).
- Pre-existing smells reported, not fixed: leankg dashboard --allow-remote gates the shell too; --token is passed on argv; go-ui-assets-check is missing from .PHONY; go-ui-assets skips npm ci.
- A pgvector fixture may exist from CI-like runs: after any dual-engine or postgres run, stop it with docker compose -f scripts/pgvector.compose.yml down and confirm docker ps --filter name=leankg-pg-500mb is empty.

## 6. How to resume

1. Merge the PRs in the order in section 2; confirm CI green; rebase stacked branches if needed.
2. From the repo root: git fetch origin; for each new slice create a worktree: git worktree add .worktrees/<type>/<name> -b <type>/<name> origin/<default-branch> (default branch from git symbolic-ref refs/remotes/origin/HEAD).
3. Work in this order: S8 and S3 in parallel (S8 touches only ui/vercel.json, a README section, the engines line and a test; S3 touches ui/src and deps), then S4, then S5 (the Go part of S5 can start alongside S4), then S6 after S5 is released.
4. Each slice: failing test first, minimum code, then make go-build, make go-vet, make go-test, npm --prefix ui ci, npm --prefix ui test, make go-ui-assets then make go-ui-assets-check (commit the refreshed embed), and the embedded Playwright e2e (playwright.embedded.config.ts, uses installed Google Chrome). Commit, push, open one PR per slice; no AI attribution in commits or PRs.
5. Vercel deploy is done by a maintainer in the Vercel dashboard: Git integration, Root Directory ui, optional VITE_LEANKG_API_URL (Production scope only); the backend operator sets LEANKG_UI_ORIGINS to the exact production origin and serves the backend over TLS.

## 7. Key files

- ui/ (graph explorer, renamed from ui-v2, on PR 644), ui-dashboard/ (telemetry console, to be merged then deleted), internal/web/ and internal/web/embed/ (graph API, SPA handler, embed), internal/dashboard/ (telemetry API, consent, linker, its own embed to be removed in S5).
- internal/httpx/cors.go (PR 645), cmd/leankg/main.go and cmd/leankg/dashboard_web.go (listeners), cmd/leankg/connect.go (install targets, PR 642).
- internal/index/doclinks.go (PR 643), internal/core/actions.go (PR 641).
- Makefile go-ui-assets and go-ui-assets-check, .github/workflows/ci.yml Frontend job, scripts/ci_workflow_guards.py.
