# Benchmark

One benchmark measures LeanKG. It replaces every earlier one. Unit, integration and golden tests are not part of it.

Size, speed and call graph beside other code graphs are measured apart: [code-graphs.md](code-graphs.md).

## Repositories

Only large open source repositories: golang/go and opencode, each a fresh public clone at a commit pinned for the round and recorded in every result row. Agent instruction files inside them are removed for both arms and install scripts do not run.

## Levels

Easy, medium and hard. The level is set from the verified answer before the first run and is not changed afterwards. Results are reported per level, never only as one average.

## Arms

- `without`: the agent alone, searching with rg.
- `with`: the same agent, model and prompt, with LeanKG.

## Rules

The criteria, level rules, pass rule, statistics and leak rules are in [docs/improvement-loop.md](../docs/improvement-loop.md).

Questions and answers are kept outside this repository, so that the models under test and the developers of LeanKG do not see them. Do not commit them, or result files that quote them.

Before a run, and on every result file after it:

```bash
LEAKCHECK_DENY_FILE=/path/outside/the/repository/deny.txt \
  python3 -I benchmark/leakcheck.py <prompts or results>
```

The deny file holds one private term per line (names, companies). A hit (exit 1) stops the round. Known false hits go in [leakcheck-allow.txt](leakcheck-allow.txt) with a reason.

## Import results into the dashboard

No runner is in the repository yet. Results from any runner load with:

```bash
leankg telemetry import-ab <dir>
```

It reads every `.json` and `.jsonl` file under `<dir>` and recognises these records:

| Record | Fields |
| --- | --- |
| Trial (one per question, arm and run) | `task`, `arm`, `trial`, `level`, `tokens`, `mcp_tool_count`, `mcp_attached`, `judged`, `judge_score`, `pins` {`corpus_sha`, `tool_shas`, `prompt_version`, `prompt_sha256`} |
| Run row (one per repository, arm and run) | `repo`, `arm`, `level`, `run_idx`, `repo_sha`, `prompt_sha256`, `valid`, `invalid_reason`, `input_tokens`, `output_tokens`, `num_turns`, `duration_s`, `total_cost_usd`, `tool_calls`, `file_reads` |
| Score of a run row | `repo`, `arm`, `run_idx`, `judge_model`, `score` |
| Pass rule result | `group`, `level`, `token_change_pct`, `target_pct`, `score`, `score_target`, `met` |

A trial counts only with complete pins, and a `without` trial that saw MCP tools does not count. The dashboard shows the comparison only when every task has at least 3 valid runs in each arm. How the dashboard reads these is described in [docs/telemetry.md](../docs/telemetry.md).
