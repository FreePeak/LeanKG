<p align="center">
  <img src="assets/icon.svg" alt="LeanKG" width="112" height="112">
</p>

<h1 align="center">LeanKG</h1>

<p align="center">
  <strong>Ask who calls, uses or depends on a symbol, and get an answer that says whether it is complete and how fresh the index is.</strong><br>
  A self-hosted code knowledge graph for AI coding agents, for engineering organizations whose agents must answer from the real codebase under their own access rules.
</p>

<p align="center">
  Agents stop grepping blind. They ask a structured question, get a traceable
  answer from the real repository, under your access rules.
</p>

<p align="center">
  <a href="#what-is-new"><strong>What is new</strong></a>
  &nbsp;&middot;&nbsp;
  <a href="docs/getting-started.md"><strong>Get started</strong></a>
  &nbsp;&middot;&nbsp;
  <a href="docs/architecture.md"><strong>Architecture</strong></a>
  &nbsp;&middot;&nbsp;
  <a href="docs/cli-reference.md"><strong>CLI</strong></a>
  &nbsp;&middot;&nbsp;
  <a href="https://leankg.onrender.com"><strong>Live demo</strong></a>
</p>

<p align="center">
  <a href="https://github.com/FreePeak/LeanKG/releases/latest"><img src="https://img.shields.io/github/v/release/FreePeak/LeanKG?label=release&logo=github" alt="Latest release"></a>
  <a href="https://pkg.go.dev/github.com/FreePeak/LeanKG"><img src="https://img.shields.io/badge/pkg.go.dev-LeanKG-00ADD8?logo=go&logoColor=white" alt="Go module reference"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License: Apache 2.0"></a>
  <img src="https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.25+">
  <img src="https://img.shields.io/badge/SQLite-default-003B57?logo=sqlite&logoColor=white" alt="SQLite default">
  <img src="https://img.shields.io/badge/CGO-free_binary-2E7D32" alt="CGO-free binary">
</p>

<p align="center">
  <img src="assets/banner.svg" alt="LeanKG" width="100%">
</p>

---

## What is new

An answer now says in its last line whether it is whole, and one question can
cover every repository below a folder.

### Index from the dashboard

```bash
leankg dashboard    # http://127.0.0.1:9701
```

Choose **Add project**, open a folder and index it. A parent folder of several
repositories works too: pick the repositories to index. Only indexed
repositories are listed. The project choice also offers the parent folder, as in
`open-source (2)`, and shows its repositories together.

### Ask about several repositories

```bash
leankg index --repos work/open-source   # each repository as its own project
cd work/open-source                     # start the agent or leankg query here
leankg query Price --action callers --depth 2
```

```text
== shop
shop/store/store.go:10 Checkout calls d1 | o.Total = Price(3)
shop/store/store.go:14 Handle calls d2 via Checkout | Checkout(o)
-- callers of store/store.go::Price (depth 2): 2, complete; ...
== webapp
webapp/src/pay.ts:8 total calls d1 | export function total(): number { return Price(2); }
-- callers of src/pay.ts::Price (depth 2): 1, complete; ...
-- 2 repositories below: complete
```

The answer comes from every indexed repository below the folder and names it in
each row. The folder itself is not indexed. Relations between repositories are
not followed. [Details](docs/cli-reference.md#core-workflow).

### Read the last line

`complete` is a promise: every indexed file that names the symbol was checked.

| Last line says | Meaning | What to do |
| --- | --- | --- |
| `complete` | Nothing cut, no open use, index current | No further search |
| `possible=N` | N places may use the symbol and could not be proven | Check the `path:line possible` lines |
| `not verified` | LeanKG cannot tell that the answer is whole | Search before you rely on it |
| `cut to N` | Rows were left out | Raise `--limit` as the line says |

Unresolved call sites are checked for Go, TypeScript and JavaScript. Answers
about other code say `not verified`. See
[Relation queries](docs/cli-reference.md#relation-queries).

### New questions

```bash
# Uses of a Go struct field (reflection, whole-value copy and comparison are not covered)
leankg query Order.Total --action callers --compress
# Two levels of callers in one answer
leankg query Price --action callers --depth 2 --compress
# Subclasses of a TypeScript class
leankg query Payment --action implementers --compress
```

### Upgrading

An index built by another LeanKG version answers
`not verified; index built by another LeanKG version` until it is rebuilt:

```bash
leankg index .        # one repository
leankg index --all    # every registered project that has an index
```

### Measured against plain search

A/B round 10 (168 runs, commit 52e57a55 = v0.45.1, 2026-12-31): an agent with
LeanKG against the same agent with plain `rg`, on two repositories not used
before. The goal, set beforehand, was -20% tokens on relation questions with no
loss of correctness, and at most +5% on the others. It was **met**, the second
time in a row (round 9: -36.4% and -13.0%).

| Questions | Tokens (95% interval) | Correctness, LeanKG / `rg` |
| --- | --- | --- |
| Relations (20) | -30.6% (-40.7 to -19.1) | 1.000 / 0.993 |
| Other (8) | -28.6% (-63.6 to +9.5) | equal |
| All | -29.5% (-49.9 to -11.0) | 1.000 / 0.995 |

LeanKG pays off for questions about relations: who calls, what is called, what
implements, what breaks. To find or explain one function, no reliable saving is
shown: the interval includes zero, one question makes most of the figure (-3.7%
without it), and the Go repository alone cost +12.2%.

Details: [item 37 of the improvement loop](docs/improvement-loop.md#queue) and
the [benchmark rules](benchmark/README.md).

## The problem

An agent starts each session knowing nothing about a repository, so it searches
and reads again and again: that costs tokens, and no answer can be traced.

## What LeanKG is

LeanKG indexes a repository into a graph of code elements and relationships,
then answers agent questions from that graph. It is one CGO-free binary with
an embedded store, and it can serve one developer or a team behind HTTP.

| What it gives an agent | How |
| --- | --- |
| A targeted answer instead of a file scan | Callers, callees, impact, paths, context and compressed reads from one graph |
| A traceable answer | A JSON answer reports the retrieval rung, the reason and index freshness; a compact answer ends with its state |
| Team knowledge in the same place | Memory, incidents, ownership, environments and requirements share the store |
| One server for many clients | MCP over stdio and HTTP, REST, ConnectRPC, CLI and a web UI over one engine |
| Access rules at the door | Viewer, Contributor and Admin roles per route, bearer tokens, project grants |

## Why LeanKG

- **Provenance.** A JSON `query` answer names the retrieval rung it came from (`retrieval.rung`, `retrieval.reason`) and how fresh the index is: `freshness` (`cold`, `fresh` or `possibly_stale`), `indexed_at`, and `head_sync` on a git-indexed store. A consumer can tell an exact match from a fallback and a current index from a stale one. The ontology, session, prd, incidents, env_conflicts, service_context, compress and languages actions carry no retrieval, and a portfolio fan-out has none at the top level (each child answer has its own); see [the tool contract](docs/mcp-tool-contract.md).
- **Per-project access.** A bearer token can be limited to named projects with `project:<name>` scopes, and the grant is checked on MCP, REST, auto-config, the dashboard API and project switcher, and portfolio reads. RPC has no grant check of its own: a token that does not cover the default project is refused there. A restricted token lists and revokes only its own token, and cannot create orgs or claim resources. Every query answer's `access` block states the role and project the caller was served as. Viewer, Contributor and Admin roles are declared per HTTP route, and a non-loopback bind is refused without a token.
- **Several repositories, one server.** `LEANKG_PROJECT_DIRS` registers several repositories in one process. Each request selects its project, and a portfolio query skips the projects the caller cannot see.
- **Deployment control.** One CGO-free binary and a container image. SQLite needs no database server. PostgreSQL with pgvector is the opt-in for shared, server-scale deployments.
- **Lower agent cost.** Agents ask for a targeted subgraph (callers, dependents, impact, tests, docs) instead of running grep-and-read loops over whole files. See [the measured result](#measured-against-plain-search).

## How it works

### From repository to answer

```mermaid
flowchart LR
    Repo["Repository<br/>HEAD commit or working tree"] --> Indexer["Indexer<br/>regex · tree-sitter · ast-grep"]
    Indexer --> Graph[("Element graph<br/>files · symbols · edges")]
    Indexer --> FTS[("Keyword index<br/>FTS5 / full-text")]
    Graph --> Embed["Embedding pipeline<br/>local · OpenAI-compatible"]
    Embed --> Vectors[("Vectors<br/>model-stamped")]
    Graph --> Engine["Query engine<br/>retrieval ladder · graph traversal"]
    FTS --> Engine
    Vectors --> Engine
    Engine --> Doors["MCP · REST · ConnectRPC · CLI · Web UI"]
    Doors --> Agent["AI coding agent"]
```

Indexing extracts elements (files, functions, types, modules) and their
relationships (`contains`, `calls`, `imports`, `references`). In a git
repository the HEAD commit is the source of truth, so uncommitted and ignored
files do not leak into the graph. Embeddings are off unless asked for
(`--embed`, or a provider in `LEANKG_EMBED_*`); they are incremental, and every vector
writer is model-stamp guarded: changing the model fails loudly instead of
mixing vector spaces.

A query stops at the first retrieval rung that can answer: exact identifier,
then keyword, then semantic. MCP, REST, ConnectRPC, CLI and the web UI share
one engine. On a multi-project server the `project` argument is required.

Read the detailed component map, indexer tiers and trust boundaries in
[Architecture](docs/architecture.md), and the request and data flows in
[Flow diagrams](docs/architecture-flow.md).

## Compared with other code graphs (2026-12-27)

Measured by us on golang/go (72 MB of source). The other tools: one run each on 2026-12-27, not measured again. LeanKG: development version at commit 0dcc465, 2026-12-28, median of three runs, under a lower machine load, so compare CPU rather than wall time. Callers found: `io.ReadAll` / `(*Server).Serve` / `strings.TrimSpace`.

| Tool | Store | First index, CPU / wall | Peak memory | One edited file, CPU / wall | Callers found |
| --- | --- | --- | --- | --- | --- |
| **LeanKG** | 117.0 MiB | 51.2 / 28.1 s | 0.43 GiB | 1.18 / 0.74 s | 312 / 21 / 271 |
| [CodeGraph](https://github.com/colbymchenry/codegraph) 1.6.7 | 606 MiB | 176 / 58 s | 3.7 GiB | 16 / 14 s | 0 / 20 / 1 |
| [codebase-memory-mcp](https://github.com/DeusData/codebase-memory-mcp) 0.13.0 | 1,267 MiB | 106 / 26 s | 1.8 GiB | 104 / 31 s | 310 / 20 / 257 |
| [GitNexus](https://github.com/abhigyanpatwari/GitNexus) 1.6.12 | 1,903 MiB (graph file 666) | 856 / 378 s | 5.6 GiB | 272 / 185 s | 0 / 2 / 0 |
| [Graphify](https://github.com/Graphify-Labs/graphify) 0.9.134 | did not finish | - / - s | 2.2 GiB | - | - |

- **Smaller and cheaper to keep fresh:** less than a fifth of the next smallest store in this table, and about 1.2 s of CPU for an edited file.
- **Not the fastest first index:** codebase-memory-mcp took 26 s of wall time against 28.1 s, with about twice the CPU.
- **Correctness:** CodeGraph finds fewer callers, but an estimated 96% of its call pairs are right. LeanKG's answers are 91.8% confirmed by the Go type checker in a different test, and it finds 422 of 500 direct callers.

Store size of LeanKG after a first index, without embeddings, at commit 0dcc465 (2026-12-28). "Store before" is a build of 2026-12-27, before names, relations and texts were stored once.

| Repository | Languages | Source | Store before | Store after indexing | Store / source |
| --- | --- | --- | --- | --- | --- |
| golang/go | Go | 72 MiB | 870 MiB | **117 MiB** | 1.7 |
| opencode | TypeScript, Rust | 112 MiB | 674 MiB | **107 MiB** | 1.0 |
| vscode | TypeScript | 241 MiB | 626 MiB | **179 MiB** | 0.8 |
| novu (NestJS) | TypeScript | 49 MiB | 134 MiB | **45 MiB** | 0.9 |
| flutter | Dart | 122 MiB | 1,391 MiB | **134 MiB** | 1.1 |
| Signal-Android | Java, Kotlin | 38 MiB | 342 MiB | **53 MiB** | 1.5 |
| WordPress-iOS | Swift, Objective-C | 20 MiB | 158 MiB | **25 MiB** | 1.3 |

Method, all figures and limits: [benchmark/code-graphs.md](benchmark/code-graphs.md).

## Comparison with context-mode (2026-11-24)

Source: the public README of [context-mode](https://github.com/mksglu/context-mode), read as of 2026-11-24. This is not a code audit of context-mode. "Not documented" means that README is silent on the point.

| Capability | LeanKG | context-mode |
| ---------- | ------ | ------------ |
| Provenance per answer | Every answer carries `access`. Index-backed answers carry `retrieval{rung,reason}`, naming the rung (L0-L3, ast-grep, lsp, graph, memory, git) | Search hits show the source file and heading |
| Per-answer freshness | `freshness` (`cold`, `fresh`, `possibly_stale`), `indexed_at` and `head_sync` (`match`, `stale`) on index-backed answers; the key is omitted from an answer when the head state is unknown, and `status` reports `unknown` | Not documented for indexed content |
| Role/ACL on reads | Viewer, Contributor and Admin roles per route; `project:<name>` grants enforced on the routed surfaces; RPC has no grant check of its own and refuses a token that lacks the default project | Not documented. The README mentions a PreToolUse deny list, not read roles |
| Multi-project from one server | `LEANKG_PROJECT_DIRS` serves several repositories from one process; each request selects one | One `context.db` per project under `~/.context-mode`; serving several projects from one server is not documented |
| Measured answer quality | Call graph on golang/go: [figures](benchmark/code-graphs.md). The agent [benchmark](benchmark/README.md) has not passed yet | Not documented. It reports bytes-based reduction (`ctx_bytes` against `raw_bytes`) |

## Get started

```bash
# 1. Install the CLI and server
go install github.com/FreePeak/LeanKG/cmd/leankg@latest

# 2. Index the repository (writes the shared ~/.leankg/leankg.db)
cd your-project
leankg index .

# 3. Wire an AI client, then restart it
leankg install --target claude-code
```

Serve one graph to many clients instead:

```bash
leankg serve --http 127.0.0.1:9699 --rest 127.0.0.1:8080 --memory
leankg install --target claude-code --http --url http://127.0.0.1:9699/mcp
```

Requirements: macOS or Linux. Go 1.25+ is needed only to build from source.
No Docker and no PostgreSQL are needed for the default SQLite store.

Continue with [Getting started](docs/getting-started.md) for prebuilt
archives, client wiring, semantic search, verification and troubleshooting.

## Documentation

| Document | Contents |
| --- | --- |
| [Getting started](docs/getting-started.md) | Install, first index, client wiring, semantic search, troubleshooting |
| [Architecture](docs/architecture.md) | Components, indexing tiers, retrieval ladder, trust boundaries, limits |
| [Flow diagrams](docs/architecture-flow.md) | Component, data, request and storage diagrams |
| [CLI reference](docs/cli-reference.md) | Commands, query actions, authentication, environment variables |
| [Central agent memory](docs/central-agent-memory.md) | Cross-repository Claude Code memory: sync, session hook, recall, rollback |
| [Deployment and security](docs/deployment.md) | Deployment models, security model, scale-out, operations, enterprise limits |
| [Performance](docs/performance.md) | Measured figures and how to read them |
| [Languages](docs/languages.md) | The 40 profiles and extraction tiers |
| [Embeddings](docs/embedding.md) | Providers, EmbeddingGemma 2, bulk embedding, model stamps |
| [MCP tool contract](docs/mcp-tool-contract.md) | Tools, arguments, stability tiers and deprecation policy |
| [Multi-project scoping](docs/mcp-multi-project-scoping.md) | How project selection and grants resolve |
| [Telemetry](docs/telemetry.md) | Consent-gated capture and transcript linking |
| [PRD](docs/prd.md) | Product requirements — the single source of truth |
| [Task tracker](docs/prd-task-tracker.md) | Done, in progress, to do |
| [AGENTS.md](AGENTS.md) | Agent context, build and test commands, auth runbook |
| [Changelog](CHANGELOG.md) | Release history |

## Project status

LeanKG is in active development on the self-host dogfood loop: this repository
is served by its own HTTP server, indexed, embedded and memorized, and used to
build LeanKG itself before scaling to nested-repo parents. See the
[PRD](docs/prd.md) and [task tracker](docs/prd-task-tracker.md).

Known gaps are documented rather than omitted:

- [Enterprise limits](docs/deployment.md#current-limits) — no SSO, no TLS
  termination, audit append not wired, no application-level encryption.
- [Indexer limits](docs/architecture.md#known-limits) — call edges resolve by
  name within a directory; repository scope is the unit.
- [Language limits](docs/languages.md#limits) — language servers are an
  optional query-time tier, not an indexing requirement.

## Contributing

1. Fork, then work on a feature branch; a git worktree is preferred.
2. Update the docs when behavior changes: [PRD](docs/prd.md) and
   [task tracker](docs/prd-task-tracker.md).
3. Run `make go-build`, `make go-test` and `make go-vet`. Storage-layer
   changes also need `make dual-engine`.
4. Open a pull request with a summary and a test plan. `main` is protected.

See [CONTRIBUTING.md](CONTRIBUTING.md) and
[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## Security

Report vulnerabilities according to [SECURITY.md](SECURITY.md). Do not open a
public issue for a security problem.

## License

[Apache License 2.0](LICENSE)
