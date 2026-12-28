// How an index run reads on screen.
import type { IndexJob } from '@/api/types';
import { plural } from './format';

export function jobText(j: IndexJob): string {
  const what = j.rebuild ? 'Rebuild' : 'Update';
  if (j.state === 'waiting') return `${what} waiting`;
  if (j.state === 'running') return `${what} running, ${j.seconds} s`;
  if (j.state === 'done') return `${what} done: ${plural(j.files, 'file')} read in ${j.seconds} s`;
  if (j.state === 'stopped') return `${what} stopped. Run it again to finish`;
  return `${what} failed`;
}

/** A reason can quote a folder, which "hide names" must not show. */
export const safeReason = (reason: string, hide: boolean) => (hide ? reason.replace(/(\/[^\s:"']+)+/g, 'a folder') : reason);
