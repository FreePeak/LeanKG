# Storybook integration: `query --action findings`

`leankg query --action findings` reads the git diff `base..head`, finds the indexed code elements that changed, and prints review points as JSON. The [storybook](https://github.com/stainii/stijnhooft-skills/tree/main/skills/storybook) agent skill reads that JSON from `leankg.findings.json` in its book folder and places each finding on the HTML page that shows its code.

## Prerequisites

- The `leankg` binary on `PATH` (`make go-build` writes `bin/leankg`).
- The repository is indexed at the commit under review. `leankg status --project <repo>` reports `head_sync`; when it is not `match`, run `leankg index <repo>`.
- The storybook skill is installed for the agent.

## Run order

The agent runs the skill's steps in order. LeanKG's command goes between `scan.py` and `build.py`:

```bash
cd <repo>
python3 gather.py .claude/storybooks/<name> --base <sha>   # or --ticket, or --against <branch>
# the agent writes book.json
python3 scan.py .claude/storybooks/<name>
leankg query --action findings --base <base sha from facts.json> --project <repo> > .claude/storybooks/<name>/leankg.findings.json
python3 build.py .claude/storybooks/<name>
```

The skill's files disagree on the folder: `SKILL.md` says `.claude/storybooks/<name>/`, `FINDINGS.md` says `.claude/session-guides/<name>/`. Write `leankg.findings.json` into whichever folder is passed to `build.py`.

## Arguments

| Flag | Default | Meaning |
|---|---|---|
| `--base <ref>` | required | Git ref the diff starts from. Without it the command writes `{"error": ...}` to stderr, exits 1 and prints nothing to stdout. |
| `--head <ref>` | `HEAD` | Git ref the diff ends at. It must be the commit the index mirrors, which is HEAD after `leankg index`; leave it unset. |
| `--depth N` | `2` | Depth of the impact walk. |
| `--limit N` | `50` | Maximum number of findings. |
| `--project <repo>` | current directory | Absolute path of the repository. |

## Finding kinds

| Kind | Raised when | Sev |
|---|---|---|
| `impact` | A changed element has transitive dependents. | `low` for 1-9 dependents, `med` for 10 or more |
| `untested` | A changed function or method has no direct caller in a test file. Worded "assumed", because regex-tier TS/JS call edges are name matches. | `med`, or `high` at 10 or more dependents |
| `tested` | A test file calls the changed element. | `ok` |
| `cochange` | Top 3 source-file partners per changed file, 3 or more shared commits: a file outside the diff that changed with a changed file. | `low` |

## Output

Top-level keys the skill reads: `tool`, `ran`, `commit`, `checked`, `findings`. Each finding has `id`, `where` (`path:line` or `path:from-to`), `claim`, `proof`, `sev` (`high|med|low|ok`) and `ask` (starts with "Your decision:"). LeanKG also adds retrieval, freshness and guidance keys, which the skill ignores. `findings` is `[]` when empty, never `null`.

```json
{
  "tool": "leankg",
  "ran": "2026-11-29T10:00:00Z",
  "commit": "<sha>",
  "checked": "kinds: impact, untested, tested, cochange; skipped 1 dirty file(s) with uncommitted changes; not checked: entry points, env conflicts, calls the graph does not resolve; co-change checked from imported git history",
  "findings": [
    {
      "id": "untested-internal-billing-service-go-charge",
      "where": "internal/billing/service.go:42-58",
      "claim": "`internal/billing/service.go::Charge` has no direct caller in a test file, assumed untested.",
      "proof": "no test caller in the graph; settle with `leankg query --action callers internal/billing/service.go::Charge`",
      "sev": "med",
      "ask": "Your decision: add a test for `internal/billing/service.go::Charge` before merge, or accept the gap?"
    }
  ]
}
```

## Limits

- The index reads committed HEAD blobs. Uncommitted edits are not in the graph.
- Dirty files (changed files with uncommitted edits) are skipped and counted in `checked`.
- When the index mirrors a commit other than `head`, the answer is `findings: []` with a `guidance` key. Leave `--head` unset. If HEAD moved since the last index, run `leankg index <repo>` and then the command again.
- No entry-point detection. The skill's journey pages still use `callers` and `path`.
- TS/JS extraction is thin: functions and classes only, no imports or JSX. Go and Java give the best results.
- Env-conflict findings are not emitted.
- `cochange` reports top 3 source-file partners per changed file, 3 or more shared commits, and needs imported git history; `checked` says when it is absent.

## Companion skill

Copy this into your own skills directory (for example `.claude/skills/storybook-leankg/SKILL.md`). It tells the agent where the LeanKG step goes.

```markdown
---
name: storybook-leankg
description: Adds LeanKG review points to a storybook book between scan and build. Use when building a storybook for a code change in a repository with a LeanKG index.
---

# Storybook: LeanKG findings

Run these steps between `scan.py` and `build.py` of the storybook skill.

1. Read `base` from `facts.json` in the book folder.
2. Check freshness with `leankg status --project <repo>`. If `head_sync` is not `match`, run `leankg index <repo>` and wait for it to finish.
3. Write the findings file into the same folder that `build.py` gets:
   `leankg query --action findings --base <base> --project <repo> > <book>/leankg.findings.json`
4. If the command exits 1 with an `{"error": ...}` on stderr, or the output has a `guidance` key, stop and report the message. Do not write findings by hand.
5. Continue with `python3 build.py <book>`.
```

## Contract

The findings format is owned upstream by the storybook skill (its `FINDINGS.md`). LeanKG pins the field contract with `TestFindingsContract` in `internal/core/findings_test.go`. A change to the keys or the `sev` vocabulary fails that test.
