import { useEffect, useState } from 'react';
import type { Benchmark, Daily } from '@/api/types';
import { compact, fmtDay, fmtInt } from '@/lib/format';
import { DataTable, Pair, useTip } from './ui';

export function useNarrow() {
  const query = () => window.matchMedia?.('(max-width: 900px)');
  const [narrow, setNarrow] = useState(() => !!query()?.matches);
  useEffect(() => {
    const m = query();
    const on = () => setNarrow(!!m?.matches);
    m?.addEventListener('change', on);
    return () => m?.removeEventListener('change', on);
  }, []);
  return narrow;
}

function ticks(max: number) {
  const raw = Math.max(1, max / 3);
  const unit = 10 ** Math.floor(Math.log10(raw));
  const step = Math.max(1, [1, 2, 5, 10].map((m) => m * unit).find((s) => s >= raw)!);
  const top = Math.max(step, Math.ceil(max / step) * step);
  return Array.from({ length: Math.round(top / step) + 1 }, (_, i) => i * step);
}

const SERIES = [['first_time', 'Answered', 'first'], ['second_search', 'Needed a second search', 'again'], ['failed', 'Failed', 'failed']] as const;

export function DayChart({ days, selected, onPick, firstLabel }: { days: Daily[]; selected: string; onPick: (d: string) => void; firstLabel: string }) {
  const tip = useTip();
  const narrow = useNarrow();
  const [W, H, L, B, T] = narrow ? [360, 240, 30, 26, 8] : [860, 335, 36, 30, 8];
  const marks = ticks(Math.max(0, ...days.map((d) => d.first_time + d.second_search + d.failed)));
  const max = marks[marks.length - 1];
  const y = (v: number) => T + (H - T - B) * (1 - v / max);
  const step = (W - L) / Math.max(1, days.length);
  const bw = Math.min(step - Math.min(4, step * 0.3), 44);
  const every = Math.max(1, Math.ceil(days.length / (narrow ? 4 : 7)));
  const label = (k: string, t: string) => (k === 'first_time' ? firstLabel : t);
  return (
    <>
      <div className="legend">{SERIES.map(([k, t, c]) => <span key={k} className={c}>{label(k, t)}</span>)}</div>
      <svg viewBox={`0 0 ${W} ${H}`} role="group" aria-label="Look-ups per day by result">
        {marks.map((v) => (
          <g key={v}><line x1={L} x2={W} y1={y(v)} y2={y(v)} className={v ? 'gridline' : 'base'} /><text className="ax" x={L - 8} y={y(v) + 4} textAnchor="end" fontSize="13">{fmtInt(v)}</text></g>
        ))}
        {days.map((d, i) => {
          const total = d.first_time + d.second_search + d.failed;
          const sel = d.date === selected;
          const cx = L + step * i + step / 2;
          let base = 0;
          return (
            <g key={d.date} className="day" tabIndex={0} role="button" aria-pressed={sel}
              aria-label={`${fmtDay(d.date)}, ${total} look-ups, ${d.failed} failed, ${d.second_search} needed a second search`}
              onClick={() => onPick(d.date)} onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onPick(d.date); } }}
              {...tip.bind([`${total} look-ups on ${fmtDay(d.date)}`, ...SERIES.map(([k, t]) => `${d[k]} ${label(k, t).toLowerCase()}`)])}>
              <rect x={L + step * i} y={T} width={step} height={H - T} rx="3" className={sel ? 'hit sel' : 'hit'} />
              {SERIES.map(([k, , c], j) => {
                if (!d[k]) return null;
                const top = y(base + d[k]);
                const h = Math.max(1, y(base) - top - (j && base ? 2 : 0));
                base += d[k];
                return <rect key={k} x={cx - bw / 2} y={top} width={bw} height={h} className={c} />;
              })}
              {(i % every === 0 && i + every / 2 < days.length) || sel || i === days.length - 1 ? (
                <text className={sel ? 'ax on' : 'ax'} x={Math.min(cx, W - 22)} y={H - 8} textAnchor="middle" fontSize="13">{sel || i % every === 0 ? fmtDay(d.date) : ''}</text>
              ) : null}
            </g>
          );
        })}
      </svg>
      {tip.node}
      <DataTable caption="Look-ups per day" head={['Day', firstLabel, 'Second search', 'Failed']} rows={days.map((d) => [fmtDay(d.date), d.first_time, d.second_search, d.failed])} />
    </>
  );
}

export function LineChart({ title, unit, points }: { title: string; unit: string; points: { date: string; value: number | null }[] }) {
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
      <figcaption className="strong">{title}</figcaption>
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

const METRIC: Record<string, string> = { score: 'Score', turns: 'Agent steps', tokens: 'Tokens', seconds: 'Seconds', cost: 'Cost', cost_usd: 'Cost in dollars', duration_s: 'Seconds' };
export const metricName = (m: string) => METRIC[m] ?? m;

/** How far LeanKG is from plain search, per measure. */
export function ChangeChart({ bench }: { bench: Benchmark }) {
  const rows = bench.metrics.filter((m) => m.metric !== 'score' && m.without.median).map((m) => ({ name: metricName(m.metric), v: Math.round((100 * (m.with.median - m.without.median)) / m.without.median) }));
  if (!rows.length) return <p className="muted">The imported runs carry no cost figure.</p>;
  const W = 440, mid = 230, k = Math.min(5, 130 / Math.max(1, ...rows.map((r) => Math.abs(r.v)))), h = rows.length * 36;
  return (
    <>
      <svg viewBox={`0 0 ${W} ${h + 26}`} role="img" aria-label={rows.map((r) => `${r.name}: ${Math.abs(r.v)}% ${r.v > 0 ? 'more' : 'fewer'} with LeanKG`).join('. ')}>
        <line x1={mid} x2={mid} y1="0" y2={h} className="base" />
        {rows.map((r, i) => {
          const w = Math.abs(r.v) * k, y = i * 36 + 6, less = r.v <= 0;
          return (
            <g key={r.name}>
              <text x={less ? mid + 10 : mid - 10} y={y + 16} textAnchor={less ? 'start' : 'end'} fontSize="15">{r.name}</text>
              <rect x={less ? mid - w : mid + 1} y={y} width={w} height="22" rx="3" className={less ? 'first' : 'again'} />
              <text x={less ? mid - w - 8 : mid + w + 8} y={y + 16} textAnchor={less ? 'end' : 'start'} fontSize="16" className="on">{r.v > 0 ? '+' : r.v < 0 ? '−' : ''}{Math.abs(r.v)}%</text>
            </g>
          );
        })}
        <text className="ax" x={mid - 10} y={h + 20} textAnchor="end" fontSize="13">LeanKG uses fewer</text>
        <text className="ax" x={mid + 10} y={h + 20} fontSize="13">LeanKG uses more</text>
      </svg>
    </>
  );
}

export function BenchPairs({ bench }: { bench: Benchmark }) {
  return (
    <div className="pairs four">
      {bench.metrics.map((m) => <Pair key={m.metric} title={metricName(m.metric)} a={m.with.median} b={m.without.median} note={`Median of ${m.with.n} and ${m.without.n} runs`} />)}
    </div>
  );
}
