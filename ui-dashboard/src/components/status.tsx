// The line at the bottom: what is true on every page.
import { useEffect, useState } from 'react';
import { fmtWhen, plural } from '@/lib/format';
import { projectName } from '@/lib/projects';
import type { View } from '@/view';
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

export function StatusLine({ view }: { view: View }) {
  const projects = view.caps?.projects ?? [];
  const project = projects.find((p) => p.id === view.url.project) ?? projects[0];
  const index = project?.index;
  const made = index?.indexed_at ? `, ${fmtWhen(index.indexed_at)}` : '';
  const state = !index ? '' : index.state === 'fresh' ? `index up to date${made}` : index.state === 'stale' ? `index behind by ${plural(index.files_changed ?? 0, 'file')}${made}` : index.state === 'not_indexed' ? 'not indexed' : 'index state unknown';
  return (
    <footer className="line">
      {project ? <span className="m">{projectName(projects, project.name, !!view.url.hide)}</span> : null}
      {view.caps ? <a href={view.href({ page: 'measurements', section: 'recording' })}>{view.caps.recording === 'off' ? 'recording off' : 'recording on'}</a> : null}
      {state ? <span>{state}</span> : null}
      <span className="keys">1-6 pages&nbsp;&nbsp; / find</span>
      <button type="button" className="hide" aria-pressed={!!view.url.hide} onClick={() => view.go({ hide: view.url.hide ? undefined : '1' })}>hide names</button>
      <ThemeSwitch />
    </footer>
  );
}
