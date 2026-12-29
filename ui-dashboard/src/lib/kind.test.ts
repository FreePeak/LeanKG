import { describe, expect, it } from 'vitest';
import { hiddenLine, kindOf } from './kind';
import { parseHash, patch, toHash } from './url';

describe('who asked', () => {
  it('shows agents unless the URL says otherwise', () => {
    expect(kindOf(parseHash(''))).toBe('agents');
    expect(kindOf(parseHash('#/sessions?kind=scripts'))).toBe('scripts');
    expect(kindOf(parseHash('#/overview?kind=all'))).toBe('all');
    expect(kindOf(parseHash('#/overview?kind=robots'))).toBe('agents');
    // A link that names one client shows that client, whichever kind it is.
    expect(kindOf(parseHash('#/overview?client=scripts'))).toBe('all');
  });

  it('keeps the choice in the URL and across pages', () => {
    expect(toHash(parseHash('#/sessions?kind=scripts&days=7'))).toBe('#/sessions?kind=scripts&days=7');
    expect(patch(parseHash('#/overview?kind=all'), { page: 'sessions' }).kind).toBe('all');
  });

  it('says how many look-ups the choice hides', () => {
    expect(hiddenLine(39, 'agents')).toBe('39 look-ups by scripts are hidden.');
    expect(hiddenLine(1, 'scripts')).toBe('1 look-up by agents is hidden.');
    expect(hiddenLine(0, 'agents')).toBe('');
    expect(hiddenLine(5, 'all')).toBe('');
  });
});
