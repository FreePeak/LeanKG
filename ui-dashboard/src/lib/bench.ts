// How a benchmark figure is named and written.
const NAMES: Record<string, string> = {
  score: 'Score', judge_score: 'Judge score', turns: 'Agent steps', tokens: 'Tokens', tool_calls: 'Tool calls',
  file_reads: 'Files read', seconds: 'Seconds', duration_s: 'Seconds', cost: 'Cost', cost_usd: 'Cost',
};
export const metricName = (m: string) => NAMES[m] ?? m.replace(/_/g, ' ');

export function benchValue(metric: string, v: number): string {
  if (metric === 'cost' || metric === 'cost_usd') return `$${v.toFixed(2)}`;
  if (metric === 'seconds' || metric === 'duration_s') return `${v.toFixed(1)} s`;
  if (metric === 'score' || metric === 'judge_score') return String(Math.round(v * 100) / 100);
  return Math.round(v).toLocaleString('en');
}
