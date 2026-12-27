# Code graphs compared, 2026-12-27

Measured by the LeanKG project, so read it as such. The other tools were measured on 2026-12-27 and not again. LeanKG was measured again on 2026-12-28 at commit 0dcc465. [code-graphs-2026-12-27.json](code-graphs-2026-12-27.json) holds the run of 2026-12-27, with the older LeanKG figures.

## Size, index and update

golang/go at go1.26.11 (commit 26b4433, 72 MB of source), 10 cores, 16 GiB, macOS on Apple silicon. Callers found: `io.ReadAll` / `(*Server).Serve` / `strings.TrimSpace`.

| Tool | Store | Definitions | Relations | First index, CPU / wall | Peak memory | One edited file, CPU / wall | Store growth | Callers found |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **LeanKG** (development, commit 0dcc465, 2026-12-28) | 117.0 MiB | 237,873 | 650,694 | 51.2 / 28.1 s | 0.43 GiB | 1.18 / 0.74 s | 0 MiB | 312 / 21 / 271 |
| [CodeGraph](https://github.com/colbymchenry/codegraph) 1.6.7 | 606 MiB | 226,000 | 686,537 | 176 / 58 s | 3.7 GiB | 16 / 14 s | 1.8 MiB | 0 / 20 / 1 |
| [codebase-memory-mcp](https://github.com/DeusData/codebase-memory-mcp) 0.13.0 | 1,267 MiB | 165,000 | 1,294,808 | 106 / 26 s | 1.8 GiB | 104 / 31 s | 1 MiB | 310 / 20 / 257 |
| [GitNexus](https://github.com/abhigyanpatwari/GitNexus) 1.6.12 | 1,903 MiB | 237,000 | 767,591 | 856 / 378 s | 5.6 GiB | 272 / 185 s | 556 MiB | 0 / 2 / 0 |
| [Graphify](https://github.com/Graphify-Labs/graphify) 0.9.134 | did not finish | - | - | - / - s | 2.2 GiB | - | - | - |
| [scip-go](https://github.com/scip-code/scip-go) 0.2.10 | 198 MiB | 125,000 | 1,339,749 | 54 / 38 s | 1.9 GiB | 40 / 18 s | - | 327 / 22 / 319 |
| [Zoekt](https://github.com/sourcegraph/zoekt) 5405482efa | 289 MiB | 0 | 0 | 5 / 5 s | 0.7 GiB | 5 / 5 s | - | - |
| [universal-ctags](https://github.com/universal-ctags/ctags) 2026-12-26 nightly | 61 MiB | 471,250 | 0 | 3 / 6 s | 0.1 GiB | 3 / 3 s | - | - |

- LeanKG: load average 2 to 4 before each run, lower than on 2026-12-27 (8 to 11), so its wall times are not comparable with the others. `GOMAXPROCS` and `GOMEMLIMIT` were unset; with `GOMAXPROCS=4` the first index took 42.0 s of CPU, 27.1 s wall and up to 480 MiB. First index and edit are medians of three runs; peak memory of the first index was 424 to 454 MiB over six runs. Store growth is the change in the size of all store files after one edit: none. Callers are the rows of `leankg query <name> --action callers --compress --limit 100000`, the second name asked as `Server.Serve`; the counts are calling functions, tests included. Query wall is the median of 5 command starts.
- CodeGraph: 344 io.ReadAll and 346 strings.TrimSpace call sites are stored as unresolved; the std module of golang/go is an unusual layout and may be the reason.
- codebase-memory-mcp: 103 MiB of the store are vectors; 1,064 MiB in its fast mode without them; CPU and memory sampled from its daemon.
- GitNexus: the graph file alone is 666 MiB, the rest are parse caches; its text index needs a download and was not built.
- Graphify: stopped at the limit of 15 minutes, after more than 720 s of CPU.
- scip-go: counts references, not calling functions; one platform; every update is a full run.
- Zoekt: no relations; text hits for the three names: 367, 30, 414.
- universal-ctags: no relations; every update is a full run.

Store is every file a tool writes; for LeanKG that includes `portfolio.db` (0.9 MiB), which the figures of 2026-12-27 left out. The edit adds one function to `src/net/http/server.go`, commits it and updates the index.

## Store size after indexing, seven repositories

LeanKG only, first index with the default build at commit 0dcc465 on 2026-12-28, no embeddings (`--no-embed`), 10 cores, `GOMAXPROCS` and `GOMEMLIMIT` unset. Source is the bytes of the indexed files. Store is every file LeanKG wrote, `portfolio.db` (0.9 MiB) included. Times and peak memory are medians of three runs with a load average of 4 or less before each; sizes and counts were the same in every run. LeanKG figures are rounded up. "Before" is a build of 2026-12-27, before names, relations and texts were stored once. The run of 2026-12-27 (commit 89099a5) is in [store-sizes-2026-12-27.json](store-sizes-2026-12-27.json).

| Repository | Commit | Files | Source | Store before | Store | Store / source | Elements | Relations | CPU / wall | Peak memory |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| golang/go | 26b4433 | 10,389 | 71.7 MiB | 870 MiB | **117.0 MiB** | 1.64 | 237,873 | 650,694 | 51.2 / 28.1 s | 433 MiB |
| opencode | 508d36bd73 | 10,086 | 112.3 MiB | 674 MiB | **106.4 MiB** | 0.95 | 144,036 | 525,124 | 28.0 / 20.2 s | 177 MiB |
| vscode | 62f5d870 | 16,524 | 241.3 MiB | 626 MiB | **178.1 MiB** | 0.74 | 229,663 | 600,778 | 60.4 / 38.3 s | 389 MiB |
| novu (NestJS) | 01a73de | 11,005 | 49.4 MiB | 134 MiB | **44.5 MiB** | 0.90 | 44,481 | 90,936 | 17.3 / 10.4 s | 185 MiB |
| flutter | dda27c2a | 12,002 | 122.2 MiB | 1,391 MiB | **133.4 MiB** | 1.10 | 225,083 | 1,337,208 | 35.1 / 26.8 s | 170 MiB |
| Signal-Android | 860446e | 7,350 | 37.6 MiB | 342 MiB | **52.9 MiB** | 1.41 | 66,654 | 240,879 | 18.2 / 15.2 s | 113 MiB |
| WordPress-iOS | 393bb50 | 4,002 | 19.6 MiB | 158 MiB | **24.7 MiB** | 1.27 | 30,007 | 112,534 | 5.8 / 4.5 s | 95 MiB |

"Before" held fewer TypeScript relations (vscode 252,591, novu 37,763) and more wrong Go ones, so the two stores do not hold the same rows. Memory is above the limit of 256 MiB on golang/go and vscode.

With the tree-sitter tier (build tag `tstree`), which reads these languages with a grammar (more relations for Java, Kotlin, Swift and Objective-C, fewer for Dart). With the tier there are fewer relations than on 2026-12-27 (flutter 916,578, Signal-Android 444,122, WordPress-iOS 268,378): calls now come from the parse tree, and a name that is only written makes no edge to a function. Which of the dropped relations were wrong was not checked. Peak memory is higher than on 2026-12-27 on all three; flutter reached 259 MiB, above the limit, in one run under a load average of 5.7.

| Repository | Store | Store / source | Relations | CPU / wall | Peak memory |
| --- | --- | --- | --- | --- | --- |
| flutter | 112.2 MiB | 0.92 | 572,060 | 53.2 / 41.9 s | 254 MiB |
| Signal-Android | 65.1 MiB | 1.73 | 290,005 | 28.1 / 22.5 s | 160 MiB |
| WordPress-iOS | 30.7 MiB | 1.57 | 151,076 | 11.6 / 8.8 s | 128 MiB |

## Correctness of the call graph

Call pairs are calling function to called function, Go files without testdata and vendor. This was measured on an older LeanKG (`47cc1dd`) and is **not** the state of the table above.

| | LeanKG (old) | CodeGraph | GitNexus |
| --- | --- | --- | --- |
| Call pairs | 341,609 | 151,234 | 147,099 |
| Shared with LeanKG | - | 127,625 | 114,073 |
| Correct, estimated | 60-65% | **96%** | 87% |

60 pairs of each group, judged by reading the source:

| Pairs found by | Real | Possible through an interface | Other platform | Wrong target | Not a call |
| --- | --- | --- | --- | --- | --- |
| only CodeGraph, against LeanKG | 29 | 14 | 0 | 17 | 0 |
| only LeanKG, against CodeGraph | 25 | 2 | 18 | 13 | 2 |
| only GitNexus, against LeanKG | 18 | 8 | 0 | 8 | 26 |
| only LeanKG, against GitNexus | 24 | 0 | 18 | 16 | 2 |

LeanKG then stopped linking names across programs and builds (`de1ae44`). A different test, answers for 60 random functions against the Go type checker, went from 75.6% to 91.8% confirmed rows, and none of the confirmed callers was lost. It finds 422 of 500 direct callers and 5 of 28 through interfaces. The other tools have not been put through this test, so 91.8% must not be ranked against their 96% and 87%.

## Limits

- One repository; one run for each of the other tools, three for LeanKG. golang/go is unusual: it is its own standard library, has many files per platform, and each file in `test/` is a program. Other repositories may rank the tools differently.
- The tools ran without network access and with embeddings and language model features off.
- The load of the machine differed between runs, so compare CPU rather than wall time.
- Query time was measured for LeanKG only: 0.12 to 0.19 s for the three questions, process start included.
- Tokens and answers of an agent were not compared here; that is the [benchmark](README.md), which has not passed yet.
