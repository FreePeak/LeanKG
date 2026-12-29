// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Comparison } from '@/pages/sessions';
import type { View } from '@/view';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const view: View = { url: { page: 'sessions', days: 7 } as View['url'], go: () => {}, href: () => '#/overview', runs: { error: '', post: async () => undefined }, addProject: () => {}, reloadCaps: () => {} };

describe('the comparison of a look-up', () => {
  it.each([
    ['the question was not recorded; capture level bodies records it', /No question was recorded for this look-up/],
    ['a plain search by name cannot answer what a function calls, so there is nothing to compare', /Nothing to compare: a plain search by name/],
  ])('is not asked for when the look-up says it cannot be: %s', (why, shown) => {
    const fetch = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal('fetch', fetch);
    render(<Comparison view={view} lookup={{ id: 'c1', no_compare: why, verdict: 'full' }} />);
    expect(screen.getByText(shown)).toBeTruthy();
    expect(fetch).not.toHaveBeenCalled();
  });
  it('is asked for otherwise', () => {
    const fetch = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal('fetch', fetch);
    render(<Comparison view={view} lookup={{ id: 'c2', verdict: 'full' }} />);
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});
