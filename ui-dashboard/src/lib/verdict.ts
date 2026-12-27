// The only place that turns verdicts and totals into sentences.
import { fmtInt, plural } from './format';

export type Verdict = 'full' | 'partial' | 'none' | 'unknown';

const LABELS: Record<Verdict, string> = { full: 'Full answer', partial: 'Incomplete', none: 'No answer', unknown: 'Not checked' };

/** Anything the server did not call full, partial or none is unknown, never success. */
export function verdictKind(v: string): Verdict {
  return v === 'full' || v === 'partial' || v === 'none' ? v : 'unknown';
}
export const verdictLabel = (v: string) => LABELS[verdictKind(v)];

const BASIS: Record<string, string> = {
  compared: 'Checked against a plain search',
  'next step': 'Judged from what the agent did next',
  'answer itself': 'Judged from the answer itself',
};
export const basisText = (basis: string) => BASIS[basis] ?? 'Nothing to judge it by';

function tally(verdicts: string[]) {
  const kinds = verdicts.map(verdictKind);
  return { total: kinds.length, full: kinds.filter((k) => k === 'full').length, unknown: kinds.filter((k) => k === 'unknown').length };
}

const notChecked = (n: number) => (n ? `, ${fmtInt(n)} not checked` : '');

export function sessionSummary(verdicts: string[]): string {
  const t = tally(verdicts);
  return `${t.full} of ${t.total} in full${notChecked(t.unknown)}`;
}

export function sessionHeadline(verdicts: string[]): string {
  const t = tally(verdicts);
  if (!t.total) return 'No look-ups in this session';
  return `LeanKG fully answered ${t.full} of ${plural(t.total, 'question')} in this session${notChecked(t.unknown)}`;
}

export interface Totals {
  lookups: number;
  first_time: number;
  second_search: number;
  failed: number;
  /** Look-ups inside first_time with nothing to judge them by. Absent: not known. */
  unknown?: number;
}

export function overviewHeadline(t: Totals): string {
  if (!t.lookups) return 'No data yet: no look-ups in this period';
  const known = t.unknown !== undefined;
  const pct = Math.round((100 * (t.first_time - (t.unknown ?? 0))) / t.lookups);
  const tail = t.unknown ? `, ${fmtInt(t.unknown)} ${t.unknown === 1 ? 'was' : 'were'} not checked` : '';
  return `Agents looked things up ${plural(t.lookups, 'time')}. ${pct}% were answered${known ? ' the first time' : ''}${tail}.`;
}

export function causeHeadline(total: number, causes: { title: string; count: number }[]): string {
  if (!total) return 'No look-up failed in this period';
  const top = [...causes].sort((a, b) => b.count - a.count)[0];
  const first = `${plural(total, 'look-up')} failed.`;
  return top ? `${first} The most common reason: ${top.title.charAt(0).toLowerCase()}${top.title.slice(1)}.` : first;
}
