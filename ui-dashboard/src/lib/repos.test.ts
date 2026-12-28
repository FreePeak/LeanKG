import { describe, expect, it } from 'vitest';
import type { IndexJob, RepoFacts } from '@/api/types';
import { allIndexedText, batchText, indexLabel, newOnes, repoNote, tickedText, twiceText } from './repos';

const repo = (path: string, over: Partial<RepoFacts> = {}): RepoFacts => ({ path, files: 3, no_commits: false, indexed: false, indexed_at: null, part_of: '', ...over });
const job = (name: string, state: IndexJob['state'], first = true): IndexJob => ({ project: '', name, root: `/s/${name}`, rebuild: false, first, state, seconds: 1, files: 0, reason: '', batch: '/s' });

describe('a folder of repositories', () => {
  const list = [repo('amber', { indexed: true }), repo('birch'), repo('cedar', { files: 1 }), repo('dune', { files: 0, no_commits: true })];
  it('ticks the new ones', () => expect(newOnes(list)).toEqual(['birch', 'cedar']));
  it('counts what is ticked', () => {
    expect(tickedText(list.slice(1, 3))).toBe('2 repositories, 4 tracked files');
    expect(tickedText([repo('x', { files: -1 })])).toBe('1 repository');
    expect(indexLabel(1)).toBe('Index 1 repository');
    expect(indexLabel(3)).toBe('Index 3 repositories');
  });
  it('says when the state was not read in time', () => {
    expect(repoNote(repo('late', { indexed: null }))).toBe('3 tracked files, not read in time');
  });

  it('says when all are indexed', () => {
    expect(allIndexedText(list)).toBe('');
    expect(allIndexedText(Array.from({ length: 4 }, (_, i) => repo(`r${i}`, { indexed: true })))).toBe('All 4 repositories are indexed');
  });
  it('describes a row', () => {
    expect(repoNote(list[1])).toBe('3 tracked files');
    expect(repoNote(list[3])).toBe('no commits yet');
    expect(repoNote(list[0])).toBe('3 tracked files, indexed');
  });
  it('warns of code stored twice', () => expect(twiceText('shop')).toBe('This folder is already part of the project shop; its code would be stored twice.'));
  it('shows progress, then the result', () => {
    const name = (j: IndexJob) => j.name;
    expect(batchText([job('a', 'done'), job('b', 'failed'), job('c', 'running'), job('d', 'waiting')], name)).toBe('3 of 4, c');
    expect(batchText([job('a', 'waiting'), job('b', 'waiting')], name)).toBe('0 of 2 indexed, waiting for another run');
    expect(batchText([job('a', 'done'), job('b', 'failed'), job('c', 'done')], name)).toBe('2 of 3 indexed, 1 failed');
    expect(batchText([job('a', 'done'), job('b', 'stopped'), job('c', 'stopped')], name)).toBe('1 of 3 indexed, 2 stopped');
  });
});
