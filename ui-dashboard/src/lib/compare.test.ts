import { describe, expect, it } from 'vitest';
import { compareView } from './compare';

const row = (path: string, leankg: boolean, plain: boolean, line = 3) => ({ path, line, text: 'x()', leankg, plain });
const base = {
  question: 'Who calls X?',
  leankg: { found: 2, lines: 3, tokens: 100, source: 'recorded' },
  plain: { found: 3, lines: 9, tokens: 400, pattern: 'X(' },
  rows: [row('a', true, true), row('b', false, true), row('c', true, false)],
  only_leankg: 1, noise_lines: 4, truncated: false, basis: '',
};

describe('compare table', () => {
  it('counts the places LeanKG missed and filters to them', () => {
    const v = compareView(base, 'missed');
    expect(v.missed).toBe(1);
    expect(v.total).toBe(3);
    expect(v.rows.map((r) => r.path)).toEqual(['b']);
    expect(compareView(base, 'all').rows).toHaveLength(3);
    expect(v.heading).toBe('LeanKG missed 1 place that a plain search shows');
  });

  it('claims less to read only when it measured less', () => {
    const rows = [row('a', true, true)];
    expect(compareView({ ...base, rows }, 'all').heading).toBe('LeanKG found everything, with less to read');
    expect(compareView({ ...base, rows, leankg: { ...base.leankg, tokens: 900 } }, 'all').heading)
      .toBe('LeanKG found everything, but sent more to read');
  });

  it('does not praise a truncated or empty comparison', () => {
    expect(compareView({ ...base, rows: [row('a', true, true)], truncated: true }, 'all').heading)
      .toBe('Nothing missed in the part that was compared');
    expect(compareView({ ...base, rows: [] }, 'all').heading).toBe('Neither search found anything');
    expect(compareView({ ...base, rows: [row('a', false, true)] }, 'all').heading).toBe('Plain search was the better tool here');
  });
});
