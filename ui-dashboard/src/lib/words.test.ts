import { describe, expect, it } from 'vitest';
import { actionWord, questionWords, serverWords } from './words';

describe('words a person reads', () => {
  it('calls a semantic look-up one by meaning', () => {
    expect(['semantic', 'callers', 'agent_recall', ''].map(actionWord)).toEqual(['meaning', 'callers', 'agent recall', 'search']);
    expect(serverWords('Semantic searches by semantic rung')).toBe('Meaning searches by meaning rung');
  });

  it('rewrites only the sentence the server wrote, never a question someone asked', () => {
    expect(questionWords('A semantic look-up (the question was not recorded)')).toBe('A meaning look-up (the question was not recorded)');
    expect(questionWords('Find semantic versioning')).toBe('Find semantic versioning');
  });
});
