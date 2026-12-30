// Screenshots for review: SHOTS_DIR=<folder> npx playwright test shots
import { contract, serve, test } from './fixtures';

const dir = process.env.SHOTS_DIR;

// Thirty days of synthetic figures, so the layout is judged with a full chart.
function full() {
  const o = contract('overview');
  o.daily = Array.from({ length: 30 }, (_, i) => {
    const d = new Date(Date.UTC(2025, 11, 17 + i)), we = [0, 6].includes(d.getUTCDay());
    const n = (we ? 9 : 40) + ((i * 7) % 13), failed = i === 17 ? 17 : 1 + (i % 4), again = 2 + (i % 5);
    return { date: d.toISOString().slice(0, 10), first_time: Math.max(0, n - failed - again), second_search: again, failed, unknown: 0, by_client: {},
      lookups: Array.from({ length: Math.max(0, n) }, (_, k) => ({ id: `q${i}-${k}`, session_id: 's', question: 'Find X', verdict: k < failed ? 'none' : k < failed + again ? 'partial' : 'full', judged: true, action: k % 3 ? 'search' : 'callers', latency_ms: 5 + ((i * 31 + k * 17) % 90) * (k % 11 ? 1 : 40) })) };
  });
  o.totals = { lookups: 968, first_time: 745, second_search: 135, failed: 88, unknown: 0 };
  o.judgement = { judged: 968, full: 745, partial: 135, failed: 88, cannot_judge: { before_mark: 0, no_claim: 0 } };
  o.causes = [['stale', 37], ['not_found', 25], ['no_project', 16], ['truncated', 10]].map(([key, count]) => ({ key, count }));
  o.clients = [{ client: 'claude-code', lookups: 600 }, { client: 'opencode', lookups: 261 }, { client: 'agy', lookups: 107 }];
  o.daily_metrics = o.daily.map((d: { date: string }, i: number) => ({ date: d.date, p50_ms: i % 9 ? 30 + (i % 7) * 4 : null, p95_ms: i % 9 ? 90 + (i % 5) * 20 : null, out_tokens: 900 + i * 40, tokens_saved: 4000 + i * 90, sessions: 1 + (i % 6) }));
  // Every other count follows the totals, as in a real answer.
  const set: Record<string, number> = { lookups: 968, full: 745, partial: 135, none: 88, unknown: 0, searched_again: 135,
    out_tokens: o.daily_metrics.reduce((n: number, d: { out_tokens: number }) => n + d.out_tokens, 0),
    tokens_saved: o.daily_metrics.reduce((n: number, d: { tokens_saved: number }) => n + d.tokens_saved, 0) };
  for (const m of o.metrics) if (m.key in set) m.value = m.n = set[m.key];
  const [a, b] = o.actions;
  Object.assign(a, { lookups: 600, full: 480, partial: 80, none: 40, unknown: 0, out_tokens: set.out_tokens - 9000, tokens_saved: set.tokens_saved - 30000 });
  Object.assign(b, { lookups: 368, full: 265, partial: 55, none: 48, unknown: 0, out_tokens: 9000, tokens_saved: 30000 });
  const share = (key: string, count: number) => ({ key, label: key, count, share: count / 968 });
  Object.assign(o.breakdowns, { by_client: o.clients.map((c: { client: string; lookups: number }) => share(c.client, c.lookups)),
    by_action: [share(a.action, a.lookups), share(b.action, b.lookups)], by_project: [share('demo-shop', 968)], by_transport: [share('stdio', 968)],
    rung: [share('exact', 700), share('keyword', 268)], confidence: [share('high', 968)], freshness: [share('fresh', 968)],
    correlation: [share('exact', 968)], link_status: [share('linked', 640), share('none', 328)] });
  const f = contract('failures');
  f.total = 88;
  f.causes = o.causes.map((c: { key: string; count: number }, i: number) => ({ ...f.causes[0], key: c.key, count: c.count, title: ['The index was out of date', 'No symbol had that name', 'No project was given', 'The answer was cut short'][i] }));
  return { overview: o, failures: f };
}

const PAGES = { overview: 'overview', sessions: 'sessions', map: 'map?symbol=orders%2Fparse.go%3A%3AParseOrder', failures: 'failures', memory: 'knowledge', measurements: 'measurements', empty: 'overview' };
const MODES = { light: { colorScheme: 'light', width: 1440, height: 900 }, dark: { colorScheme: 'dark', width: 1440, height: 900 }, narrow: { colorScheme: 'light', width: 390, height: 844 } } as const;

for (const [mode, m] of Object.entries(MODES)) {
  test(`screenshots ${mode}`, async ({ page }) => {
    test.skip(!dir, 'set SHOTS_DIR');
    await page.setViewportSize({ width: m.width, height: m.height });
    await page.emulateMedia({ colorScheme: m.colorScheme, reducedMotion: 'reduce' });
    for (const [name, hash] of Object.entries(PAGES)) {
      await page.unrouteAll();
      await serve(page, name === 'empty' ? { capabilities: { ...contract('capabilities'), recording: 'off' }, overview: { ...contract('overview'), daily: contract('overview').daily.map((d: { date: string }) => ({ date: d.date, first_time: 0, second_search: 0, failed: 0, unknown: 0, by_client: {}, lookups: [] })), clients: [], totals: { lookups: 0, first_time: 0, second_search: 0, failed: 0, unknown: 0 }, judgement: { judged: 0, full: 0, partial: 0, failed: 0, cannot_judge: { before_mark: 0, no_claim: 0 } } }, failures: { total: 0, causes: [] } } : full());
      await page.goto('about:blank');
      await page.goto(`/#/${hash}`);
      await page.waitForLoadState('networkidle');
      await page.evaluate(() => document.fonts.ready);
      await page.screenshot({ path: `${dir}/${name}-${mode}.png`, fullPage: true });
      if (name === 'overview') await page.screenshot({ path: `${dir}/${name}-${mode}-fold.png` });
    }
  });
}
