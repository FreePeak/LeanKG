// Every look-up as one mark in time order, stacked per day, drawn in the line code.
import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { apiGet } from '@/api/client';
import type { Daily, SessionDetail } from '@/api/types';
import { actionOf } from '@/lib/sessions';
import { dayTotal, stripLayout } from '@/lib/strip';
import { clientName, fmtDay, fmtWhen, plural } from '@/lib/format';
import { VERDICTS, verdictKind, verdictLabel } from '@/lib/verdict';
import { scopeOf, type View } from '@/view';
import { Legend, LinePath } from './line';
import { DataTable } from './ui';

const ROW = 12;
const COUNT = { full: 'first_time', partial: 'second_search', none: 'failed', unknown: 'unknown' } as const;

function useWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(960);
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(([e]) => e.contentRect.width && setWidth(e.contentRect.width));
    watch.observe(el);
    return () => watch.disconnect();
  }, []);
  return [ref, width] as const;
}

/** Fill textures of the columns: the line code at column size. */
function Patterns() {
  return (
    <defs>
      <pattern id="fill-partial" width="6" height="5" patternUnits="userSpaceOnUse"><rect width="6" height="3" className="f-partial" /></pattern>
      <pattern id="fill-none" width="8" height="8" patternUnits="userSpaceOnUse"><path d="M0 0l8 8M8 0L0 8" className="ln none thin" /></pattern>
      <pattern id="fill-unknown" width="4" height="4" patternUnits="userSpaceOnUse"><circle cx="2" cy="2" r="1.2" className="f-unknown" /></pattern>
    </defs>
  );
}

interface Active { key: string; x: number; y: number; lines: string[]; session?: string; call?: string }

export function Strip({ view, days }: { view: View; days: Daily[] }) {
  const [ref, width] = useWidth();
  const layout = stripLayout(days, view.url.days, width);
  const marks = layout.slots.flatMap((s) => (s.kind === 'day' && layout.mode === 'marks' ? (s.day.lookups ?? []) : []));
  const [focus, setFocus] = useState<string | null>(null);
  const [active, setActive] = useState<Active | null>(null);
  const [details, setDetails] = useState<Record<string, SessionDetail>>({});
  const asked = useRef(new Set<string>());
  const current = marks.some((m) => m.id === focus) ? focus : marks[marks.length - 1]?.id;

  const show = (el: Element, x: number | null, y: number | null, a: Omit<Active, 'x' | 'y'>) => {
    const r = el.getBoundingClientRect();
    setActive({ ...a, x: x ?? r.left + r.width / 2, y: y ?? r.top });
    const id = a.session;
    if (!id || asked.current.has(id)) return;
    asked.current.add(id);
    // Time, agent and action of a mark are in its session.
    apiGet<SessionDetail>(`sessions/${encodeURIComponent(id)}`, { project: view.url.project }).then((d) => setDetails((all) => ({ ...all, [id]: d })), () => asked.current.delete(id));
  };
  const move = (e: KeyboardEvent<SVGGElement>) => {
    const step = e.key === 'ArrowRight' || e.key === 'ArrowUp' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowDown' ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const next = marks[marks.findIndex((m) => m.id === current) + step];
    if (!next) return;
    setFocus(next.id);
    e.currentTarget.ownerSVGElement?.querySelector<SVGAElement>(`[data-mark="${next.id}"]`)?.focus();
  };

  const rows = Math.max(4, layout.max);
  const plot = layout.mode === 'marks' ? rows * ROW : 132;
  const height = plot + 26;
  const detail = active?.session ? details[active.session] : undefined;
  const call = detail?.lookups.find((l) => l.id === active?.call);
  return (
    <>
      <Legend />
      <div ref={ref} className="strip">
        <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} role="group" aria-label={layout.mode === 'marks' ? 'Every look-up by day. Arrow keys move between look-ups.' : 'Look-ups per day by result'}>
          <Patterns />
          <path className="axis" d={`M0 ${plot + 2}H${width}`} />
          <g className="draw" onKeyDown={move}>
            {layout.slots.map((s) => {
              if (s.kind === 'gap') {
                const c = s.x + s.w / 2;
                return <g key={s.x}><title>{`${s.days} days without look-ups`}</title><path className="break" d={`M${c - 7} ${plot + 9}l6 -14M${c + 1} ${plot + 9}l6 -14`} /></g>;
              }
              const w = Math.max(2, Math.min(s.w - (s.w > 10 ? 6 : 1), 34));
              const x = s.x + (s.w - w) / 2;
              const label = s.label ? <text className="ax" x={s.x + s.w / 2} y={plot + 20} textAnchor="middle">{fmtDay(s.day.date)}</text> : null;
              if (layout.mode === 'columns') {
                const total = dayTotal(s.day);
                let base = plot;
                const lines = [`${fmtDay(s.day.date)}: ${plural(total, 'look-up')}`, ...VERDICTS.map((v) => `${s.day[COUNT[v]]} ${verdictLabel(v).toLowerCase()}`)];
                return (
                  <g key={s.day.date}>
                    {total ? (
                      <a href={view.href({ page: 'sessions', day: s.day.date })} aria-label={lines.join(', ')}
                        onPointerMove={(e) => show(e.currentTarget, e.clientX, e.clientY, { key: s.day.date, lines })} onPointerLeave={() => setActive(null)}
                        onFocus={(e) => show(e.currentTarget, null, null, { key: s.day.date, lines })} onBlur={() => setActive(null)}>
                        <rect className="hit" x={s.x} y="0" width={s.w} height={plot} />
                        {VERDICTS.map((v) => {
                          const h = (s.day[COUNT[v]] / layout.max) * (plot - 4);
                          if (!h) return null;
                          base -= h;
                          return <rect key={v} className={`col ${v}`} x={x} y={base} width={w} height={Math.max(1, h - 1)} />;
                        })}
                      </a>
                    ) : null}
                    {label}
                  </g>
                );
              }
              return (
                <g key={s.day.date}>
                  {(s.day.lookups ?? []).map((q, i) => {
                    const y = plot - i * ROW - ROW / 2;
                    const a = { key: q.id, session: q.session_id, call: q.id, lines: [q.question, verdictLabel(q.verdict)] };
                    return (
                      <a key={q.id} data-mark={q.id} tabIndex={q.id === current ? 0 : -1} href={view.href({ page: 'sessions', session: q.session_id, lookup: q.id })}
                        aria-label={`${fmtDay(s.day.date)}, ${verdictLabel(q.verdict)}: ${q.question}`}
                        onPointerMove={(e) => show(e.currentTarget, e.clientX, e.clientY, a)} onPointerLeave={() => setActive(null)}
                        onFocus={(e) => { setFocus(q.id); show(e.currentTarget, null, null, a); }} onBlur={() => setActive(null)}>
                        <rect className="hit" x={s.x} y={y - ROW / 2} width={s.w} height={ROW} />
                        <LinePath kind={verdictKind(q.verdict)} x={x} y={y} w={w} />
                      </a>
                    );
                  })}
                  {label}
                </g>
              );
            })}
          </g>
        </svg>
      </div>
      {active ? (
        <div id="tip" role="status" style={{ left: Math.max(8, Math.min(active.x + 14, window.innerWidth - 290)), top: active.y + 16 }}>
          {call && detail ? <div><b>{fmtWhen(call.at)}</b>, {clientName(detail.session.client)}, {call.action || actionOf(call.question) || 'search'}</div> : null}
          {active.lines.map((l) => <div key={l}>{l}</div>)}
        </div>
      ) : null}
      <DataTable caption="Look-ups per day" head={['Day', ...VERDICTS.map(verdictLabel)]} rows={days.filter(dayTotal).map((d) => [fmtDay(d.date), ...VERDICTS.map((v) => d[COUNT[v]])])} />
    </>
  );
}
