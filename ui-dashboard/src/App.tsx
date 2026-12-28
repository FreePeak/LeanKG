import { Component, useEffect, useState, useSyncExternalStore, type FormEvent, type ReactNode } from 'react';
import { ApiError, apiGet, codeGet, setToken } from '@/api/client';
import type { Capabilities, Failures } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { saveConsent } from '@/components/consent';
import { Search } from '@/components/search';
import { Problem } from '@/components/ui';
import { fmtDay, fmtInt, plural } from '@/lib/format';
import { projectName } from '@/lib/projects';
import { parseHash, patch, toHash, type Page, type UrlState } from '@/lib/url';
import { FailuresPage } from '@/pages/failures';
import { KnowledgePage } from '@/pages/knowledge';
import { MapPage } from '@/pages/map';
import { MeasurementsPage } from '@/pages/measurements';
import { OverviewPage } from '@/pages/overview';
import { SessionsPage } from '@/pages/sessions';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

const NAV: [Page, string][] = [['overview', 'Overview'], ['sessions', 'Sessions'], ['failures', 'Failures'], ['map', 'Code map'], ['knowledge', 'Memory and rules'], ['measurements', 'Measurements']];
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

/** The two facts that are true on every page: whether calls are recorded, and how current the index is. */
function State({ view }: { view: View }) {
  const [error, setError] = useState('');
  if (!view.caps) return null;
  const off = view.caps.recording === 'off';
  const index = (view.caps.projects.find((p) => p.id === view.url.project) ?? view.caps.projects[0])?.index;
  const start = () => saveConsent({ capture: 'metadata', sessions: [], purge: false }).then(view.reloadCaps, (e: Error) => setError(`Recording did not start. ${e.message}`));
  const made = index?.indexed_at ? `, ${fmtDay(index.indexed_at)}` : '';
  return (
    <div className="state-lines">
      <p>
        <span className={off ? 'strong' : undefined}>{off ? 'Recording is off' : `Recording ${view.caps.recording}`}</span>
        {off ? <button type="button" className="link" onClick={start}>Start recording</button> : <a href={view.href({ page: 'measurements', section: 'recording' })}>Change</a>}
      </p>
      {error ? <p role="alert">{error}</p> : null}
      {index ? (
        <p>
          {index.state === 'fresh' ? `Index fresh${made}` : index.state === 'stale' ? `Index behind by ${plural(index.files_changed ?? 0, 'file')}${made}` : index.state === 'not_indexed' ? 'Not indexed' : 'Index state unknown'}
        </p>
      ) : null}
    </div>
  );
}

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
  const failed = useLoad(caps.data ? `failures ${windowKey(view)}` : null, scopeOf(view), (signal) => apiGet<Failures>('failures', windowParams(view), signal)).data?.total;
  const Screen = SCREENS[url.page];
  const unauthorized = caps.error instanceof ApiError && caps.error.status === 401;
  const saveToken = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setToken(String(new FormData(e.currentTarget).get('token') ?? '').trim());
    caps.reload();
  };
  return (
    <div className="shell">
      <header className="rail">
        <span className="brand">LeanKG</span>
        <select aria-label="Project" aria-busy={wanted !== null} value={url.project ?? projects[0]?.id ?? ''} onChange={(e) => open(e.target.value)} disabled={!projects.length}>
          {url.project && !projects.some((p) => p.id === url.project) ? <option value={url.project}>{url.project} (not found)</option> : null}
          {projects.map((p) => <option key={p.id} value={p.id} title={url.hide ? undefined : p.path_label}>{projectName(projects, p.name, !!url.hide)}</option>)}
        </select>
        <nav aria-label="Pages">
          {NAV.map(([p, t]) => (
            <a key={p} href={href({ page: p })} aria-current={url.page === p ? 'page' : undefined}>
              {t}{p === 'failures' && failed ? <> <span className="count">{fmtInt(failed)}</span></> : null}
            </a>
          ))}
        </nav>
        <div className="rail-foot">
          <State view={view} />
          <button type="button" className="toggle" aria-pressed={!!url.hide} onClick={() => go({ hide: url.hide ? undefined : '1' })}>Hide names</button>
        </div>
      </header>
      <div className="content">
        <Search view={view} />
        <main>
          {wanted !== null ? <p className="muted" role="status">Opening the project</p> : null}
          {switchError ? <Problem what={`the project ${switchError.name}; the page still shows the earlier one`} error={switchError.error} retry={() => setSwitchError(null)} /> : null}
          {unauthorized ? (
            <form className="panel" onSubmit={saveToken}>
              <h1>This server needs a token</h1>
              <p>Paste the token the server was started with. It stays in this browser tab.</p>
              <input name="token" type="password" aria-label="Token" autoComplete="off" required /> <button type="submit" className="go">Open the dashboard</button>
            </form>
          ) : (
            <>
              {caps.error ? <Problem what="the server's capabilities" error={caps.error} retry={caps.reload} /> : null}
              {caps.data || caps.error ? <Boundary key={`${url.page} ${url.project ?? ''}`}><Screen view={view} /></Boundary> : <p className="muted wait" role="status">Loading</p>}
            </>
          )}
        </main>
      </div>
    </div>
  );
}
