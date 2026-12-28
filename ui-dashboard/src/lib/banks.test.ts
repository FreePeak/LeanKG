import { describe, expect, it } from 'vitest';
import type { Project } from '@/api/types';
import { bankRows, projectBank } from './banks';

const project = (name: string, local_root?: string): Project => ({ id: name, name, path_label: name, local_root, lookups: 0, index: { state: 'fresh', indexed_at: null, files_changed: null } });
const bank = (name: string, recalls: number, written = 0) => ({ bank: name, recalls, hit_rate: 0.5, written, never_recalled_share: 0 });

describe('memory banks', () => {
  it('derives the bank of a project as the server does', async () => {
    // sha256("-srv-demo-shop"), first 16 hex digits.
    expect(await projectBank('/srv/demo.shop')).toBe('cc-p-e4419011824c664f');
  });

  it('names banks by project, sorts by recalls and folds the idle ones', () => {
    const r = bankRows([bank('cc-p-aaaaaaaaaaaaaaaa', 0), bank('cc-p-bbbbbbbbbbbbbbbb', 2), bank('cc-p-cccccccccccccccc', 9), bank('cc-global', 1), bank('cc-p-dddddddddddddddd', 0, 3)], { 'cc-p-cccccccccccccccc': 'shop' });
    expect(r.rows.map((x) => [x.name, x.short])).toEqual([['shop', ''], ['Unnamed project', 'bbbbbbbb'], ['All projects', ''], ['Unnamed project', 'dddddddd']]);
    expect(r.idle).toBe(1);
    expect(project('a').name).toBe('a');
  });
});
