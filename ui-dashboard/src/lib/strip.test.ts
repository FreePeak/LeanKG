import { describe, expect, it } from 'vitest';
import type { Daily } from '@/api/types';
import { stripLayout } from './strip';

const day = (i: number, full = 0, failed = 0): Daily => ({ date: new Date(Date.UTC(2026, 0, 1 + i)).toISOString().slice(0, 10), first_time: full, second_search: 0, failed, unknown: 0, by_client: {}, lookups: Array.from({ length: full + failed }, (_, k) => ({ id: `${i}-${k}`, session_id: 's', question: 'Find X', verdict: k < full ? 'full' : 'none' })) });
const days = (counts: number[]) => counts.map((n, i) => day(i, n));

describe('strip layout', () => {
  it('shortens runs of empty days into one break', () => {
    const l = stripLayout(days([0, 0, 0, 0, 2, 0, 1, 0, 0, 0, 0, 0, 3]), 30, 900);
    expect(l.slots.map((s) => (s.kind === 'gap' ? `gap${s.days}` : s.day.date.slice(8)))).toEqual(['gap4', '05', '06', '07', 'gap5', '13']);
  });

  it('draws marks up to 12 a day, and columns beyond that or for 90 days', () => {
    expect(stripLayout(days([12, 3]), 30, 900).mode).toBe('marks');
    expect(stripLayout(days([13, 3]), 30, 900).mode).toBe('columns');
    expect(stripLayout(days([1, 3]), 90, 900).mode).toBe('columns');
  });

  it('never lets two day labels collide, and labels the last day', () => {
    for (const width of [320, 700, 1100]) {
      for (const counts of [Array(30).fill(1), Array(90).fill(1), [1, 0, 0, 0, 0, 1], [2]]) {
        const l = stripLayout(days(counts), counts.length > 30 ? 90 : 30, width);
        const labels = l.slots.flatMap((s) => (s.kind === 'day' && s.label ? [s.x + s.w / 2] : []));
        labels.slice(1).forEach((x, i) => expect(x - labels[i]).toBeGreaterThanOrEqual(56));
        const last = l.slots[l.slots.length - 1];
        expect(last.kind === 'day' && last.label).toBeTruthy();
        expect(last.x + last.w).toBeLessThanOrEqual(width + 0.5);
      }
    }
  });

  it('keeps a mark narrow and readable', () => {
    const l = stripLayout(days([3]), 30, 1200);
    expect(l.slots[0].w).toBeLessThanOrEqual(64);
    expect(stripLayout([], 30, 900).slots).toEqual([]);
  });
});
