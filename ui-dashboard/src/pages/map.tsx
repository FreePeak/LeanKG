import { codeGet } from '@/api/client';
import type { FileImpact, GraphMap, SearchHit } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { MapFrame, TrackMap } from '@/components/track';
import { Box, Command, Copy, Loading, Seg } from '@/components/ui';
import { plural } from '@/lib/format';
import { mapHeadline } from '@/lib/map-layout';
import { codeSelector, folderName, repoNames } from '@/lib/projects';
import { folderRepos, scopeOf, type View } from '@/view';

const SOURCE_LINES = 12;

function Source({ view, path, line }: { view: View; path: string; line: number }) {
  const state = useLoad(`file ${path}`, scopeOf(view), (signal) => codeGet<{ content: string }>('file', { path, project: codeSelector(view.project) }, signal));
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
  const p = view.project;
  if (!p) return null;
  const { state, indexed_at, files_changed } = p.index;
  if (state === 'stale' && p.index.reason) {
    return <><p>The {p.index.reason.split(',')[0]}.</p><Command text="leankg index" /></>;
  }
  if (state === 'stale' || state === 'not_indexed' || state === 'incomplete') {
    return <><p>{state === 'stale' ? `${plural(files_changed ?? 0, 'file')} changed since the index, so lines may have moved.` : 'The index of this project is not complete.'}</p><Command text="leankg index" /></>;
  }
  return state === 'fresh' && indexed_at ? null : <p className="dim">Index state unknown.</p>;
}

function FileView({ view, file }: { view: View; file: string }) {
  const state = useLoad(`impact ${file}`, scopeOf(view), (signal) =>
    codeGet<FileImpact>('graph/file', { path: file, project: codeSelector(view.project) }, signal));
  return (
    <Loading state={state} what={`the impact of ${file}`}>
      {(r) => {
        const hits = r.impact ?? [];
        return (
          <>
            <h1>{hits.length ? `Changing ${file} reaches ${r.truncated ? 'at least ' : ''}${plural(hits.length, 'place')}` : r.truncated ? `No place that depends on ${file} is shown, and the list is cut` : `Nothing that depends on ${file} was found`}</h1>
            <p>Select a name to see its calls.</p>
            <section>
              <ul className="files">{hits.map((h) => <li key={h.qualified_name}><a href={view.href({ symbol: h.qualified_name, file: undefined })}>{h.qualified_name}</a><span className="dim">{plural(h.depth, 'step')} away</span></li>)}</ul>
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
  const state = useLoad('start', scopeOf(view), (signal) => codeGet<SearchHit[]>('search', { q: 'main', project: codeSelector(view.project) }, signal));
  return (
    <>
      <h1>Find a function to see who calls it</h1>
      <p>Type a name in the search above, or start from one of these.</p>
      <IndexNote view={view} />
      <Loading state={state} what="the code index" frame={<MapFrame reading="the entry points from the code index" />}>
        {(hits) => hits.length ? (
          <ul className="files">{hits.slice(0, 10).map((h) => <li key={h.id}><a href={view.href(h.kind === 'file' ? { file: h.path } : { symbol: h.id })}>{h.name}</a><span className="dim">{h.path}:{h.line}</span></li>)}</ul>
        ) : <p>No data yet. Index the project with <code>leankg index</code>.</p>}
      </Loading>
    </>
  );
}

function Choose({ view }: { view: View }) {
  const projects = view.caps?.projects ?? [];
  const hide = !!view.url.hide;
  return (
    <>
      <h1>Choose a repository of {folderName(view.caps?.folders ?? [], view.folder!, hide)}</h1>
      <p>A call map is read from the code index of one repository.</p>
      <ul className="files">{folderRepos(view).map((p) => <li key={p.id}><a href={view.href({ project: p.id, page: 'map' })}>{repoNames(projects, [p.id], hide)}</a><span className="dim">{hide ? '' : p.path_label}</span></li>)}</ul>
    </>
  );
}

export function MapPage({ view }: { view: View }) {
  const { symbol, depth, file, tests } = view.url;
  const project = codeSelector(view.project);
  const state = useLoad(symbol && !view.folder ? `map ${symbol} ${depth} ${tests}` : null, scopeOf(view), (signal) => codeGet<GraphMap>('graph/map', { symbol, depth, tests: tests ? 1 : undefined, project }, signal));
  if (view.caps && !view.caps.code) return <><h1>This server has no code index to read.</h1><p>Run this inside an indexed project.</p><Command text="leankg dashboard" /></>;
  if (view.folder) return <Choose view={view} />;
  if (file) return <FileView view={view} file={file} />;
  if (!symbol) return <Start view={view} />;
  const root = view.project;
  return (
    <Loading state={state} what={`the call map of ${symbol}`} frame={<Box title="Calls"><MapFrame reading={`the callers and calls of ${symbol.split('::').pop()} from the code index`} /></Box>}>
      {(map) => {
        const f = map.focus;
        const entry = !!map.nodes.find((n) => n.id === f.id)?.entry_point;
        const callers = map.nodes.filter((n) => n.level === -1).map((n) => `${n.name} (${n.path}:${n.line})`);
        return (
          <>
            <h1>{mapHeadline(f.name, entry, map.reach, map.unresolved, map.truncated)}.</h1>
            <Box title="Calls" act={<Seg label="Steps" value={depth} options={[[1, '1 step'], [2, '2 steps'], [3, '3 steps']]} onPick={(d) => view.go({ depth: d })} />}>
              <IndexNote view={view} />
              {tests || map.tests_hidden ? <label className="s"><input type="checkbox" checked={!!tests} onChange={(e) => view.go({ tests: e.target.checked ? '1' : undefined })} /> Show tests{tests ? '' : ` (${map.tests_hidden} hidden)`}</label> : null}
              <div className="scroll" tabIndex={0} role="group" aria-label="Call map, scrolls sideways"><TrackMap map={map} height={240} onFocus={(id) => view.go({ symbol: id })} /></div>
              <p className="s dim">A line is a call found in the code. Select a function to centre the map on it.{map.unresolved ? ` ${plural(map.unresolved, 'call site')} could not be followed.` : ''}{map.truncated ? ' The map is cut: not every call is shown, and the counts are lower bounds.' : ''}</p>
            </Box>
            <div className="two">
              <Box title="Files to check">
                {map.reach.files.length ? (
                  <table><tbody>{map.reach.files.map((x) => <tr key={x.path}><td><a href={view.href({ file: x.path, symbol: undefined })} aria-label={`Impact of ${x.path}`}>{x.path}</a></td><td className="dim r">{x.relation}</td></tr>)}</tbody></table>
                ) : <p className="dim">No file that calls it was found.</p>}
              </Box>
              <Box title={f.name}>
                <p className="s dim">{f.path}:{f.line}</p>
                <Source view={view} path={f.path} line={f.line} />
                <div className="acts">
                  {root?.local_root ? <a className="btn" href={`vscode://file/${encodeURI(`${root.local_root.replace(/^\//, '')}/${f.path}`)}:${f.line}`}>Open in editor</a> : <Copy text={`${f.path}:${f.line}`} label="copy path" />}
                  <Copy label="copy for an agent" text={`${f.name} is defined at ${f.path}:${f.line}. Direct callers: ${callers.join(', ') || 'none found'}. Files to check: ${map.reach.files.map((x) => x.path).join(', ') || 'none'}.${map.truncated || map.folded?.length ? ' These lists are not complete.' : ''}`} />
                </div>
              </Box>
            </div>
          </>
        );
      }}
    </Loading>
  );
}
