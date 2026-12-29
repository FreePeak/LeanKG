import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { Headline } from '@/lib/verdict';
import type { View } from '@/view';

/** A panel with its title in the border line. */
export function Box({ title, act, id, children }: { title: string; act?: ReactNode; id?: string; children: ReactNode }) {
  return (
    <section className="box" id={id} aria-label={title}>
      <h2>{title}</h2>
      {act ? <div className="act">{act}</div> : null}
      {children}
    </section>
  );
}

export function Head({ lead, rest }: Headline) {
  return <h1>{lead} {rest ? <span>{rest}</span> : null}</h1>;
}

export function Seg<T extends string | number | boolean>({ label, options, value, onPick }: { label: string; options: [T, string][]; value: T; onPick: (v: T) => void }) {
  return (
    <span className="seg" role="group" aria-label={label}>
      {options.map(([v, text]) => (
        <button key={String(v)} type="button" aria-pressed={v === value} onClick={() => onPick(v)}>{text}</button>
      ))}
    </span>
  );
}

export function Period({ view }: { view: View }) {
  return <Seg label="Period" value={view.url.days} options={[[7, '7 days'], [30, '30 days'], [90, '90 days']]} onPick={(days) => view.go({ days, day: undefined })} />;
}

/** Every failure says what failed and what to do. */
export function Problem({ what, error, retry }: { what: string; error: Error; retry: () => void }) {
  return (
    <div className="problem" role="alert">
      <span>Could not load {what}. {error.message.charAt(0).toUpperCase() + error.message.slice(1).replace(/\.$/, '')}. Check that LeanKG is running, then try again.</span>
      <button type="button" className="t" onClick={retry}>Try again</button>
    </div>
  );
}

/** Keeps the earlier result on screen, dimmed, while the next one loads. */
export function Loading<T>({ state, what, children, frame }: { state: { data?: T; error?: Error; loading: boolean; reload: () => void }; what: string; children: (data: T) => ReactNode; frame?: ReactNode }) {
  return (
    <>
      {state.error ? <Problem what={what} error={state.error} retry={state.reload} /> : null}
      {state.data !== undefined && state.data !== null ? (
        <div className={state.loading || state.error ? 'stack stale' : 'stack'} aria-busy={state.loading}>{children(state.data)}</div>
      ) : state.error ? null : (
        frame ?? <p className="dim" role="status">Loading {what}</p>
      )}
    </>
  );
}

export function Copy({ text, label = 'copy' }: { text: string; label?: string }) {
  const [done, setDone] = useState('');
  return (
    <>
      <button type="button" className="t" onClick={() => navigator.clipboard.writeText(text).then(() => setDone('copied'), () => setDone('select the text and copy it'))}>{label}</button>
      <span role="status" className="dim">{done}</span>
    </>
  );
}

/** A command to run in a terminal. */
export function Command({ text }: { text: string }) {
  return <div className="term row"><span><b>$</b> <code>{text}</code></span><span><Copy text={text} /></span></div>;
}

export interface Bar { key: string; label: string; value: number; shown: string; href?: string; title?: string; current?: boolean; extra?: ReactNode }
/** Ranked rows, each with its share of the largest drawn behind it. */
export function Bars({ rows }: { rows: Bar[] }) {
  const max = Math.max(1, ...rows.map((r) => r.value));
  return (
    <ol className="bars">
      {rows.map((r) => {
        const body = (<><i style={{ width: `${(r.value / max) * 100}%` }} /><span>{r.label}</span><b>{r.shown}</b></>);
        return (
          <li key={r.key} title={r.title}>
            {r.href ? <a className="row" aria-current={r.current || undefined} href={r.href}>{body}</a> : <div className="row">{body}</div>}
            {r.extra}
          </li>
        );
      })}
    </ol>
  );
}

export function Pair({ title, a, b, note, show }: { title: string; a: number; b: number; note?: string; show: (v: number) => string }) {
  const max = Math.max(1, a, b);
  return (
    <div>
      <b>{title}</b>
      {([['LeanKG', a, ''], ['Plain search', b, 'plain']] as const).map(([name, v, tone]) => (
        <div className="pr" key={name}><span>{name}</span><span><i className={tone} style={{ width: `${Math.max(1, (v / max) * 100)}%` }} /></span><b>{show(v)}</b></div>
      ))}
      {note ? <div className="dim s">{note}</div> : null}
    </div>
  );
}

export function DataTable({ caption, head, rows }: { caption: string; head: string[]; rows: ReactNode[][] }) {
  return (
    <details className="astable">
      <summary>Show as table</summary>
      <div className="scroll">
        <table>
          <caption className="sr">{caption}</caption>
          <thead><tr>{head.map((h, i) => <th key={h} scope="col" className={i ? 'r' : undefined}>{h}</th>)}</tr></thead>
          <tbody>{rows.map((r, j) => <tr key={j}>{r.map((c, i) => <td key={i} className={i ? 'r' : undefined}>{c}</td>)}</tr>)}</tbody>
        </table>
      </div>
    </details>
  );
}

/** The width of a chart's container, so that it is drawn at its real size. */
export function useWidth(start = 640) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(start);
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(([e]) => e.contentRect.width && setWidth(Math.floor(e.contentRect.width)));
    watch.observe(el);
    return () => watch.disconnect();
  }, []);
  return [ref, width] as const;
}

/** A choice made by default stays while it still exists, so a reload does not move the reader. */
export function useKept(by: string, first: string | undefined, all: string[]) {
  const kept = useRef({ by, id: first });
  if (kept.current.by !== by || !kept.current.id || !all.includes(kept.current.id)) kept.current = { by, id: first };
  return kept.current.id;
}
