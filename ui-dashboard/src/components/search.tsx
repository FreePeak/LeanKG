import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { codeGet } from '@/api/client';
import type { SearchHit } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { scopeOf, type View } from '@/view';

export function Search({ view }: { view: View }) {
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  const [at, setAt] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  // "/" puts the cursor in the search, unless the reader is typing somewhere.
  useEffect(() => {
    const on = (e: globalThis.KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || /^(INPUT|TEXTAREA|SELECT)$/.test((e.target as Element).tagName)) return;
      e.preventDefault();
      input.current?.focus();
    };
    window.addEventListener('keydown', on);
    return () => window.removeEventListener('keydown', on);
  }, []);
  useEffect(() => { const t = setTimeout(() => setQ(text.trim()), 150); return () => clearTimeout(t); }, [text]);
  const state = useLoad(q ? `search ${q}` : null, scopeOf(view), (signal) => codeGet<SearchHit[]>('search', { q, project: view.url.project }, signal));
  const hits = (state.data ?? []).slice(0, 8);
  const target = (h: SearchHit) => (h.kind === 'file' ? { page: 'map' as const, file: h.path, symbol: undefined } : { page: 'map' as const, symbol: h.id, file: undefined });
  const close = () => { setText(''); setQ(''); setAt(0); };
  const key = (e: KeyboardEvent) => {
    if (e.key === 'Escape') close();
    if (e.key === 'ArrowDown') { e.preventDefault(); setAt((a) => Math.min(a + 1, hits.length - 1)); }
    if (e.key === 'ArrowUp') { e.preventDefault(); setAt((a) => Math.max(a - 1, 0)); }
    if (e.key === 'Enter' && hits[at]) { view.go(target(hits[at])); close(); }
  };
  return (
    <div className="find">
      <input ref={input} value={text} onChange={(e) => { setText(e.target.value); setAt(0); }} onKeyDown={key} placeholder="Find a function to see who calls it" aria-label="Find a function" autoComplete="off" />
      {text ? null : <kbd aria-hidden="true">/</kbd>}
      {q && text ? (
        <ul aria-label="Search results">
          {state.error ? <li role="alert">Search failed. {state.error.message}. Try again.</li> : null}
          {hits.map((h, i) => <li key={h.id}><a className={i === at ? 'cur' : undefined} href={view.href(target(h))} onClick={close}><span>{h.name}</span><span className="muted code">{h.path}:{h.line}</span></a></li>)}
          {!state.error && !hits.length ? <li>{state.loading ? 'Searching' : 'No function has that name'}</li> : null}
        </ul>
      ) : null}
    </div>
  );
}
