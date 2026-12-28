// A folder of repositories: which of them to index, and how their runs go.
import { useEffect, useRef, useState, type FormEvent } from 'react';
import type { FolderFacts, IndexJob, Project } from '@/api/types';
import { projectName } from '@/lib/projects';
import { allIndexedText, batchText, busy, indexLabel, newOnes, repoNote, tickedText, twiceText } from '@/lib/repos';
import { safeReason } from '@/lib/runs';
import { plural } from '@/lib/format';

export function RepoList({ facts, projects, hide, onStart }: { facts: FolderFacts; projects: Project[]; hide: boolean; onStart: (repos: string[]) => void }) {
  const repos = facts.repos ?? [];
  const [ticked, setTicked] = useState(() => new Set(newOnes(repos)));
  const chosen = repos.filter((r) => ticked.has(r.path));
  const twice = facts.part_of || chosen.find((r) => r.part_of)?.part_of;
  const all = allIndexedText(repos);
  const tick = (paths: string[]) => setTicked(new Set(paths));
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (chosen.length) onStart(chosen.map((r) => r.path));
  };
  return (
    <form className="repos" onSubmit={submit}>
      <p>This folder holds {plural(repos.length, 'repository', 'repositories')}.</p>
      <p className="acts">
        <button type="button" className="t" onClick={() => tick(repos.map((r) => r.path))}>Select all</button>
        <button type="button" className="t" onClick={() => tick([])}>None</button>
      </p>
      <ul className="folders" aria-label="Repositories">
        {repos.map((r, i) => (
          <li key={r.path}>
            <label>
              <input type="checkbox" checked={ticked.has(r.path)} onChange={(e) => tick(e.target.checked ? [...ticked, r.path] : [...ticked].filter((p) => p !== r.path))} />
              <span>{hide ? `Repository ${i + 1}` : r.path}</span>
              <span className="dim">{repoNote(r)}</span>
            </label>
          </li>
        ))}
      </ul>
      {facts.limits?.map((l) => <p key={l} className="s dim">{l}</p>)}
      {twice ? <p role="alert">{twiceText(projectName(projects, twice, hide))}</p> : null}
      {chosen.length ? (
        <p className="acts"><span>{tickedText(chosen)}</span> <button type="submit" className="btn k">{indexLabel(chosen.length)}</button></p>
      ) : all ? (
        <p className="acts"><span className="dim">{all}</span> <button type="button" className="btn k" onClick={() => onStart(repos.map((r) => r.path))}>Update all {repos.length}</button></p>
      ) : <p className="dim">No repository is ticked.</p>}
    </form>
  );
}

/** "3 of 12, name", and why any of them failed. */
export function Batch({ jobs, hide, names }: { jobs: IndexJob[]; hide: boolean; names?: string[] }) {
  const name = (j: IndexJob) => {
    if (!hide) return j.name;
    const i = names ? names.indexOf(j.name) : jobs.indexOf(j);
    return `Repository ${i + 1}`;
  };
  return (
    <div className="batch">
      <p role="status">{batchText(jobs, name)}</p>
      {jobs.filter((j) => j.state === 'failed').map((j) => <p key={j.root} className="problem">{name(j)}: {safeReason(j.reason, hide)}</p>)}
    </div>
  );
}

/**
 * Once the runs of a chosen folder have ended, names the first project they
 * made, whether or not the chooser is still open. clean: none failed.
 */
export function useFirstAdded(jobs: IndexJob[] | undefined, projects: Project[], added: (id: string, clean: boolean) => void) {
  const pending = useRef('');
  useEffect(() => {
    const live = jobs?.find((j) => j.batch && busy(j));
    if (live?.batch) pending.current = live.batch;
    if (live || !pending.current) return;
    const batch = jobs?.filter((j) => j.batch === pending.current) ?? [];
    const first = batch.find((j) => j.state === 'done' && j.first);
    const made = projects.find((p) => p.local_root === first?.root);
    if (first && !made) return; // the project list is not read again yet
    pending.current = '';
    if (made) added(made.id, batch.every((j) => j.state === 'done'));
  });
}
