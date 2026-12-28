import { describe, expect, it } from 'vitest';
import { memoryHeadline } from './knowledge';

const totals = (recalls: number, rate: number) => ({ kpis: [{ key: 'recall_calls', value: recalls }, { key: 'recall_hit_rate', value: rate }] });

describe('memory and rules sentence', () => {
  it('counts each recall once, as the server does', () => {
    // One recall reads several banks, so the bank rows add up to more than the total.
    const memory = { ...totals(377, 97.08), banks: [{ recalls: 377, hit_rate: 0.97 }, { recalls: 317, hit_rate: 0.99 }] };
    expect(memoryHeadline(memory, { sources: [], harnesses: [] }))
      .toEqual({ lead: '97% of 377 recalls found something.', rest: 'No shared rules are set up yet.' });
    expect(memoryHeadline(totals(0, 0), undefined)).toEqual({ lead: 'No memory recall was recorded in this period.', rest: '' });
    expect(memoryHeadline(totals(1, 100), { sources: [{ name: 'h', path_label: 'h' }], harnesses: [{ name: 'codex', in_sync: 1, differs: 0, missing: 0, unsupported: 0 }] }).rest)
      .toBe('Every agent has your rules and skills.');
  });
});
