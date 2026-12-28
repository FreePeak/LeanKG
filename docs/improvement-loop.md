# Improvement loop

The working memory of the loop that improves LeanKG by building, testing and comparing it on its own codebase. Update entries in place: replace a statement that is no longer true, and add a line only for something new. History stays in git.

## What Claude Code must gain

Owner decision of 2026-12-27: LeanKG is judged by the benefit to the harness that uses it, Claude Code first. A fast or correct LeanKG that leaves Claude Code as it was has not met the goal. Every A/B round reports all rows below for Claude Code alone and Claude Code with LeanKG, on the same tasks and model; the first four decide.

| # | Criterion | Formula and source | Target | Baseline |
| --- | --- | --- | --- | --- |
| 1 | Task solved | solved runs / all runs, blind grader or the task's own tests | no loss; +0.05 on hard tasks | round 2: 0.957 against 0.954 |
| 2 | Cost per solved task | cost of all runs, failed ones too / solved runs (`total_cost_usd`) | at most 0.85 of Claude alone | round 2: cost 0.85 ($1.74 / $2.04), equal scores |
| 3 | Missed places in a change | places missed / places that had to change, against an independent list | half of Claude alone | not measured: needs change tasks |
| 4 | Steps before the right file | tool calls before the first read or edit of a correct file (tool calls in `stream-json`); runs that never get there count with the maximum | -20% | not measured |
| 5 | Tokens | input + output + cache read + cache creation, each shown | relation -20%, others at most +5% | round 2: -14%, -15% |
| 6 | Turns and time | `num_turns`, `duration_ms` | -20%, -10% | round 2: -14%, -17% |
| 7 | Text returned by tools | sum of tool result sizes; repeated reads of the same lines | -20% | not measured per arm |
| 8 | Context at the end | input and cache of the last request; number of compactions | -10%, no extra compaction | not measured per arm |
| 9 | Fixed overhead | tokens of the first request, with minus without | at most 500 | MCP: 2,959; CLI: not measured |
| 10 | Used without being told | sessions that call LeanKG / sessions with relation questions, 7 days | at least 30% | 11 look-ups by Claude Code in 30 days |
| 11 | Memory | corrections and repeated explanations per session, over a series of tasks | -30% | not measured |
| 12 | Harm | tasks solved only without LeanKG against tasks solved only with it | not more harm than help | round 2: one question scored lower with LeanKG, two higher |

Current phase (owner decision of 2026-12-27): one repository, answered really well, with very little of the computer's resources. Relations between repositories come next and are only collected for now (docs/cross-repo-relations.md).

| Kind | Test repository, pinned |
| --- | --- |
| Go | golang/go |
| TypeScript and Rust | anomalyco/opencode |
| TypeScript, JavaScript | microsoft/vscode, the source that VSCodium builds (the VSCodium repository is mostly build scripts) |
| Android, Kotlin and Java | signalapp/Signal-Android |
| iOS, Swift and Objective-C | wordpress-mobile/WordPress-iOS |
| Flutter | flutter/flutter |
| NestJS | novuhq/novu |

Resource targets, first version; the baseline over all seven decides whether they are strict enough:

- No process has to stay resident; an idle server uses at most 25 MB and no CPU (`serve` on a tiny project: 21 MB, no CPU in 12 s).
- A query peaks at 60 MB or less.
- A first index peaks at 256 MB or less (golang/go: 424 to 454 MiB at 0dcc465) and leaves half of the cores free.
- The store takes at most 3 times the indexed source, and is heading for 1 time (golang/go: 117 MiB for 72 MiB of code at 0dcc465). A smaller layout that makes an edit or a query dearer is rejected.
- Indexing after a commit of a few files costs at most 2 s of CPU.

Test subjects (owner decision of 2026-12-27): benchmarks run only on large open source repositories, the seven above; the paid A/B round 3 uses golang/go and opencode. The current sets (round 3 questions and the 18 change tasks) replace every earlier benchmark; earlier results are history and are not compared with new ones. Unit and integration tests of the code are not affected.

No leaks: a run starts with an empty home and configuration, so no personal rules, memory, settings, MCP servers or connectors reach the model or a log; repositories are fresh public clones; agent instruction files inside them are removed for both arms; install scripts do not run; there are no web tools. A script searches prompts before a run and every result file after it for user names, home paths, e-mail addresses, tokens and company names, and a hit stops the round.

Difficulty (owner decision of 2026-12-27): every round reports each criterion for easy, medium and hard tasks, never only one average. The level is set from the verified answer before the first run and is not changed afterwards.

| Level | Rule (the first that fits, from hard to easy) | What LeanKG must show |
| --- | --- | --- |
| Hard | 7 or more places in 4 or more files; or a place that a search for the name does not find (interface, embedding, alias, value passed on, 2 or more calls away); or a name shared by 3 or more symbols | score +0.05, missed places halved, tokens -25% |
| Medium | 3 to 6 places, or 2 to 3 files; a search for the name finds them all, among other lines | score no loss, tokens -15%, steps -20% |
| Easy | 1 or 2 places in one file; the prompt names the symbol or the file | no harm: score no loss, tokens and turns at most 5% up |

These targets come on top of the pass rule for each question type, which stays as it is. At least 6 tasks per level and 3 runs per arm; with fewer, a level is reported as a direction, not as met or missed.

Room for improvement, measured on one long session of 35 transcripts on this repository (2026-12-27, 1,862 tool calls): commands with a code search were 47% of the calls and 58% of the returned text, viewing files 19% and 26%. Only 23% of the search patterns held a code name, the part a graph can answer; batched commands are counted as searches, so the first figures are upper bounds.

Statistics: median of the paired log ratios with a bootstrap interval over tasks, and a sign test; totals beside it. At the usual spread about 20 pairs show a 20% effect and 37 a 15% effect, so a result near the target needs more tasks before it is called met or missed.

## Goals of LeanKG and how each is measured

| Goal | Target | Latest measurement (2026-12-28) | State |
| --- | --- | --- | --- |
| 1. Better answers | Mean score at least 0.05 above the rg arm on a hard question set | round 5: 0.982 to 0.978 over all questions; round 4: 0.973 to 0.995; 17 change tasks: all solved in both arms; round 3: 0.958 to 1.000 on behaviour questions, equal on the others; round 2: 0.957 against 0.954; round 1: 1.00 in both arms | not met |
| 2. Fewer look-up turns, less time | Turns down 20%, wall time down 10% | round 5: turns 130 to 112 (-14%), wall 519 s to 459 s (-12%); round 4: turns 109 to 100 (-8%), wall 431 s to 419 s (-3%); round 2: turns 90 to 77 (-14%), wall 402 s to 335 s (-17%); round 1: -28%, -3% | partly met |
| 3. Fewer tokens | Relation questions down 20%; all others at most 5% up | round 5 (CLI): relation -26.8%, others -27.8%, all -27.3%; round 4 (CLI): relation -16.3%, others -21.4%, all -18.5%; round 3 (CLI): relation +0.5%, others +1.8%, behaviour -29%; round 2 (CLI): relation -14%, others -15%, all -15%; round 1 (MCP): relation -23%, locate +26%, explain +16%, all +9.5% | not met |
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
- Every speed test ran on this repository, where reading a whole table takes milliseconds. On golang/go the same query took seconds. Test speed on a large repository and assert the query plan, not the time.
- Sample data made the dashboard look finished. A copy of real usage showed an empty comparison, a page 14,400 pixels high and unchecked look-ups drawn as answered. Look at real data before calling a screen done.
- 705 of 705 callers were right in a sample that left out `test/` and the files of other platforms, where 24% of the answers' rows were wrong. A sample is drawn from everything the index holds, and rows outside the reference count against it until they are judged.
- Scores on one repository hid faults in common framework code: 27 of 263 questions on small projects had a false `complete`. Each language gets such a table before it is merged.
- Packing relations by the called function made the store small and an edit 12 times dearer. Measure the cost of an edit beside the size.
- `leankg index` started a model server nobody had asked for and ran for minutes after the index was done. A default that costs resources is off.
- A green suite passed an answer format that said `complete` with open uses and lost 270 names in a cut. A new answer form gets a review that compares it with the structured answer on real symbols, before the merge.
- An error with a better text lost the cause that other code tested for (`os.ErrNotExist`). When an error changes, search for `errors.Is` and `errors.As` on the old one.
- `complete` is a promise, so test it alone: compare with an outside source (type checker, own search) and count answers that are wrong and say `complete`. A green suite and the builder's own check missed 34 of 60.
- A capped lookup must tell its caller that it was cut. A limit of 200 rows inside the store became "complete" three layers up.
- A check that fails is not a clean result: a `git status` that timed out made every answer `index fresh`.
- After two fix rounds without gain in the blind score, stop and prove where the loss arises. The flow walk grew by 1,300 lines while the fault lay in the index.
- Tests wrote to the real home of the person who ran them, because two of the paths ignored `LEANKG_HOME`, and an unreleased migration broke the installed binary. A test process now refuses the real home.
- A total added up from rows counts twice what belongs to several rows: 377 recalls were shown as 694. Take totals from the ledger.
- Show a mockup before building a screen. The first design was built for an hour and rejected in one line.

## Queue

State on 2026-12-28: work is merged into `feat/lightweight-agent-hub`; draft pull request 666 is open.

1. Store size and time. Merged: golang/go 751 to 115 MiB; relations written for one edited file 784 to 24 KB at the median; first index 39 to 29 s (one transaction for 2 MB of source instead of one per file); dearest deletion of a file 12.3 to 6.2 s of CPU (a lookup now names the methods that it needs); TypeScript queries 325 to 180 ms. An updated index equals a fresh one after 70 edits and 30 deletions on golang/go (three link defects and a stale `test_only` mark fixed); dearest deletion now 2.8 s; second server start 1.36 to 0.17 s of CPU. Open, cause known: a commit in `runtime` re-links the whole directory and spends a third of its CPU in garbage collection (5-file commits 2.6 s, one-file commits above 1.6 s in 5 of 41; GOGC 200 gives 1.6 s for 113 MB more memory, not taken); a duplicate declared name re-links its directory for 14 to 20 s; the first server start after an index runs VACUUM once (1.3 s), kept there because it would add 5% to a first index; an index without git compares only size and modification time. Then a smaller word index and element text read from git objects. Pass: the same answers, no dearer edit.
2. Correct answers. Go: relations no longer cross programs or builds (0.756 to 0.918 on 60 functions that include `test/` and platform files); 78 of 500 static callers were missed, all listed as possible; 17 on `fix/go-misses`. `fix/go-pkgvars`: a call on a package variable resolves. Against `go/types` on golang/go (4 platforms, indexed files), 3,895 of 4,234 static calls of this kind are found (before: 24), 339 are possible, 271 of them on anonymous struct types, and none is wrong; 5,185 relations are added and 26 removed (23 field reads that were linked to a method, 3 through `import "./a"`). Pass: no miss without a hint. TypeScript and JavaScript are merged; query time (about 300 ms) comes next; memory is below the target (opencode 177 MiB at 0dcc465). Java, Kotlin, Swift, Objective-C and Dart (tree-sitter build): taking calls from the parse tree dropped 35 to 44% of the relations; 60 of 60 sampled dropped calls were wrong (Signal-Android, WordPress-iOS). Next there: receiver types, as 24 of 30 sampled new calls point at a namesake; and two kinds of call that `callers` misses without a hint: an Objective-C message to a Swift method (73 of 86 candidates not listed; the scan by name does not read `[x name:`) and Swift `.init()` without a type. `!foo()` in Swift and `this::foo` in Kotlin are listed as possible only.
3. Memory recall over HTTP failed in 240 of 572 real calls (42%, 2026-11-25 to 2026-12-25), because the client leaves after about 3 seconds (`fix/recall-timeouts`). Pass: p95 below 0.5 s while memories are written; then measure real use for 7 days.
4. One dashboard, `ui-v2` is removed. Rebuilt on 2026-12-28 in the terminal design that the owner approved from a clickable mockup: one column per day, failures grouped by their real cause with the command that helps, a time axis for a session, reload in place. Search and call map read only the elements they show (search on a store of 162,000 elements 2.9 to 0.08 s, same results). Open: `api_graph.go`, `api_report.go`, `api_relation_query.go`, `clustering.go`, `export.go` and `dashboard/compare.go` still read the whole element table; Safari, Firefox, touch and a screen reader are not tested.
5. A/B round 3 on 0dcc465 (2026-12-28, 192 runs, 24 questions and a behaviour track, 3 runs per arm): failed. Relation questions +0.5% tokens (95% interval -20 to +25, target -20%) at equal score (0.994 against 0.992); others +1.8% (passes); behaviour questions -29% (-39 to -18) with a score of 1.000 against 0.958; missed places 1 of 570 with LeanKG, 24 with rg. Cause, from the transcripts: 4.9 requests per run against 4.8, since 21 of 22 runs that called LeanKG searched again. Answers did not list all callers, Go package variables gave only possible calls, and no guide said which call answers what. All three are changed since (item 17). Round 4 needs a new set (28 questions, 20 of them relation, are frozen) and a budget.
6. The search hook (`leankg hook search`, opt-in) works in a live Claude Code session, but was silent on both first tries (75 ms limit), added about 90 tokens and saved nothing visible in two sessions. Next: faster lookup after item 1, count test call sites separately. Keep it only if a paired run on relation questions saves at least 10% of the tokens at the same score, and text searches gain no tokens. Adapters for other harnesses only after that.
7. Change tasks for Claude Code, done on 2026-12-28 on 9de4044: 18 changes (6 easy, 6 medium, 6 hard) on golang/go and opencode, one run per arm. No measurable difference. On 17 clean pairs both arms solved every task, missed 0 places and made 2 needless edits each; tokens 0.0% (95% interval -17 to +13), cost -4.6% (-14 to +5). One pair is left out because the memory limit of the machine stopped processes inside it. LeanKG was called once per task in most runs and never in 4 of 18. The tasks are too easy to separate the arms: a next set needs changes with many places that rg does not find by name. The first grading failed 4 correct runs, because the graded tree lacked generated files and a build tag; a grader has to pass the untouched baseline first.
8. Race tests and the full suite after the last merge. The fourth security review found one gap (`secrets.<language>.yaml`, fixed); not tested: submodules, tokens restored from the environment.
9. After a commit without a new index, `freshness` can still say `fresh` beside `head_sync: stale`.
10. No repeats within a session and one index state per answer (steps 4 and 5 of [code-map-research.md](code-map-research.md)).
11. The shared rules are applied to agy on one real machine since 2026-12-27. Next: memory and harness hooks there, then measure real use for 7 days.
12. Shadow router for bounded contexts, only if round 3 and real use leave goal 1 or 2 open.
13. PostgreSQL migrations have the same first-start race by reading (`internal/store/pgmigrate.go`): waits for the owner's permission to work on PostgreSQL.
14. Deferred by the owner on 2026-12-27: index memory. Target 256 MB. Measured peaks at 0dcc465 (2026-12-28, 10 cores): golang/go 424 to 454 MiB, vscode 389 MiB; opencode (177 MiB), flutter, novu, Signal-Android and WordPress-iOS are below the target. Causes shown by an earlier profile of golang/go: name tables of the whole repository stay in memory (about 93 MB); a large directory is held until all its files are read (live data rises to 213 MB); garbage up to 115 MB, as no memory limit or GC percent is set; up to 134 MB of freed or unused spans stay resident. These maxima do not fall together. The large directories are `cmd/compile/internal/ssa` (213 MB live) and `syscall` (209 MB); the spike of opencode comes from one generated file, `draco_decoder.js`. About 25 MB lie outside of the Go runtime (footprint 423 MB, runtime 398 MB); what they are is not known. The tree-sitter build peaks at 252 to 259 MiB on flutter. Order when it is taken up: write by bytes instead of by directory, a memory limit for the index command, ids instead of strings in the name tables. On 2026-12-28 the smaller store (item 20) was measured again with one buffer of blob marks per file: medians of 3 runs, golang/go 485 MB resident (457 before the smaller store), opencode 219 MB (213). The remaining 28 MB on golang/go have no proven cause.
15. Standard input and output: merged on 2026-12-28 (`contract: 1`, described in [mcp-tool-contract.md](mcp-tool-contract.md)). Compact text is the default on MCP. Bytes for 10 answers each against JSON: search 8,237 to 2,161, callers 7,674 to 5,891, callees 3,457 to 1,599. Impact had shrunk by only 6%, because 39% of its bytes are file paths and more than half of them repeat the row before; rows without the repeated path, the relation `calls` and depth 1 take 26 to 27% off again, with the same content in 20 of 20 answers. Callees rows name the lines of the calls (+3 to 5%). A review by someone else found 12 defects behind a green suite, among them `complete` on a `context` answer with open uses; all are fixed. Open: the advice of a cut can take two rounds (first `limit`, then `token_budget`); some errors a caller can cause still have no code (memory writes, a corrupt store); no agent has been tested on the short impact rows yet, round 3 does that. JSON keys keep their names until there is a reason beyond tidiness.
16. Business flow index (asked by the owner on 2026-12-27). Investigated on six flows of novu: 17 of 29 hand-picked hops are found today, a trial and not a precision figure. Decision: store no flows yet. Missing hops come from call resolution first: an alias of `this`, constructor parameters with `@Inject(...)`, and `Class.method` when more than 200 methods share the name; a method called by the framework also says "callers: 0, complete" (`fix/nest-relations`). Then, in order: entry points as facts of the index, merged on 2026-12-28 (action `entrypoints`, TypeScript and JavaScript; blind reference of 950 entries in novu and opencode: precision 100% in scope, HTTP 753 of 753, but only about a third of the commands, events, messages, schedules and queue consumers are found at the reference line; missing are project event buses, handlers behind a local helper, plain loops; store +0.04%, index CPU +0.6 to +4.3% on a busy machine, target 2%, to be measured again); a flow computed at query time from one entry, listing only effects and gaps; a name and the missing links saved by the agent, marked as asserted, and stale when a symbol or its file changes. Gate before it is kept: 30 flows labelled by hand in two repositories, precision at least 90%, recall at least 70%, fewer tokens than chained `callees` or plain search. Risk: a walk from a central method reaches 457 symbols (106 s through the CLI), so it needs limits that can hide real effects. Entry points are built on `feat/entry-points` ([spec](cli-reference.md#entry-points)); weak: the VS Code core registry and novu's worker base classes are not read, and commands of a project wrapper have no handler. Measured on novu, opencode and vscode: store +0.03 to +0.18%, first index CPU within +1.4%, peak memory +1 to +5%. A query that walks from one entry point to its effects exists on a branch (`feat/flows`), not merged. Blind score against 30 labelled flows, gate 90% precision, 70% recall and no false `complete`: novu 100% and 75% (82% on new flows), opencode 86% and 30%. Cause for opencode: the index resolves none of 3,455 calls on services taken with `yield*`, because members of a returned object are no elements. That is fixed in the index first; the walk keeps no resolver of its own. Moved to the next phase by the owner on 2026-12-28.
17. Relation answers, merged on 2026-12-28. `implementers` and whole `path` answers: on 60 Go interfaces against the type checker, 2,330 missing implementers to 0, and wrong `complete` answers 34 to 0. Calls on Go package variables: 3,895 of 4,234 found (24 before), 0 wrong. Common TypeScript names: the scan for possible sites ran once per symbol of the name (60,500 parses for 15,571 files); it runs once and reads the 100 files nearest the symbol, the answer counts the rest and `--mode full` reads them. `impact URI` on vscode 25.8 to 1.4 s and 3.6 GB to 288 MB; median of 51 weighted vscode names 3.5 to 0.3 s. Open: three vscode queries take 1.4 to 1.6 s and up to 302 MB, spent in store walks; targets 1.0 s and 150 MB.
18. A/B round 4 on 3421892 (2026-12-28, 168 runs, 28 questions, 3 runs per arm, 8.15 USD): failed on relation questions. Tokens -16.3% (95% interval -27.3 to -3.5, target -20%) at a score of 1.000 against 0.970; all other questions -21.4% (passes) at equal score; all questions -18.5% (-27.1 to -8.6), cost 1.53 to 1.05 USD. In 28 of 60 relation runs the agent searched again after the first LeanKG answer. Upper bounds if a cause disappeared: names without a symbol (TypeScript types and interfaces, constants built by a call) -30.9%; correct implementer lists marked `not verified` -22.3%; caller rows that name only the inner function -19.8%. One answer said `complete` without a call of such a constant; fixed with item 19. The question set is analysed and must not be used again.
19. From round 4. Merged on 2026-12-28: symbols for TypeScript types and interfaces and for exported constants built by a call (100 new relations read, 0 wrong; 1.1% more callees answers with `possible`). Open: the outermost declaration beside the inner function in caller rows; answers for an ambiguous bare name; built-in method calls out of `possible`; `impact` of a class misses users of `typeof` an instance constant and still says `complete`. Then round 5 with new questions; it needs a budget from the owner.
20. Smaller store, merged on 2026-12-28: source text is read from git objects and only what git does not hold is stored; `content` is the first column of the word index. golang/go 122 to 95 MB, opencode 111 to 78 MB, index CPU within 2%; 600 answers per repository equal in 4 states of the tree. Migration 27 is one-way. Keeping files as a folder tree instead of paths would save less than 1 MB of 105 and was not built.
21. Members of returned objects and Effect services, merged on 2026-12-28. On opencode the callers of the 20 most-called service members went from 0 to 419 certain and 87 possible of 517 call sites; no wrong certain relation in the relations read. Index CPU +2.2%, peak memory 186 to 210 MiB.
22. Search by meaning without embeddings, merged on 2026-12-28: the agent passes the question and its own words, LeanKG returns up to 40 rows and the agent chooses. On 40 held-out questions the target is in the list in 29 instead of 22, for 966 instead of 280 tokens; the top 5 stay at 22. Not compared with rg and not tested in real sessions: part of round 5.
23. Repositories that are not trusted, merged on 2026-12-28: read-only git calls neither fetch missing objects nor run a command that the configuration of the repository names (textconv, clean and process filters, LFS extensions, gpg program, submodules). A missing object, a `go.mod` or `tsconfig.json` among them, leaves the index incomplete. A second person found two holes behind a green suite. Cost: about 5 ms per `git status`. Open: git before 2.31 only simulated; entry points read their configuration from the working tree, so a sparse checkout can hide a file.
24. A/B round 5 on 0b5908a1 (2026-12-28, 168 runs, 28 new questions, 3 runs per arm, 9.69 USD): failed by the rule set beforehand, although the token goals were met. Relation questions -26.8% tokens (95% interval -35.3 to -15.6, target -20%) at an equal score (0.975): passed. The 8 other questions -27.8% (-44.6 to -9.8), but 0.984 against 1.000, and the rule allowed no loss: two runs of one question left out one fact, one of them without a LeanKG call. Money for the model fell by a third. Go gained less (-19%) than opencode (-35%), callers almost nothing (-4%). Both repositories were used for tuning, so a repository never used is the next test. Causes of the remaining cost: `not verified` or `possible` on implementers, impact and callees (19 relation runs searched on), a second search although the answer said `complete` (22 runs), cut answers (25 of 82 calling runs), members of structs that are no symbols (3 runs). One wrong `complete`: uses of a TypeScript type leave out a module-level constant annotated with it. Repair in `fix/complete-relations`.
