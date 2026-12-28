import { describe, expect, it } from 'vitest';
import { changeText, fmtMs } from './format';

describe('durations', () => {
  it('writes them as people do', () => {
    expect([0, 50, 50.4, 999, 3800, 4000, 9960, 20141.9, 89000, 150000].map(fmtMs)).toEqual(['0 ms', '50 ms', '50 ms', '999 ms', '3.8 s', '4 s', '10 s', '20 s', '89 s', '3 min']);
  });
});

describe('change against the period before', () => {
  it('names the direction and the earlier value', () => {
    expect(changeText(12, 10, 'count')).toBe('up from 10');
    expect(changeText(3800, 5000, 'ms')).toBe('down from 5 s');
    expect(changeText(40, 40, 'percent')).toBe('same as before');
    expect(changeText(40, null, 'percent')).toBe('');
    expect(changeText(null, 3, 'count')).toBe('');
  });
});
