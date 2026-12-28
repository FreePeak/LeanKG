// One stacked column per day, one slot for every day, empty days included.
import { useId, useState } from 'react';
import { labelEvery, ticks } from '@/lib/chart';
import { fmtDay, plural } from '@/lib/format';
import { VERDICTS, verdictLabel, type Verdict } from '@/lib/verdict';
import { useWidth } from './ui';

export interface Column { date: string; values: number[] }

export function Columns({ days, height, mini, only }: { days: Column[]; height: number; mini?: boolean; only?: Verdict }) {
  const [ref, width] = useWidth();
  const [active, setActive] = useState<{ i: number; x: number; y: number } | null>(null);
  const dots = useId();
  const left = mini ? 0 : 34;
  const slot = (width - left) / Math.max(1, days.length);
  const bar = Math.max(2, Math.floor(slot * 0.74));
  const totals = days.map((d) => d.values.reduce((a, b) => a + b, 0));
  const scale = ticks(Math.max(0, ...totals));
  const top = mini ? Math.max(1, ...totals) : scale.top;
  const y = (v: number) => (v / top) * (height - 4);
  const every = labelEvery(slot, days.length);
  const show = (i: number, el: Element) => {
    const r = el.getBoundingClientRect();
    setActive({ i, x: r.right, y: r.top });
  };
  const lit = active && totals[active.i] ? active.i : null;
  const tipDay = active ? days[active.i] : undefined;
  return (
    <div ref={ref} className="chart">
      <svg className={lit === null ? undefined : 'h'} width={width} height={height + (mini ? 18 : 26)} role="group" aria-label={mini ? 'Failures of this kind per day' : 'Look-ups per day'}>
        <defs><pattern id={dots} width="6" height="6" patternUnits="userSpaceOnUse" x={left}><circle cx="1.5" cy="1.5" r=".75" className="dot" /></pattern></defs>
        <rect x={left} width={width - left} height={height} fill={`url(#${dots})`} />
        {mini ? null : Array.from({ length: scale.top / scale.step + 1 }, (_, i) => i * scale.step).map((v) => (
          <text key={v} x={left - 10} y={height - y(v) + (v ? 4 : 0)} textAnchor="end">{v}</text>
        ))}
        {days.map((d, i) => {
          const x = left + i * slot + (slot - bar) / 2;
          let base = height;
          const stack = VERDICTS.map((v, k) => {
            const n = d.values[k];
            if (!n || (only && only !== v)) return null;
            const h = y(n);
            base -= h;
            return <rect key={v} className={`g ${v}`} x={x} y={base} width={bar} height={Math.max(1.5, h - (h > 4 ? 2 : 0.8))} />;
          });
          const labelled = mini ? i === 0 || i === days.length - 1 : (days.length - 1 - i) % every === 0;
          return (
            <g key={d.date}>
              <g className={lit === i ? 'col on' : 'col'} tabIndex={totals[i] ? 0 : undefined} role="img" aria-label={`${fmtDay(d.date)}: ${plural(totals[i], 'look-up')}`}
                onPointerEnter={(e) => show(i, e.currentTarget)} onPointerLeave={(e) => e.pointerType === 'mouse' && setActive(null)}
                onFocus={(e) => show(i, e.currentTarget)} onBlur={() => setActive(null)}>
                {base < height ? <rect x={x - 1} y={base} width={bar + 2} height={height - base} className="back" /> : null}
                {stack}
                <rect x={left + i * slot} width={slot} height={height} fill="transparent" />
              </g>
              {labelled ? <text x={mini ? (i ? width : 0) : x + bar / 2} y={height + (mini ? 14 : 22)} textAnchor={mini ? (i ? 'end' : 'start') : 'middle'}>{fmtDay(d.date)}</text> : null}
            </g>
          );
        })}
      </svg>
      {tipDay && active ? (
        <div id="tip" role="status" style={active.x + 220 > window.innerWidth ? { right: Math.max(8, window.innerWidth - active.x + slot + 10), top: active.y + 30 } : { left: active.x + 10, top: active.y + 30 }}>
          <b>{fmtDay(tipDay.date)}</b>
          <div className="dim">{totals[active.i] ? plural(totals[active.i], 'look-up') : 'No look-ups'}</div>
          {VERDICTS.map((v, k) => (tipDay.values[k] ? <div key={v}><i className={`sq ${v}`} />{verdictLabel(v)}<b>{tipDay.values[k]}</b></div> : null))}
        </div>
      ) : null}
    </div>
  );
}
