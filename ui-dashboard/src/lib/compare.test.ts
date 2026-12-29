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
    expect(compareView({ ...base, rows }, 'all', 'full').heading).toBe('LeanKG found everything, with less to read');
    expect(compareView({ ...base, rows, leankg: { ...base.leankg, tokens: 900 } }, 'all', 'full').heading)
      .toBe('LeanKG found everything, but sent more to read');
  });

  it('does not praise a truncated or empty comparison', () => {
    expect(compareView({ ...base, rows: [row('a', true, true)], truncated: true }, 'all', 'full').heading)
      .toBe('Nothing missed in the part that was compared');
    expect(compareView({ ...base, rows: [] }, 'all').heading).toBe('Neither search found anything');
    expect(compareView({ ...base, rows: [row('a', false, true)] }, 'all').heading).toBe('Plain search was the better tool here');
  });

  it('promises completeness only for an answer rated full', () => {
    const rows = [row('a', true, true)];
    const heading = (verdict?: string, c = { ...base, rows }) => compareView(c, 'all', verdict).heading;
    expect(heading('partial')).toBe('Plain search found no further places, but the answer is rated incomplete');
    expect(heading('none')).toBe('Plain search found no further places, but this look-up is rated as not answered');
    expect(heading('unknown')).toBe('Plain search found no further places; whether the answer was complete was not checked');
    expect(heading(undefined)).toBe(heading('unknown'));
    expect(heading('partial', { ...base, rows, truncated: true }))
      .toBe('Plain search found no further places in the part that was compared, but the answer is rated incomplete');
    expect(heading('full', { ...base, rows, leankg: { ...base.leankg, source: 'run again' } }))
      .toBe('Plain search found no further places than LeanKG, which was asked again');
  });
});
