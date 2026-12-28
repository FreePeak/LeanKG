import { describe, expect, it } from 'vitest';
import { memoryHeadline } from './knowledge';

const bank = (recalls: number, hit_rate: number) => ({ bank: 'b', recalls, hit_rate, written: 0, never_recalled_share: 0 });

describe('memory and rules sentence', () => {
  it('weighs each bank by its recalls', () => {
    expect(memoryHeadline([bank(30, 1), bank(10, 0.6), bank(0, 0)], { sources: [], harnesses: [] }))
      .toEqual({ lead: '90% of 40 recalls found something.', rest: 'No shared rules are set up yet.' });
    expect(memoryHeadline([], undefined)).toEqual({ lead: 'No memory recall was recorded in this period.', rest: '' });
    expect(memoryHeadline([bank(1, 1)], { sources: [{ name: 'h', path_label: 'h' }], harnesses: [{ name: 'codex', in_sync: 1, differs: 0, missing: 0, unsupported: 0 }] }).rest)
      .toBe('Every agent has your rules and skills.');
  });
});
