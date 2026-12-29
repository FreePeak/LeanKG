# Telemetry and the dashboard

LeanKG can record how well it serves your coding agents and show the result in a local web dashboard (`leankg dashboard`). This page covers what is recorded, where it is stored, how to turn it on and off, and how to delete it. The design and work items are in [`plan-dashboard.md`](plan-dashboard.md) (DS-01..DS-27).

## Off by default

Nothing is recorded until you consent. With capture off:
- no file is created,
- no queue runs inside the server,
- no agent transcript is opened.

Consent is stored in `$LEANKG_HOME/telemetry.yaml`, and `$LEANKG_HOME` defaults to `~/.leankg`. You can give it in two ways:
- run `leankg telemetry enable`, which asks y/N on a terminal
- use the consent screen that `leankg dashboard` opens on first run

The environment variable `LEANKG_TELEMETRY=off|metadata` can lower the level for one process. It can never raise the level above what you granted.

Every process that records reads this file again on each call, so a change from the dashboard, the CLI or an editor applies to the next call, with no restart and no signal. A file that is missing, unreadable or damaged records nothing. A withdrawn transcript grant ends the reading of that client's transcripts at once.

## Levels

| Level | What each call records |
|---|---|
| `off` | nothing (default) |
| `metadata` | call metadata, listed below; no argument values and no response bodies |
| `bodies` | everything in `metadata`, plus the request arguments and response body, after redaction and capped at `max_body_bytes` (16 KiB) |

The text of a memory write (`remember`, `supersede` and the other
`import action=memory` commands) is masked at every level, whether the call
succeeded or not: only the labels that say which memory it was are kept.

`metadata` records these fields for each call:
- tool, action and command
- outcome label and reason
- error code
- retrieval rung, confidence and freshness
- hit count and the files the response named
- latency
- tokens before and after the budget, the baseline estimate and tokens saved
- client name and version, and client session id
- argument keys and a SHA-256 hash of the arguments
- the answer mark: what a callers, callees, impact, implementers, context, path or entrypoints answer says of its own completeness, as one word, `complete`, `partial` or `not_verified`, taken from the state the answer prints; empty when the answer claims nothing. An entry point list that says `complete for known forms` makes no claim about other forms, so its mark is empty. It holds no part of the question or the answer. An answer asked with `format=json` states no verdict of its own: its mark is `not_verified` when a field says that it was cut, stale or open (possible or unresolved sites, files not searched), else empty; it is never `complete`

Redaction runs before anything is queued. It masks:
- bearer tokens and JWTs
- `sk-`, `ghp_`, `github_pat_`, `AKIA` and `xox*` keys
- `password=`, `token=` and `secret=` values
- PEM private keys

It also rewrites paths under your home directory to `~`.

### How the client name and session id are decided

`client name` comes from, in order: the `X-LeanKG-Client` request header, the
`User-Agent` product token, or `unknown`. `client session id` comes from the
`X-LeanKG-Session` header (HTTP) or, for a stdio spawn, the agent's own session
variable in the **server's** environment: `CLAUDE_CODE_SESSION_ID`,
`PI_SESSION_ID`, `XDEV_SESSION_ID`, `OPENCODE_SESSION_ID`.

When neither is present the row is attributed by heuristic (client derived
from the transport, session derived from a hash of the prompt+turn) and the
dashboard labels it `correlation: heuristic` rather than `exact`. That label is
the honest signal: a heuristic row is a good guess, not an identity.

**Getting exact correlation for xdev** needs the agent side to export the
session id, which is a change in the xdev repository (`XDEV_SESSION_ID` in the
MCP child env, plus the `X-LeanKG-Session` header on HTTP). Until that lands,
a shared server sees this session's calls as `curl`/`python-urllib` with
`correlation: heuristic` — measured on this machine's own self-host, where a
session's tool calls arrived exactly that way. The ledger still records them;
they are simply not tied to a conversation.

## Transcript reading (separate grant)

To work out whether LeanKG's answer was actually used, the dashboard can read the calling agent's own session transcript. It finds:
- the prompt that led to the call
- the turns around it
- whether the agent then read the files LeanKG returned
- whether it fell back to grep instead

Transcript reading is a separate opt-in for each client, through `leankg telemetry enable --sessions claude-code,opencode` or the consent screen. It is read-only, runs in the dashboard process rather than during the tool call, and stores only a redacted, capped window around each LeanKG call.

| Client | Transcript location read |
|---|---|
| Claude Code | `~/.claude/projects/` (or `$CLAUDE_CONFIG_DIR`) |
| xdev | `~/.xdev/agent/sessions/` (or `$XDEV_AGENT_DIR`) |
| omp | `~/.omp/agent/sessions/` |
| pi | `~/.pi/agent/sessions/` (or `$PI_CODING_AGENT_DIR`) |
| opencode | `~/.local/share/opencode/opencode.db` (read-only) |
| Grok CLI | `~/.grok/sessions/` (experimental) |
| Codex CLI | `~/.codex/sessions/` (experimental) |
| Gemini CLI | `~/.gemini/tmp/` (experimental) |

## Where it is stored

Everything lives in one SQLite file, `$LEANKG_HOME/telemetry.db`.
- It is per user, not per project, because one agent session can span projects.
- Every LeanKG server process on the machine writes to it: the stdio servers each agent starts, and `serve`.
- Writes are batched in the background. A full queue drops events rather than slowing a tool call, and the dashboard shows the drop count.
- Nothing is sent off the machine. The dashboard binds to `127.0.0.1`, and remote access needs both `--allow-remote` and `--token`.

## Commands

```bash
leankg telemetry status [--json]                 # level, grants, paths, ledger size
leankg telemetry enable [--bodies] [--sessions claude-code,pi|all] [--yes]
leankg telemetry disable                         # capture off, transcript reading off
leankg telemetry purge [--before 30d | --all]    # delete recorded data
leankg telemetry link [--older-than 2m]          # link calls to transcripts once
leankg telemetry accounts [--forget <path>]      # stores with accounts that close the dashboard
leankg telemetry import-ab <dir>                 # load controlled A/B benchmark results

leankg dashboard                                 # web UI on 127.0.0.1:9701, opens the browser
leankg dashboard --no-open --addr 127.0.0.1:9800
leankg dashboard --format text|json              # the previous text/JSON usage tables
```

**Index runs.** A dashboard on this computer can update, rebuild and add projects. A run it starts ignores the store settings in the repository's `leankg.yaml` and runs nothing the repository names. For a folder of several repositories, "Add project" lists them and indexes the ticked ones, each as its own project; one indexed before is updated, not added again.

- A reverse proxy that rewrites `Host` to a loopback name and sets no `X-Forwarded-For` or `Forwarded` header passes for a local browser, so put a proxy only in front of `--allow-remote --token`; that dashboard starts no index runs.
- A repository that an earlier version indexed into its own `.leankg` folder has to be indexed once more: the shared store does not read that file.

Records older than `retention_days` (default 30) are swept daily.
A purge keeps the list of stores with accounts on; see [the usage ledger is one per home](cli-reference.md).

## How to read the numbers

**Measured** means taken straight from the call, or from the controlled A/B benchmark:
- outcomes, latency, tokens delivered
- the controlled A/B results

**Estimate** means a counterfactual. The badge shows its method:
- tokens saved: whole-file tokens of the files a hit named, minus what LeanKG returned (`file_read`), or a lines-of-code rule when a file is unreadable (`sloc`)
- the observational with/without comparison of task segments, which is confounded and not causal

A look-up's verdict comes from what it recorded when it ran and from a repeated search after it, nothing else.

- **Failed**: it was refused, timed out, errored, ran on no index or found nothing.
- **Partial**: the mark is `partial` or `not_verified`, or the answer was cut, listed unresolved call sites or files it did not search, was stale or degraded, or the same thing was searched again.
- **Answered in full**: the mark is `complete` and nothing above holds, for any language: the engine says `complete` only of what it checked. A row from before the mark but with a recorded body is full when it is a callers, callees or impact answer over Go files.
- **Cannot be judged**: the row could never have been full, so it is outside the judged total (`judgement` in `GET /overview`). `before_mark`: recorded before the answer mark, without a body to read. `no_claim`: the answer makes no such claim: a search, a `format=json` answer with nothing open, a list that is complete for known forms. Each day look-up carries `judged`, so the overview tiles, chart and table add up to the headline; their failures stay on the failures page.

`GET /overview` and `GET /sessions` take `kind=agents`, `scripts` or `all` (the default). The overview, sessions and failures pages have a switch for it: they show agents first, keep the choice in the URL and say how many look-ups it hides.

The same rules read a compact answer, the default of the MCP `query` tool: its rows and state line (`cut`, `possible=N`, `not verified`, `index behind` or `dirty`, `not found`) are read by one reader, `internal/telemetry/metrics/compactanswer.go`. A list of candidates for an ambiguous name counts as **Partial**. The plain-search comparison shows the tokens recorded for the answer the agent received; only a call with no recorded count is estimated from a new answer in the same form.

The comparison with a plain text search is shown on the look-up's page only: it is not saved and changes no statistic. It is bounded: the first 12 words of a long question, the first 1 MiB of each file, at most 5 seconds, and one comparison at a time (others are told to try again).

**Proxy** means inferred from the transcript:
- used-hit precision
- fallback to grep or read after a LeanKG answer
- re-query
- memory reuse

## Client identity

The dashboard groups calls into agent sessions.
- **stdio:** the server reads the agent's session id from its environment (`CLAUDE_CODE_SESSION_ID`, `PI_SESSION_ID`, `XDEV_SESSION_ID`, `OPENCODE_SESSION_ID`). That lets a call be matched exactly to its transcript.
- **HTTP:** clients can send the `X-LeanKG-Client`, `X-LeanKG-Session` and `X-LeanKG-Cwd` headers. Without them, the server works out the client from `User-Agent` and matches calls to transcripts by working directory, time and arguments, and the dashboard labels those matches heuristic.
