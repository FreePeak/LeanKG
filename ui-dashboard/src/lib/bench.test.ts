import { describe, expect, it } from 'vitest';
import { benchValue } from './bench';

describe('benchValue', () => {
  it('keeps one decimal below 10 and two below 1, so small averages stay apart', () => {
    expect([0.08, 0.5, 6.4, 7.5, 9.94, 0].map((v) => benchValue('file_reads', v)))
      .toEqual(['0.08', '0.50', '6.4', '7.5', '9.9', '0']);
  });
  it('rounds from 10 up', () => {
    expect(benchValue('turns', 12.4)).toBe('12');
    expect(benchValue('tokens', 12345.6)).toBe('12,346');
  });
});
