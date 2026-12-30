// Narrow screens, the status line, reloading, and the states a healthy server does not show.
import type { Page } from '@playwright/test';
import { contract, expect, serve, test } from './fixtures';

test.beforeEach(async ({ page }) => serve(page));

const SHOTS = process.env.SHOTS_DIR;
const shot = async (page: Page, name: string) => {
  if (!SHOTS) return;
  // The fixed status line would be drawn across the middle of a whole-page picture.
  const style = await page.addStyleTag({ content: '.line{position:static}' });
  await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
  await style.evaluate((e) => (e as HTMLElement).remove());
};
const h1 = (page: Page) => page.getByRole('heading', { level: 1 });
const API = (url: URL) => url.pathname.startsWith('/api/');
const DOWN = { success: false, data: null, error: 'the usage ledger cannot be read' };

test('on a narrow screen a chosen session takes the place of the list', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/#/sessions');
  const list = page.locator('.lst');
  const row = page.locator('[data-session="codex:synthetic-2"]');
  await expect(row).toBeVisible();
  await expect(page.locator('.pane')).toBeHidden();
  await row.click();
  await expect(list).toBeHidden();
  await expect(page.locator('.pane h3.asked')).toBeFocused();
  await page.getByRole('button', { name: 'Back to sessions' }).click();
  await expect(list).toBeVisible();
  await expect(row).toBeFocused();
});

test('on a wide screen the detail stays beside the list and scrolls in itself', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 600 });
  await page.goto('/#/sessions');
  await expect(page.locator('.pane h3.asked')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Back to sessions' })).toBeHidden();
  const pane = await page.locator('.pane').evaluate((e) => ({ position: getComputedStyle(e).position, fits: e.getBoundingClientRect().height <= window.innerHeight, scrolls: e.scrollHeight > e.clientHeight }));
  expect(pane).toEqual({ position: 'sticky', fits: true, scrolls: true });
});

for (const width of [360, 390]) {
  test(`the status line is two rows on a ${width} px phone, reload failed or not`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/');
    await expect(h1(page)).toBeVisible();
    await expect(page.locator('.line .upd')).toContainText(/\d\d:\d\d/);
    await expect(page.getByRole('button', { name: 'reload', exact: true })).toBeVisible();
    await expect(page.locator('.line .idx')).toBeHidden();
    const box = async (css: string) => (await page.locator(css).boundingBox())!;
    const rows = async () => (await box('.line')).height;
    expect(await rows()).toBeLessThanOrEqual(72);
    expect((await box('.line .rec')).y, 'recording stands beside the project').toBeLessThan((await box('.line .upd')).y);
    const hide = await box('.line .hide');
    expect((await box('.line .seg')).x - (hide.x + hide.width)).toBeGreaterThanOrEqual(12);
    await page.route(API, (route) => route.fulfill({ status: 503, json: DOWN }));
    await page.getByRole('button', { name: 'reload', exact: true }).click();
    await expect(page.locator('.line').getByRole('alert')).toBeAttached();
    expect(await rows(), 'after a failed reload').toBeLessThanOrEqual(72);
  });
}

test('page keys, "/" and "r" do nothing while typing in the find field or the project list', async ({ page }) => {
  await page.goto('/#/failures');
  await expect(h1(page)).toBeVisible();
  await expect(page.locator('.line')).toContainText('updated');
  let asked = 0;
  page.on('request', (r) => { if (r.url().includes('/dashboard/v1/failures')) asked++; });
  const find = page.getByRole('textbox', { name: 'Find a function' });
  await find.focus();
  for (const key of '123456/r') await page.keyboard.press(key);
  await expect(find).toHaveValue('123456/r');
  await find.fill('');
  const select = page.getByRole('combobox', { name: 'Project' });
  await select.focus();
  for (const key of '123456/r') await page.keyboard.press(key);
  await expect(select).toBeFocused();
  await expect(page).toHaveURL(/#\/failures/);
  expect(asked).toBe(0);
});

test('"r" and the reload button renew the figures in place; a failed reload keeps them', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 600 });
  await page.goto('/');
  await expect(h1(page)).toContainText('judged look-up');
  const before = await h1(page).innerText();
  const table = page.getByRole('region', { name: 'How long an answer took' }).locator('details');
  await table.locator('summary').click();
  await page.evaluate(() => scrollTo(0, 300));
  expect(await page.evaluate(() => scrollY)).toBeGreaterThan(100);
  const stands = async () => Math.round((await table.boundingBox())!.y);
  const stood = await stands();
  const overview = contract('overview');
  await serve(page, { overview: { ...overview, judgement: { ...overview.judgement, full: 40, judged: 42 } } });
  await page.keyboard.press('r');
  await expect(h1(page)).not.toHaveText(before);
  await expect(page.getByText(/^Loading/)).toHaveCount(0);
  await expect(table).toHaveAttribute('open', '');
  expect(await stands(), 'what was being read stays put').toBe(stood);
  const renewed = await h1(page).innerText();
  await page.route(API, (route) => route.fulfill({ status: 503, json: DOWN }));
  await page.getByRole('button', { name: 'reload', exact: true }).click();
  await expect(page.locator('.line').getByRole('alert')).toContainText(/reload failed, showing \d\d:\d\d/);
  await expect(h1(page)).toHaveText(renewed);
  await expect(page.getByText(/Could not load/)).toHaveCount(0);
  await shot(page, 'state-reload-failed');
});

for (const recording of ['metadata', 'off']) {
  test(`with recording ${recording} it ${recording === 'off' ? 'never reloads by itself' : 'reloads every 30 seconds'}`, async ({ page }) => {
    await page.clock.install();
    await serve(page, { capabilities: { ...contract('capabilities'), recording } });
    await page.goto('/#/sessions');
    await expect(page.locator('.line')).toContainText('updated');
    let asked = 0;
    page.on('request', (r) => { if (r.url().includes('/dashboard/v1/capabilities')) asked++; });
    for (const tick of [1, 2]) {
      await page.clock.runFor(31_000);
      await expect.poll(() => asked).toBe(recording === 'off' ? 0 : tick);
      await page.waitForLoadState('networkidle');
    }
  });
}

test('starting recording says so, and the status line can stop it', async ({ page }) => {
  let level = 'off';
  const sent: unknown[] = [];
  await page.route('**/api/dashboard/v1/capabilities', (route) => route.fulfill({ json: { ...contract('capabilities'), recording: level } }));
  await page.route('**/api/dashboard/v1/consent', (route) => {
    if (route.request().method() !== 'POST') return route.fulfill({ json: contract('consent') });
    const body = route.request().postDataJSON();
    sent.push(body);
    level = body.capture;
    return route.fulfill({ json: {} });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Start recording' }).click();
  await expect(page.getByText('Recording is on. New look-ups appear here.')).toBeVisible();
  await expect(page.locator('.line')).toContainText('recording on');
  await page.getByRole('button', { name: 'Stop recording' }).click();
  await expect(page.locator('.line')).toContainText('recording off');
  await expect(page.getByRole('button', { name: 'Start recording' })).toBeVisible();
  expect(sent).toEqual([expect.objectContaining({ capture: 'metadata' }), { capture: 'off', sessions: [], purge: false }]);
});

const SCREENS = ['overview', 'sessions', 'failures', 'map', 'knowledge', 'measurements'];

for (const screen of SCREENS) {
  test(`${screen}: loading, then failing, then recovering`, async ({ page }) => {
    let release = () => {};
    const held = new Promise<void>((done) => { release = done; });
    const slow = (url: URL) => API(url) && !url.pathname.endsWith('/capabilities');
    await page.route(slow, async (route) => { await held; await route.fallback(); });
    await page.goto(`/#/${screen}`);
    await expect(page.getByRole('status').filter({ hasText: /Loading|Reading/ }).first()).toBeVisible();
    await shot(page, `state-loading-${screen}`);
    release();
    await page.unroute(slow);
    await expect(h1(page)).toBeVisible();
    await page.route(slow, (route) => route.fulfill({ status: 503, json: DOWN }));
    await page.reload();
    const alert = page.getByRole('alert').first();
    await expect(alert).toContainText('Could not load');
    await expect(alert).toContainText('The usage ledger cannot be read.');
    await shot(page, `state-failing-${screen}`);
    await page.unroute(slow);
    const retry = page.getByRole('button', { name: 'Try again' });
    while (await retry.count()) await retry.first().click();
    await expect(page.getByRole('alert')).toHaveCount(0);
    await expect(h1(page)).toBeVisible();
  });
}

test('a server that answers nothing says so', async ({ page, problems }) => {
  await page.route(API, (route) => route.abort());
  await page.goto('/');
  await expect(page.getByRole('alert')).toContainText('cannot be reached');
  await shot(page, 'state-server-gone');
  problems.length = 0; // the browser's own report of the refused connection
});

test('above 500 look-ups the marks become a band', async ({ page, problems }) => {
  const overview = contract('overview');
  const last = overview.daily.at(-1);
  const many = Array.from({ length: 620 }, (_, i) => ({ id: `bulk-${i}`, session_id: 'claude-code:synthetic-1', question: 'Find ParseOrder', verdict: 'full', action: i % 3 ? 'search' : 'callers', latency_ms: 5 + ((i * 37) % 400) }));
  await serve(page, { overview: { ...overview, daily: [...overview.daily.slice(0, -1), { ...last, lookups: many }] } });
  await page.goto('/');
  const box = page.getByRole('region', { name: 'How long an answer took' });
  await expect(box).toContainText('A band holds the middle 90% of look-ups.');
  await expect(box.locator('rect.band').first()).toBeVisible();
  await expect(box.locator('rect.mark')).toHaveCount(0);
  await shot(page, 'state-band');
  expect(problems).toEqual([]);
});

test('a session shows what the agent did between look-ups', async ({ page }) => {
  const transcript = contract('transcript');
  const did = (id: string, at: string, toolName: string, argsText: string, isError = false) => ({ id, role: 'assistant', createdAt: at, tokens: 0, content: [{ type: 'tool-call', tool: { type: 'tool-call', toolCallId: id, toolName, argsText, result: isError ? 'exit status 1' : 'ok', isError, fallback: false } }] });
  await serve(page, { transcript: { ...transcript, messages: [...transcript.messages, did('a1', '2026-01-15T09:06:20Z', 'Read', 'orders/handler.go'), did('a2', '2026-01-15T09:07:10Z', 'Edit', 'orders/parse.go'), did('a3', '2026-01-15T09:08:00Z', 'Bash', 'go test ./orders', true)] } });
  await page.goto('/#/sessions');
  const steps = page.locator('.wf .step');
  await expect(steps.filter({ hasText: 'Read orders/handler.go' })).toContainText('not known');
  await expect(steps.filter({ hasText: 'Edit orders/parse.go' })).toBeVisible();
  await expect(steps.filter({ hasText: 'Bash go test ./orders' })).toContainText('Failed');
  await expect(steps.locator('i.agent')).toHaveCount(3);
  await shot(page, 'state-agent-actions');
});

test('the switch of who asked works with the keyboard, keeps the choice after a reload and fits 390 px', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  for (const path of ['/#/overview', '/#/sessions', '/#/failures']) {
    await page.goto(path);
    const scripts = page.getByRole('group', { name: 'Asked by' }).getByRole('button', { name: 'Scripts' });
    await scripts.focus();
    await page.keyboard.press('Enter');
    await expect(scripts).toHaveAttribute('aria-pressed', 'true');
    await page.reload();
    await expect(scripts).toHaveAttribute('aria-pressed', 'true');
    for (const button of await page.getByRole('group', { name: 'Asked by' }).getByRole('button').all()) await expect(button).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  }
});
