import { ApiError } from '@/api/client';
import type { Compare } from '@/api/types';
import { plural } from './format';
import { verdictKind, type Verdict } from './verdict';

export type RowFilter = 'all' | 'missed';

const RATED: Record<Verdict, string> = {
  full: '',
  partial: ', but the answer is rated incomplete',
  none: ', but this look-up is rated as not answered',
  unknown: '; whether the answer was complete was not checked',
};

/** The heading when a plain search shows nothing LeanKG did not. Completeness is
    promised only for the judged answer itself, and only when it was rated full. */
function nothingExtra(c: Compare, verdict: Verdict): string {
  const part = c.truncated ? ' in the part that was compared' : '';
  // The verdict is of the recorded answer, not of one asked for now.
  if (c.leankg.source === 'run again') return `Plain search found no further places${part} than LeanKG, which was asked again`;
  if (verdict !== 'full') return `Plain search found no further places${part}${RATED[verdict]}`;
  if (c.truncated) return 'Nothing missed in the part that was compared';
  if (c.leankg.tokens < c.plain.tokens) return 'LeanKG found everything, with less to read';
  if (c.leankg.tokens > c.plain.tokens) return 'LeanKG found everything, but sent more to read';
  return 'LeanKG and a plain search found the same places';
}

/** The table rows, counts and conclusion of one LeanKG against plain search comparison. */
export function compareView(c: Compare, filter: RowFilter, verdict = 'unknown') {
  const missedRows = c.rows.filter((r) => r.plain && !r.leankg);
  const missed = missedRows.length;
  const total = c.rows.length;
  let heading: string;
  if (!total) heading = 'Neither search found anything';
  else if (!c.rows.some((r) => r.leankg)) heading = 'Plain search was the better tool here';
  else if (missed) heading = `LeanKG missed ${plural(missed, 'place')} that a plain search shows`;
  else heading = nothingExtra(c, verdictKind(verdict));
  const files = c.basis === 'files';
  return { rows: filter === 'missed' ? missedRows : c.rows, missed, total, heading, unit: files ? 'Files found' : c.basis === 'call sites' ? 'Real callers found' : 'Places found' };
}

/** The words for a look-up that has no comparison, from the server's reason. */
export function nothingToCompare(reason: string): string {
  if (reason.includes('not recorded')) {
    return 'No question was recorded for this look-up, so there is nothing to compare. To keep questions, set the capture level to Bodies under Recording.';
  }
  return `Nothing to compare: ${reason.replace(/\.$/, '')}.`;
}

/** Why there is nothing to compare, or null when the request really failed. */
export function noCompare(error: Error): string | null {
  if (!(error instanceof ApiError) || (error.status !== 422 && error.status !== 409)) return null;
  return nothingToCompare(error.message);
}
