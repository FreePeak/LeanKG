import { Component, useEffect, useState, useSyncExternalStore, type FormEvent, type ReactNode } from 'react';
import { ApiError, apiGet, codeGet, setToken } from '@/api/client';
import type { Capabilities } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Search } from '@/components/search';
import { Problem } from '@/components/ui';
import { projectName } from '@/lib/projects';
import { parseHash, patch, toHash, type Page, type UrlState } from '@/lib/url';
import { FailuresPage } from '@/pages/failures';
import { KnowledgePage } from '@/pages/knowledge';
import { MapPage } from '@/pages/map';
import { OverviewPage } from '@/pages/overview';
import { SessionsPage } from '@/pages/sessions';
import type { View } from '@/view';

const NAV: [Page, string][] = [['overview', 'Overview'], ['sessions', 'Sessions'], ['map', 'Code map'], ['failures', 'Failures'], ['knowledge', 'Knowledge']];
const SCREENS = { overview: OverviewPage, sessions: SessionsPage, map: MapPage, failures: FailuresPage, knowledge: KnowledgePage };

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

  // The new name is shown only after the project has answered.
  const open = async (id: string) => {
    setSwitchError(null);
    setWanted(id);
    try {
      if (caps.data?.code) await codeGet('index/status', { project: id });
      else await apiGet('sessions', { project: id, limit: 1 });
      go({ project: id });
    } catch (e) {
      setSwitchError({ name: projectName(projects, projects.find((p) => p.id === id)?.name ?? id, !!url.hide), error: e as Error });
    } finally {
      setWanted(null);
    }
  };
  useEffect(() => { window.scrollTo(0, 0); }, [url.page]);

  const view: View = { url, go, href, caps: caps.data, reloadCaps: caps.reload };
  const Screen = SCREENS[url.page];
  const unauthorized = caps.error instanceof ApiError && caps.error.status === 401;
  const saveToken = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setToken(String(new FormData(e.currentTarget).get('token') ?? '').trim());
    caps.reload();
  };
  return (
    <>
      <header className="bar">
        <span className="brand">LeanKG</span>
        <select aria-label="Project" aria-busy={wanted !== null} value={url.project ?? projects[0]?.id ?? ''} onChange={(e) => open(e.target.value)} disabled={!projects.length}>
          {url.project && !projects.some((p) => p.id === url.project) ? <option value={url.project}>{url.project} (not found)</option> : null}
          {projects.map((p) => <option key={p.id} value={p.id} title={url.hide ? undefined : p.path_label}>{projectName(projects, p.name, !!url.hide)}</option>)}
        </select>
        <Search view={view} />
        <button type="button" className="hide" aria-pressed={!!url.hide} onClick={() => go({ hide: url.hide ? undefined : '1' })}>Hide names</button>
        <nav className="main" aria-label="Pages">
          {NAV.map(([p, t]) => <a key={p} href={href({ page: p })} aria-current={url.page === p ? 'page' : undefined}>{t}</a>)}
        </nav>
      </header>
      <main>
        {wanted !== null ? <p className="muted" role="status">Opening the project</p> : null}
        {switchError ? <Problem what={`the project ${switchError.name}; the page still shows the earlier one`} error={switchError.error} retry={() => setSwitchError(null)} /> : null}
        {unauthorized ? (
          <form className="plate" onSubmit={saveToken}>
            <h1>This server needs a token</h1>
            <p className="sub">Paste the token the server was started with. It stays in this browser tab.</p>
            <input name="token" type="password" aria-label="Token" autoComplete="off" required /> <button type="submit" className="go">Open the dashboard</button>
          </form>
        ) : (
          <>
            {caps.error ? <Problem what="the server's capabilities" error={caps.error} retry={caps.reload} /> : null}
            {caps.data || caps.error ? <Boundary key={`${url.page} ${url.project ?? ''}`}><Screen view={view} /></Boundary> : <p className="muted" role="status">Loading</p>}
          </>
        )}
      </main>
    </>
  );
}
