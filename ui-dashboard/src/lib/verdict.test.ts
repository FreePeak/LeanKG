import { describe, expect, it } from 'vitest';
import { basisText, failuresHeadline, cannotReasons, dayCounts, overviewHeadline, sessionSummary, verdictKind, verdictLabel } from './verdict';

const j = (full: number, partial: number, failed: number, before_mark = 0, no_claim = 0) => ({ judged: full + partial + failed, full, partial, failed, cannot_judge: { before_mark, no_claim } });

describe('verdict text', () => {
  it('names each verdict and never shows unknown as success', () => {
    expect(['full', 'partial', 'none', 'unknown'].map(verdictLabel)).toEqual(['Answered in full', 'Answered in part', 'Failed', 'Cannot be judged']);
    expect(verdictLabel('something new')).toBe('Cannot be judged');
    expect(verdictKind('something new')).toBe('unknown');
  });

  it('says what a verdict rests on', () => {
    expect(basisText('next step')).toBe('Judged from what the agent did next');
    expect(basisText('answer itself')).toBe('Judged from the answer itself');
    expect(basisText('none')).toBe('Nothing to judge it by');
  });

  it('counts full answers and names the unknown ones', () => {
    expect(sessionSummary(['full', 'partial', 'none'])).toBe('1 of 3 in full');
    expect(sessionSummary(['full', 'unknown', 'unknown'])).toBe('1 of 3 in full, 2 cannot be judged');
  });

  it('leads with the judged look-ups and leaves the rest out', () => {
    expect(overviewHeadline(j(0, 11, 14, 20, 5))).toEqual({ lead: '0 of 25 judged look-ups were answered in full,', rest: '11 in part, 14 failed.' });
    expect(overviewHeadline(j(1, 0, 0))).toEqual({ lead: '1 of 1 judged look-up was answered in full,', rest: '0 in part, 0 failed.' });
    expect(overviewHeadline(j(0, 1, 0)).lead).toBe('0 of 1 judged look-up was answered in full,');
    expect(overviewHeadline(j(0, 0, 0))).toEqual({ lead: 'No look-ups in this period.', rest: '' });
  });

  it('says in one sentence why nothing could be judged, with no "0 of 0"', () => {
    expect(overviewHeadline(j(0, 0, 0, 49))).toEqual({ lead: 'No look-up can be judged yet:', rest: '49 were recorded before LeanKG stored whether an answer was complete.' });
    expect(overviewHeadline(j(0, 0, 0, 0, 1))).toEqual({ lead: 'No look-up can be judged yet:', rest: '1 does not say whether it is complete, such as a text search.' });
    expect(overviewHeadline(j(0, 0, 0, 1, 3))).toEqual({ lead: 'No look-up can be judged yet:', rest: '1 was recorded before LeanKG stored whether an answer was complete, and 3 do not say whether they are complete, such as a text search.' });
  });

  it('names the two reasons in short', () => {
    expect(cannotReasons({ before_mark: 49, no_claim: 1 })).toBe('49 older records, 1 such as a text search');
    expect(cannotReasons({ before_mark: 1, no_claim: 0 })).toBe('1 older record');
    expect(cannotReasons({ before_mark: 0, no_claim: 0 })).toBe('');
  });

  it('counts a look-up that cannot be judged as that, whatever its verdict', () => {
    const l = (verdict: string, judged: boolean) => ({ verdict, judged });
    expect(dayCounts([l('full', true), l('partial', true), l('none', true), l('none', false), l('partial', false), l('unknown', false)])).toEqual([1, 1, 1, 3]);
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
