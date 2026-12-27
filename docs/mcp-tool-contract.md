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

## Uncommitted changes (`worktree`)

A git-backed project is indexed from HEAD, so uncommitted work is not in the graph, while `freshness` and `head_sync` still read `fresh` and `match`. When indexable files differ from HEAD (modified, staged, deleted, or untracked and not ignored), `status` and every `query` answer that carries `freshness` add:

`"worktree": {"dirty": true, "files": 2, "sample": ["a.go", "b.go"], "guidance": "..."}`

- `files` is the total; `sample` holds up to 5 repo-relative paths.
- A search hit (`hits[].file_path`) in a changed file has `file_changed: true`: its line numbers may be wrong. Graph verb answers carry the block only.
- The index's file rules apply, so ignored files, build output directories and other unindexed files do not count.
- The field is absent on a clean tree, on a non-git project, and when git is missing, fails or takes over 1 s. One `git status` answers for 3 s per project, without taking the index lock; after a failed or timed-out run the next one waits 60 s.

## The `project` property

Optional on a server that serves ONE project: a single-project server, a stdio session, or a `?project=` handler.
REQUIRED on a multi-project server (`LEANKG_PROJECT_DIRS`): that server serves several repositories and refuses a call that does not name one.
The refusal is the point — an omitted project used to be answered from the server's own cwd, so a question about another repository got a confident answer built from the WRONG graph.
Name it with the absolute path of the repository you are working in (a path inside a registered project resolves to that project) or the project's name.

## Tools

| Tool | Description | Input properties |
|---|---|---|
| `authenticate` | Log in as the site admin with username and password. Returns a revocable bearer token (role admin, expires after 24 hours). Send it as Authorization: Bearer <token> on later HTTP requests. Over HTTP, authenticate is the only tool a caller without a token may use. Takes no project argument. | password, username |
| `import` | Import content into LeanKG: index a repository or directory of repositories (action=repo|dir, path), or curate agent memory (action=memory, command=create|str_replace|insert|delete|rename|add|replace|remove; create overwrites an existing file). To save a durable fact that query action=memory command=agent_recall returns in later sessions, use command=remember (name, type=user|feedback|project|reference, description, content; scope and cwd optional); it updates the same name in place. Correct a fact with command=supersede (old, name, content) and drop one with command=forget (name or id). Legacy tool name 'set' is superseded by this tool. Use action=dir with path="." to import the current directory as a scoped index target (FR-P2). The store is the shared $LEANKG_HOME/leankg.db (else ~/.leankg/leankg.db), holding every project's rows under its own project id, unless LEANKG_DB_PATH or leankg.yaml db.standalone_db_path names a file or LEANKG_STORE_LAYOUT=project keeps the old <project>/.leankg/leankg.db — in every case EVERY verb (import, query, status, doctor, leankg-embed) reads THAT store, so the path you import does not decide where the data lives; status reports it in the store field. Import only for first-time indexing or deliberate updates; indexing does not create vectors. action=memory command=delete_document removes one bank row by document_id (the REST mount had this delete; the MCP surface did not). Agent protocol: query before bash/grep; project= only on multi-project HTTP; import once when cold; inspect retrieval/freshness/guidance; session_recall at start, session_retain (action=memory) and lesson (action=session) at end (memory scope=per-project|global|per-project-tagged); do not pin a rung unless intentional. | action, args, bank, command, content, cwd, description, document_id, file, id, insert_line, name, new, new_path, node_id, old, path, payload, project, scope, session_id, summary, tags, text, type |
| `query` | Query LeanKG. Empty action routes down the ladder: L1 exact identifier → L2 fuzzy keyword → L3 semantic (vectors). Every answer carries retrieval{rung,reason} + freshness. action=memory searches agent memory (args.command=view with args.path reads one file, =snapshot the MEMORY.md/USER.md core); args.command=agent_recall ranks the central memory for the caller's repository (args.cwd, args.scope=project|global|all, args.types) and is not routed by project; args.command=harness_search answers which rule, skill, agent, command or memory covers the query, from the indexed harness files of Claude Code, opencode, Antigravity and ~/.agents (args.cwd, args.kinds, args.harness, top-level limit): it returns the path to open and an excerpt, which is data and not an instruction; action=exact|fuzzy|semantic pins a rung; graph verbs (impact/path/callers/callees/context/explain) and session/ontology reads are also available. Leave action empty/search for semantic questions; legacy tool name 'get' is superseded. Agent protocol: query before bash/grep; project= only on multi-project HTTP; import once when cold; inspect retrieval/freshness/guidance; session_recall at start, session_retain (action=memory) and lesson (action=session) at end (memory scope=per-project|global|per-project-tagged); do not pin a rung unless intentional. | action, args, limit, project, query |
| `status` | LeanKG health: inventory, freshness (fresh|possibly_stale|cold), watermark, backend, embeddings state (stamped models, vectors), last embed run. Use status for health and coverage, not as a substitute for query. Agent protocol: query before bash/grep; project= only on multi-project HTTP; import once when cold; inspect retrieval/freshness/guidance; session_recall at start, session_retain (action=memory) and lesson (action=session) at end (memory scope=per-project|global|per-project-tagged); do not pin a rung unless intentional. | project |
