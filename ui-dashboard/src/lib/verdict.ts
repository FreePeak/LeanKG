// The only place that turns verdicts and totals into sentences.
import type { Judgement } from '@/api/types';
import { fmtInt, plural } from './format';

export type Verdict = 'full' | 'partial' | 'none' | 'unknown';

export const VERDICTS: Verdict[] = ['full', 'partial', 'none', 'unknown'];
const LABELS: Record<Verdict, string> = { full: 'Answered in full', partial: 'Answered in part', none: 'Failed', unknown: 'Cannot be judged' };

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

const notJudged = (n: number) => (n ? `, ${fmtInt(n)} cannot be judged` : '');

export function sessionSummary(verdicts: string[]): string {
  const t = tally(verdicts);
  return `${t.full} of ${t.total} in full${notJudged(t.unknown)}`;
}

/** A page heading: the finding first, the rest of it in second ink. */
export interface Headline { lead: string; rest: string }

const only = (lead: string): Headline => ({ lead, rest: '' });

type Cannot = Judgement['cannot_judge'];

const some = (n: number, one: string, many: string) => (n ? `${fmtInt(n)} ${n === 1 ? one : many}` : '');

/** The two reasons why look-ups cannot be judged, in short. */
export const cannotReasons = (c: Cannot) => [some(c.before_mark, 'older record', 'older records'), c.no_claim ? `${fmtInt(c.no_claim)} such as a text search` : ''].filter(Boolean).join(', ');

/** How good the answers were, counted over the look-ups that could be judged. */
export function overviewHeadline(j: Judgement): Headline {
  if (!j.judged) {
    const why = [
      some(j.cannot_judge.before_mark, 'was recorded before LeanKG stored whether an answer was complete', 'were recorded before LeanKG stored whether an answer was complete'),
      some(j.cannot_judge.no_claim, 'does not say whether it is complete, such as a text search', 'do not say whether they are complete, such as a text search'),
    ].filter(Boolean);
    return why.length ? { lead: 'No look-up can be judged yet:', rest: `${why.join(', and ')}.` } : only('No look-ups in this period.');
  }
  return { lead: `${fmtInt(j.full)} of ${plural(j.judged, 'judged look-up')} ${j.full === 1 || j.judged === 1 ? 'was' : 'were'} answered in full,`, rest: `${fmtInt(j.partial)} in part, ${fmtInt(j.failed)} failed.` };
}

/** The look-ups of one day by verdict, in the order of VERDICTS, agreeing with the headline. */
export function dayCounts(lookups: { verdict: string; judged?: boolean }[]): number[] {
  const kinds = lookups.map((l) => (l.judged ? verdictKind(l.verdict) : 'unknown'));
  return VERDICTS.map((v) => kinds.filter((k) => k === v).length);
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
