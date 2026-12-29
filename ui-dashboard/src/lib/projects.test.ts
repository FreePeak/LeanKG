import { describe, expect, it } from 'vitest';
import type { Project } from '@/api/types';
import { indexedShares, projectChoices, projectGroups, repoNames, stateText } from './projects';

const project = (id: string, name: string, path_label: string, state: Project['index']['state']): Project => ({ id, name, path_label, lookups: 1, index: { state, indexed_at: null, files_changed: null } });

describe('project choices', () => {
  const list = [project('1', 'shop', '~/code/shop', 'fresh'), project('2', 'app', '~/old/app', 'stale'), project('3', 'app', '~/new/app', 'incomplete')];

  it('tells two of one name apart by their folder', () => {
    expect(projectChoices(list, false).map((p) => p.label)).toEqual(['shop', 'app (in old)', 'app (in new)']);
  });

  it('shows no name, folder or path when names are hidden', () => {
    expect(JSON.stringify(projectChoices(list, true))).not.toMatch(/shop|app|old|new|code/);
    expect(projectChoices(list, true).map((p) => p.label)).toEqual(['Project 1', 'Project 2', 'Project 3']);
  });
});

describe('shares per project', () => {
  it('counts projects without an index in one row and never names them', () => {
    const list = [{ id: 's', name: 'shop', path_label: '~/shop', lookups: 1, index: { state: 'fresh' as const, indexed_at: null, files_changed: null } }];
    const share = (label: string, count: number) => ({ key: label, label, detail: `~/x/${label}`, count, share: count / 10 });
    const rows = indexedShares(list, [share('shop', 5), share('secret', 3), share('other', 2)]);
    expect(rows.map((r) => [r.label, r.count, r.share])).toEqual([['shop', 5, 0.5], ['Projects without an index', 5, 0.5]]);
    expect(JSON.stringify(rows)).not.toMatch(/secret|other/);
  });
});

describe('the selector', () => {
  const at = (id: string, path_label: string) => ({ id, name: id, path_label, lookups: 0, index: { state: 'fresh' } }) as unknown as Project;
  const list = [at('amber', '~/suite/amber'), at('solo', '~/code/solo'), at('birch', '~/suite/birch')];
  it('groups by parent folder when there are two or more', () => {
    expect(projectGroups(list, false).map((g) => [g.label, g.choices.map((c) => c.id)])).toEqual([['~/suite', ['amber', 'birch']], ['~/code', ['solo']]]);
    expect(projectGroups([list[0], list[2]], false).map((g) => g.label)).toEqual(['']);
    expect(projectGroups(list, true).map((g) => g.label)).toEqual(['']);
  });
  const suite = { id: 'folder/suite~1', name: 'suite', path_label: '~/suite', repos: ['amber', 'birch'] };
  it('offers a folder above its repositories, with their number', () => {
    expect(projectGroups(list, false, [suite])[0].choices.map((c) => c.label)).toEqual(['suite, 2 repositories', 'amber', 'birch']);
    expect(projectGroups([list[0], list[2]], false, [suite])[0].choices.map((c) => c.id)).toEqual(['folder/suite~1', 'amber', 'birch']);
    expect(projectGroups(list, true, [suite])[0].choices.map((c) => c.label)).toEqual(['Folder 1, 2 repositories', 'Project 1', 'Project 2', 'Project 3']);
  });
  it('names the repositories of a row as the selector does', () => {
    expect(repoNames(list, ['birch', 'amber'], false)).toBe('birch, amber');
    expect(repoNames(list, ['birch'], true)).toBe('Project 3');
  });
  it('says a stale index changed when the files were not counted', () => {
    expect(stateText({ state: 'stale', indexed_at: null, files_changed: null } as Project['index'])).toBe('changed since the index');
    expect(stateText({ state: 'stale', indexed_at: null, files_changed: 2 } as Project['index'])).toBe('behind by 2 files');
  });
});
