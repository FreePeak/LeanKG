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
