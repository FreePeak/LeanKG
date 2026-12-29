import { describe, expect, it } from 'vitest';
import { basisText, failuresHeadline, overviewHeadline, sessionSummary, verdictKind, verdictLabel } from './verdict';

const totals = (lookups: number, first_time: number, second_search: number, failed: number, unknown?: number) => ({ lookups, first_time, second_search, failed, unknown });

describe('verdict text', () => {
  it('names each verdict and never shows unknown as success', () => {
    expect(['full', 'partial', 'none', 'unknown'].map(verdictLabel)).toEqual(['Answered in full', 'Answered in part', 'Failed', 'Not checked']);
    expect(verdictLabel('something new')).toBe('Not checked');
    expect(verdictKind('something new')).toBe('unknown');
  });

  it('says what a verdict rests on', () => {
    expect(basisText('next step')).toBe('Judged from what the agent did next');
    expect(basisText('answer itself')).toBe('Judged from the answer itself');
    expect(basisText('none')).toBe('Nothing to judge it by');
  });

  it('counts full answers and names the unknown ones', () => {
    expect(sessionSummary(['full', 'partial', 'none'])).toBe('1 of 3 in full');
    expect(sessionSummary(['full', 'unknown', 'unknown'])).toBe('1 of 3 in full, 2 not checked');
  });

  it('leads with the judged look-ups and leaves the rest out', () => {
    expect(overviewHeadline(totals(50, 0, 11, 14, 25))).toEqual({ lead: '0 of 25 judged look-ups were answered in full,', rest: '11 in part, 14 failed.' });
    expect(overviewHeadline(totals(1, 1, 0, 0, 0))).toEqual({ lead: '1 of 1 judged look-up was answered in full,', rest: '0 in part, 0 failed.' });
    expect(overviewHeadline(totals(0, 0, 0, 0, 0))).toEqual({ lead: 'No look-ups in this period.', rest: '' });
    expect(overviewHeadline(totals(3, 0, 0, 0, 3))).toEqual({ lead: 'None of the 3 look-ups could be judged.', rest: '' });
    expect(overviewHeadline(totals(1, 0, 0, 0, 1))).toEqual({ lead: 'The one look-up could not be judged.', rest: '' });
    expect(overviewHeadline(totals(10, 5, 1, 1))).toEqual({ lead: '10 look-ups.', rest: '5 answered or not checked, 1 in part, 1 failed.' });
  });

  it('names the reasons that share the top of the failures', () => {
    const g = (title: string, count: number) => ({ title, count });
    expect(failuresHeadline(14, [g('Memory was searched without a question', 4), g('The project was not indexed', 4), g('Nothing was found', 2)]))
      .toEqual({ lead: '14 look-ups failed.', rest: 'Most often, memory was searched without a question or the project was not indexed.' });
    expect(failuresHeadline(5, [g('The project was not indexed', 3), g('Nothing was found', 2)]).rest).toBe('Most often, the project was not indexed.');
    expect(failuresHeadline(3, [g('LeanKG refused the call', 3)]).rest).toBe('In every case, LeanKG refused the call.');
    expect(failuresHeadline(0, [])).toEqual({ lead: 'No look-up failed in this period.', rest: '' });
  });
});
