import AxeBuilder from '@axe-core/playwright';
import { contract, expect, serve, test } from './fixtures';

test.beforeEach(async ({ page }) => serve(page));

test('/ opens the overview and shows every measured metric', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('link', { name: 'Overview', exact: true })).toHaveAttribute('aria-current', 'page');
  for (const m of contract('overview').metrics) await expect(page.locator(`[data-metric="${m.key}"]`), m.key).toHaveCount(1);
  const chart = await page.getByRole('group', { name: 'Look-ups per day by result' }).boundingBox();
  expect(chart!.y + chart!.height, 'daily chart above the fold').toBeLessThan(900);
});

// The six tasks, each in at most three clicks from the start page.
test('task 1: who calls a function', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Find a function' }).fill('Parse');
  await page.getByRole('link', { name: /ParseOrder orders/ }).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Changing ParseOrder reaches');
  await expect(page.getByRole('button', { name: /^Create,/ })).toBeVisible();
});
test('task 2: impact of a file', async ({ page }) => {
  await page.goto('/#/map?symbol=orders%2Fparse.go%3A%3AParseOrder');
  await page.getByRole('link', { name: 'Impact of orders/handler.go' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Changing orders/handler.go reaches 2 places');
});
test('task 3: source of a symbol', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('link', { name: 'Code map', exact: true }).click();
  await page.getByRole('link', { name: 'ParseOrder', exact: true }).click();
  await expect(page.locator('pre')).toContainText('line 12 of the example file');
});
test('task 4: why look-ups failed and how to fix it', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('link', { name: /Nothing found/ }).first().click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('1 look-up failed');
  await expect(page.getByText('leankg index', { exact: true })).toBeVisible();
});
test('task 5: a session against a plain search', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('link', { name: 'Sessions' }).click();
  await expect(page.getByRole('heading', { name: 'LeanKG missed 1 place that a plain search shows' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'What happened in this session' })).toBeVisible();
  await page.getByRole('button', { name: /^Missed by LeanKG 1/ }).click();
  await expect(page.getByRole('cell', { name: 'orders/replay.go:44' })).toBeVisible();
});
test('task 6: the full conversation', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('link', { name: 'Sessions' }).click();
  await page.getByText('Full conversation').click();
  await expect(page.getByText('mcp__leankg__query')).toBeVisible();
});

test('a project that cannot be opened keeps the old name and says why', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('combobox', { name: 'Project' }).selectOption('demo-lib');
  await expect(page.getByRole('alert')).toContainText('cannot be read');
  await expect(page.getByRole('combobox', { name: 'Project' })).toHaveValue('demo-shop');
});

test('knowledge says only what differs', async ({ page }) => {
  await page.goto('/#/knowledge');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Codex has 1 missing.');
});

test('first run offers recording and the code map', async ({ page }) => {
  await serve(page, { capabilities: { ...contract('capabilities'), recording: 'off' }, overview: { ...contract('overview'), totals: { lookups: 0, first_time: 0, second_search: 0, failed: 0, unknown: 0 } } });
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Recording is off');
  await expect(page.getByRole('button', { name: 'Start recording' })).toBeVisible();
});

for (const scheme of ['light', 'dark'] as const) {
  test(`no serious accessibility finding, ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    for (const hash of ['overview', 'sessions', 'map?symbol=orders%2Fparse.go%3A%3AParseOrder', 'failures', 'knowledge']) {
      await page.goto(`/#/${hash}`);
      await page.waitForLoadState('networkidle');
      const { violations } = await new AxeBuilder({ page }).analyze();
      expect(violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${hash} ${v.id}: ${v.nodes.map((n) => n.target.join(' ')).slice(0, 3).join(', ')}`)).toEqual([]);
    }
  });
}
