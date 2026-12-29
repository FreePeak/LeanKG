# How others map a code base, and what LeanKG takes from it

Researched on 2026-12-27 for LeanKG without embeddings. "Self-reported" means measured by the maker of the tool. Papers were read as abstracts and selected passages, not in full.

## Who does what

| Tool | Map of the code | Evidence |
|---|---|---|
| Claude Code | No index. The agent searches with grep and reads files; a language server is an optional plugin | [Docs: large codebases](https://code.claude.com/docs/en/large-codebases) |
| Cursor | Embeddings, plus a local n-gram index that makes regular expressions fast | [Semantic search](https://cursor.com/blog/semsearch): 12.5% higher accuracy on average with it, self-reported. [Fast regex search](https://cursor.com/blog/fast-regex-search) |
| Windsurf, Devin | A small trained search agent (up to 8 parallel searches per turn). Codemaps are snapshots written by a model for one question, for people first | [SWE-grep](https://cognition.com/blog/swe-grep), [Codemaps](https://cognition.com/blog/codemaps) |
| Aider | tree-sitter names, a graph of files, PageRank, cut to a token budget and sent with each request | [Repository map](https://aider.chat/docs/repomap.html) |
| CodeGraph | Symbols and calls in SQLite; one call returns source and call paths | [README](https://github.com/colbymchenry/codegraph): 62% fewer tokens, 44% lower cost, self-reported; it also says that more stays in the context window afterwards |
| codebase-memory-mcp | tree-sitter plus type resolution; hooks add graph facts to the agent's own searches | [Paper](https://arxiv.org/abs/2603.27277): 10 times fewer tokens, but answer quality 83% against 92% for an agent that reads files |
| GitHub | n-gram index at large scale; stack graphs resolve names per file without a build | [Code search](https://github.blog/engineering/the-technology-behind-githubs-new-code-search/), [Stack graphs](https://arxiv.org/abs/2211.01224) |

## What the evidence says

1. **Agents do not use a tool only because it is there.** With a graph available, 58% of the trials never called it ([CodeCompass](https://arxiv.org/abs/2602.20048)); with a free language server, use on simple look-ups was 0 to 6% ([LSP study](https://arxiv.org/abs/2608.13568)). In our round 2, 2 of 8 relation runs never called LeanKG.
2. **A graph helps where the text gives no hint.** On hidden dependencies CodeCompass reached 99.4% against 76.2% without it and 78.2% with BM25 (one repository, one author).
3. **A graph hurts as a ranking signal for plain-language questions.** Keyword search found the function in the top 5 in 48.7% of the tasks, graph ranking in 31.6 to 36.8% ([audit](https://arxiv.org/abs/2612.04270)).
4. **Locations alone cost turns.** A language server that returned only `path:line` was dearer than grep, because the agent opened every file; and it missed call sites in renames. Returning the source line closed most of the gap, not all: names in comments and strings are not references (LSP study, small pilot).
5. **Identifiers written by the model close most of the gap to embeddings; prose does not** ([Embeddings vs. Grep](https://arxiv.org/abs/2611.20455), mainly Python, file level). For plain language without that step, embeddings stay ahead ([audit](https://arxiv.org/abs/2612.04270), [Code RAG at scale](https://arxiv.org/abs/2510.20609)). This is the price of leaving them off.
6. **Too much context is worse than a little missing**, because the agent can search again (SWE-grep). Removing what was already shown cut the estimated cost to 40.3% of plain grep ([Agentic-Grep](https://arxiv.org/abs/2612.13150)).
7. **Answers must come from one state of the code.** During a rename, two graph tools mixed old and new facts in 30 of 30 trials ([Revision-consistent context](https://arxiv.org/abs/2611.21616)).
8. **Files that are always loaded do not raise success measurably and cost more** ([Evaluating AGENTS.md](https://arxiv.org/abs/2602.11988)).
9. **Independent comparisons are mixed.** In one benchmark by a competing author, two of four code tools scored below plain grep ([Sense](https://luuuc.github.io/sense/benchmark.html)).

## Rivals, read from their source on 2026-12-27

Read only, nothing was run. Ideas are taken, code is not; GitNexus is under a non-commercial licence.

| Tool (commit) | What it does that LeanKG does not | What it shows |
|---|---|---|
| CodeGraph (`b071ed1`, MIT) | One tool for the agent, which returns numbered source, call paths and what depends on it. A hook on the user's prompt adds that answer to structural questions before the agent starts. It remembers per session what it already returned | Its authors name adoption as the reason for the hook. They measure whether an answer was enough by what the agent does next: in their own hard three-turn sessions only 18% of the answers were followed by an edit or the final answer, 47% by another call |
| GitNexus (`6552890`) | A hook on Grep, Glob and shell searches adds callers, callees and the flow a symbol belongs to; keyword search only, for speed (goal below 200 ms warm) | The same direction as our step 3 |
| codebase-memory-mcp (MIT) | A hook before searches and after file reads: at most 5 symbols, words of 4 letters or more, a hard time limit, and silence on every error. It warns when a file that was read is not covered by the index | It must never block a tool: an earlier version did (their issue 362) |
| graphify (`64c17f0`, Apache-2.0) | Each edge says whether it was read from the source or inferred; also maps documents. A hook tells the agent to ask the graph first | On a repository of about 1M lines its authors report 70.8% to 82.0% with it, at about 140K tokens per query |

All four use hooks, because agents do not reach for an extra tool on their own. LeanKG has hooks for memory and for indexing, none for searching.

What we take: the search hook with a hard time limit and silence on doubt; a per-session record of what was already returned, which never withholds something the agent has not seen; "what did the agent do next" as a measure of each answer, which the dashboard verdicts already use; a label for inferred edges.

What we do not take: telling the agent to stop using grep, 9,000 characters added to a prompt, a graph of documents.

Where LeanKG can be better: call sites it could not resolve are listed instead of hidden; memory and rules are shared between harnesses; look-ups are compared with a plain search in the dashboard.

## bgrep instead of ripgrep: not inside LeanKG

[bgrep](https://blood-lang.org/bgrep) is a search tool with ripgrep's flags, written in Blood by the OpenCode team (MIT). LeanKG starts no `rg` or `grep` process, so there is nothing to replace. Linking it is not an option either: its [language](https://github.com/anomalyco/blood) calls itself early pre-alpha and advises against production use, and LeanKG ships as one Go binary without C. OpenCode itself still bundles ripgrep 16.0.0 (its changelog, source at `597073a7`).

Measured on 2026-12-27, macOS arm64, bgrep 0.1.9 against ripgrep 14.1.1, 4 searches on 3 repositories, median of 9 runs, machine busy: same output in 12 of 12 cases. Without its cache between 0.8 and 1.9 times the speed of ripgrep. With `--cache` 1.5 to 7.8 times on 9 selective searches, 1.0 to 1.4 times when listing many files.

An agent waits seconds for the model and 40 to 580 ms for a search here, so a faster grep changes neither turns nor tokens. What we take: the search hook must recognise `bgrep` next to `rg` and `grep` in shell commands. A user may install it for the harness; LeanKG does not depend on it.

## What LeanKG replaces in a harness: no tool, only repeated steps

Read from source on 2026-12-27, nothing was run: opencode `597073a`, omp `a5437f9`, DeepSeek Harness `a27af8b`, Codex `9e3eebc`, Gemini CLI `6506765`.

| Harness tool | Stays | What LeanKG adds |
|---|---|---|
| grep, glob, `rg`, bgrep | yes, for text, names of files and anything not indexed | who calls it, how many sites, which could not be resolved |
| read, edit, shell, subagents, compaction | yes | nothing |
| LSP (omp; DeepSeek Harness has one that no preset mounts; optional in opencode v1) | yes, better for one definition or one reference list | effects over several levels, answers without a language server |
| memory and rules of each harness | yes, as readers | one source for all of them |

What it saves is the chain "grep, read each file, grep each caller, read again". That this is where turns are lost follows from the tools' output and is not measured yet.

One command can serve all five: it reads the search on standard input and prints one line or nothing. The place to attach it differs.

| Harness | Attach at | Trap |
|---|---|---|
| Claude Code | hook after Grep and shell searches | |
| opencode | v2 `execute.after`, v1 `tool.execute.after` | no time limit of its own; an exception breaks the call |
| omp | `tool_result` | grep runs inside `bash`, so text can end up in a pipe |
| DeepSeek Harness | `tools/post-execute`, extra context only | an exception fails the tool call; the sandbox may block writes |
| Codex | hook after `Bash` | the search must be parsed from the command |
| Gemini CLI | `AfterTool` on `grep_search` | |

## Decision

LeanKG does not try to replace grep. It makes the agent's own search better and answers what text search cannot: who calls this, what breaks, is this list complete.

| Step | Change | Kept only if |
|---|---|---|
| 1 | Relation answers show the source line of each place, and list text mentions that the graph could not resolve | recall not below rg, no "complete" while a mention is open |
| 2 | Likely identifiers in one query; LeanKG says which words exist | held-out questions improve |
| 3 | Search hook, opt-in, one command with a thin adapter per harness: when the agent greps for a known symbol, add at most about 80 tokens of graph facts (definition, number of call sites, what grep cannot see). Never blocks, never delays by more than 100 ms, silent when it knows nothing | fewer turns at equal score, and no extra tokens on questions where it does not help |
| 4 | Do not repeat what the session was already shown | fewer tokens at equal score |
| 5 | Every part of one answer comes from the same index state; otherwise it says so | test with a rename during an update |

Not doing: graph ranking for plain-language questions, a repository map loaded into every session, a trained search model, embeddings by default.

## Open

- Whether step 3 helps Claude, opencode and agy equally; their hooks differ.
- Calls between repositories: none of these sources measured it.
- Nearly all large savings are self-reported. Our own round 3 decides.
