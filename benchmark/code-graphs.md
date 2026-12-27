# Code graphs compared, 2026-12-27

Measured by the LeanKG project, so read it as such. The figures are also in [code-graphs-2026-12-27.json](code-graphs-2026-12-27.json).

## Size, index and update

golang/go at go1.26.11 (commit 26b4433, 72 MB of source), 10 cores, 16 GiB, macOS on Apple silicon. Callers found: `io.ReadAll` / `(*Server).Serve` / `strings.TrimSpace`.

| Tool | Store | Definitions | Relations | First index, CPU / wall | Peak memory | One edited file, CPU / wall | Store growth | Callers found |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **LeanKG** (development, commit 8e470fb) | 150.6 MiB | 237,874 | 611,257 | 56.7 / 54.6 s | 0.52 GiB | 1.45 / 1.24 s | 0.1 MiB | 310 / 21 / 270 |
| [CodeGraph](https://github.com/colbymchenry/codegraph) 1.6.7 | 606 MiB | 226,000 | 686,537 | 176 / 58 s | 3.7 GiB | 16 / 14 s | 1.8 MiB | 0 / 20 / 1 |
| [codebase-memory-mcp](https://github.com/DeusData/codebase-memory-mcp) 0.13.0 | 1,267 MiB | 165,000 | 1,294,808 | 106 / 26 s | 1.8 GiB | 104 / 31 s | 1 MiB | 310 / 20 / 257 |
| [GitNexus](https://github.com/abhigyanpatwari/GitNexus) 1.6.12 | 1,903 MiB | 237,000 | 767,591 | 856 / 378 s | 5.6 GiB | 272 / 185 s | 556 MiB | 0 / 2 / 0 |
| [Graphify](https://github.com/Graphify-Labs/graphify) 0.9.134 | did not finish | - | - | - / - s | 2.2 GiB | - | - | - |
| [scip-go](https://github.com/scip-code/scip-go) 0.2.10 | 198 MiB | 125,000 | 1,339,749 | 54 / 38 s | 1.9 GiB | 40 / 18 s | - | 327 / 22 / 319 |
| [Zoekt](https://github.com/sourcegraph/zoekt) 5405482efa | 289 MiB | 0 | 0 | 5 / 5 s | 0.7 GiB | 5 / 5 s | - | - |
| [universal-ctags](https://github.com/universal-ctags/ctags) 2026-12-26 nightly | 61 MiB | 471,250 | 0 | 3 / 6 s | 0.1 GiB | 3 / 3 s | - | - |

- LeanKG: load average 8 to 11 during the run; query wall is the median of 5 command starts.
- CodeGraph: 344 io.ReadAll and 346 strings.TrimSpace call sites are stored as unresolved; the std module of golang/go is an unusual layout and may be the reason.
- codebase-memory-mcp: 103 MiB of the store are vectors; 1,064 MiB in its fast mode without them; CPU and memory sampled from its daemon.
- GitNexus: the graph file alone is 666 MiB, the rest are parse caches; its text index needs a download and was not built.
- Graphify: stopped at the limit of 15 minutes, after more than 720 s of CPU.
- scip-go: counts references, not calling functions; one platform; every update is a full run.
- Zoekt: no relations; text hits for the three names: 367, 30, 414.
- universal-ctags: no relations; every update is a full run.

Store is every file a tool writes. The edit adds one function to `src/net/http/server.go`, commits it and updates the index.

## Store size after indexing, seven repositories

LeanKG only, first index with the default build at `89099a5`, no embeddings. Source is the bytes of the indexed files. "Before" is a build of the same day, before names, relations and texts were stored once. Figures: [store-sizes-2026-12-27.json](store-sizes-2026-12-27.json).

| Repository | Commit | Files | Source | Store before | Store | Store / source | Elements | Relations | CPU | Peak memory |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| golang/go | 26b4433 | 10,389 | 71.7 MiB | 870 MiB | **150.6 MiB** | 2.1 | 237,873 | 611,256 | 62.2 s | 517 MiB |
| opencode | 508d36bd73 | 10,086 | 112.3 MiB | 674 MiB | **120.4 MiB** | 1.07 | 144,036 | 525,106 | 50.8 s | 283 MiB |
| vscode | 62f5d870 | 16,524 | 241.3 MiB | 626 MiB | **192.4 MiB** | 0.8 | 229,663 | 599,867 | 94.5 s | 440 MiB |
| novu (NestJS) | 01a73de | 11,005 | 49.4 MiB | 134 MiB | **45.5 MiB** | 0.92 | 44,481 | 90,875 | 33.1 s | 216 MiB |
| flutter | dda27c2a | 12,002 | 122.2 MiB | 1,391 MiB | **174.9 MiB** | 1.43 | 225,083 | 1,337,208 | 63.9 s | 183 MiB |
| Signal-Android | 860446e | 7,350 | 37.6 MiB | 342 MiB | **57.6 MiB** | 1.53 | 66,654 | 240,879 | 33.9 s | 108 MiB |
| WordPress-iOS | 393bb50 | 4,002 | 19.6 MiB | 158 MiB | **25.9 MiB** | 1.32 | 30,007 | 112,534 | 13.0 s | 91 MiB |

"Before" held fewer TypeScript relations (vscode 252,591, novu 37,763) and more wrong Go ones, so the two stores do not hold the same rows. Memory is above the limit of 256 MiB on golang/go, vscode and opencode.

With the tree-sitter tier (build tag `tstree`), which reads these languages with a grammar (more relations for Java, Kotlin, Swift and Objective-C, fewer for Dart):

| Repository | Store | Store / source | Relations | CPU | Peak memory |
| --- | --- | --- | --- | --- | --- |
| flutter | 139.3 MiB | 1.14 | 916,578 | 119.5 s | 249 MiB |
| Signal-Android | 75.6 MiB | 2.01 | 444,122 | 58.8 s | 137 MiB |
| WordPress-iOS | 36.4 MiB | 1.86 | 268,378 | 27.2 s | 107 MiB |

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

- One run a tool and one repository. golang/go is unusual: it is its own standard library, has many files per platform, and each file in `test/` is a program. Other repositories may rank the tools differently.
- The tools ran without network access and with embeddings and language model features off.
- The load of the machine differed between runs, so compare CPU rather than wall time.
- Query time was measured for LeanKG only: 0.16 to 0.27 s for the three questions, process start included.
- Tokens and answers of an agent were not compared here; that is the [benchmark](README.md), which has not passed yet.
