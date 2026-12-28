// How long answers took, on a log axis: one thin mark per look-up, a bold mark at the median.
import { BAND_FROM, latencyRows, logAt } from '@/lib/chart';
import { fmtMs, plural } from '@/lib/format';
import { DataTable, useWidth } from './ui';

const AXIS: [number, string][] = [[1, '1 ms'], [10, '10'], [100, '100'], [1000, '1 s'], [10000, '10 s']];
const ROW = 38;

export function Latency({ lookups, least }: { lookups: { action?: string; latency_ms?: number }[]; least?: number }) {
  const [ref, width] = useWidth(480);
  const rows = latencyRows(lookups, least);
  if (!rows.length) return <p className="dim">No answer times were recorded in this period.</p>;
  const counted = rows.reduce((n, r) => n + r.values.length, 0);
  const max = Math.max(30000, ...rows.flatMap((r) => r.values));
  const x = (ms: number) => 92 + logAt(ms, max) * (width - 92 - 70);
  const band = counted > BAND_FROM;
  const bottom = rows.length * ROW;
  return (
    <div ref={ref} className="chart">
      <svg width={width} height={bottom + 26} role="img" aria-label={`Answer times of ${plural(counted, 'look-up')}. ${rows.map((r) => `${r.label}: typical ${fmtMs(r.median)}`).join('. ')}`}>
        {AXIS.map(([v, t]) => (
          <g key={v}><path d={`M${x(v)} 0V${bottom}`} className="grid" /><text x={x(v)} y={bottom + 20} textAnchor="middle">{t}</text></g>
        ))}
        {rows.map((r, i) => {
          const y = i * ROW + ROW / 2;
          return (
            <g key={r.label}>
              <text className="on" x="0" y={y + 4}>{r.label.length > 11 ? `${r.label.slice(0, 10)}…` : r.label}</text>
              {band ? <rect className="band" x={x(r.p5)} y={y - 8} width={Math.max(2, x(r.p95) - x(r.p5))} height="16" />
                : r.values.map((v, k) => <rect key={k} className="mark" x={x(v) - 1.5} y={y - 8} width="3" height="16" />)}
              <rect className="median" x={x(r.median) - 2.5} y={y - 13} width="5" height="26" />
              <text className="on" x={width} y={y + 4} textAnchor="end">{fmtMs(r.median)}</text>
            </g>
          );
        })}
      </svg>
      <p className="s dim">{band ? 'A band holds the middle 90% of look-ups.' : 'One thin mark is one look-up.'} The bold mark is the typical wait.</p>
      <DataTable caption="Answer times" head={['Kind of look-up', 'Look-ups', 'Typical wait', 'Slowest 5%']} rows={rows.map((r) => [r.label, r.values.length, fmtMs(r.median), fmtMs(r.p95)])} />
    </div>
  );
}
