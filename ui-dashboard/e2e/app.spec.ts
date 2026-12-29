import AxeBuilder from '@axe-core/playwright';
import { contract, expect, serve, test } from './fixtures';

test.beforeEach(async ({ page }) => serve(page));

const HASHES = ['overview', 'sessions', 'failures', 'map?symbol=orders%2Fparse.go%3A%3AParseOrder', 'knowledge', 'measurements'];

test('/ opens the overview: the finding, then a column for every day', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('link', { name: 'Overview', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('heading', { level: 1 })).toContainText('judged look-up');
  const chart = page.getByRole('group', { name: 'Look-ups per day' });
  await expect(chart.getByRole('img')).toHaveCount(contract('overview').daily.length);
  expect((await chart.boundingBox())!.y, 'daily chart above the fold').toBeLessThan(700);
  await page.getByRole('button', { name: /^1 Answered in part/ }).click();
  await expect(chart.locator('rect.g.full')).toHaveCount(0);
});

test('measurements shows every measured metric in its group', async ({ page }) => {
  const metrics = contract('overview').metrics as { key: string; group: string }[];
  for (const group of new Set(metrics.map((m) => m.group))) {
    await page.goto(`/#/measurements?section=${group}`);
    for (const m of metrics.filter((x) => x.group === group)) await expect(page.locator(`[data-metric="${m.key}"]`), m.key).toHaveCount(1);
  }
});

test('keys open pages and the search, but not while typing', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await page.keyboard.press('3');
  await expect(page.getByRole('link', { name: /^Failures/ })).toHaveAttribute('aria-current', 'page');
  await page.keyboard.press('/');
  await expect(page.getByRole('textbox', { name: 'Find a function' })).toBeFocused();
  await page.keyboard.press('1');
  await expect(page.getByRole('link', { name: /^Failures/ })).toHaveAttribute('aria-current', 'page');
});

test('old links and the theme switch still work', async ({ page }) => {
  await page.goto('/#/overview?section=usage');
  await expect(page.getByRole('region', { name: 'Usage' })).toBeVisible();
  await page.getByRole('button', { name: 'light' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
});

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
  await page.getByRole('link', { name: /Nothing was found/ }).click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('1 look-up failed');
  await expect(page.getByText('leankg index', { exact: true })).toBeVisible();
});
test('task 5: a session against a plain search', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('link', { name: 'Sessions' }).click();
  await expect(page.getByRole('heading', { name: 'LeanKG missed 1 place that a plain search shows' })).toBeVisible();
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

test('memory and rules leads with what was found', async ({ page }) => {
  await page.goto('/#/knowledge');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('75% of 4 recalls found something. Codex has 1 missing.');
  await expect(page.getByText('One recall can read several memories, so the rows can add up to more than the total.')).toBeVisible();
});

test('with recording off the overview offers to start it', async ({ page }) => {
  await serve(page, { capabilities: { ...contract('capabilities'), recording: 'off' } });
  await page.goto('/');
  await expect(page.getByText(/^Recording is off\. The last recorded look-up/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Start recording' })).toBeVisible();
});

for (const scheme of ['light', 'dark'] as const) {
  test(`no accessibility finding, ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    for (const hash of HASHES) {
      await page.goto(`/#/${hash}`);
      await page.waitForLoadState('networkidle');
      const { violations } = await new AxeBuilder({ page }).analyze();
      expect(violations.map((v) => `${hash} ${v.id}: ${v.nodes.map((n) => n.target.join(' ')).slice(0, 3).join(', ')}`)).toEqual([]);
    }
  });
}
