// Choosing the folder that holds several repositories.
import { contract, expect, serve, test } from './fixtures';

const caps = contract('capabilities');
const folder = { id: 'folder/src~1a2b3c4d', name: 'src', path_label: '~/src', repos: ['demo-shop', 'demo-lib'] };
const other = { ...caps.projects[0], id: 'aside', name: 'aside', path_label: '~/aside', local_root: '/synthetic/aside' };
const capabilities = { ...caps, projects: [...caps.projects, other], folders: [folder] };

test('a folder is chosen, survives a reload, updates its repositories only and is left with back', async ({ page }) => {
  const posted: unknown[] = [];
  await serve(page, { capabilities });
  await page.route('**/api/dashboard/v1/index', (route) => {
    if (route.request().method() !== 'POST') return route.fulfill({ json: { actions: true, csrf_token: 't', running: false, jobs: [] } });
    posted.push(route.request().postDataJSON());
    return route.fulfill({ status: 202, body: '' });
  });
  await page.goto('/#/overview');
  const select = page.getByRole('combobox', { name: 'Project' });
  const entry = page.getByRole('option', { name: 'src, 2 repositories' });
  await expect(entry).toHaveText('src (2)');
  await expect(entry).toHaveAttribute('title', 'src, 2 repositories');
  await select.selectOption({ label: 'src (2)' });
  await expect(page).toHaveURL(/project=folder%2Fsrc%7E1a2b3c4d/);
  await page.reload();
  await expect(select).toHaveValue(folder.id);
  await expect(page.getByText('Figures of the 2 repositories in src.')).toBeVisible();
  const repos = page.locator('#projects li[data-project]');
  await expect(repos).toHaveCount(2);
  await page.getByRole('button', { name: 'Update all' }).click();
  await expect.poll(() => posted).toEqual([{ project: folder.id }]);
  // The map is of one repository: it offers them.
  await page.getByRole('navigation', { name: 'Pages' }).getByRole('link', { name: 'Code map' }).click();
  await expect(page.getByRole('heading', { name: 'Choose a repository of src' })).toBeVisible();
  await page.getByRole('link', { name: 'demo-lib' }).click();
  await expect(page).toHaveURL(/#\/map\?project=demo-lib/);
  await page.goBack();
  await expect(select).toHaveValue(folder.id);
});
