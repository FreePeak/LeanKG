// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Comparison } from '@/pages/sessions';
import type { View } from '@/view';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const view: View = { url: { page: 'sessions', days: 7 } as View['url'], go: () => {}, href: () => '#/overview', reloadCaps: () => {} };

describe('the comparison of a look-up', () => {
  it('is not asked for when the question was not recorded', () => {
    const fetch = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal('fetch', fetch);
    render(<Comparison view={view} lookup={{ id: 'c1', query: '' }} />);
    expect(screen.getByText(/No question was recorded for this look-up/)).toBeTruthy();
    expect(fetch).not.toHaveBeenCalled();
  });
  it('is asked for when it was', () => {
    const fetch = vi.fn(() => new Promise<Response>(() => {}));
    vi.stubGlobal('fetch', fetch);
    render(<Comparison view={view} lookup={{ id: 'c2', query: 'ParseOrder' }} />);
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});
