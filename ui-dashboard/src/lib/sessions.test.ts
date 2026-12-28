import { describe, expect, it } from 'vitest';
import type { Daily, SessionRow } from '@/api/types';
import { actionOf, actionsBySession, foldSessions, sessionName } from './sessions';

const row = (id: string, client: string, started_at: string, title = '', n = 1): SessionRow => ({ id, title, title_source: title ? 'prompt' : 'none', client, started_at, duration_s: 1, lookups: Array(n).fill('unknown'), searched_again: 0 });

describe('session names', () => {
  it('reads the action from the question the server wrote', () => {
    expect(['A callers look-up (the question was not recorded)', 'Who calls X?', 'What does X call?', 'What breaks if X changes?', 'Show X', 'Find X', 'something else'].map(actionOf))
      .toEqual(['callers', 'callers', 'callees', 'impact', 'read', 'search', '']);
  });

  it('collects the actions of each session from the daily look-ups', () => {
    const q = (session_id: string, question: string) => ({ id: question, session_id, question, verdict: 'unknown' });
    const days = [{ lookups: [q('a', 'Find X'), q('a', 'Who calls X?'), q('a', 'Find Y'), q('b', 'Show Z')] }] as Daily[];
    expect(actionsBySession(days)).toEqual({ a: ['search', 'callers'], b: ['read'] });
  });

  it('names a session from what is known', () => {
    expect(sessionName(row('a', 'claude-code', '2026-01-15T09:00:00Z', 'Who calls X?'), [])).toBe('Who calls X?');
    expect(sessionName(row('a', 'claude-code', '2026-01-15T09:00:00Z', '', 3), ['search', 'callers'])).toBe('3 look-ups by Claude Code: search, callers');
    expect(sessionName(row('a', 'scripts', '2026-01-15T09:00:00Z'), [])).toBe('1 look-up by a script');
  });

  it('groups by day and folds identical unnamed sessions of one minute', () => {
    const list = [row('a', 'scripts', '2026-01-16T09:00:40'), row('b', 'scripts', '2026-01-16T09:00:20'), row('c', 'scripts', '2026-01-16T09:00:10'), row('d', 'scripts', '2026-01-16T08:59:00'), row('e', 'codex', '2026-01-15T10:00:00', 'Named'), row('f', 'codex', '2026-01-15T10:00:00', 'Named')];
    const days = foldSessions(list, { a: ['search'], b: ['search'], c: ['search'], d: ['search'] });
    expect(days.map((d) => [d.day, d.rows.map((r) => r.sessions.map((s) => s.id).join(''))])).toEqual([['2026-01-16', ['abc', 'd']], ['2026-01-15', ['e', 'f']]]);
  });
});
