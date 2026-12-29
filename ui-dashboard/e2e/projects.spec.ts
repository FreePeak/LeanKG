// Add a folder, watch its index run, and the Projects panel, against a fake server.
import type { Page } from '@playwright/test';
import { contract, expect, serve, test } from './fixtures';

const SHOTS = process.env.SHOTS_DIR;
const shot = async (page: Page, name: string) => {
  if (!SHOTS) return;
  const style = await page.addStyleTag({ content: '.line{position:static}' });
  await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
  await style.evaluate((e) => (e as HTMLElement).remove());
};

const made = { id: 'new-repo', name: 'new-repo', path_label: '~/src/new-repo', local_root: '/home/u/new-repo', lookups: 0, index: { state: 'fresh', indexed_at: '2026-02-01T10:00:00Z', files_changed: 0 } };
type Job = { project: string; name: string; root: string; rebuild: boolean; first: boolean; state: string; seconds: number; files: number; reason: string };

/** A server that runs what it is asked and ends it when the test says. */
async function fake(page: Page, projects?: object[]) {
  const caps = contract('capabilities');
  const state = { projects: projects ?? caps.projects, jobs: [] as Job[], posts: [] as string[] };
  const job = (project: string, name: string, root: string, rebuild = false, first = false): Job => ({ project, name, root, rebuild, first, state: 'running', seconds: 4, files: 0, reason: '' });
  await serve(page);
  await page.route((url) => url.pathname.startsWith('/api/dashboard/v1/capabilities'), (route) => route.fulfill({ json: { ...caps, projects: state.projects } }));
  await page.route((url) => /\/api\/dashboard\/v1\/index(\/|$)/.test(url.pathname), (route) => {
    const path = new URL(route.request().url()).pathname.replace('/api/dashboard/v1/', '');
    if (route.request().method() === 'GET') return route.fulfill({ json: { actions: true, csrf_token: 't', running: state.jobs.some((j) => j.state === 'running'), jobs: state.jobs } });
    expect(route.request().headers()['x-csrf-token']).toBe('t');
    const body = route.request().postDataJSON();
    state.posts.push(`${path} ${JSON.stringify(body)}`);
    if (path === 'index/folders') {
      const at = body.path || '/home/u';
      return route.fulfill({ json: { path: at, parent: at === '/home/u' ? '/home' : '/home/u', limit: 500, cut: false, entries: [{ name: 'new-repo', git: true, indexed: false }, { name: 'notes', git: false, indexed: false }] } });
    }
    if (path === 'index/folder') return route.fulfill({ json: { path: body.path, git: true, files: 128, more: false, indexed: false, refusal: '' } });
    if (path === 'index/stop') state.jobs = state.jobs.map((j) => ({ ...j, state: 'stopped' }));
    else if (body.path) state.jobs = [job('', 'new-repo', body.path, false, true)];
    else state.jobs = [job(body.project, body.project, `/synthetic/${body.project}`, body.rebuild)];
    return route.fulfill({ status: 202 });
  });
  return state;
}

test('a chosen folder is indexed, then listed and selected', async ({ page }) => {
  const server = await fake(page, []);
  await page.goto('/');
  await expect(page.getByText('No project is indexed yet.').first()).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Project' })).toHaveCount(0);
  await shot(page, 'empty-start');
  await page.getByRole('button', { name: 'Choose a folder' }).click();
  await page.getByRole('button', { name: /new-repo/ }).click();
  await expect(page.getByText('A git repository with 128 tracked files.')).toBeVisible();
  await shot(page, 'folder-chooser');
  await page.getByRole('button', { name: 'Index this folder' }).click();
  await expect(page.getByText('Indexing, 4 s')).toBeVisible();
  server.projects = [made];
  server.jobs = server.jobs.map((j) => ({ ...j, state: 'done', files: 128 }));
  await expect(page.getByRole('combobox', { name: 'Project' })).toHaveValue('new-repo');
  await expect(page.locator('#add')).toHaveCount(0);
});

test('the Projects panel updates, asks before a rebuild, stops and says why it failed', async ({ page }) => {
  const server = await fake(page);
  await page.goto('/#/measurements?section=index');
  const panel = page.locator('#projects');
  await expect(panel.getByRole('button', { name: 'Update all' })).toBeVisible();
  await shot(page, 'panel-idle');
  await panel.getByRole('button', { name: 'Rebuild index of demo-shop' }).press('Enter');
  await expect(panel.getByText('Extract every file again?')).toBeVisible();
  expect(server.posts).toEqual([]);
  await panel.getByRole('button', { name: 'Rebuild', exact: true }).press('Enter');
  await expect(panel.getByText('Rebuilding, 4 s')).toBeVisible();
  await shot(page, 'panel-running');
  await panel.getByRole('button', { name: 'Stop' }).click();
  await expect(panel.getByText('Rebuild stopped. Run it again to finish')).toBeVisible();
  await panel.getByRole('button', { name: 'Update index of demo-shop' }).click();
  await expect(panel.getByText('Updating, 4 s')).toBeVisible();
  server.jobs = server.jobs.map((j) => ({ ...j, state: 'failed', reason: 'another LeanKG process is indexing this project; try again when it is done' }));
  await expect(panel.getByText(/Update failed: another LeanKG process/)).toBeVisible();
  await shot(page, 'panel-failed');
  await page.emulateMedia({ colorScheme: 'dark' });
  await shot(page, 'panel-dark');
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await shot(page, 'panel-390');
});

/** A server whose /home/u/suite holds three repositories; the test ends each run. */
async function suite(page: Page, indexed: string[]) {
  const project = (name: string) => ({ ...made, id: name, name, path_label: `~/suite/${name}`, local_root: `/home/u/suite/${name}` });
  const server = await fake(page, indexed.map(project));
  const names = ['amber', 'birch', 'cedar'];
  const done = (name: string) => server.projects.some((p) => (p as { name: string }).name === name);
  await page.route((url) => /\/api\/dashboard\/v1\/index(\/folder)?$/.test(url.pathname), (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    const body = route.request().postDataJSON();
    if (route.request().url().endsWith('/index/folder')) {
      const repos = names.map((path, i) => ({ path, files: 40 + i, no_commits: false, indexed: done(path), indexed_at: done(path) ? '2026-02-01T10:00:00Z' : null, part_of: '' }));
      return route.fulfill({ json: { path: body.path, git: false, files: 0, more: false, indexed: false, refusal: '', repos, part_of: '', holds: '' } });
    }
    server.posts.push(`index ${JSON.stringify(body)}`);
    server.jobs = (body.repos as string[]).map((name, i) => ({ project: done(name) ? name : '', name, root: `/home/u/suite/${name}`, rebuild: false, first: !done(name), state: i ? 'waiting' : 'running', seconds: 2, files: 0, reason: '', batch: body.path }));
    return route.fulfill({ status: 202 });
  });
  /** Ends the running one, with a reason when it failed, and starts the next. */
  const end = (reason = '') => {
    const at = server.jobs.findIndex((j) => j.state === 'running');
    if (!reason) server.projects = [...server.projects, project(server.jobs[at].name)];
    server.jobs = server.jobs.map((j, i) => (i === at ? { ...j, state: reason ? 'failed' : 'done', reason } : i === at + 1 ? { ...j, state: 'running' } : j));
  };
  const open = async () => {
    await expect(page.locator('#add .folders button').first()).toBeVisible();
    await page.getByLabel('Folder path').fill('/home/u/suite');
    await page.getByRole('button', { name: 'Open', exact: true }).click();
  };
  return { server, end, open };
}

test('three repositories are added, one fails, and its reason stays', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  const { server, end, open } = await suite(page, []);
  await page.goto('/#/measurements?section=index');
  await page.getByRole('button', { name: 'Choose a folder' }).click();
  await open();
  const chooser = page.locator('#add');
  await expect(chooser.getByText('This folder holds 3 repositories.')).toBeVisible();
  await expect(chooser.getByRole('checkbox', { checked: true })).toHaveCount(3);
  await chooser.getByRole('button', { name: 'None' }).press('Enter');
  await expect(chooser.getByText('No repository is ticked.')).toBeVisible();
  await chooser.getByRole('button', { name: 'Select all' }).press('Enter');
  await expect(chooser.getByText('3 repositories, 123 tracked files')).toBeVisible();
  await shot(page, 'repos-list-dark');
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await shot(page, 'repos-list-390');
  await page.setViewportSize({ width: 1440, height: 900 });
  await chooser.getByRole('checkbox', { name: /amber/ }).press('Space');
  await chooser.getByRole('checkbox', { name: /amber/ }).press('Space');
  await chooser.getByRole('button', { name: 'Index 3 repositories' }).press('Enter');
  await expect.poll(() => server.posts.at(-1)).toContain('"path":"/home/u/suite"');
  await expect(chooser.getByText('1 of 3, birch').or(chooser.getByText('1 of 3, amber'))).toBeVisible();
  const second = server.jobs[1].name;
  end();
  await expect(chooser.getByText(`2 of 3, ${second}`)).toBeVisible();
  await shot(page, 'repos-progress-dark');
  end('the disk is full');
  await expect(chooser.getByText(`${second}: the disk is full`)).toBeVisible();
  end();
  await expect(chooser.getByText('2 of 3 indexed, 1 failed')).toBeVisible();
  await expect(chooser.getByText(`${second}: the disk is full`)).toBeVisible();
  await expect(chooser.getByRole('button', { name: 'Index 1 repository' })).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Project' })).toHaveValue(server.jobs[0].name);
});

test('one repository indexed earlier, its parent is added later', async ({ page }) => {
  const { server, end, open } = await suite(page, ['amber']);
  await page.goto('/#/measurements?section=index');
  await page.locator('#projects').getByRole('button', { name: 'Add project' }).click();
  await open();
  const chooser = page.locator('#add');
  await expect(chooser.getByRole('checkbox', { name: /amber.*indexed/ })).not.toBeChecked();
  await expect(chooser.getByRole('checkbox', { checked: true })).toHaveCount(2);
  await chooser.getByRole('button', { name: 'Index 2 repositories' }).click();
  await expect.poll(() => server.posts.at(-1)).toContain('"repos":["birch","cedar"]');
  await chooser.getByRole('button', { name: 'Close' }).click();
  await expect(page.locator('#projects').getByText('1 of 2, birch')).toBeVisible();
  end();
  await expect(page.locator('#projects').getByText('2 of 2, cedar')).toBeVisible();
  end();
  await expect(page.getByRole('combobox', { name: 'Project' })).toHaveValue('birch');
  await page.goto('/#/measurements?section=index');
  await page.locator('#projects').getByRole('button', { name: 'Add project' }).click();
  await open();
  await expect(chooser.getByText('All 3 repositories are indexed')).toBeVisible();
  await chooser.getByRole('checkbox', { name: /amber/ }).check();
  await expect(chooser.getByRole('button', { name: 'Index 1 repository' })).toBeVisible();
});

test('projects of two parent folders are grouped, and an indexed folder updates all', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  const { server, open } = await suite(page, ['amber', 'birch', 'cedar']);
  server.projects = [...server.projects, made];
  await page.goto('/#/measurements?section=index');
  const select = page.locator('select[aria-label="Project"]');
  await expect(select.locator('optgroup')).toHaveCount(2);
  await select.evaluate((e: HTMLSelectElement) => { e.size = 8; });
  await shot(page, 'selector-grouped-dark');
  await select.evaluate((e: HTMLSelectElement) => { e.size = 0; });
  await page.locator('#projects').getByRole('button', { name: 'Add project' }).click();
  await open();
  await page.locator('#add').getByRole('button', { name: 'Update all 3' }).click();
  await expect.poll(() => server.posts.at(-1)).toContain('"repos":["amber","birch","cedar"]');
});
