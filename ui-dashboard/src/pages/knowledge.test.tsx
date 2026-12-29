// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { parseHash, patch, toHash } from '@/lib/url';
import type { View } from '@/view';
import { KnowledgePage } from './knowledge';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const stub = (recalls: number) => {
  const fetch = vi.fn(async (to: string) => new Response(JSON.stringify(to.includes('/memory')
    ? { kpis: [{ key: 'recall_calls', value: recalls }, { key: 'recall_hit_rate', value: 0 }], banks: [], recent: [] }
    : { sources: [], harnesses: [], items: [], command: '', hint: '' })));
  vi.stubGlobal('fetch', fetch);
  return fetch;
};
const open = (hash: string) => {
  const url = parseHash(hash);
  const view: View = { url, go: () => {}, href: () => '#', runs: { error: '', post: async () => undefined }, addProject: () => {}, reloadCaps: () => {} };
  render(<KnowledgePage view={view} />);
};

describe('the memory page', () => {
  it('asks for the period that is chosen', async () => {
    const fetch = stub(0);
    open('#/knowledge?days=7');
    await screen.findByRole('heading', { level: 1, name: 'No memory recall was recorded in this period. No shared rules are set up yet.' });
    expect(fetch.mock.calls.map((c) => c[0])).toContain('/api/dashboard/v1/memory?days=7');
  });

  it('keeps the period when the page changes', () => {
    const there = patch(parseHash('#/knowledge?days=7'), { page: 'overview' });
    expect(toHash(patch(there, { page: 'knowledge' }))).toBe('#/knowledge?days=7');
  });
});
