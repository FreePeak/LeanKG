// Whose look-ups the figures count: coding agents, scripts or both.
import { plural } from './format';

export type Kind = 'agents' | 'scripts' | 'all';

/** Agents unless the URL says otherwise; a link to one client shows that client. */
export const kindOf = (url: { kind?: string; client?: string }): Kind =>
  url.kind === 'agents' || url.kind === 'scripts' || url.kind === 'all' ? url.kind : url.client ? 'all' : 'agents';

export function hiddenLine(n: number, kind: Kind): string {
  if (kind === 'all' || n <= 0) return '';
  return `${plural(n, 'look-up')} by ${kind === 'agents' ? 'scripts' : 'agents'} ${n === 1 ? 'is' : 'are'} hidden.`;
}
