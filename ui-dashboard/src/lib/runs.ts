// How an index run reads on screen.
import type { IndexJob } from '@/api/types';
import { plural } from './format';

export function jobText(j: IndexJob): string {
  const [what, doing] = j.rebuild ? ['Rebuild', 'Rebuilding'] : j.first ? ['Index', 'Indexing'] : ['Update', 'Updating'];
  if (j.state === 'waiting') return `${what} waiting`;
  if (j.state === 'running') return `${doing}, ${j.seconds} s`;
  if (j.state === 'done') return `${what} done: ${plural(j.files, 'file')} read in ${j.seconds} s`;
  if (j.state === 'stopped') return `${what} stopped. Run it again to finish`;
  return `${what} failed`;
}

/** What a folder's running run has a run waiting behind it, or ''. */
export function waitsText(jobs: IndexJob[]): string {
  const [first, next] = jobs;
  if (first?.state !== 'running' || next?.state !== 'waiting') return '';
  return next.rebuild ? 'A rebuild waits' : 'An update waits';
}

/** What the chooser says of the run of the folder on screen. */
export function chosenText(job: IndexJob, jobs: IndexJob[], hide: boolean): string {
  const name = hide ? 'This folder' : job.name;
  const ahead = job.state === 'waiting' ? jobs.find((j) => j.state === 'running') : undefined;
  if (ahead) return `${name}: waits for ${hide ? 'another run' : ahead.name}`;
  return `${name}: ${jobText(job)}${job.reason ? `: ${safeReason(job.reason, hide)}` : ''}`;
}

/** A reason can quote a folder, which "hide names" must not show. */
export const safeReason = (reason: string, hide: boolean) => (hide ? reason.replace(/(\/[^\s:"']+)+/g, 'a folder') : reason);
