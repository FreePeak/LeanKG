import { describe, expect, it } from 'vitest';
import { insightSentence } from './insight';

const say = (key: string, text_values: Record<string, string | number>) => insightSentence({ key: key as 'result', text_values, lookup_ids: [] });

describe('session insight', () => {
  it('words the result, the effect and the cost from server numbers', () => {
    expect(say('result', { full: 2, partial: 1, none: 0, unknown: 1 })).toBe('LeanKG answered 2 questions in full, 1 in part and 1 not checked.');
    expect(say('effect', { used: 0, searched_again: 1, searched_elsewhere: 2 })).toBe('The agent used the answer directly 0 times, searched again 1 time and read files outside the answer 2 times.');
    expect(say('cost', { time_ms: 42, tokens: 310, plain_tokens: 120 })).toBe('It spent 42 ms in LeanKG and received 310 tokens. The plain searches that followed cost about 120 tokens (estimate).');
  });

  it('gives the fix of the most frequent cause, and no sentence without data', () => {
    expect(say('action', { title: 'Nothing found', count: 2, text: 'Re-index the project.', cause: 'not_found' })).toBe('Most frequent problem, 2 times: Nothing found. Re-index the project.');
    expect(say('result', {})).toBe('');
    expect(say('something', { a: 1 })).toBe('');
  });
});
