import { describe, expect, it } from 'vitest';
import { basisText, overviewHeadline, sessionHeadline, sessionSummary, verdictLabel, verdictKind, causeHeadline } from './verdict';

describe('verdict text', () => {
  it('names each verdict and never shows unknown as success', () => {
    expect(['full', 'partial', 'none', 'unknown'].map(verdictLabel)).toEqual(['Full answer', 'Incomplete', 'No answer', 'Not checked']);
    expect(verdictKind('unknown')).toBe('unknown');
    expect(verdictLabel('something new')).toBe('Not checked');
    expect(verdictKind('something new')).toBe('unknown');
  });

  it('says what a verdict rests on', () => {
    expect(basisText('compared')).toBe('Checked against a plain search');
    expect(basisText('next step')).toBe('Judged from what the agent did next');
    expect(basisText('answer itself')).toBe('Judged from the answer itself');
    expect(basisText('none')).toBe('Nothing to judge it by');
  });

  it('counts full answers and names the unknown ones', () => {
    expect(sessionSummary(['full', 'partial', 'none'])).toBe('1 of 3 in full');
    expect(sessionSummary(['full', 'unknown', 'unknown'])).toBe('1 of 3 in full, 2 not checked');
    expect(sessionHeadline(['full', 'partial', 'none'])).toBe('LeanKG fully answered 1 of 3 questions in this session');
    expect(sessionHeadline(['unknown'])).toBe('LeanKG fully answered 0 of 1 question in this session, 1 not checked');
    expect(sessionHeadline([])).toBe('No look-ups in this session');
  });

  it('gives no percentage without data', () => {
    expect(overviewHeadline({ lookups: 0, first_time: 0, second_search: 0, failed: 0 })).toBe('No data yet: no look-ups in this period');
  });

  it('says first time only when the basis is known', () => {
    expect(overviewHeadline({ lookups: 1000, first_time: 770, second_search: 130, failed: 100 }))
      .toBe('Agents looked things up 1,000 times. 77% were answered.');
    expect(overviewHeadline({ lookups: 1000, first_time: 770, second_search: 130, failed: 100, unknown: 0 }))
      .toBe('Agents looked things up 1,000 times. 77% were answered the first time.');
    expect(overviewHeadline({ lookups: 10, first_time: 8, second_search: 1, failed: 1, unknown: 3 }))
      .toBe('Agents looked things up 10 times. 50% were answered the first time, 3 were not checked.');
    expect(overviewHeadline({ lookups: 1, first_time: 1, second_search: 0, failed: 0, unknown: 0 }))
      .toBe('Agents looked things up 1 time. 100% were answered the first time.');
  });

  it('names the most common failure', () => {
    expect(causeHeadline(88, [{ title: 'The answer was cut short', count: 10 }, { title: 'The index was out of date', count: 37 }]))
      .toBe('88 look-ups failed. The most common reason: the index was out of date.');
    expect(causeHeadline(0, [])).toBe('No look-up failed in this period');
  });
});
