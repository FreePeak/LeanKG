// How one metric of GET overview is written. A null is "Not measured", never 0.
import type { Metric } from '@/api/types';

export const GROUPS: [string, string][] = [
  ['answers', 'Answers'], ['speed', 'Speed'], ['tokens', 'Tokens'], ['usage', 'Usage'], ['quality', 'Answer quality signals'],
  ['memory', 'Memory'], ['index', 'Index'], ['benchmark', 'Benchmark'], ['recording', 'Recording'],
];

export const dayTotal = (d: { first_time: number; second_search: number; failed: number; unknown: number }) => d.first_time + d.second_search + d.failed + d.unknown;

export const BENCH_COMMAND = 'leankg telemetry import-ab <dir>';

/** One line for the measures of a group that have no value. */
export function missingText(hints: string[]): string {
  const need = hints.every((h) => h === 'Turn on recording') ? (hints.length === 1 ? 'needs recording' : 'need recording') : hints.length === 1 ? 'is not measured yet' : 'are not measured yet';
  return `${hints.length} ${hints.length === 1 ? 'measure' : 'measures'} ${need}`;
}

/** What to turn on so that a metric gets a value. */
export function notMeasuredHint(m: Pick<Metric, 'key' | 'group'>, recording: string): string {
  if (m.group === 'benchmark') return `Import a benchmark: ${BENCH_COMMAND}`;
  if (m.group === 'index') return 'Index the project: leankg index';
  if (recording === 'off') return 'Turn on recording';
  if (['fell_back', 'results_used', 'guidance_followed', 'abandoned'].includes(m.key)) return "Allow reading your agent's sessions in Recording";
  if (m.group === 'memory') return 'Use memory recall while recording is on';
  return 'No recorded look-up in this period carries it';
}

/** A metric link such as "sessions?verdict=full" or "overview#usage" as URL state. */
export function linkState(link: string) {
  const [head, section] = link.split('#');
  const [page, query = ''] = head.split('?');
  const q = new URLSearchParams(query);
  return {
    page: (page === 'overview' && section ? 'measurements' : page) as 'overview' | 'sessions' | 'failures' | 'measurements',
    section,
    verdict: q.get('verdict') ?? undefined,
    again: q.get('searched_again') ?? undefined,
  };
}
