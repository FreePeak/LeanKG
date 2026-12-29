# Performance

## Measured results

The result of the last A/B round is in the
[README](../README.md#measured-against-plain-search). The benchmark, its
repositories and its arms are described in [`benchmark/README.md`](../benchmark/README.md).
Store size, index and update cost beside other code graphs are in
[`benchmark/code-graphs.md`](../benchmark/code-graphs.md).

| Metric | Result | Source |
| --- | --- | --- |
| Cold time-to-first-value (Go) | 17.8 s with a cold build cache on the project's macOS ARM64 runner; CI budget 300 s | [`.github/workflows/ci.yml`](../.github/workflows/ci.yml), [`docs/prd.md`](prd.md) (warm 4.9 s, fully cold 21.6 s) |

An agent asks for a targeted subgraph — callers, dependents, impact, tests,
docs — instead of running grep-and-read loops over whole files. How the ladder
produces that subgraph is described in [Architecture](architecture.md).

The cold time-to-first-value figure comes from the `ttfv` CI job, which
measures index plus first query on a clean cache.

## Reading the numbers

Two effects dominate cost in an agent session: the number of tool calls and
the amount of source text pulled into the context window. LeanKG reduces both
by returning a compressed, ranked subgraph and by letting the agent read one
element or one file slice instead of a directory. Exact and keyword matches
need no embedding round trip; semantic search adds one provider call for the
query vector, then a vector comparison in the store.

On a cold store, the first query pays indexing and embedding cost. Warm
stores with fresh vectors pay only the query path, which is why `leankg
status` reports `fresh`, `possibly_stale` or `cold` alongside every answer.
