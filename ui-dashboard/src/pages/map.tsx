import { useEffect, useState } from 'react';
import { codeGet, codePost } from '@/api/client';
import type { FileImpact, GraphMap, SearchHit } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { LevelList, TrackMap } from '@/components/track';
import { Copy, Loading, Seg } from '@/components/ui';
import { fmtWhen, plural } from '@/lib/format';
import { mapHeadline } from '@/lib/map-layout';
import { scopeOf, type View } from '@/view';

const SOURCE_LINES = 12;

function Source({ view, path, line }: { view: View; path: string; line: number }) {
  const state = useLoad(`file ${path}`, scopeOf(view), (signal) => codeGet<{ content: string }>('file', { path, project: view.url.project }, signal));
  return (
    <Loading state={state} what={`the source of ${path}`}>
      {(f) => (
        <pre tabIndex={0} aria-label={`Source from line ${line}`}>
          {f.content.split('\n').slice(line - 1, line - 1 + SOURCE_LINES).map((t, i) => (i ? <span key={i}>{`${t}\n`}</span> : <b key={i}>{`${t}\n`}</b>))}
        </pre>
      )}
    </Loading>
  );
}

function IndexNote({ view }: { view: View }) {
  const p = view.caps?.projects.find((x) => x.id === view.url.project) ?? view.caps?.projects[0];
  if (!p) return null;
  const { state, indexed_at, files_changed } = p.index;
  if (state === 'stale' || state === 'not_indexed') {
    return <div className="fix"><span>{state === 'stale' ? `${plural(files_changed ?? 0, 'file')} changed since the index, so lines may have moved.` : 'This project is not indexed yet.'}</span><Copy text="leankg index" /></div>;
  }
  return <p className="muted">{state === 'fresh' && indexed_at ? `Index up to date, made ${fmtWhen(indexed_at)}.` : 'Index state unknown.'}</p>;
}

function FileView({ view, file }: { view: View; file: string }) {
  const state = useLoad(`impact ${file}`, scopeOf(view), (signal) =>
    codePost<{ result: FileImpact }>('query', { project: view.url.project }, { query: file, params: { action: 'impact' } }, signal).then((d) => d.result));
  return (
    <Loading state={state} what={`the impact of ${file}`}>
      {(r) => {
        const hits = r.impact ?? [];
        return (
          <>
            <h1>{hits.length ? `Changing ${file} reaches ${plural(hits.length, 'place')}` : `Nothing that depends on ${file} was found`}</h1>
            <p className="sub">Select a name to see its calls.</p>
            <section className="plate">
              <ul className="files">{hits.map((h) => <li key={h.qualified_name}><a href={view.href({ symbol: h.qualified_name, file: undefined })}>{h.qualified_name}</a><span className="muted">{plural(h.depth, 'step')} away</span></li>)}</ul>
              <Source view={view} path={file} line={1} />
              <Copy text={file} label="Copy path" />
            </section>
          </>
        );
      }}
    </Loading>
  );
}

function Start({ view }: { view: View }) {
  const state = useLoad('start', scopeOf(view), (signal) => codeGet<SearchHit[]>('search', { q: 'main', project: view.url.project }, signal));
  return (
    <>
      <h1>Find a function to see who calls it</h1>
      <p className="sub">Type a name in the search box, or start from one of these.</p>
      <IndexNote view={view} />
      <Loading state={state} what="the code index">
        {(hits) => hits.length ? (
          <section className="plate"><ul className="files">{hits.slice(0, 10).map((h) => <li key={h.id}><a href={view.href(h.kind === 'file' ? { file: h.path } : { symbol: h.id })}>{h.name}</a><span className="muted">{h.path}:{h.line}</span></li>)}</ul></section>
        ) : <p>No data yet. Index the project with <code>leankg index</code>.</p>}
      </Loading>
    </>
  );
}

export function MapPage({ view }: { view: View }) {
  const { symbol, depth, file, tests, project } = view.url;
  const [trail, setTrail] = useState<{ id: string; name: string; project?: string }[]>([]);
  const state = useLoad(symbol ? `map ${symbol} ${depth} ${tests}` : null, scopeOf(view), (signal) => codeGet<GraphMap>('graph/map', { symbol, depth, tests: tests ? 1 : undefined, project }, signal));
  const focus = state.data?.focus;
  useEffect(() => {
    if (!focus) return;
    setTrail((t) => {
      const mine = t.filter((x) => x.project === project);
      const at = mine.findIndex((x) => x.id === focus.id);
      return at >= 0 ? mine.slice(0, at + 1) : [...mine, { id: focus.id, name: focus.name, project }].slice(-6);
    });
  }, [focus?.id, focus?.name, project]);

  if (view.caps && !view.caps.code) return <><h1>This server has no code index to read</h1><p className="sub">Run <code>leankg dashboard</code> inside an indexed project.</p></>;
  if (file) return <FileView view={view} file={file} />;
  if (!symbol) return <Start view={view} />;
  const root = view.caps?.projects.find((p) => p.id === project) ?? view.caps?.projects[0];
  return (
    <Loading state={state} what={`the call map of ${symbol}`}>
      {(map) => {
        const f = map.focus;
        const entry = !!map.nodes.find((n) => n.id === f.id)?.entry_point;
        const callers = map.nodes.filter((n) => n.level === -1).map((n) => `${n.name} (${n.path}:${n.line})`);
        return (
          <>
            <h1>{mapHeadline(f.name, entry, map.reach, map.unresolved)}</h1>
            <p className="sub">Calls run left to right. Select a station to centre the map on it; point at one to light its route.</p>
            <div className="filters">
              <Seg label="Steps" value={depth} options={[[1, '1 step'], [2, '2 steps'], [3, '3 steps']]} onPick={(d) => view.go({ depth: d })} />
              <span className="muted">from the selected function</span>
              {tests || map.tests_hidden ? <label><input type="checkbox" checked={!!tests} onChange={(e) => view.go({ tests: e.target.checked ? '1' : undefined })} /> Show tests{tests ? '' : ` (${map.tests_hidden} hidden)`}</label> : null}
            </div>
            <IndexNote view={view} />
            <div className="row map">
              <div className="board">
                <div className="trail"><span className="muted">Visited</span>{trail.map((t) => <a key={t.id} aria-current={t.id === f.id || undefined} href={view.href({ symbol: t.id })}>{t.name}</a>)}</div>
                <TrackMap map={map} onFocus={(id) => view.go({ symbol: id })} />
                <LevelList map={map} href={(id) => view.href({ symbol: id })} />
                {map.truncated ? <p className="muted">The map is cut: not every call is shown.</p> : null}
              </div>
              <aside className="inspect">
                <h2>{f.name}</h2>
                <div className="muted">{f.path}:{f.line}</div>
                <p className="reach">{map.reach.files.length ? `Check ${plural(map.reach.files.length, 'file')} before you change it` : 'No file that calls it was found'}</p>
                <ul className="files">{map.reach.files.map((x) => <li key={x.path}><a href={view.href({ file: x.path, symbol: undefined })} aria-label={`Impact of ${x.path}`}>{x.path}</a><span className="muted">{x.relation}</span></li>)}</ul>
                {map.unresolved ? <p className="muted">{plural(map.unresolved, 'call site')} could not be resolved.</p> : null}
                <Source view={view} path={f.path} line={f.line} />
                <div className="acts">
                  {root?.local_root ? <a className="go" href={`vscode://file/${encodeURI(`${root.local_root.replace(/^\//, '')}/${f.path}`)}:${f.line}`}>Open in editor</a> : <Copy primary show={false} text={`${f.path}:${f.line}`} label="Copy path" />}
                  <Copy show={false} label="Copy for agent" text={`${f.name} is defined at ${f.path}:${f.line}. Direct callers: ${callers.join(', ') || 'none found'}. Files to check: ${map.reach.files.map((x) => x.path).join(', ') || 'none'}.`} />
                </div>
              </aside>
            </div>
          </>
        );
      }}
    </Loading>
  );
}
