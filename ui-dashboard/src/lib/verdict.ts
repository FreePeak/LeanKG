// The only place that turns verdicts and totals into sentences.
import { fmtInt, plural } from './format';

export type Verdict = 'full' | 'partial' | 'none' | 'unknown';

export const VERDICTS: Verdict[] = ['full', 'partial', 'none', 'unknown'];
const LABELS: Record<Verdict, string> = { full: 'Answered in full', partial: 'Answered in part', none: 'Failed', unknown: 'Not checked' };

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

export interface Totals {
  lookups: number;
  first_time: number;
  second_search: number;
  failed: number;
  /** Look-ups with nothing to judge them by. Absent: not known. */
  unknown?: number;
}

/** A page heading: the finding first, the rest of it in second ink. */
export interface Headline { lead: string; rest: string }

const only = (lead: string): Headline => ({ lead, rest: '' });

/** How good the answers were, counted over the look-ups that could be judged. */
export function overviewHeadline(t: Totals): Headline {
  if (!t.lookups) return only('No look-ups in this period.');
  const after = `${fmtInt(t.second_search)} in part, ${fmtInt(t.failed)} failed.`;
  if (t.unknown === undefined) return { lead: `${plural(t.lookups, 'look-up')}.`, rest: `${fmtInt(t.first_time)} answered or not checked, ${after}` };
  const judged = t.lookups - t.unknown;
  if (!judged) return only(t.lookups === 1 ? 'The one look-up could not be judged.' : `None of the ${fmtInt(t.lookups)} look-ups could be judged.`);
  return { lead: `${fmtInt(t.first_time)} of ${plural(judged, 'judged look-up')} ${t.first_time === 1 ? 'was' : 'were'} answered in full,`, rest: after };
}

const inSentence = (t: string) => (/^(LeanKG|[A-Z]{2})/.test(t) ? t : t.charAt(0).toLowerCase() + t.slice(1));

/** Names the reason, or the two reasons, with the most failures. */
export function failuresHeadline(total: number, groups: { title: string; count: number }[]): Headline {
  if (!total) return only('No look-up failed in this period.');
  const lead = `${plural(total, 'look-up')} failed.`;
  if (!groups.length) return only(lead);
  const top = groups.filter((g) => g.count === groups[0].count).slice(0, 2);
  const names = top.map((g) => inSentence(g.title)).join(' or ');
  return { lead, rest: `${groups[0].count >= total ? 'In every case' : 'Most often'}, ${names}.` };
}
