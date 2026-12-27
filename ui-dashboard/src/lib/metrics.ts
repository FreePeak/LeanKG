// How one metric of GET overview is written. A null is "Not measured", never 0.
import type { Metric } from '@/api/types';
import { compact, fmtInt } from './format';

export const GROUPS: [string, string][] = [
  ['answers', 'Answers'], ['speed', 'Speed'], ['tokens', 'Tokens'], ['usage', 'Usage'], ['quality', 'Answer quality signals'],
  ['memory', 'Memory'], ['index', 'Index'], ['benchmark', 'Benchmark'], ['recording', 'Recording'],
];

export function fmtValue(value: number | null, unit: string): string {
  if (value === null) return 'Not measured';
  const n = Math.round(value * 100) / 100;
  if (unit === 'percent') return `${n}%`;
  if (unit === 'ms') return `${fmtInt(n)} ms`;
  if (unit === 'usd') return `$${n.toFixed(2)}`;
  if (unit === 'bytes') return n < 1024 ? `${n} B` : n < 1048576 ? `${Math.round(n / 1024)} KB` : `${(n / 1048576).toFixed(1)} MB`;
  if (unit === 'days') return `${n} ${n === 1 ? 'day' : 'days'}`;
  return compact(n);
}

export const BENCH_COMMAND = 'leankg metrics import-ab <results-file>';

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
    page: page as 'overview' | 'sessions' | 'failures',
    section,
    verdict: q.get('verdict') ?? undefined,
    again: q.get('searched_again') ?? undefined,
  };
}
