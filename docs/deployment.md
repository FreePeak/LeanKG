# Deployment and security

LeanKG is self-hosted software. This document covers the deployment models,
the security model, scale-out, operations and the limits a buyer or operator
should know before adopting it. Setup steps are in
[Getting started](getting-started.md); every command is in the
[CLI reference](cli-reference.md).

## Deployment models

| Model | What it is | Notes |
| --- | --- | --- |
| Developer or CI | The `leankg` binary with a SQLite store per repository | No database server, no Docker |
| Shared team server | `leankg serve --http`, `--rest`, `--rpc` behind bearer tokens | Non-loopback binds need a token; terminate TLS in front |
| Reader instance | The same server with `--read-only` | Mutations return `LEANKG_ERROR_READ_ONLY` |
| Multi-project server | One process, `LEANKG_PROJECT_DIRS` registering several repositories | Requests select a project; selection is fail-closed |
| Shared database | PostgreSQL with pgvector (`LEANKG_DB_ENGINE=postgres`, `LEANKG_PG_URL`) | Opt-in; the default flow never touches PostgreSQL |
| Container | [`Dockerfile`](../Dockerfile) builds a read-only demo image | Not a production deployment template |
| Hosted or managed | Not provided by this repository | |

## Security and access control

| Capability | How it works | Evidence |
| --- | --- | --- |
| Role model | Viewer (read), Contributor (writes such as import and memory writes), Admin (management actions); an org role can only lower a token's role | [`internal/auth/auth.go`](../internal/auth/auth.go) |
| Role floors per route | Every route on a gated listener declares its role at registration: `auth.Require(role, h)` or `auth.Public(h)` | [`internal/auth/route.go`](../internal/auth/route.go), [`internal/rest/rest.go`](../internal/rest/rest.go) |
| Bearer tokens | Opaque `lkg_...` secrets sent as `Authorization: Bearer`; optional expiry; revocable; a token minted by a token keeps its scope, expires with it and dies when it is revoked | [`internal/auth/tokens.go`](../internal/auth/tokens.go) |
| Project grants | `project:<name>` scopes limit a token to named projects; a withheld or unknown project gets the same refusal | [`AGENTS.md`](../AGENTS.md#auth-and-the-http-gate) |
| Admin bootstrap | `leankg auth admin init` creates one site-admin account with a generated password; only the PBKDF2 hash is stored, credentials go to a 0600 env file that git does not track | [`cmd/leankg/auth.go`](../cmd/leankg/auth.go) |
| Accounts and project claims | With the gate on, only a server admin (no org or project scope) may register an account or claim a project | [`internal/auth/http.go`](../internal/auth/http.go) |
| Browser guard | Refuses cross-origin state-changing requests and non-protocol browser bodies; while the gate is off, a loopback connection also needs a `localhost` or loopback `Host`, so a proxy or container using another name needs a token | [`internal/httpx/browser.go`](../internal/httpx/browser.go) |
| Request body limit | A body has 30 seconds to arrive; the bearer gate lifts the limit for an accepted caller (MCP bodies keep it) | [`internal/httpx/deadline.go`](../internal/httpx/deadline.go) |
| Password storage | PBKDF2-HMAC-SHA256 at 600,000 iterations (standard library) | [`internal/auth/accounts.go`](../internal/auth/accounts.go) |
| Login throttling | After 5 consecutive failures for a username, `authenticate` locks that username for 60 seconds | [`internal/auth/login_throttle.go`](../internal/auth/login_throttle.go) |
| Exposure guard | A non-loopback `--http`, `--rest` or `--rpc` bind exits unless a bearer token is configured | [`cmd/leankg/main.go`](../cmd/leankg/main.go), [`internal/servebind`](../internal/servebind) |
| Secret files | No surface reads or imports a file that may hold secrets, also through a symlink or any spelling the filesystem treats as the same name, and also as a copy of one (`~`, `.bak`, `.old`, `.orig`, `.save`, `.swp`, numbered): `.env*` and `*.env` (the `.env.example`, `.sample`, `.template` and `.dist` templates stay readable), key and certificate files, credential files (`.netrc`, `.npmrc`, `.git-credentials`, `.mcp.json`, `secrets.*` and `credentials.*` data files, including `secrets.<word>.yaml`, `.yml`, `.json` and `.toml`, except where the word is `example`, `sample`, `template`, `dist`, `schema` or `scan`), `.git/`, `.ssh/` and similar, and `.leankg/` except `ontology/` and `memory/`. Other dot files stay readable | [`internal/index/secretfile.go`](../internal/index/secretfile.go) |
| File reads and project grants | A caller limited to some projects reads files only below the project it is served; the `LEANKG_PROJECT_DIRS` sibling lookup of `/api/file` is for unlimited callers | [`internal/web/api_file.go`](../internal/web/api_file.go) |
| Shared memory | Under `--memory-global` a caller limited to some projects reaches only the bank named for the project it is served; other banks, the shared bank, and the memory files and search are refused | [`internal/core/memorybanks.go`](../internal/core/memorybanks.go) |
| Read-only serving | `serve --read-only` opens the store read-only and skips migrations | [`cmd/leankg/main.go`](../cmd/leankg/main.go), [`internal/errs`](../internal/errs) |
| Secret redaction | A shared redaction helper scrubs secrets from stored memory and session-link text | [`internal/telemetry`](../internal/telemetry) |

stdio is not gated. It is a local subprocess started by the user and runs as
Admin.

## Scale and multi-repo

| Capability | How it works |
| --- | --- |
| Multi-project server | `LEANKG_PROJECT_DIRS` registers repositories; requests select one with `?project=<dir or name>` or the MCP `project` argument |
| Fail-closed selection | On a multi-project server the `project` argument is required; the server refuses to guess |
| Lazy stores | A project's store opens on first use, not at boot |
| Shared database | PostgreSQL with pgvector, schema per project, per-model HNSW index |
| Shared SQLite (default) | `$LEANKG_HOME/leankg.db` with WAL, partitioned by `project_id`; no server process. `LEANKG_STORE_LAYOUT=project` restores per-repository `.leankg/leankg.db` |

## Keeping a hub current

A hub is a shared server that answers for several repositories. `leankg push`
sends a repository's graph to it:

```bash
leankg index .
leankg push --remote 'https://leankg.example.com?project=my-repo' --token "$LEANKG_PUSH_TOKEN"
```

- The token needs the Contributor role. `?project=` picks a registered project
  on the hub and follows the same project grant as every other request.
- The graph travels in requests under the 1 MiB body cap, and only the files the
  hub does not already hold are sent. A single row larger than a request is
  named in the output and the push exits 1.
- A symbol or file deleted locally is removed on the hub after every batch has
  arrived. A push that stops halfway removes nothing; run it again.
- A push writes and removes only rows of its own source. Rows the hub indexed
  itself, or holds from another source, are left as they are and counted as not
  written; removal also spares rows from a newer push.
- A source is named by `--name`, `federation.name` in `leankg.yaml` or the
  directory name. It is bound to the repository and to the account or token that
  wrote it first, so two repositories called `app` need two names
  ([push and pull](cli-reference.md#push-and-pull)).
- A push of an empty or half-indexed store is refused; `--allow-empty` removes
  every row of the source on purpose.
- A hosted server's routed projects, and any `serve --read-only` server, refuse
  a push.
- An older server takes the whole graph in batches and cannot remove anything;
  the client says so. An older client against a newer server still works for a
  graph under 1 MiB and is otherwise told to upgrade.

## Updating a hub from git (webhook)

The other direction needs no client at all: the hub keeps its own checkout of a
repository, and a push to the git host tells it to update that checkout and
reindex.

```text
POST /api/v1/webhook/git?project=<name>     on the --rest listener
```

Set the secret in the server's environment and restart. Without it the route
answers 404.

```bash
export LEANKG_WEBHOOK_SECRET="$(openssl rand -hex 32)"
leankg serve --rest 127.0.0.1:8080
```

`<name>` is the directory name of a registered project. Put the listener behind
your TLS proxy and point the git host at it:

- **GitHub**: repository Settings, Webhooks, Add webhook. Payload URL
  `https://leankg.example.com/api/v1/webhook/git?project=my-repo`, content type
  `application/json`, Secret set to the value of `LEANKG_WEBHOOK_SECRET`, event
  "Just the push event".
- **GitLab**: project Settings, Webhooks. URL as above, Secret token set to the
  same value, trigger "Push events".

What a signal does:

1. Answers `202` at once. One run per project at a time; signals that arrive
   during a run add one more run.
2. Runs `git fetch`, then takes the index lock and fast-forwards the checkout's
   current branch to its upstream. Git runs no hook, fsmonitor program,
   submodule or filter driver of the checkout's own configuration (global filter
   drivers, `core.sshCommand` and credential helpers are the operator's and
   stay). A dirty tree (untracked files aside), a
   detached HEAD or a diverged branch changes nothing.
3. Runs `leankg index <checkout>` as a child process.
4. Logs one line with the project, the commit, and `ok` or the reason it failed:
   `webhook: project "my-repo" ok at commit "..."`.

Security: the route is outside the bearer gate because a git host cannot send a
bearer token. It authenticates with GitHub's `X-Hub-Signature-256` HMAC over the
raw body or GitLab's `X-Gitlab-Token`, both compared in constant time, and reads
nothing else from the payload: no URL, ref, path or command. One secret covers
every registered project, and whoever holds it can only ask for this update. The
body is limited to 5 MiB.

**Repository content runs nothing.** Anyone who can push to the tracked branch
writes the checkout's `leankg.yaml`, so no language server it names
(`lsp.servers.*.command`, and the default servers it would switch on) is started
by the child index, nor by any index inside a process that has
`LEANKG_WEBHOOK_SECRET`, `LEANKG_SETUP` or `LEANKG_NO_REPO_EXEC` set; the log
says so. The child also gets a reduced environment: `LEANKG_*` settings without
the webhook secret, tokens and admin credentials, database variables only for
PostgreSQL, model keys only for the embed provider (and `LEANKG_LLM_*` with
`LEANKG_SUMMARIZE_AFTER_INDEX`). Set `LEANKG_NO_REPO_EXEC=1` on every other
process that indexes this checkout and takes no requests: a `leankg writer` and
a cron job.

A server that serves several projects (`LEANKG_PROJECT_DIRS`, `--hosted`,
registered projects) runs no repository tool either, with or without those
settings. This covers queries as well as indexing: `query` with `action=lsp` is
refused, and `action=pattern` answers with keyword search and says why instead of
running `ast-grep`. A single-project `serve` and local CLI runs keep both.

Under the same three settings, and for every project of such a server whether or
not a webhook is on, the repository also does not choose where the store is: `db.standalone_db_path` and `db.url` in `leankg.yaml` are not used (set
`LEANKG_DB_PATH` for one hub-wide file, `LEANKG_PG_URL` for PostgreSQL), and a
`project.project_path` or `project.root` that leads outside the project is ignored, so a push cannot make one project
answer with another project's rows. The process that ignores a value logs it
once per project, without the value.

Nor does such a process write through a link out of the checkout: when `.leankg`,
or a file the index writes there, resolves outside it, the index refuses with a
message that names the path, and a shared server refuses to open the project.
The webhook then stops updating that checkout until someone removes the link
there. A `leankg.yaml` or `.leankg/leankg.yaml` that leads out of the checkout is
neither read nor rewritten. A local run follows its user's own `.leankg` link.

The memory layer follows the same rule for its folder: under those settings, and
on a server of several projects, a `.leankg` or `.leankg/memory` link that leads
outside the project keeps the memory tree closed, while a local run follows its
user's own. A file or folder inside the tree that leads out of the tree is
neither read nor written, on any run. Your own `~/.leankg/memory` (and
`$LEANKG_HOME/memory`) may be a link. A server that ran an earlier version on a
checkout with such links should delete that tree's `index.db`, which is rebuilt
from the files.

**A server others can reach trusts no repository setting.** `leankg serve` needs
no marker for this: it applies when the auth gate is on (an env token, a token or
a site admin exists, also one created while it runs) and when any listener is
beyond loopback, with one project or many. Such a server starts no language
server from `leankg.yaml` and refuses repository links that lead out of the
project; the start log says which state applies.
CLI commands, `serve --stdio`, and an open server on loopback with one
project trust the repository as before. To get that trust back on a server,
for example when only you can push to the checkout, set `LEANKG_TRUST_REPO=1`;
it is ignored when `LEANKG_WEBHOOK_SECRET` is set, and it overrides neither
`LEANKG_NO_REPO_EXEC`, `LEANKG_SETUP` nor the several-projects rule.

**A listening server takes no store and no root from the repository.** `leankg
serve` (not `--stdio`) refuses to start, on loopback and with no accounts too,
when a `leankg.yaml` of the repository sets `db.standalone_db_path` (`db.url`
with the PostgreSQL engine), when `.leankg/leankg.yaml` sets a
`project.project_path` or `project.root` that leads out of the repository, or
when git tracks the store file, its write-ahead log or a link on the way to it.
It refuses rather than ignores, because the store it would fall back to may have
no accounts. Decide with `--db`, `LEANKG_DB_PATH` or `LEANKG_PG_URL` (the root:
`--project` or `LEANKG_DB_PATH`), or remove the setting. `leankg setup` writes a
`project_path` of the project itself, which starts; a checkout copied or linked
elsewhere whose config still names the old folder does not. A push that adds
such a setting therefore stops the next restart until one of those is done.

The hub's checkout needs its own read access to the remote (deploy key or
credential helper; git never prompts). Keep it clean: if a tracked
`leankg.yaml` has a `project:` block without `project_path`, the first index
adds that line, so commit it upstream.

On a hosted server the serving process still opens routed stores read-only: the
child `leankg index` is the writer, the same command a worker runs, under the
same index lock. `leankg writer` takes that lock too
([one index run per store](cli-reference.md#one-index-run-per-store)), so a
writer loop on the same checkout waits for the run instead of overlapping it.

**Index lock.** The writer lock of a project is `<project>/.leankg/index.lock` plus
`<LeanKG home>/locks/<hash of the resolved project path>.lock`. A process that cannot
write the project (another user, a sandbox, a read-only mount) takes only the second
one and still indexes into its store. Processes with the same LeanKG home, and so the
same shared store, always exclude each other. Processes with different homes exclude
each other only when both can write `index.lock`; for a PostgreSQL store shared by
such users, do not let a process that cannot write the project index it.

**Cron fallback**, for a git host that cannot reach the hub, or to catch a
missed delivery:

```cron
*/10 * * * * cd /srv/repos/my-repo && git pull --ff-only --quiet && LEANKG_NO_REPO_EXEC=1 leankg index . >> /var/log/leankg-index.log 2>&1
```

## Operations

| Capability | How it works |
| --- | --- |
| Single binary | CGO-free build (`CGO_ENABLED=0`); builds `leankg` and `leankg-embed` |
| Container image | Three-stage build, unprivileged user (uid 10001), `HEALTHCHECK` on `/health` |
| Health endpoint | `GET /health`, registered as a public route with no role floor |
| Diagnostics | `leankg doctor` (`--deep`, `--format text\|json`) and `leankg status` |
| Self-update | `leankg update [--check]` follows published GitHub releases |
| Telemetry | Capture is off by default and needs explicit consent in `telemetry.yaml` |
| Embedding providers | `local` (llama.cpp sidecar, default), `openai`, `deterministic` (tests). Every writer is model-stamp guarded |

### Backups and maintenance

- The SQLite store is a single directory (`.leankg/`); back it up with
  `sqlite3 .backup` or a filesystem snapshot while the writer is stopped.
- Run `leankg gc` to drop abandoned embedding collections and
  `leankg vacuum` to reclaim space.
- Upgrading to the hub-auth rules: tokens, self-registered accounts and resource
  claims made before this version stay valid. Review them (`leankg auth token
  list`), revoke what you did not intend (`leankg auth token revoke --token-id
  ID`), and on a hosted hub drop a wrong claim with `DELETE /api/v1/projects`.
  Stop every server of the old version before you start the new one: an old
  server can hold the index lock, and a server can exit during a mixed start.
- After an upgrade, `leankg doctor` is the first check; `leankg status`
  reports freshness and embedding state.

### Runbook: restarting a server safely

A restart can leave a duplicate process behind, and the duplicate can be the
one answering. Find listeners, not process names:

```bash
lsof -nP -iTCP:9699 -sTCP:LISTEN
lsof -nP -iTCP:9700 -sTCP:LISTEN
```

Every line must be the same pid, and that pid must be the one your supervisor
reports. Kill by the listener's pid, confirm the port is free, then start.

## Governance and traceability

| Capability | How it works |
| --- | --- |
| Incidents and ownership | `leankg incident`, `leankg team-map`, `leankg note`; queryable with `query --action incidents` and `service_context` |
| Environment governance | `leankg env-conflicts --service NAME`; `--env` on notes and service context |
| Requirement traceability | `leankg prd` ingests a PRD; `leankg prd-trace <FEATURE_ID>` traces a requirement to code |
| Ontology | Concept and workflow catalog in [`ontology/`](../ontology); match API at `POST /api/v1/ontology/match` |
| Self-description | The MCP surface, ladder and storage are described as an importable ontology |

## Current limits

These are the gaps a buyer is likely to ask about. None is claimed as
implemented.

- **No SSO.** There is no OIDC, SAML or SCIM integration. Users are local
  accounts with bearer tokens.
- **No TLS in the server.** Listeners do not terminate TLS. Put them behind a
  TLS-terminating reverse proxy.
- **Audit ledger is not wired.** The store has a hash-chained audit ledger, and
  `leankg audit export` and `leankg audit verify` read and check it, but the
  runtime does not append events yet (`AppendAudit` is called only from tests).
- **No encryption at rest by LeanKG.** Use disk or database encryption.
- **No SIEM export, no compliance attestations.** No SOC 2, ISO 27001 or GDPR
  claim is made.
- **No hosted service.** This repository ships software only.
- **stdio is not gated.** The stdio transport runs as Admin.
- **`--ui` exposes a data API.** Bind it to loopback or front it with a proxy.
  The public demo serves it `--read-only` against a disposable baked graph.

Technical limits of the indexer and graph (call resolution, heuristic guards,
repository scope) are in [Architecture § Known limits](architecture.md#known-limits).

## Who can read dashboard usage data

Usage data holds prompts and code. With the auth gate on, every
`/api/dashboard/v1/` route needs an admin token with no org scope and no
`project:` scope. With the gate off, those routes are served on a loopback bind
only; a public `serve --ui` bind answers 403 for them.
