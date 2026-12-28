// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { IndexJob } from '@/api/types';
import type { View } from '@/view';
import { Chooser } from './projects';

const running: IndexJob = { project: '', name: 'one', root: '/h/one', rebuild: false, first: true, state: 'running', seconds: 9, files: 0, reason: '' };

function view(jobs: IndexJob[]): View {
  const post = async (path: string, body: unknown) => {
    const at = (body as { path: string }).path;
    if (path === 'index/folders') return { path: '/h', parent: '', limit: 500, cut: false, entries: ['one', 'two'].map((name) => ({ name, git: true, indexed: false })) };
    if (path === 'index/folder') return { path: at, git: true, files: 2, more: false, indexed: false, refusal: '' };
    return undefined;
  };
  return { url: {}, caps: { projects: [] }, go: () => {}, runs: { status: { actions: true, csrf_token: 't', running: true, jobs }, error: '', post } } as unknown as View;
}

const choose = async (name: string) => fireEvent.click(await screen.findByRole('button', { name: new RegExp(`^${name}`) }));

describe('the folder chooser during a run', () => {
  afterEach(cleanup);
  it('shows the run of the folder on screen only, and lets another be queued', async () => {
    render(<Chooser view={view([running])} onClose={() => {}} />);
    await choose('one');
    expect((await screen.findByRole('status')).textContent).toBe('one: Indexing, 9 s');
    await choose('two');
    expect(await screen.findByRole('button', { name: 'Index this folder' })).toBeTruthy();
    expect(screen.queryByRole('status')).toBeNull();
  });
  it('says what a queued folder waits for', async () => {
    render(<Chooser view={view([running, { ...running, name: 'two', root: '/h/two', state: 'waiting', seconds: 0 }])} onClose={() => {}} />);
    await choose('two');
    expect((await screen.findByRole('status')).textContent).toBe('two: waits for one');
  });
});
