<!-- GENERATED-BY: go test ./internal/mcp -run TestToolContractDoc -->
<!-- DO NOT EDIT BY HAND -->

# MCP Tool Contract

Generated from the live tool registry (`leankgmcp.New(...).registerTools`, via `ListTools`). **4 tools.**
To change the surface: edit the registry, run `go test ./internal/mcp -run TestToolContractDoc`, commit both.

## Stability tiers

- **stable** — input schema and output shape are contractual; breaking changes follow the deprecation policy below.
- **beta** — may change or be removed in any minor release; feedback welcome.
- New tools enter as **beta** and are promoted after one minor release without schema change.

## Deprecation policy

- Tool removal requires **2 minor releases** of deprecation notices (doc + tool description marked deprecated).
- A breaking input-schema change to a stable tool requires a **minor version bump treated as major-equivalent**, plus a release notice.
- Additive optional properties do not break the contract.

## Deprecation history

_None. The Go registry's tool count shrank from 76 Rust tools to 3, which is a rewrite, not a deprecation; authenticate is the one tool added since (3 to 4)._

## Input and output (`contract: 1`)

`status` and the `query` schema (`x-contract`) state the version.

- `query` takes the top-level keys `action`, `query`, `limit`, `format`, `args` and `project`; any other is refused and the error names the right place (`depth` is `args.depth`). `args.limit` is an alias of `limit`, `args.cmd` of `args.command`.
- Over MCP, search, callers, callees, implementers, impact and context answer one line per result, and path one line per call; `format: "json"` gives the full structure. REST, RPC and web answer JSON unless asked for `format: "compact"`, which is `{"text": ...}`.
- An `impact` row that starts with `:line` is in the file of the row before it; no relation means `calls`, no `dN` means depth 1. Other rows are whole.
- State line: `complete`, `cut`, `possible=N` or `not verified`; `index fresh`, `behind`, `dirty` or `unchecked, <why>` (`git status failed`, `git status took over 1 s`; never with `complete`). A search says nothing when it is whole and fresh. `possible=N near` with `X also in up to M other files, not read` means only the script files nearest the symbol were read ([how they are chosen](cli-reference.md#common-names-in-typescript-and-javascript)); `args.mode` `full` reads all.
- `entrypoints` answers one line per registered handler, compact over MCP ([entry points](cli-reference.md#entry-points)); its state line says `complete for known forms` at most.
- A search of several words leaves weak matches out and says `N weaker hits left out`; no option returns them (a one-word search keeps every match). The compact form of a search of 8 words or more with no `limit` is the exception: it lists up to 30 rows, weak matches too.
- A callers line is a call site. A callees line is where the callee is declared, and `@60,72` are the lines of the asked symbol that call it (JSON `sites`). A symbol that calls itself is no caller of itself: `also calls itself at line N`, in JSON `self_calls`.
- An unknown name is an answer, not an error: `not found`, up to 3 suggestions (JSON `did_you_mean`).
- Errors carry a code, the cause and a fix for that cause.

## Uncommitted changes (`worktree`)

A git-backed project is indexed from HEAD, so uncommitted work is not in the graph; `head_sync` still reads `match`. When indexable files differ from HEAD (modified, staged, deleted, or untracked and not ignored), `status` and every `query` answer that carries `freshness` add:

`"worktree": {"dirty": true, "files": 2, "sample": ["a.go", "b.go"], "guidance": "..."}`

- `files` is the total; `sample` holds up to 5 repo-relative paths.
- A search hit (`hits[].file_path`) in a changed file has `file_changed: true`: its line numbers may be wrong. Graph verb answers carry the block only.
- `freshness` reads `possibly_stale` instead of `fresh` on `status` whenever the field is present, and on a `query` answer only when the answer names a changed file (a path, qualified name or site). An edit to any other file leaves the answer `fresh`, even if a new result would come from it.
- The index's file rules apply, so ignored files, build output directories and other unindexed files do not count.
- The field is absent on a clean tree and on a non-git project. When git is missing, fails or takes over 1 s the tree is not known: an answer that would read `fresh` reads `possibly_stale` and adds `"index_unchecked": "git status failed"` (or `"git status took over 1 s"`); its state line says `not verified; index unchecked, <why>`. `behind` and `dirty` outrank it. One `git status` answers for 3 s per project, without taking the index lock; after a failed or timed-out run the next one waits 60 s.

## The `project` property

Optional on a server that serves ONE project: a single-project server, a stdio session, or a `?project=` handler.
REQUIRED on a multi-project server (`LEANKG_PROJECT_DIRS`): that server serves several repositories and refuses a call that does not name one.
The refusal is the point — an omitted project used to be answered from the server's own cwd, so a question about another repository got a confident answer built from the WRONG graph.
Name it with the absolute path of the repository you are working in (a path inside a registered project resolves to that project) or the project's name.

## Tools

| Tool | Description | Input properties |
|---|---|---|
| `authenticate` | Site-admin login; returns a 24h bearer token. | password, username |
| `import` | Index a repo or directory (action=repo|dir, path), docs, PRD, git history or ontology, or write agent memory (action=memory). To save a fact agent_recall returns later: command=remember; correct with supersede, drop with forget. create overwrites a file. Store: ~/.leankg/leankg.db, LEANKG_DB_PATH, db.standalone_db_path, <project>/.leankg/leankg.db (LEANKG_STORE_LAYOUT=project); status shows it. Query before grep. | action, args, bank, command, content, cwd, description, document_id, file, id, insert_line, name, new, new_path, node_id, old, path, payload, project, scope, session_id, summary, tags, text, type |
| `query` | Code search, graph and memory (agent_recall). Actions: empty=find by words, callers=who calls X, +args.depth:2=their callers, implementers=who implements X, callees=what X calls, impact=what breaks if X or a file changes, path=how A reaches B. A shown line needs no reopening, `complete` no check. In a parent folder, every repo below answers, by name. Query before grep. | action, args, format, limit, project, query |
| `status` | Index health: inventory, freshness, backend, embeddings, worktree. Query before grep. | project |
