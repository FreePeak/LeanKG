# LeanKG graph explorer (ui)

React + Vite + Sigma single-page app for exploring a LeanKG graph: Force, Tree and
Circles layouts, a file tree with node/edge filters, a code panel and search.
The shell is adapted from [GitNexus](https://github.com/abhigyanpatwari/GitNexus)
`gitnexus-web`; the data layer (`src/services/backend-client.ts`) talks to the
LeanKG REST routes (`/api/graph/*`, `/api/file`, `/api/search`), not to MCP.

The production build is embedded in the Go binary (`internal/web/embed`) and
served by `leankg serve --ui`.

## Develop

```bash
# Terminal A: a LeanKG server with the REST listener the dev proxy targets
leankg serve --http 127.0.0.1:9699 --rest 127.0.0.1:8080 --memory

# Terminal B: Vite dev server with hot reload (proxies /api to BACKEND_TARGET,
# default http://127.0.0.1:8080)
cd ui && npm ci && npm run dev    # http://127.0.0.1:5173
```

URL parameters: `?path=`, `?project=`, `?skipGraph=1` (mega-graph skip), `?expand=1`.

## npm scripts

| Script | What it does |
|--------|--------------|
| `npm run dev` | Vite dev server (port 5173, `PORT` overrides) |
| `npm run build` | `tsc -b` then `vite build` into `dist/` |
| `npm run lint` | ESLint |
| `npm test` | Vitest unit tests (`test/unit`) |
| `npm run test:e2e` | Playwright against the Vite dev server (`playwright.config.ts`) |

## Refresh the embedded build

From the repository root:

```bash
make go-ui-assets         # npm run build, then sync dist/ into internal/web/embed
make go-ui-assets-check   # CI drift gate: a fresh build must equal the embed
```

Commit the refreshed `internal/web/embed` together with the source change.
`ui-build.json` there is a hand-maintained provenance marker and is kept across the sync.

## End-to-end tests

CI runs the Playwright suite against the embedded build, not the dev server
(`playwright.embedded.config.ts`, Frontend job in `.github/workflows/ci.yml`):

```bash
go build -o /tmp/leankg ./cmd/leankg
/tmp/leankg index <fixture-dir>
/tmp/leankg serve --http 127.0.0.1:9801 --ui 127.0.0.1:9802 --project <fixture-dir> &
cd ui && E2E=1 FRONTEND_URL=http://127.0.0.1:9802 BACKEND_URL=http://127.0.0.1:9802 \
  npx playwright test --config playwright.embedded.config.ts
```

The embedded config launches the system Chrome (override the path with
`PLAYWRIGHT_CHROME_PATH`); `E2E=1` makes a missing server fail instead of skip.
`npm run test:e2e` uses the default config, which starts Vite and expects the
backend from the Develop section.

`scripts/capture-screenshots.mjs` regenerates the images under `docs/reports/screenshots`.
