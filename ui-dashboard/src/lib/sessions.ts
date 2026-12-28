// Names and grouping of sessions, from what was recorded.
import type { Daily, SessionRow } from '@/api/types';
import { clientName, plural } from './format';

const QUESTIONS: [RegExp, string | null][] = [
  [/^An? (\S+) look-up \(the question was not recorded\)$/, null],
  [/^Who calls /, 'callers'],
  [/^What does .* call\?$/, 'callees'],
  [/^What breaks if /, 'impact'],
  [/^Show /, 'read'],
  [/^Find /, 'search'],
];

/** The action behind a question, as the server words it. */
export function actionOf(question: string): string {
  for (const [re, action] of QUESTIONS) {
    const m = re.exec(question);
    if (m) return action ?? m[1];
  }
  return '';
}

export function actionsBySession(days: Daily[]): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  for (const q of days.flatMap((d) => d.lookups ?? [])) {
    const action = actionOf(q.question);
    const mine = (out[q.session_id] ??= []);
    if (action && !mine.includes(action)) mine.push(action);
  }
  return out;
}

export function sessionName(s: SessionRow, actions: string[]): string {
  if (s.title) return s.title;
  return `${plural(s.lookups.length, 'look-up')} by ${s.client === 'scripts' ? 'a script' : clientName(s.client)}${actions.length ? `: ${actions.join(', ')}` : ''}`;
}

export interface SessionGroup { name: string; sessions: SessionRow[] }

export const localDay = (iso: string) => new Date(iso).toLocaleDateString('en-CA');

/** Sessions by day; identical unnamed ones that started in one minute become one row. */
export function foldSessions(list: SessionRow[], actions: Record<string, string[]>) {
  const days: { day: string; rows: SessionGroup[] }[] = [];
  const minute = (s: SessionRow) => Math.floor(Date.parse(s.started_at) / 60000);
  for (const s of list) {
    const day = localDay(s.started_at);
    if (days[days.length - 1]?.day !== day) days.push({ day, rows: [] });
    const rows = days[days.length - 1].rows;
    const name = sessionName(s, actions[s.id] ?? []);
    const last = rows[rows.length - 1];
    const same = last && !s.title && !last.sessions[0].title && last.name === name && minute(last.sessions[0]) === minute(s);
    if (same) last.sessions.push(s);
    else rows.push({ name, sessions: [s] });
  }
  return days;
}
