import { describe, expect, it } from 'vitest';
import { labelEvery, latencyRows, logAt, perDay, ticks } from './chart';

const q = (action: string, latency_ms: number) => ({ action, latency_ms });

describe('column chart', () => {
  it('picks a few round ticks that hold the highest column', () => {
    expect(ticks(27)).toEqual({ step: 10, top: 30 });
    expect(ticks(3)).toEqual({ step: 1, top: 3 });
    expect(ticks(0)).toEqual({ step: 1, top: 1 });
    expect(ticks(5200)).toEqual({ step: 2000, top: 6000 });
  });

  it('labels about every fourth day of a month, and fewer when narrow or long', () => {
    expect(labelEvery(36, 30)).toBe(4);
    expect(labelEvery(10, 30)).toBe(7);
    expect(labelEvery(12, 90)).toBe(10);
    expect(labelEvery(150, 7)).toBe(1);
  });

  it('counts calls on the days of the window', () => {
    expect(perDay(['2026-01-14', '2026-01-15'], [{ at: '2026-01-15T10:00:00' }, { at: '2026-01-15T11:00:00' }, { at: '2025-01-01T00:00:00' }])).toEqual([0, 2]);
  });
});

describe('answer times', () => {
  it('keeps every look-up, by kind, most asked first', () => {
    const rows = latencyRows([q('callers', 40), q('search', 10), q('search', 30), q('search', 20), q('', 5)]);
    expect(rows.map((r) => [r.label, r.values.length, r.median])).toEqual([['Search', 4, 10], ['Callers', 1, 40]]);
    expect(rows.reduce((n, r) => n + r.values.length, 0)).toBe(5);
  });

  it('gathers kinds with few look-ups into one row, last, when asked', () => {
    const lookups = [q('search', 1), q('search', 2), q('search', 3), q('explore', 40), q('context', 10), q('semantic', 5), q('semantic', 6), q('semantic', 7)];
    expect(latencyRows(lookups, 3).map((r) => [r.label, r.values.length, r.median])).toEqual([['Search', 3, 2], ['Meaning', 3, 6], ['Other', 2, 10]]);
    expect(latencyRows(lookups).map((r) => r.label)).toEqual(['Search', 'Meaning', 'Context', 'Explore']);
  });

  it('gives the middle 90% for a band', () => {
    const [r] = latencyRows(Array.from({ length: 100 }, (_, i) => q('search', i + 1)));
    expect([r.p5, r.median, r.p95]).toEqual([5, 50, 95]);
  });

  it('places a time on a log axis', () => {
    expect(logAt(0, 10000)).toBe(0);
    expect(logAt(100, 10000)).toBe(0.5);
    expect(logAt(10000, 10000)).toBe(1);
  });
});
