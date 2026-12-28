import type { Benchmark } from '@/api/types';
import { compact, fmtDay, fmtInt, fmtMs, plural } from '@/lib/format';
import { benchValue, measured, metricName } from '@/lib/bench';
import { DataTable, Pair, useTip } from './ui';

function ticks(max: number) {
  const raw = Math.max(1, max / 3);
  const unit = 10 ** Math.floor(Math.log10(raw));
  const step = Math.max(1, [1, 2, 5, 10].map((m) => m * unit).find((s) => s >= raw)!);
  const top = Math.max(step, Math.ceil(max / step) * step);
  return Array.from({ length: Math.round(top / step) + 1 }, (_, i) => i * step);
}

/** A line needs this many days with a figure; fewer are read as a table. */
const LINE_FROM = 5;

export function Trend({ title, unit, points }: { title: string; unit: string; points: { date: string; value: number | null }[] }) {
  const known = points.filter((p) => p.value !== null && (unit === 'ms' || p.value !== 0));
  if (known.length >= LINE_FROM) return <LineChart title={title} unit={unit} points={points} />;
  if (!known.length) return null;
  return (
    <figure>
      <figcaption>{title}</figcaption>
      <table>
        <thead><tr><th scope="col">Day</th><th scope="col">{unit === 'ms' ? 'Wait' : unit.charAt(0).toUpperCase() + unit.slice(1)}</th></tr></thead>
        <tbody>{known.map((p) => <tr key={p.date}><td>{fmtDay(p.date)}</td><td>{unit === 'ms' ? fmtMs(p.value!) : fmtInt(p.value!)}</td></tr>)}</tbody>
      </table>
    </figure>
  );
}

function LineChart({ title, unit, points }: { title: string; unit: string; points: { date: string; value: number | null }[] }) {
  const tip = useTip();
  const [W, H, L, B, T] = [420, 150, 46, 22, 10];
  const known = points.flatMap((p) => (p.value === null ? [] : [p.value]));
  const marks = ticks(Math.max(0, ...known));
  const max = marks[marks.length - 1];
  const x = (i: number) => L + ((W - L - 8) * i) / Math.max(1, points.length - 1);
  const y = (v: number) => T + (H - T - B) * (1 - v / max);
  let d = '';
  let pen = false;
  points.forEach((p, i) => { if (p.value === null) pen = false; else { d += `${pen ? 'L' : 'M'}${x(i)} ${y(p.value)}`; pen = true; } });
  return (
    <figure>
      <figcaption>{title}</figcaption>
      {known.length ? (
        <svg viewBox={`0 0 ${W} ${H}`} role="group" aria-label={title}>
          {marks.map((v) => (<g key={v}><line x1={L} x2={W} y1={y(v)} y2={y(v)} className={v ? 'gridline' : 'base'} /><text className="ax" x={L - 6} y={y(v) + 4} textAnchor="end" fontSize="12">{compact(v)}</text></g>))}
          <path d={d} className="line" />
          {points.map((p, i) => p.value === null ? null : (
            <circle key={p.date} cx={x(i)} cy={y(p.value)} r={points.length > 40 ? 2.5 : 4} className="pt" tabIndex={0} role="img" aria-label={`${fmtDay(p.date)}: ${fmtInt(p.value)} ${unit}`} {...tip.bind([`${fmtDay(p.date)}: ${fmtInt(p.value)} ${unit}`])} />
          ))}
          {[0, points.length - 1].map((i, j) => <text key={j} className="ax" x={x(i)} y={H - 6} textAnchor={j ? 'end' : 'start'} fontSize="12">{points[i] ? fmtDay(points[i].date) : ''}</text>)}
        </svg>
      ) : <p className="muted">No data yet</p>}
      {tip.node}
      <DataTable caption={title} head={['Day', unit]} rows={points.map((p) => [fmtDay(p.date), p.value === null ? 'Not measured' : p.value])} />
    </figure>
  );
}

export function BenchPairs({ bench }: { bench: Benchmark }) {
  return (
    <div className="pairs four">
      {measured(bench.metrics).map((m) => <Pair key={m.metric} title={metricName(m.metric)} a={m.with.mean} b={m.without.mean} show={(v) => benchValue(m.metric, v)} note={`Average over ${plural(m.with.n, 'question')}`} />)}
    </div>
  );
}

/** What the runs can and cannot say, and the imported pass rule results. */
export function BenchVerdict({ bench }: { bench: Benchmark }) {
  return (
    <>
      <p className="muted">{plural(bench.questions, 'question')}, {plural(bench.runs, 'run')}.</p>
      {bench.enough_runs ? null : <p className="warn">Too few runs to conclude anything: {bench.note}. The figures are shown as they are.</p>}
      {bench.rules?.length ? (
        <table className="stack">
          <thead><tr>{['Question group', 'Token change', 'Target', 'Score', 'Pass rule'].map((h) => <th key={h} scope="col">{h}</th>)}</tr></thead>
          <tbody>{bench.rules.map((r) => (
            <tr key={r.group}>
              <td>{r.group}</td><td data-label="Token change">{signed(r.token_change_pct)}</td><td data-label="Target">{signed(r.target_pct)}</td>
              <td data-label="Score">{scored(r.score, r.score_target)}</td>
              <td data-label="Pass rule"><b>{r.met ? 'met' : 'not met'}</b></td>
            </tr>
          ))}</tbody>
        </table>
      ) : bench.levels?.some((l) => l.met !== null) ? null : <p className="muted">No pass rule result was imported, so this page does not say whether LeanKG passed.</p>}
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
      <table className="stack">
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
      {rows.some((r) => r.direction_only) ? <p className="muted">Direction only: a level with fewer than 6 questions shows which way it points, not how far.</p> : null}
    </>
  );
}
