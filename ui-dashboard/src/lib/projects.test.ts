import { describe, expect, it } from 'vitest';
import type { Project } from '@/api/types';
import { indexedShares, projectChoices } from './projects';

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
