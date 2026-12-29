// The Projects panel, the folder chooser, and the index runs both start.
import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { apiGet, apiPost } from '@/api/client';
import type { FolderFacts, FolderListing, IndexJob, IndexStatus, Project } from '@/api/types';
import { fmtInt, fmtWhen } from '@/lib/format';
import { indexRows, keepProject, projectName, stateText } from '@/lib/projects';
import { busy, twiceText } from '@/lib/repos';
import { chosenText, jobText, safeReason, waitsText } from '@/lib/runs';
import { folderRepos, type View } from '@/view';
import { Batch, RepoList } from './repos';
import { Box } from './ui';

export interface Runs {
  status?: IndexStatus;
  error: string;
  /** Starts, stops or asks: a POST of the index API with the page's token. */
  post: <T>(path: string, body: unknown) => Promise<T | undefined>;
}

/** The state of the index runs, asked every second while one runs. */
export function useRuns(onFinished: () => void): Runs {
  const [status, setStatus] = useState<IndexStatus>();
  const [error, setError] = useState('');
  const seen = useRef<string>(undefined);
  const load = useCallback(() => apiGet<IndexStatus>('index').then(setStatus, () => {}), []);
  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    if (!status?.running) return;
    const timer = window.setInterval(() => void load(), 1000);
    return () => window.clearInterval(timer);
  }, [status?.running, load]);
  useEffect(() => {
    if (!status) return;
    const ended = (status.jobs ?? []).filter((j) => j.state !== 'waiting' && j.state !== 'running').map((j) => `${j.root} ${j.state}`).join('\n');
    if (seen.current !== undefined && ended && ended !== seen.current) onFinished();
    seen.current = ended;
  });
  const post = useCallback(async <T,>(path: string, body: unknown) => {
    setError('');
    try {
      if (path === 'index') seen.current = '';
      const out = await apiPost<T>(path, body, status?.csrf_token ?? '');
      if (path === 'index' || path === 'index/stop') await load();
      return out;
    } catch (e) {
      setError((e as Error).message);
      return undefined;
    }
  }, [status?.csrf_token, load]);
  return { status, error, post };
}

// The running run of a project, or its last one, then the one waiting behind it.
const jobsOf = (runs: Runs, p: Project) => runs.status?.jobs.filter((j) => (j.root && j.root === p.local_root) || j.project === p.id) ?? [];
const Stop = ({ runs }: { runs: Runs }) => (runs.status?.running ? <button type="button" className="t" onClick={() => void runs.post('index/stop', {})}>Stop</button> : null);

function Job({ jobs: [job, ...behind], hide }: { jobs: IndexJob[]; hide: boolean }) {
  const waits = waitsText([job, ...behind]);
  return <span role="status" className={job.state === 'failed' ? 'problem' : 'dim'}>{jobText(job)}{job.reason ? `: ${safeReason(job.reason, hide)}` : ''}{waits ? `. ${waits}` : ''}</span>;
}

export function ProjectsPanel({ view }: { view: View }) {
  const all = view.caps?.projects ?? [];
  const { folder } = view;
  const projects = folder ? folderRepos(view) : all;
  const { runs } = view;
  const hide = !!view.url.hide;
  const actions = !!runs.status?.actions;
  const [confirm, setConfirm] = useState('');
  const unlisted = (runs.status?.jobs ?? []).filter((j) => !all.some((p) => jobsOf(runs, p).includes(j)));
  const added = folder ? [] : unlisted.filter((j, i) => unlisted.findIndex((o) => o.root === j.root) === i);
  const batch = (runs.status?.jobs ?? []).filter((j) => j.batch);
  return (
    <Box title="Projects" id="projects" act={actions ? (
      <span className="acts">
        <Stop runs={runs} />
        {projects.length && !runs.status?.running ? <button type="button" className="t" onClick={() => void runs.post('index', folder ? { project: folder.id } : { all: true })}>Update all</button> : null}
        <button type="button" className="t" onClick={view.addProject}>Add project</button>
      </span>
    ) : undefined}>
      {runs.error ? <p className="problem" role="alert">{runs.error}</p> : null}
      {batch.some(busy) ? <Batch jobs={batch} hide={hide} /> : null}
      {!actions ? <p className="s dim">Index runs start from a dashboard on the computer that has the code, or with <code>leankg index</code>.</p> : null}
      {!projects.length && !added.length ? <p className="dim">No project is indexed yet.</p> : (
        <ul className="projects">
          {indexRows(projects).map((p) => {
            const jobs = jobsOf(runs, p);
            const job = jobs[0];
            const name = projectName(projects, p.name, hide);
            return (
              <li key={p.id} data-project={p.id}>
                <b>{name}</b>
                <span className="dim">{hide ? '' : p.path_label}</span>
                <span>{stateText(p.index)}{p.index.indexed_at ? `, indexed ${fmtWhen(p.index.indexed_at)}` : ''}</span>
                {actions && !busy(job) ? (
                  <span className="do">
                    <button type="button" className="t" aria-label={`Update index of ${name}`} onClick={() => void runs.post('index', { project: p.id })}>Update index</button>
                    <button type="button" className="t" aria-label={`Rebuild index of ${name}`} onClick={() => setConfirm(p.id)}>Rebuild index</button>
                  </span>
                ) : null}
                {confirm === p.id ? (
                  <span className="ask">
                    Extract every file again? Memory, documents and history stay. Code questions wait until it ends.
                    <button type="button" className="btn k" autoFocus onClick={() => { setConfirm(''); void runs.post('index', { project: p.id, rebuild: true }); }}>Rebuild</button>
                    <button type="button" className="t" onClick={() => setConfirm('')}>Cancel</button>
                  </span>
                ) : null}
                {job ? <Job jobs={jobs} hide={hide} /> : null}
              </li>
            );
          })}
          {added.map((j) => <li key={j.root}><b>{hide ? 'A new project' : j.name}</b><Job jobs={unlisted.filter((o) => o.root === j.root)} hide={hide} /></li>)}
        </ul>
      )}
    </Box>
  );
}

/** Add project: walk to a folder, see what would be read, index it. */
export function Chooser({ view, onClose }: { view: View; onClose: () => void }) {
  const { runs } = view;
  const hide = !!view.url.hide;
  const [typed, setTyped] = useState('');
  const [list, setList] = useState<FolderListing>();
  const [facts, setFacts] = useState<FolderFacts>();
  const [started, setStarted] = useState('');
  const open = async (path: string) => {
    const out = await runs.post<FolderListing>('index/folders', { path });
    if (out) {
      setList(out);
      setTyped(out.path);
    }
  };
  const choose = async (path: string) => setFacts(await runs.post<FolderFacts>('index/folder', { path }));
  const ready = !!runs.status?.csrf_token;
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { if (ready) void open(''); }, [ready]);
  // The run shown is that of the folder on screen, not of the one last started.
  const jobs = runs.status?.jobs ?? [];
  const job = jobs.find((j) => j.root === facts?.path);
  const made = view.caps?.projects.find((p) => p.local_root === started);
  useEffect(() => {
    if (job?.state !== 'done' || facts?.path !== started || !made) return;
    keepProject(made.id);
    view.go({ project: made.id });
    onClose();
  });
  const batch = facts?.repos ? jobs.filter((j) => j.batch === facts.path) : [];
  const adding = batch.some(busy);
  const wasAdding = useRef(false);
  // The runs ended: ask again which are indexed, so that a failed one is ticked.
  useEffect(() => {
    if (wasAdding.current && !adding && facts) void choose(facts.path);
    wasAdding.current = adding;
  });
  const projects = view.caps?.projects ?? [];
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setFacts(undefined);
    void open(typed).then(() => choose(typed));
  };
  const start = async (f: FolderFacts) => {
    setStarted(f.path);
    await runs.post('index', { path: f.path, confirm: !f.git });
  };
  const files = facts ? `${facts.more ? 'more than ' : ''}${fmtInt(facts.files)}` : '';
  // The folder itself as one project.
  const single = facts ? (
    <div className="facts">
        {facts.refusal ? <p role="alert">{facts.refusal}</p> : job && (busy(job) || job.state === 'done') ? (
          <p><span role="status" className="dim">{chosenText(job, jobs, hide)}</span> <Stop runs={runs} /></p>
        ) : (
          <>
            <p>{facts.git ? `A git repository with ${files} tracked files.` : `This folder is not a git repository. Indexing reads ${files} files.`}{facts.indexed ? ' It is indexed already.' : ''}</p>
            {job ? <p role="status" className="problem">{chosenText(job, jobs, hide)}</p> : null}
            {facts.part_of ? <p role="alert">{twiceText(projectName(projects, facts.part_of, hide))}</p> : facts.holds ? <p role="alert">This folder holds the project {projectName(projects, facts.holds, hide)}; its code would be stored twice.</p> : null}
            <button type="button" className="btn k" onClick={() => void start(facts)}>{facts.git ? 'Index this folder' : `Index all ${files} files`}</button>
          </>
        )}
      </div>
  ) : null;
  return (
    <Box title="Add project" id="add" act={<button type="button" className="t" onClick={onClose}>Close</button>}>
      <form onSubmit={submit} className="path">
        <input aria-label="Folder path" type={hide ? 'password' : 'text'} value={typed} autoComplete="off" spellCheck={false} autoFocus onChange={(e) => setTyped(e.target.value)} />
        <button type="submit" className="btn">Open</button>
      </form>
      {runs.error ? <p className="problem" role="alert">{runs.error}</p> : null}
      {facts && (facts.git || !facts.repos) ? single : null}
      {facts?.repos ? (
        <div className="facts many">
          {batch.length ? <Batch jobs={batch} hide={hide} names={facts.repos.map((r) => r.path)} /> : null}
          {adding ? <Stop runs={runs} /> : (
            <RepoList key={facts.path + facts.repos.map((r) => Number(r.indexed === true)).join('')} facts={facts} projects={projects} hide={hide}
              onStart={(repos) => void runs.post('index', { path: facts.path, repos })} />
          )}
        </div>
      ) : null}
      {list ? (
        <>
          <p className="acts">
            {list.parent ? <button type="button" className="t" onClick={() => { setFacts(undefined); void open(list.parent); }}>Up one folder</button> : null}
            {!facts ? <button type="button" className="t" onClick={() => void choose(list.path)}>Choose this folder</button> : facts.repos ? <button type="button" className="t" onClick={() => setFacts(undefined)}>Browse this folder</button> : null}
          </p>
          {facts?.repos ? null : (<>
          <ul className="folders">
            {list.entries.map((e, i) => {
              const path = `${list.path.replace(/\/$/, '')}/${e.name}`;
              return (
                <li key={e.name} data-chosen={facts && typed === path ? '' : undefined}>
                  <button type="button" onClick={() => { setFacts(undefined); if (e.git) { setTyped(path); void choose(path); } else void open(path); }}>
                    <span>{hide ? `Folder ${i + 1}` : e.name}</span>
                    <span className="dim">{[e.git ? 'git repository' : '', e.indexed ? 'indexed' : ''].filter(Boolean).join(', ')}</span>
                  </button>
                </li>
              );
            })}
          </ul>
          <p className="s dim">{list.cut ? `Only the first ${list.limit} folders are listed; type a path for another.` : `Up to ${list.limit} folders are listed. Hidden folders are left out; type the path of one.`}</p>
          </>)}
        </>
      ) : null}
    </Box>
  );
}
