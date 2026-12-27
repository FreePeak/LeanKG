# One source for rules, skills and setup

A git repository of files is the source of the rules, skills and setup of every
coding harness on a machine. LeanKG checks and distributes it; its database
never holds the only copy. The index of what the harnesses hold is a separate
thing: [Harness index](harness-index.md).

## Commands

```bash
leankg harness status [--source DIR]... [--harness H] [--manifest FILE] [--json]
leankg harness apply  [--source DIR]... [--harness H] [--manifest FILE] [--yes] [--adopt PATH]...
leankg harness undo
```

- `--source` is a repository with a `harness.yaml` (default: the current
  directory). Repeat it, team first: with the same kind and name in two sources
  the first wins and it is reported, unless the later entry says
  `override: true`. Nothing is ever written into a source.
- `status` writes nothing. Exit 0 in sync, 1 drift, 2 error.
- `apply` without `--yes` prints the plan and writes nothing. With `--yes` it
  creates missing targets and updates stale ones. An `edited`, `foreign` or
  not-LeanKG broken target stays until `--adopt PATH` names it; its content is
  backed up first. One failing target does not stop the others. Exit 0 when
  everything is in sync afterwards, 1 when something is left, 2 on an error.
- `undo` puts back what the last apply that changed something replaced: bytes,
  mode and link target. A target changed since then is left as it is (exit 1).
  A second `undo` reverses the apply before.
- `--manifest` previews a manifest that is not committed yet, with paths still
  relative to `--source`. `apply --yes` refuses it.

## Manifest

```yaml
version: 1
entries:
  - {kind: instruction, from: rules/AGENTS.md, to: [opencode, antigravity]}
  - {kind: rule, from: rules/db.md, to: [claude-code, opencode, antigravity]}
  - {kind: skill, from: skills/release, to: [claude-code, shared]}
  - {kind: agent, from: agents/reviewer.md, to: [claude-code], mode: copy}
  - {kind: mcp, name: docs, command: [docs-server, --stdio], env: [DOCS_TOKEN], to: [claude-code, opencode]}
  - {kind: mcp, name: hub, url: "https://SERVICE_DNS_PLACEHOLDER/mcp", token_env: HUB_TOKEN, to: [opencode]}
```

`from` is a relative path inside the repository (a markdown file, or a folder
with a `SKILL.md`); `..`, absolute paths and links that leave the repository are
refused. Where a file goes comes from the table in
`internal/harnessdocs/sources.go`, never from the manifest. `env` and
`token_env` are environment variable names; a literal secret is refused.
Nothing in a manifest is executed.

| Mode | What the harness gets |
|---|---|
| `link` (default) | a symlink to the source |
| `copy` | the file, with a marker naming the source and the hash of the content |
| `render` | the marked file in the harness's format; the default for Antigravity rules (`trigger: always_on`) |

A harness without a rules folder (opencode) gets its rules in one file with its
instruction, rendered. A skill is a folder and takes `link` only. A harness
without a place for a kind reads `unsupported`.

## States

| State | Meaning |
|---|---|
| `ok` | in sync, including a folder that is itself a link to the source |
| `missing` | nothing there |
| `stale` | what LeanKG wrote is behind the source |
| `edited` | changed by hand since it was applied |
| `foreign` | a file or link LeanKG did not make, also a real file where a link is expected |
| `broken link` | the link leads nowhere; ones the manifest does not name are reported and left |
| `refused` | the path leads out of the harness folders or into the source |
| `unsupported` | the harness has no place for this kind |
| `error` | the path could not be read |

## MCP, hooks and state

MCP entries are written with the writers of `leankg connect`, for claude-code
(`~/.claude.json`) and opencode. A config file is opened only when the manifest
has an entry for that harness, and only names and hashes of entries are kept.
An entry of the same name that LeanKG did not write is never replaced. As with
`connect`, `CLAUDE_CONFIG_DIR` does not move `~/.claude.json`.

Hooks and harness settings are managed by the source repository's own
installer. Records, journals and backups are in
`$LEANKG_HOME/harness-source` (default `~/.leankg/harness-source`).
