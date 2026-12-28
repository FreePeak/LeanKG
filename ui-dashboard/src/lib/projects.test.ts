import { describe, expect, it } from 'vitest';
import type { Project } from '@/api/types';
import { projectChoices } from './projects';

const project = (id: string, name: string, path_label: string, state: Project['index']['state']): Project => ({ id, name, path_label, lookups: 1, index: { state, indexed_at: null, files_changed: null } });

describe('project choices', () => {
  const list = [project('1', 'shop', '~/code/shop', 'fresh'), project('2', 'app', '~/old/app', 'not_indexed'), project('3', 'app', '~/new/app', 'unknown')];

  it('says which projects are indexed and tells two of one name apart', () => {
    expect(projectChoices(list, false).map((g) => [g.title, g.items.map((p) => p.label)])).toEqual([
      ['Indexed', ['shop']],
      ['Recorded look-ups, no index open here', ['app (in old)', 'app (in new)']],
    ]);
  });

  it('shows no name, folder or path when names are hidden', () => {
    const shown = JSON.stringify(projectChoices(list, true));
    expect(shown).not.toMatch(/shop|app|old|new|code/);
    expect(projectChoices(list, true).flatMap((g) => g.items.map((p) => p.label))).toEqual(['Project 1', 'Project 2', 'Project 3']);
  });
});
