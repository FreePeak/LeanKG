import { codeSelector } from '@/lib/projects';
import { useEffect, useState, type KeyboardEvent } from 'react';
import { codeGet } from '@/api/client';
import type { SearchHit } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { scopeOf, type View } from '@/view';

export function Search({ view }: { view: View }) {
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  const [at, setAt] = useState(0);
  // The text Enter was pressed on before its results arrived.
  const [pending, setPending] = useState<string | null>(null);
  useEffect(() => { const t = setTimeout(() => setQ(text.trim()), 150); return () => clearTimeout(t); }, [text]);
  const state = useLoad(q ? `search ${q}` : null, scopeOf(view), (signal) => codeGet<SearchHit[]>('search', { q, project: codeSelector(view.project) }, signal));
  const hits = (state.data ?? []).slice(0, 8);
  const target = (h: SearchHit) => (h.kind === 'file' ? { page: 'map' as const, file: h.path, symbol: undefined } : { page: 'map' as const, symbol: h.id, file: undefined });
  const close = () => { setText(''); setQ(''); setAt(0); setPending(null); };
  // Until both hold, the list on screen answers an earlier text.
  const current = q === text.trim() && !state.loading && !state.error;
  useEffect(() => {
    if (pending === null || pending !== q || state.loading) return;
    setPending(null);
    if (!state.error && hits[0]) { view.go(target(hits[0])); close(); }
  });
  const key = (e: KeyboardEvent) => {
    if (e.key === 'Escape') { close(); (e.target as HTMLElement).blur(); }
    if (e.key === 'ArrowDown') { e.preventDefault(); setAt((a) => Math.min(a + 1, hits.length - 1)); }
    if (e.key === 'ArrowUp') { e.preventDefault(); setAt((a) => Math.max(a - 1, 0)); }
    if (e.key === 'Enter') {
      if (!current) { setQ(text.trim()); setPending(text.trim() || null); }
      else if (hits[at]) { view.go(target(hits[at])); close(); }
    }
  };
  return (
    <div className="find">
      <span aria-hidden="true">&gt;</span>
      <input id="find" value={text} onChange={(e) => { setText(e.target.value); setAt(0); setPending(null); }} onKeyDown={key} placeholder="Find a function to see who calls it" aria-label="Find a function" autoComplete="off" />
      <kbd aria-hidden="true">/</kbd>
      {q && text ? (
        <ul aria-label="Search results">
          {state.error ? <li role="alert">Search failed. {state.error.message}. Try again.</li> : null}
          {hits.map((h, i) => <li key={h.id}><a className={i === at ? 'cur' : undefined} href={view.href(target(h))} onClick={close}><span>{h.name}</span><span className="dim">{h.path}:{h.line}</span></a></li>)}
          {!state.error && !hits.length ? <li>{state.loading ? 'Searching' : 'No function has that name'}</li> : null}
        </ul>
      ) : null}
    </div>
  );
}
