import { useState, type ReactNode, type PointerEvent, type FocusEvent } from 'react';
import { compact } from '@/lib/format';
import { verdictKind } from '@/lib/verdict';

export function Seg<T extends string | number | boolean>({ label, options, value, onPick }: { label: string; options: [T, string][]; value: T; onPick: (v: T) => void }) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map(([v, text]) => (
        <button key={String(v)} type="button" aria-pressed={v === value} onClick={() => onPick(v)}>{text}</button>
      ))}
    </div>
  );
}

/** Every failure says what failed and what to do. */
export function Problem({ what, error, retry }: { what: string; error: Error; retry: () => void }) {
  return (
    <div className="problem" role="alert">
      <span>Could not load {what}. {error.message.replace(/\.$/, '')}. Check that LeanKG is running, then try again.</span>
      <button type="button" className="quiet" onClick={retry}>Try again</button>
    </div>
  );
}

/** Keeps the earlier result on screen, dimmed, while the next one loads. */
export function Loading<T>({ state, what, children }: { state: { data?: T; error?: Error; loading: boolean; reload: () => void }; what: string; children: (data: T) => ReactNode }) {
  return (
    <>
      {state.error ? <Problem what={what} error={state.error} retry={state.reload} /> : null}
      {state.data !== undefined && state.data !== null ? (
        <div className={state.loading || state.error ? 'stale' : undefined} aria-busy={state.loading}>{children(state.data)}</div>
      ) : state.error ? null : (
        <p className="muted" role="status">Loading {what}</p>
      )}
    </>
  );
}

export function Icon({ kind }: { kind: 'ok' | 'diff' | 'miss' | 'no' | 'unknown' }) {
  return (
    <svg className={`icon ${kind}`} viewBox="0 0 18 18" aria-hidden="true">
      {kind === 'ok' && (<><circle cx="9" cy="9" r="8" className="fill" /><path d="M5 9.2l2.8 2.8L13 6.6" className="tick" /></>)}
      {kind === 'diff' && <path d="M9 1l8 8-8 8-8-8z" className="fill" />}
      {kind === 'miss' && <circle cx="9" cy="9" r="7" className="ring" />}
      {kind === 'unknown' && <circle cx="9" cy="9" r="7" className="ring dash" />}
      {kind === 'no' && <line x1="4" x2="14" y1="9" y2="9" className="ring" />}
    </svg>
  );
}
export const VERDICT_ICON = { full: 'ok', partial: 'diff', none: 'miss', unknown: 'unknown' } as const;
export const verdictIcon = (v: string) => VERDICT_ICON[verdictKind(v)];

export function Copy({ text, label = 'Copy command', show = true, primary }: { text: string; label?: string; show?: boolean; primary?: boolean }) {
  const [done, setDone] = useState('');
  return (
    <span className="copy">
      {show ? <code>{text}</code> : null}
      <button type="button" className={primary ? 'go' : 'quiet'} onClick={() => navigator.clipboard.writeText(text).then(() => setDone('Copied'), () => setDone('Copy failed: select the text and copy it'))}>{label}</button>
      <span role="status" className="muted">{done}</span>
    </span>
  );
}

export interface HBar { key: string; label: string; value: number; shown?: string; tone?: string; href?: string; title?: string }
export function HBars({ rows, empty = 'No data yet' }: { rows: HBar[]; empty?: string }) {
  if (!rows.length) return <p className="muted">{empty}</p>;
  const max = Math.max(1, ...rows.map((r) => r.value));
  return (
    <ul className="hbars">
      {rows.map((r) => {
        const body = (<><span>{r.label}</span><span className="track"><i className={r.tone} style={{ width: `${(r.value / max) * 100}%` }} /></span><span className="n">{r.shown ?? compact(r.value)}</span></>);
        return <li key={r.key} title={r.title}>{r.href ? <a className="hbrow" href={r.href}>{body}</a> : <div className="hbrow">{body}</div>}</li>;
      })}
    </ul>
  );
}

export function Pair({ title, a, b, note, show = compact }: { title: string; a: number; b: number; note?: string; show?: (v: number) => string }) {
  const max = Math.max(1, a, b);
  return (
    <div>
      <div className="strong">{title}</div>
      {([['LeanKG', a, ''], ['Plain search', b, 'plain']] as const).map(([name, v, tone]) => (
        <div className="pr" key={name}><span>{name}</span><span className="track"><i className={tone} style={{ width: `${Math.max(1, (v / max) * 100)}%` }} /></span><b>{show(v)}</b></div>
      ))}
      {note ? <div className="muted">{note}</div> : null}
    </div>
  );
}

/** A tooltip that follows the pointer and also opens on keyboard focus. */
export function useTip() {
  const [tip, setTip] = useState<{ x: number; y: number; lines: string[] } | null>(null);
  const bind = (lines: string[]) => ({
    onPointerMove: (e: PointerEvent) => setTip({ x: e.clientX, y: e.clientY, lines }),
    onPointerLeave: () => setTip(null),
    onFocus: (e: FocusEvent) => { const r = e.currentTarget.getBoundingClientRect(); setTip({ x: r.left + r.width / 2, y: r.top, lines }); },
    onBlur: () => setTip(null),
  });
  const node = tip ? (
    <div id="tip" role="status" style={{ left: Math.min(tip.x + 14, window.innerWidth - 270), top: tip.y + 16 }}>
      {tip.lines.map((l) => <div key={l}>{l}</div>)}
    </div>
  ) : null;
  return { bind, node };
}

export function DataTable({ caption, head, rows }: { caption: string; head: string[]; rows: (string | number)[][] }) {
  return (
    <details className="astable">
      <summary>Show as table</summary>
      <div className="scroll">
        <table>
          <caption className="sr">{caption}</caption>
          <thead><tr>{head.map((h) => <th key={h} scope="col">{h}</th>)}</tr></thead>
          <tbody>{rows.map((r) => <tr key={String(r[0])}>{r.map((c, i) => <td key={i}>{c}</td>)}</tr>)}</tbody>
        </table>
      </div>
    </details>
  );
}
