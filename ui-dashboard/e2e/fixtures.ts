import { readFileSync } from 'node:fs';
import { test as base, expect, type Page } from '@playwright/test';

export const contract = (name: string) => JSON.parse(readFileSync(new URL(`../../internal/dashboard/testdata/contract/${name}.json`, import.meta.url), 'utf8'));
const ok = (data: unknown) => ({ success: true, data, error: null });
export type Override = Record<string, unknown>;

export async function serve(page: Page, override: Override = {}) {
  await page.route((url) => url.pathname.startsWith('/api/'), (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname.replace('/api/dashboard/v1/', '').replace('/api/', '');
    const name = /^sessions\/[^/]+\/transcript$/.test(path) ? 'transcript' : path.startsWith('sessions/') ? 'session' : path.startsWith('calls/') ? 'compare' : path === 'graph/map' ? 'graph_map' : path;
    if (name in override) return route.fulfill({ json: override[name] as object });
    if (name === 'index') return route.fulfill({ json: { actions: false, running: false, jobs: [] } });
    if (name === 'file') return route.fulfill({ json: ok({ content: Array.from({ length: 40 }, (_, i) => `// line ${i + 1} of the example file`).join('\n') }) });
    if (name === 'graph/file') return route.fulfill({ json: ok({ impact: [{ qualified_name: 'orders/handler.go::Create', depth: 1 }, { qualified_name: 'cmd/shop/main.go::main', depth: 2 }] }) });
    if (name === 'index/status') return url.searchParams.get('project')?.endsWith('demo-lib') ? route.fulfill({ status: 503, json: { success: false, data: null, error: 'the index of this project cannot be read' } }) : route.fulfill({ json: ok({}) });
    return route.fulfill({ json: contract(name) });
  });
}

export const test = base.extend<{ problems: string[] }>({
  problems: [async ({ page }, use) => {
    const problems: string[] = [];
    page.on('pageerror', (e) => problems.push(e.message));
    page.on('console', (m) => m.type() === 'error' && !m.text().includes('503') && problems.push(m.text()));
    await use(problems);
    expect(problems, 'console errors').toEqual([]);
  }, { auto: true }],
});
export { expect };
