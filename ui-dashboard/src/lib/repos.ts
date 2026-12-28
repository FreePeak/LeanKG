// How a folder of repositories, and the runs it starts, read on screen.
import type { IndexJob, RepoFacts } from '@/api/types';
import { fmtInt, fmtWhen, plural } from './format';

/** The repositories ticked at first: those without an index that have commits. */
export const newOnes = (repos: RepoFacts[]) => repos.filter((r) => !r.indexed && !r.no_commits).map((r) => r.path);

export const indexLabel = (n: number) => `Index ${plural(n, 'repository', 'repositories')}`;

export function tickedText(ticked: RepoFacts[]): string {
  const files = ticked.reduce((n, r) => n + Math.max(r.files, 0), 0);
  return `${plural(ticked.length, 'repository', 'repositories')}${files ? `, ${plural(files, 'tracked file')}` : ''}`;
}

export const allIndexedText = (repos: RepoFacts[]) => (repos.length && repos.every((r) => r.indexed) ? `All ${fmtInt(repos.length)} repositories are indexed` : '');

export function repoNote(r: RepoFacts): string {
  const files = r.no_commits ? 'no commits yet' : r.files < 0 ? 'files not counted' : plural(r.files, 'tracked file');
  if (r.indexed === null) return `${files}, not read in time`;
  return r.indexed ? `${files}, indexed${r.indexed_at ? ` ${fmtWhen(r.indexed_at)}` : ''}` : files;
}

export const twiceText = (name: string) => `This folder is already part of the project ${name}; its code would be stored twice.`;

export const busy = (job: IndexJob | undefined) => job?.state === 'waiting' || job?.state === 'running';

/** The runs of one chosen folder: the one at work, then what came of them all. */
export function batchText(jobs: IndexJob[], name: (j: IndexJob) => string): string {
  const running = jobs.find((j) => j.state === 'running');
  if (running) return `${jobs.filter((j) => !busy(j)).length + 1} of ${jobs.length}, ${name(running)}`;
  const count = (state: IndexJob['state']) => jobs.filter((j) => j.state === state).length;
  const rest = count('waiting') ? 'waiting for another run' : [count('failed') ? `${count('failed')} failed` : '', count('stopped') ? `${count('stopped')} stopped` : ''].filter(Boolean).join(', ');
  return `${count('done')} of ${jobs.length} indexed${rest ? `, ${rest}` : ''}`;
}
