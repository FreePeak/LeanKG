import { Component, useEffect, useState, useSyncExternalStore, type FormEvent, type ReactNode } from 'react';
import { ApiError, apiGet, codeGet, setToken } from '@/api/client';
import type { Capabilities, Failures } from '@/api/types';
import { refresh, useAutoRefresh, useLoad } from '@/api/use-load';
import { Search } from '@/components/search';
import { StatusLine } from '@/components/status';
import { Chooser, useRuns } from '@/components/projects';
import { useFirstAdded } from '@/components/repos';
import { Problem } from '@/components/ui';
import { clientName, fmtInt } from '@/lib/format';
import { keyAction, NAV } from '@/lib/keys';
import { chosenProject, codeSelector, folderName, keepProject, lastProject, projectGroups, projectName } from '@/lib/projects';
import { parseHash, patch, toHash, type UrlState } from '@/lib/url';
import { FailuresPage } from '@/pages/failures';
import { KnowledgePage } from '@/pages/knowledge';
import { MapPage } from '@/pages/map';
import { MeasurementsPage } from '@/pages/measurements';
import { OverviewPage } from '@/pages/overview';
import { SessionsPage } from '@/pages/sessions';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

const SCREENS = { overview: OverviewPage, sessions: SessionsPage, map: MapPage, failures: FailuresPage, knowledge: KnowledgePage, measurements: MeasurementsPage };

/** A page that fails to draw says so, instead of leaving the window blank. */
class Boundary extends Component<{ children: ReactNode }, { error?: Error }> {
  state: { error?: Error } = {};
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  render() {
    return this.state.error ? <Problem what="this page" error={this.state.error} retry={() => window.location.reload()} /> : this.props.children;
  }
}

const subscribe = (cb: () => void) => {
  window.addEventListener('hashchange', cb);
  return () => window.removeEventListener('hashchange', cb);
};

export default function App() {
  const url = parseHash(useSyncExternalStore(subscribe, () => window.location.hash));
  const href = (change: Partial<UrlState>) => toHash(patch(url, change));
  const go = (change: Partial<UrlState>) => { window.location.hash = href(change); };
  const caps = useLoad('capabilities', '', (signal) => apiGet<Capabilities>('capabilities', undefined, signal));
  const [switchError, setSwitchError] = useState<{ name: string; error: Error } | null>(null);
  const [wanted, setWanted] = useState<string | null>(null);
  const projects = caps.data?.projects ?? [];
  const folders = caps.data?.folders ?? [];
  const folder = folders.find((f) => f.id === url.project);
  const project = folder ? undefined : chosenProject(projects, url.project, lastProject());
  const [adding, setAdding] = useState(false);
  const runs = useRuns(() => { caps.reload(); void refresh(); });

  // The new name is shown only after the project has answered.
  const open = async (id: string) => {
    setSwitchError(null);
    setWanted(id);
    const chosen = folders.find((f) => f.id === id);
    try {
      if (caps.data?.code && !chosen) await codeGet('index/status', { project: codeSelector(projects.find((p) => p.id === id)) });
      else await apiGet('sessions', { project: id, limit: 1 });
      if (!chosen) keepProject(id);
      go({ project: id });
    } catch (e) {
      setSwitchError({ name: chosen ? folderName(folders, chosen, !!url.hide) : projectName(projects, projects.find((p) => p.id === id)?.name ?? id, !!url.hide), error: e as Error });
    } finally {
      setWanted(null);
    }
  };
  useEffect(() => { window.scrollTo(0, 0); }, [url.page]);
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const action = keyAction(e);
      if (!action) return;
      e.preventDefault();
      if (action === 'find') document.getElementById('find')?.focus();
      else if (action === 'reload') void refresh();
      else window.location.hash = toHash(patch(parseHash(window.location.hash), { page: action }));
    };
    window.addEventListener('keydown', on);
    return () => window.removeEventListener('keydown', on);
  }, []);

  useFirstAdded(runs.status?.jobs, projects, (id, clean) => {
    keepProject(id);
    go({ project: id });
    if (clean) setAdding(false);
  });

  useAutoRefresh(!!caps.data && caps.data.recording !== 'off');

  const view: View = { url, go, href, caps: caps.data, reloadCaps: caps.reload, project, folder, runs, addProject: () => setAdding(true) };
  const failed = useLoad(caps.data ? `failures ${windowKey(view)}` : null, scopeOf(view), (signal) => apiGet<Failures>('failures', windowParams(view), signal)).data?.total;
  const Screen = SCREENS[url.page];
  const unauthorized = caps.error instanceof ApiError && caps.error.status === 401;
  const saveToken = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setToken(String(new FormData(e.currentTarget).get('token') ?? '').trim());
    caps.reload();
  };
  return (
    <>
      <div className="app">
        <header className="rail">
          <div className="in">
            <div className="name">leankg</div>
            {projects.length ? (
              <select aria-label="Project" aria-busy={wanted !== null} value={url.project ?? project?.id ?? ''} onChange={(e) => (e.target.value === '+' ? setAdding(true) : open(e.target.value))}>
                {url.project && !folder && !projects.some((p) => p.id === url.project) ? <option value={url.project}>Not found</option> : null}
                {projectGroups(projects, !!url.hide, folders).map((g) => {
                  const options = g.choices.map((p) => <option key={p.id} value={p.id} title={p.full ?? p.path} aria-label={p.full}>{p.label}</option>);
                  return g.label ? <optgroup key={g.label} label={g.label}>{options}</optgroup> : options;
                })}
                {runs.status?.actions ? <option value="+">Add project</option> : null}
              </select>
            ) : caps.data ? (
              <div className="start">
                <p>No project is indexed yet.</p>
                {runs.status?.actions ? <button type="button" className="btn k" onClick={() => setAdding(true)}>Choose a folder</button> : <p className="dim s">Run <code>leankg index</code> in one.</p>}
              </div>
            ) : null}
            <nav aria-label="Pages">
              {NAV.map(([p, t], i) => (
                <a key={p} href={href({ page: p })} aria-current={url.page === p ? 'page' : undefined}>
                  <i aria-hidden="true">{i + 1}</i><span>{t}</span>{p === 'failures' && failed ? <span className="count"> {fmtInt(failed)}</span> : null}
                </a>
              ))}
            </nav>
          </div>
        </header>
        <main>
          <Search view={view} />
          {adding ? <Chooser view={view} onClose={() => setAdding(false)} /> : null}
          {url.client ? <p className="dim s">Only look-ups by {clientName(url.client)}. <a href={href({ client: undefined })}>show all agents</a></p> : null}
          {wanted !== null ? <p className="dim" role="status">Opening the project</p> : null}
          {switchError ? <Problem what={`the project ${switchError.name}; the page still shows the earlier one`} error={switchError.error} retry={() => setSwitchError(null)} /> : null}
          {unauthorized ? (
            <form onSubmit={saveToken}>
              <h1>This server needs a token.</h1>
              <p>Paste the token the server was started with. It stays in this browser tab.</p>
              <input name="token" type="password" aria-label="Token" autoComplete="off" required /> <button type="submit" className="btn k">Open the dashboard</button>
            </form>
          ) : (
            <>
              {caps.error ? <Problem what="the server's capabilities" error={caps.error} retry={caps.reload} /> : null}
              {caps.data || caps.error ? <Boundary key={`${url.page} ${url.project ?? ''}`}><Screen view={view} /></Boundary> : <p className="dim" role="status">Loading</p>}
            </>
          )}
        </main>
      </div>
      <StatusLine view={view} />
    </>
  );
}
