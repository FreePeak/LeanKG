// The imported benchmark: what LeanKG and plain search cost.
import type { Benchmark } from '@/api/types';
import { benchValue, measured, metricName } from '@/lib/bench';
import { plural } from '@/lib/format';
import { Pair } from './ui';

export function BenchPairs({ bench }: { bench: Benchmark }) {
  return (
    <div className="pairs">
      {measured(bench.metrics).map((m) => <Pair key={m.metric} title={metricName(m.metric)} a={m.with.mean} b={m.without.mean} show={(v) => benchValue(m.metric, v)} note={`Average over ${plural(m.with.n, 'question')}`} />)}
    </div>
  );
}

/** What the runs can and cannot say, and the imported pass rule results. */
export function BenchVerdict({ bench }: { bench: Benchmark }) {
  return (
    <>
      <p className="dim">{plural(bench.questions, 'question')}, {plural(bench.runs, 'run')}.</p>
      {bench.enough_runs ? null : <p className="warn">Too few runs to conclude anything: {bench.note}. The figures are shown as they are.</p>}
      {bench.rules?.length ? (
        <table>
          <thead><tr>{['Question group', 'Token change', 'Target', 'Score', 'Pass rule'].map((h) => <th key={h} scope="col">{h}</th>)}</tr></thead>
          <tbody>{bench.rules.map((r) => (
            <tr key={r.group}>
              <td>{r.group}</td><td data-label="Token change">{signed(r.token_change_pct)}</td><td data-label="Target">{signed(r.target_pct)}</td>
              <td data-label="Score">{scored(r.score, r.score_target)}</td>
              <td data-label="Pass rule"><b>{r.met ? 'met' : 'not met'}</b></td>
            </tr>
          ))}</tbody>
        </table>
      ) : bench.levels?.some((l) => l.met !== null) ? null : <p className="dim">No pass rule result was imported, so this page does not say whether LeanKG passed.</p>}
      {bench.levels?.length ? <Levels rows={bench.levels} /> : null}
    </>
  );
}
const signed = (v: number) => `${v > 0 ? '+' : ''}${Math.round(v * 10) / 10}%`;

const scored = (score: number | null, target: number | null) =>
  score === null ? 'Not scored' : `${Math.round(score * 100) / 100}${target === null ? '' : ` of ${target} needed`}`;

function Levels({ rows }: { rows: NonNullable<Benchmark['levels']> }) {
  return (
    <>
      <h3>By difficulty</h3>
      <table>
        <thead><tr>{['Level', 'Questions', 'Token change', 'Score', 'Pass rule'].map((h) => <th key={h} scope="col">{h}</th>)}</tr></thead>
        <tbody>{rows.map((r) => (
          <tr key={`${r.level} ${r.group ?? ''}`}>
            <td>{r.level.charAt(0).toUpperCase() + r.level.slice(1)}{r.group ? `: ${r.group}` : ''}</td>
            <td data-label="Questions">{r.questions}</td>
            <td data-label="Token change">{r.token_change_pct === null ? 'Not measured' : signed(r.token_change_pct)}</td>
            <td data-label="Score">{scored(r.score, r.score_target)}</td>
            <td data-label="Pass rule"><b>{r.met === null ? 'no pass rule result' : r.met ? 'met' : 'not met'}</b>{r.direction_only ? ', direction only' : ''}</td>
          </tr>
        ))}</tbody>
      </table>
      {rows.some((r) => r.direction_only) ? <p className="dim">Direction only: a level with fewer than 6 questions shows which way it points, not how far.</p> : null}
    </>
  );
}
