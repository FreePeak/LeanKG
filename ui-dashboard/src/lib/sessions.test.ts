import { describe, expect, it } from 'vitest';
import type { Daily, SessionRow } from '@/api/types';
import { actionOf, actionsBySession, foldSessions, sessionLine, sessionName } from './sessions';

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

  it('names a session without repeating its day, and its second line without repeating the name', () => {
    const titled = row('a', 'claude-code', '2026-01-15T14:03:00', 'Who calls X?', 3);
    const bare = row('b', 'claude-code', '2026-01-15T14:03:00');
    expect([sessionName(titled, ['callers']), sessionLine(titled)]).toEqual(['Who calls X?', 'Claude Code, 14:03, 3 look-ups']);
    expect([sessionName(bare, ['search', 'semantic']), sessionLine(bare)]).toEqual(['Claude Code: search, meaning', '14:03, 1 look-up']);
    expect(sessionName(row('c', 'scripts', '2026-01-15T09:00:00'), [])).toBe('Script');
  });

  it('groups by day and folds identical unnamed sessions of one minute', () => {
    const list = [row('a', 'scripts', '2026-01-16T09:00:40'), row('b', 'scripts', '2026-01-16T09:00:20'), row('c', 'scripts', '2026-01-16T09:00:10', '', 2), row('d', 'scripts', '2026-01-16T08:59:00'), row('e', 'codex', '2026-01-15T10:00:00', 'Named'), row('f', 'codex', '2026-01-15T10:00:00', 'Named')];
    const days = foldSessions(list, { a: ['search'], b: ['search'], c: ['search'], d: ['search'] });
    expect(days.map((d) => [d.day, d.rows.map((r) => r.sessions.map((s) => s.id).join(''))])).toEqual([['2026-01-16', ['ab', 'c', 'd']], ['2026-01-15', ['e', 'f']]]);
  });
});
