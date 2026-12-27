# Dashboard API contract

One synthetic response per route. Handlers are tested against the keys and
types of these files.

| File | Route | Notes |
|------|-------|-------|
| capabilities.json | GET /api/dashboard/v1/capabilities | project id is the value of `project` on both APIs; index state is fresh, stale, not_indexed or unknown |
| overview.json | GET /api/dashboard/v1/overview?days&client&project | totals.unknown is part of first_time; benchmark may be null |
| sessions.json | GET /api/dashboard/v1/sessions?limit&cursor | bare list; cursor is the id of the last row received |
| session.json | GET /api/dashboard/v1/sessions/{id} | answer may be null; prompts need the transcript grant |
| compare.json | GET /api/dashboard/v1/calls/{id}/compare | |
| failures.json | GET /api/dashboard/v1/failures | |
| knowledge.json | GET /api/dashboard/v1/knowledge | used is null when unknown; hint says why sources is empty |
| graph_file.json | GET /api/graph/file?path= | what depends on a file: callers of its functions |
| transcript.json | GET /api/dashboard/v1/sessions/{id}/transcript | the full conversation |
| memory.json | GET /api/dashboard/v1/memory | |
| consent.json | GET and POST /api/dashboard/v1/consent | POST body {capture, sessions[], purge}, header X-CSRF-Token |
| graph_map.json | GET /api/graph/map?symbol&depth=1..3&tests=1 | code API envelope |
| search.json | GET /api/search?q= | code API envelope |

next_step.kind: searched_again, searched_elsewhere, used_result, moved_on, unknown.
verdict: full, partial, none, unknown. verdict_basis: compared, next step, answer itself, none.

overview.json metrics: `link` is `<page>[?filter]` or `overview#<section>`.
`value` null means not measured; `n` is what a value was computed from.
`capture_level` is 0 off, 1 metadata, 2 bodies. `benchmark` is null only when
no runs are imported; `passed` says whether the controlled panel is valid.

`daily[].lookups` lists what was asked that day, oldest first.
`sessions?day=YYYY-MM-DD` keeps the sessions that asked something that day.
`projects[].local_root` is sent only to a loopback caller behind no proxy.
