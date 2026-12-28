import { describe, expect, it } from 'vitest';
import type { IndexJob, Project } from '@/api/types';
import { chosenProject, codeSelector } from './projects';
import { jobText, safeReason, waitsText } from './runs';

const job = (over: Partial<IndexJob>): IndexJob => ({ project: 'a', name: 'a', root: '/r', rebuild: false, first: false, state: 'done', seconds: 2, files: 3, reason: '', ...over });
const project = (id: string, indexed_at: string): Project => ({ id, name: id, path_label: id, lookups: 0, index: { state: 'fresh', indexed_at, files_changed: 0 } });

describe('index runs', () => {
  it('says each state in words', () => {
    expect(jobText(job({}))).toBe('Update done: 3 files read in 2 s');
    expect(jobText(job({ state: 'running' }))).toBe('Updating, 2 s');
    expect(jobText(job({ state: 'running', rebuild: true }))).toBe('Rebuilding, 2 s');
    expect(jobText(job({ state: 'running', first: true }))).toBe('Indexing, 2 s');
    expect(jobText(job({ first: true }))).toBe('Index done: 3 files read in 2 s');
    expect(jobText(job({ state: 'stopped' }))).toContain('stopped');
  });
  it('says what waits behind the running run', () => {
    const running = job({ state: 'running' });
    expect(waitsText([running, job({ state: 'waiting', rebuild: true })])).toBe('A rebuild waits');
    expect(waitsText([running, job({ state: 'waiting' })])).toBe('An update waits');
    expect(waitsText([running])).toBe('');
    expect(waitsText([job({ state: 'waiting', rebuild: true })])).toBe('');
  });
  it('keeps folders out of a reason while names are hidden', () => {
    expect(safeReason('open /home/u/shop/x.go: denied', true)).toBe('open a folder: denied');
    expect(safeReason('open /home/u/x: denied', false)).toContain('/home/u/x');
  });
  it('shows the project of the URL, else the last chosen, else the newest', () => {
    const list = [project('old', '2026-01-01T00:00:00Z'), project('new', '2026-02-01T00:00:00Z')];
    expect(chosenProject(list, 'old', 'new')?.id).toBe('old');
    expect(chosenProject(list, undefined, 'old')?.id).toBe('old');
    expect(chosenProject(list, undefined, 'gone')?.id).toBe('new');
    expect(chosenProject([], undefined, 'gone')).toBeUndefined();
    expect(codeSelector({ ...list[0], local_root: '/r' })).toBe('/r');
  });
});
