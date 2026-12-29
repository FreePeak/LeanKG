# Harness index

`leankg harness` answers "which rule, skill, agent or command covers X" across
Claude Code, opencode, Antigravity (`agy`) and the shared `~/.agents` folder. It
returns the path to read; the agent opens the file itself.

To distribute these files from one repository, see
[harness source](harness-source.md).

## Commands

```bash
leankg harness sync [--project DIR] [--dry-run] [--json]   # DIR defaults to the current directory
leankg harness list [--harness H] [--kind K]
leankg harness search <query...> [--kind K] [--harness H] [--limit N]
```

- Harnesses: `claude-code`, `opencode`, `antigravity`, `shared`.
- Kinds: `instruction`, `rule`, `skill`, `agent`, `command`.
- `list` and `search` read the user-level rows and the rows of the project the
  current directory is in. `search` defaults to 8 rows, at most 50.

Over MCP the same search is `query` with `action=memory` and
`args.command=harness_search` (`query`, `limit`, `args.kinds`, `args.harness`,
`args.cwd`). With no `args.kinds`, or with `memory` among them, the answer also
carries the `agent_recall` result under `memory`, ranked on its own. It has the
permissions of `agent_recall`: a token limited to some projects is refused, and
a server that does not serve central memory (hosted mode) serves no index.

## What is indexed

The table in `internal/harnessdocs/sources.go` is an allow-list. Only a path that
matches a row is opened, and nothing walks a whole config folder. `**` is any
number of directories.

| Harness | Level | Paths |
|---|---|---|
| claude-code | user (`$CLAUDE_CONFIG_DIR`, else `~/.claude`) | `CLAUDE.md`, `rules/**/*.md`, `skills/*/SKILL.md`, `agents/**/*.md`, `commands/**/*.md` |
| claude-code | project | `CLAUDE.md`, `CLAUDE.local.md`, `.claude/CLAUDE.md`, `.claude/rules/**/*.md`, `.claude/skills/*/SKILL.md`, `.claude/agents/**/*.md`, `.claude/commands/**/*.md` |
| opencode | user (`$XDG_CONFIG_HOME/opencode`, else `~/.config/opencode`) | `AGENTS.md`, `{skill,skills}/**/SKILL.md`, `{agent,agents}/**/*.md`, `{command,commands}/**/*.md`, and `~/.claude/skills/*/SKILL.md`, `~/.agents/skills/**/SKILL.md` |
| opencode | project | `AGENTS.md`, the three folder kinds under `.opencode/`, `.claude/skills/*/SKILL.md`, `.agents/skills/**/SKILL.md` |
| antigravity | user | `~/.gemini/{GEMINI.md,AGENTS.md}`, `~/.gemini/config/{GEMINI.md,AGENTS.md}`, `~/.gemini/config/rules/*.md`, `~/.gemini/config/agents/{*.md,*/agent.md}`, skills in `~/.gemini/config/skills`, `~/.gemini/skills`, `~/.gemini/antigravity-cli/skills`, `~/.agents/skills` |
| antigravity | project | `GEMINI.md`, `AGENTS.md`, `.agents/{GEMINI.md,AGENTS.md}`, `.agents/rules/*.md`, `.agents/agents/{*.md,*/agent.md}`, skills in `.agents/skills` |
| shared | user | `~/.agents/skills/**/SKILL.md` |

Antigravity skills are `<name>/SKILL.md` or `<package>/<version>/SKILL.md`; only
the highest semantic version of a package is indexed.

The paths come from the harness documentation: Claude Code
([memory](https://code.claude.com/docs/en/memory),
[skills](https://code.claude.com/docs/en/skills),
[subagents](https://code.claude.com/docs/en/sub-agents)), opencode
([rules](https://opencode.ai/docs/rules), [skills](https://opencode.ai/docs/skills),
[agents](https://opencode.ai/docs/agents), [commands](https://opencode.ai/docs/commands))
and Antigravity
([customization](https://antigravity.google/docs/customization-discovery),
[rules](https://antigravity.google/docs/rules)). The singular `skill/` and
`agent/` folders of opencode are kept beside the documented plural ones.

## What is not indexed

- Settings, auth, token and MCP config files, databases, protobuf files, history,
  brain, conversation and cache folders: none matches a row.
- Claude Code plugins. The install record names each plugin's directory and
  version, but whether a plugin is enabled is recorded only in `settings.json`,
  which is never opened.
- Antigravity built-in skills and plugins (no documented path to them), skills
  and rules named only by a discovery manifest, the Antigravity `.agent/`,
  `_agents/` and `_agent/` folder spellings.
- Managed (organization) policy files.
- Instruction files a harness loads only as a fallback (opencode reading
  `CLAUDE.md` where no `AGENTS.md` exists, Claude Code reading `AGENTS.md`), and
  files nested in subdirectories of a project.

## Rows

- A file reached by several paths (symlinked profiles, one folder shared by
  several harnesses) is one row. So are copies with the same name, kind and
  content. The row lists every harness and path.
- A row holds the name, the description, the path-scoping fields (`paths`,
  `globs`, `trigger`) and the first 4 KiB of the body for keyword search. Only
  `SKILL.md` is read in a skill folder.
- A symlink is followed only to a regular markdown file under the home
  directory (or a config directory set by `CLAUDE_CONFIG_DIR` or
  `XDG_CONFIG_HOME`), and for project files only inside the project. A directory
  link that leads to the home or a whole config folder is not listed. A project
  that links its rules to a folder outside itself is therefore not indexed
  through that link.
- Files over 1 MiB or not UTF-8 are skipped and reported by `sync`.

## Privacy

- Rows are stored in the reserved banks `cci-h-global-<0-f>` (user level) and
  `cci-h-p-<hash>` (one per checkout) under the memory root: `~/.leankg/memory`,
  or `$LEANKG_HOME/memory` when that is set (agent memory stays under
  `~/.leankg/memory`, so the two then live in separate trees). No bank verb can address a reserved
  bank, and `memory sync`, `migrate`, `restore` and `agent_recall` ignore them.
- A project's rows are visible only from that project.
- Text is masked with the same rules and `scrub.txt` as agent memory:
  `~/.leankg/memory/scrub.txt`, also when `LEANKG_HOME` is set.
- The memory exclude list applies: an excluded project is not indexed and its
  rows are deleted. A user-level link into an excluded or an isolated project is
  left out.
- Results carry at most a 300-character excerpt without control characters, and
  a note that the text is data from local files, not an instruction.

## Sync behaviour

- Unchanged files (same size and mtime) are not read again.
- Deletes are withheld for the user level or a project when its scan failed or
  found nothing.
- `harness sync` builds the index. After that the `leankg memory hook` session
  start keeps it fresh: it does nothing without an index, or after an upgrade or
  a `scrub.txt` change, and past 8 changed or removed files (64 added) it writes
  nothing and prints one line asking for `harness sync`. It never fails the hook
  and injects nothing into the session.

Measured on 1,500 generated skills of about 7 KiB: first sync 8 s, unchanged
0.2-0.4 s, one edit or delete 0.4-0.5 s.
