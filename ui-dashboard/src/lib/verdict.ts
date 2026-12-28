// The only place that turns verdicts and totals into sentences.
import { fmtInt, fmtMs, plural } from './format';

export type Verdict = 'full' | 'partial' | 'none' | 'unknown';

export const VERDICTS: Verdict[] = ['full', 'partial', 'none', 'unknown'];
const LABELS: Record<Verdict, string> = { full: 'Full answer', partial: 'Incomplete', none: 'No answer', unknown: 'Not checked' };

/** Anything the server did not call full, partial or none is unknown, never success. */
export function verdictKind(v: string): Verdict {
  return v === 'full' || v === 'partial' || v === 'none' ? v : 'unknown';
}
export const verdictLabel = (v: string) => LABELS[verdictKind(v)];

const BASIS: Record<string, string> = {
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
  /** Look-ups with nothing to judge them by. Absent: not known. */
  unknown?: number;
}

/** A share is given from this many judged look-ups on. */
const ENOUGH = 20;

/** How good the answers were, counted over the look-ups that could be judged. */
export function judgedSentence(t: Totals): string {
  if (!t.lookups) return 'No look-ups in this period';
  const rest = `${fmtInt(t.second_search)} in part, ${fmtInt(t.failed)} failed.`;
  if (t.unknown === undefined) return `${plural(t.lookups, 'look-up')}. ${fmtInt(t.first_time)} were answered or not checked, ${rest}`;
  const judged = t.lookups - t.unknown;
  const one = t.lookups === 1;
  if (!judged) return one ? 'The one look-up could not be judged.' : `None of the ${fmtInt(t.lookups)} look-ups could be judged.`;
  const head = one ? 'The one look-up' : judged === t.lookups ? `All ${fmtInt(t.lookups)} look-ups` : `${fmtInt(judged)} of ${fmtInt(t.lookups)} look-ups`;
  const share = judged >= ENOUGH && t.first_time ? ` (${Math.round((100 * t.first_time) / judged)}%)` : '';
  return `${head} could be judged. ${fmtInt(t.first_time)}${share} ${t.first_time === 1 ? 'was' : 'were'} answered in full, ${rest}`;
}

const inSentence = (t: string) => {
  const s = t.replace(/\.$/, '');
  return /^(LeanKG|[A-Z]{2})/.test(s) ? s : s.charAt(0).toLowerCase() + s.slice(1);
};

export function failuresHeadline(total: number, top?: { title: string; count: number }): string {
  if (!total) return 'No look-up failed in this period';
  const first = `${plural(total, 'look-up')} failed`;
  if (!top) return first;
  if (total === 1) return `${first}: ${inSentence(top.title)}`;
  if (top.count >= total) return `${first}, all of them: ${inSentence(top.title)}`;
  return `${first}, ${fmtInt(top.count)} of them for one reason: ${inSentence(top.title)}`;
}

/** The typical wait, and the slowest 5% in words. */
export function waitSentence(p50: number | null, p95: number | null) {
  return { value: p50 === null ? 'Not measured' : fmtMs(p50), note: p95 === null ? '' : `the slowest 5% take ${fmtMs(p95)} or more` };
}
