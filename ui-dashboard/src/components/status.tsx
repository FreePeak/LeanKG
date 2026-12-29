// The line at the bottom: what is true on every page.
import { useEffect, useState } from 'react';
import { refresh, useFreshness } from '@/api/use-load';
import { fmtTime, fmtWhen, plural } from '@/lib/format';
import { folderName, projectName } from '@/lib/projects';
import { folderRepos, type View } from '@/view';
import { setCapture } from './consent';
import { Seg } from './ui';

type Theme = 'auto' | 'dark' | 'light';
const KEY = 'leankg-theme';
const stored = (): Theme => {
  try {
    const v = window.localStorage.getItem(KEY);
    return v === 'dark' || v === 'light' ? v : 'auto';
  } catch {
    return 'auto';
  }
};

function ThemeSwitch() {
  const [theme, setTheme] = useState<Theme>(stored);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      window.localStorage.setItem(KEY, theme);
    } catch {
      /* storage blocked: the choice lasts until reload */
    }
  }, [theme]);
  return <Seg label="Theme" value={theme} options={[['auto', 'auto'], ['dark', 'dark'], ['light', 'light']]} onPick={setTheme} />;
}

/** Whether look-ups are being recorded, and the way to stop it. */
function Recording({ view }: { view: View }) {
  const [error, setError] = useState('');
  if (!view.caps) return null;
  const off = view.caps.recording === 'off';
  const stop = () => {
    setError('');
    setCapture('off').then(view.reloadCaps, (e: Error) => setError(`not stopped: ${e.message}`));
  };
  return (
    <span className="rec">
      <a href={view.href({ page: 'measurements', section: 'recording' })}>{off ? 'recording off' : 'recording on'}</a>
      {off ? null : <button type="button" className="t" aria-label="Stop recording" title="Stops recording and reading agent sessions. Recorded data stays." onClick={stop}>stop</button>}
      {error ? <span role="alert"> {error}</span> : null}
    </span>
  );
}

/** When the figures were loaded, and the way to load them again. */
function Updated() {
  const { at, failed } = useFreshness();
  return (
    <span className="upd">
      {at ? failed ? <span role="alert"><span className="word">reload </span>failed<span className="word">, showing {fmtTime(at)}</span></span> : <span><span className="word">updated </span>{fmtTime(at)}</span> : null}
      <button type="button" className="t" onClick={() => void refresh()}>reload</button>
    </span>
  );
}

export function StatusLine({ view }: { view: View }) {
  const projects = view.caps?.projects ?? [];
  const project = view.project;
  const index = project?.index;
  const repos = folderRepos(view);
  const made = index?.indexed_at ? `, ${fmtWhen(index.indexed_at)}` : '';
  const state = view.folder ? `${repos.filter((p) => p.index.state === 'fresh').length} of ${repos.length} indexes up to date` : !index ? '' : index.state === 'fresh' ? `index up to date${made}` : index.state === 'stale' && index.reason ? index.reason : index.state === 'stale' ? `index behind by ${plural(index.files_changed ?? 0, 'file')}${made}` : index.state === 'incomplete' ? 'index incomplete' : index.state === 'not_indexed' ? 'not indexed' : 'index state unknown';
  return (
    <footer className="line">
      {project ? <span className="m">{projectName(projects, project.name, !!view.url.hide)}</span> : null}
      {view.folder ? <span className="m">{folderName(view.caps?.folders ?? [], view.folder, !!view.url.hide)}</span> : null}
      <Recording view={view} />
      {state ? <a className="idx" href={view.href({ page: 'measurements', section: 'index' })}>{state}</a> : null}
      <Updated />
      <span className="keys">1-6 pages&nbsp;&nbsp; / find&nbsp;&nbsp; r reload</span>
      <button type="button" className="hide" aria-pressed={!!view.url.hide} onClick={() => view.go({ hide: view.url.hide ? undefined : '1' })}>hide names</button>
      <ThemeSwitch />
    </footer>
  );
}
