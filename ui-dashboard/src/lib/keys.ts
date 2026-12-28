import type { Page } from './url';

/** The pages in the order of the rail; their place is their key. */
export const NAV: [Page, string][] = [['overview', 'Overview'], ['sessions', 'Sessions'], ['failures', 'Failures'], ['map', 'Code map'], ['knowledge', 'Memory and rules'], ['measurements', 'Measurements']];

interface Press { key: string; metaKey: boolean; ctrlKey: boolean; altKey: boolean; target: unknown }

export function keyAction(e: Press): Page | 'find' | 'reload' | null {
  const t = e.target as { tagName?: string; isContentEditable?: boolean } | null;
  if (e.metaKey || e.ctrlKey || e.altKey || t?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t?.tagName ?? '')) return null;
  if (e.key === '/') return 'find';
  if (e.key === 'r') return 'reload';
  return NAV[Number(e.key) - 1]?.[0] ?? null;
}
