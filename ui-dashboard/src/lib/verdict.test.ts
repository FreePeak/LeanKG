import { describe, expect, it } from 'vitest';
import { basisText, failuresHeadline, judgedSentence, sessionHeadline, sessionSummary, verdictKind, verdictLabel, waitSentence } from './verdict';

const totals = (lookups: number, first_time: number, second_search: number, failed: number, unknown?: number) => ({ lookups, first_time, second_search, failed, unknown });

describe('verdict text', () => {
  it('names each verdict and never shows unknown as success', () => {
    expect(['full', 'partial', 'none', 'unknown'].map(verdictLabel)).toEqual(['Full answer', 'Incomplete', 'No answer', 'Not checked']);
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
    expect(sessionHeadline(['full', 'partial', 'none'])).toBe('LeanKG fully answered 1 of 3 questions in this session');
    expect(sessionHeadline(['unknown'])).toBe('LeanKG fully answered 0 of 1 question in this session, 1 not checked');
    expect(sessionHeadline([])).toBe('No look-ups in this session');
  });

  it('counts only judged look-ups in the overview sentence', () => {
    expect(judgedSentence(totals(50, 0, 11, 14, 25))).toBe('25 of 50 look-ups could be judged. 0 were answered in full, 11 in part, 14 failed.');
    expect(judgedSentence(totals(0, 0, 0, 0, 0))).toBe('No look-ups in this period');
    expect(judgedSentence(totals(3, 0, 0, 0, 3))).toBe('None of the 3 look-ups could be judged.');
    expect(judgedSentence(totals(1, 0, 0, 0, 1))).toBe('The one look-up could not be judged.');
    expect(judgedSentence(totals(1, 1, 0, 0, 0))).toBe('The one look-up could be judged. 1 was answered in full, 0 in part, 0 failed.');
    expect(judgedSentence(totals(12, 9, 2, 1, 0))).toBe('All 12 look-ups could be judged. 9 were answered in full, 2 in part, 1 failed.');
  });

  it('gives a share only from 20 judged look-ups on, and only of judged ones', () => {
    expect(judgedSentence(totals(30, 14, 3, 2, 11))).not.toContain('%');
    expect(judgedSentence(totals(1000, 600, 130, 70, 200))).toBe('800 of 1,000 look-ups could be judged. 600 (75%) were answered in full, 130 in part, 70 failed.');
  });

  it('claims nothing about judging when the server does not say', () => {
    expect(judgedSentence(totals(10, 5, 1, 1))).toBe('10 look-ups. 5 were answered or not checked, 1 in part, 1 failed.');
  });

  it('names the largest group of failures in plain words', () => {
    expect(failuresHeadline(14, { title: 'The project is not indexed.', count: 9 })).toBe('14 look-ups failed, 9 of them for one reason: the project is not indexed');
    expect(failuresHeadline(1, { title: 'Nothing found', count: 1 })).toBe('1 look-up failed: nothing found');
    expect(failuresHeadline(3, { title: 'LeanKG has no action with that name.', count: 3 })).toBe('3 look-ups failed, all of them: LeanKG has no action with that name');
    expect(failuresHeadline(0)).toBe('No look-up failed in this period');
  });

  it('writes the typical and the slow wait', () => {
    expect(waitSentence(50, 20141.9)).toEqual({ value: '50 ms', note: 'the slowest 5% take 20 s or more' });
    expect(waitSentence(null, null)).toEqual({ value: 'Not measured', note: '' });
  });
});
