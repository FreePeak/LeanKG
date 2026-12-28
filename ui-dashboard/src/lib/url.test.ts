import { describe, expect, it } from 'vitest';
import { parseHash, toHash, patch } from './url';

describe('url state', () => {
  it('defaults an empty hash to the overview, 30 days, 2 steps', () => {
    expect(parseHash('')).toEqual({ page: 'overview', days: 30, depth: 2 });
    expect(toHash(parseHash(''))).toBe('#/overview');
  });

  it('round-trips every field so reload and shared links work', () => {
    const s = {
      page: 'sessions', project: 'p 1', days: 7, client: 'claude-code', session: 'claude-code:a/b', lookup: '42', depth: 3,
    } as const;
    expect(parseHash(toHash(s))).toEqual(s);
    const m = { page: 'map', days: 30, depth: 1, symbol: 'internal/core/budget.go::QueryAnswer' } as const;
    expect(parseHash(toHash(m))).toEqual(m);
  });

  it('drops values it does not know instead of passing them to the API', () => {
    expect(parseHash('#/nope?days=12&depth=9')).toEqual({ page: 'overview', days: 30, depth: 2 });
  });

  it('keeps project, window and client when the page changes and drops page details', () => {
    const from = parseHash('#/sessions?project=a&days=7&client=agy&session=s&lookup=l');
    expect(patch(from, { page: 'failures' })).toEqual({ page: 'failures', project: 'a', days: 7, client: 'agy', depth: 2 });
  });

  it('forgets session, symbol and day of the old project and opens Overview when the project changes', () => {
    const from = parseHash('#/map?project=a&symbol=X&depth=3');
    expect(patch(from, { project: 'b' })).toEqual({ page: 'overview', project: 'b', days: 30, depth: 3 });
  });

  it('forgets the look-up when another session is chosen', () => {
    const from = parseHash('#/sessions?session=s&lookup=l');
    expect(patch(from, { session: 't' }).lookup).toBeUndefined();
  });
});

describe('links from before Measurements', () => {
  it('opens a section of the old overview at Measurements', () => {
    expect(parseHash('#/overview?section=usage')).toMatchObject({ page: 'measurements', section: 'usage' });
    expect(parseHash('#/overview?day=2026-01-15').page).toBe('overview');
    expect(parseHash('#/knowledge').page).toBe('knowledge');
  });
});
