// How a benchmark figure is named and written.
const NAMES: Record<string, string> = {
  score: 'Score', judge_score: 'Judge score', turns: 'Agent steps', tokens: 'Tokens', tool_calls: 'Tool calls',
  file_reads: 'Files read', seconds: 'Seconds', duration_s: 'Seconds', cost: 'Cost', cost_usd: 'Cost',
};
export const metricName = (m: string) => NAMES[m] ?? m.replace(/_/g, ' ');

export function benchValue(metric: string, v: number): string {
  if (metric === 'cost' || metric === 'cost_usd') return `$${v.toFixed(2)}`;
  if (metric === 'seconds' || metric === 'duration_s') return `${v.toFixed(1)} s`;
  // Averages of small counts: 0.08 against 0.5 must not read "0 against 1".
  const places = v === 0 || Math.abs(v) >= 10 ? 0 : Math.abs(v) < 1 ? 2 : 1;
  return v.toLocaleString('en', { minimumFractionDigits: places, maximumFractionDigits: places });
}

type Arms = { metric: string; with: { n: number }; without: { n: number } };
/** The figures both arms have. */
export const measured = <T extends Arms>(metrics: T[]) => metrics.filter((m) => m.with.n > 0 && m.without.n > 0);
/** The figures where less is better: a score is not one. */
export const costs = <T extends Arms>(metrics: T[]) => measured(metrics).filter((m) => m.metric !== 'score' && m.metric !== 'judge_score');
