# Improvement loop

The working memory of the loop that improves LeanKG by building, testing and comparing it on its own codebase. Update entries in place: replace a statement that is no longer true, and add a line only for something new. History stays in git.

## Goals and how each is measured

| Goal | Target | Latest measurement (2026-12-27) | State |
| --- | --- | --- | --- |
| 1. Better answers | Mean score at least 0.05 above the rg arm on a hard question set | round 2: 0.957 against 0.954; round 1: 1.00 in both arms | not met |
| 2. Fewer look-up turns, less time | Turns down 20%, wall time down 10% | round 2: turns 90 to 77 (-14%), wall 402 s to 335 s (-17%); round 1: -28%, -3% | partly met |
| 3. Fewer tokens | Relation questions down 20%; all others at most 5% up | round 2 (CLI): relation -14%, others -15%, all -15%; round 1 (MCP): relation -23%, locate +26%, explain +16%, all +9.5% | partly met |
| 4. One source of truth across harnesses | One source repository; `harness status` clean for Claude Code, opencode and Antigravity; a memory saved in one is recalled in the others | search over rules and skills built; distribution not built | not met |
| Real use | LeanKG is called in at least 30% of sessions that ask relation questions, over 7 days | 1 MCP call in 30 days | not met |

The loop ends when every row is met in two rounds in a row.

## Procedure

1. Take the first open item in the queue. Write its pass criterion before any work.
2. Build in the shared worktree, failing test first. One item per commit.
3. Validate: the touched packages, then the full suite, vet and gofmt; then the real scenario that exposed the problem.
4. Compare with the last measurement. A retrieval or token change needs an agent A/B with new questions. The person or agent that changes LeanKG never sees the questions.
5. Decide keep, change or revert by the criterion, and update this file: measurement, decision, lesson, queue.
6. Go to 1.

Checkpoints: stop and report after three items in a row that improve no goal, when the only open items need the owner, or when a check cannot be run honestly.

Limits: local tests run on SQLite only; PostgreSQL is checked by CI, and until CI has run, a changed PostgreSQL path is reported as not verified. At most 10 agents work at the same time. Nothing is pushed, tagged or published without the owner's explicit permission. Changes to a real machine setup are backed up and reversible. No secrets, personal paths or company names in this repository.

## Decisions in force

| Decision | Reason | Revisit when |
| --- | --- | --- |
| Do not install the code-search MCP server by default | Round 1 (MCP): +9.5% tokens, equal quality. Round 2 (CLI): -15%, equal quality, but the relation target failed | an A/B round passes |
| Offer relation queries through the CLI, not MCP tools | Tool definitions and instructions cost 2,959 tokens in every model request; round 2 through the CLI used 15% fewer tokens than rg, round 1 through MCP 9.5% more | round 3 result |
| Memory: one markdown file per fact is the truth, indexes are derived | Survives a server outage; readable and easy to diff | - |
| The source for rules, skills and setup is a git repository of files, not the database | Review by pull request, history, recovery | - |
| No ontology or bounded-context injection on each prompt | The expected file was in the top 3 concepts for 2 of 40 Vietnamese and 4 of 40 English questions; 5 and 12 of 15 unrelated requests matched | a shadow run has precision of at least 70%, speaks on at least 30% of code requests and on at most 5% of unrelated ones |
| Embeddings: embeddinggemma-2 at 256 dimensions where Vietnamese matters, bge-small where size matters | File MRR on raw Vietnamese 0.307 against 0.162; no clear difference between 256 and 768 | a smaller multilingual model appears |
| Only MCP answers are trimmed; REST, web and ConnectRPC keep every field, and the parity test names the trimmed fields | A model pays for every token of an MCP answer; programs read the echoed request and the defaults, and removing them would break those clients | a REST or ConnectRPC client is itself a model |

## Lessons

- A tool that waits to be called is not used. The agent's own rules sent code search to rg, so LeanKG stayed idle however good it was. Check the routing rules before improving the engine.
- Fixed overhead is multiplied by every model request. Measure it before answer quality.
- Several processes indexing one store dropped correct edges while status still said fresh. Concurrency needs a comparison with a single run, not only the absence of errors.
- A concurrent run can look right while the single run it is compared with is wrong: a first start alone indexed nothing, six together indexed all. Check the single run against a known count.
- A flag can carry a value nobody chose: old releases wrote `"embed": false` on every index. Look at who writes a setting before giving it an effect.
- Importing the ontology silently turned semantic search off (39 of 40 questions to 0 of 40 in English). A feature that feeds a gate needs a test of the gate.
- Questions that every arm answers perfectly measure cost only. Check difficulty before spending on a round.
- Documentation of a setup is not its state: links described as shared were real, old files. Verify by resolving paths.
- Parallel workers need separate scratch folders and one worktree each until they merge.
- A green suite did not find that a repository's own `leankg.yaml` could run commands on a hub that indexes after a webhook. Code that reaches indexed content from a server needs a review by someone who did not write it, with a reproduction for every serious finding.
- A new lock or a new index version needs three tests: a read-only project, several processes starting during the rebuild, and an old binary that still writes.
- An agent that stopped a test run by killing its parent process ended the whole session and every other agent. Stop only a process whose id you saved when you started it; never a parent, a process group or a search result.
- Six servers on an existing home passed while six servers on an empty home lost five. Test concurrent starts on a fresh home as well.
- A command that deletes what is missing must first prove that its own view is complete: a push from an empty store removed every row of that source.

- Two of eight relation runs in round 2 never called LeanKG, and one of them held most of the saving: without them relation tokens fell 7%, not 14%. Count the calls per run and report the effect without the runs that made none.
- A side-by-side list with rg showed a caller answer marked "complete" that missed 5 of 14 call sites, the main production caller among them. A token benchmark did not show it: check answers against an independent list, and never print "complete" beside unresolved call sites.

## Queue

State on 2026-12-27: work is merged into `feat/lightweight-agent-hub`; nothing is on origin.

1. A server with accounts on loopback still takes its store from the repository settings: a pusher can swap the store, skip the login and get a command run (found by the third review, 2026-12-27). The same way moves the project root (`project.project_path`) and lets a viewer read outside it. Fix: a listening server refuses to start when repository files name a store or an outside root, unless `LEANKG_TRUST_REPO=1`. Blocks every release.
2. Callers through a differently named receiver or interface are missed while the answer says "complete", and impact does not accept a file path (`fix/relation-gaps`). Measure precision and recall against the Go type checker.
3. Memory recall over HTTP failed in 240 of 572 real calls (42%, 2026-11-25 to 2026-12-25): the client leaves after about 3 seconds. Find the cause and answer without embeddings (`fix/recall-timeouts`).
4. Search without embeddings, the owner's default since 2026-12-27 (`feat/word-hints`): the agent sends likely identifiers in one query, LeanKG says which words exist in the code. Then one at a time, each kept only if held-out questions improve: weights per field before saturation (Sourcegraph BM25F), a second retrieval for definitions and paths (Google Code Search), whole-file scoring. Basis: arXiv 2611.20455, where identifiers written by a model let BM25 match dense retrieval on the Python pools, and prose synonyms did not help.
5. Steps 1, 3, 4 and 5 of [code-map-research.md](code-map-research.md), in that order: source line in relation answers, an opt-in search hook (agents often never call a tool that is merely available), no repeats within a session, one index state per answer. Commit messages as search text come after these. No graph ranking for plain-language questions.
6. `freshness` still says `fresh` beside `worktree.dirty: true`.
7. A short commit id made only of letters is not recognised as a commit (`internal/core/core.go`, `commitRef`: 7 to 12 characters must hold a digit, so that a word such as "defaced" is not read as one). `TestShortAndFullSHAFindTheCommit` fails when HEAD gets such an id, about 1 run in 1000.
8. `TestSuiteIsGreenUnderAnExportedEmbedEnv` (`no_sidecar_binary`) failed once in a full run and passed twice after it; cause unknown.
9. Race tests and the full suite again after the last merge; then one more short security review.
10. One dashboard instead of two: every measured metric on the first page, session insight, side-by-side with a plain search (`feat/dashboard-one`).
11. A/B round 3, after the missing callers and file impact are fixed: new frozen questions, at least 3 runs per arm, on this repository and on golang/go (owner decision 2026-12-27). It does not test calls between repositories. Same pass rule as round 2, which failed on 2026-12-27 at commit 5376ff4 (relation -14% against the required -20%; others passed at -15%).
12. The shared rules are applied to agy on one real machine since 2026-12-27. Next: memory and harness hooks there, then measure real use for 7 days.
13. Shadow router for bounded contexts, only if the A/B round and real use leave goal 1 or 2 open.
14. PostgreSQL migrations have the same first-start race by reading (`internal/store/pgmigrate.go`): waits for the owner's permission to work on PostgreSQL.
