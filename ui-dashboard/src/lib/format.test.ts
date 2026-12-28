import { describe, expect, it } from 'vitest';
import { fmtMs } from './format';

describe('durations', () => {
  it('writes them as people do', () => {
    expect([0, 50, 50.4, 999, 3800, 4000, 9960, 20141.9, 89000, 150000].map(fmtMs)).toEqual(['<1 ms', '50 ms', '50 ms', '999 ms', '3.8 s', '4 s', '10 s', '20 s', '89 s', '3 min']);
  });
});

