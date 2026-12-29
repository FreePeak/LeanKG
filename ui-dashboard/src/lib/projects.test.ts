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
  const shown = (groups: ReturnType<typeof projectGroups>) => groups.map((g) => [g.label, ...g.choices.map((c) => c.label)]);
  it('offers a folder above its repositories, with a short label and the full text', () => {
    expect(shown(projectGroups(list, false, [suite]))).toEqual([['~/suite', 'suite (2)', 'amber', 'birch'], ['~/code', 'solo']]);
    expect(projectGroups(list, false, [suite])[0].choices[0].full).toBe('suite, 2 repositories');
    expect(shown(projectGroups([list[0], list[2]], false, [suite]))).toEqual([['', 'suite (2)', 'amber', 'birch']]);
    expect(shown(projectGroups(list, true, [suite]))).toEqual([['', 'Folder 1 (2)', 'Project 1', 'Project 3', 'Project 2']]);
  });
  it('lists each repository once, under its deepest folder', () => {
    const nest = [at('e', '~/w/x/e'), at('a', '~/w/os/a'), at('f', '~/w/y/f'), at('b', '~/w/os/b')];
    const folders = [{ id: 'folder/w~1', name: 'w', path_label: '~/w', repos: ['e', 'a', 'f', 'b'] }, { id: 'folder/os~2', name: 'os', path_label: '~/w/os', repos: ['a', 'b'] }];
    expect(shown(projectGroups(nest, false, folders))).toEqual([['~/w', 'w (4)', 'e', 'f'], ['~/w/os', 'os (2)', 'a', 'b']]);
  });
  it('cuts a long folder name and keeps the number', () => {
    const long = { ...suite, name: 'open-source-mirrors' };
    const entry = projectGroups(list, false, [long])[0].choices[0];
    expect(entry.label).toBe('open-source\u2026 (2)');
    expect(entry.full).toBe('open-source-mirrors, 2 repositories');
    expect(projectGroups(list, false, [{ ...suite, name: 'opensources' }])[0].choices[0].label).toBe('opensources (2)');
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
