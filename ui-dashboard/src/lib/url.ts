// All view state lives in the hash, so back, reload and shared links work and
// the Go server needs no fallback route.
export const PAGES = ['overview', 'sessions', 'map', 'failures', 'knowledge', 'measurements'] as const;
export type Page = (typeof PAGES)[number];
export type Days = 7 | 30 | 90;
export type Depth = 1 | 2 | 3;

export interface UrlState {
  page: Page;
  days: Days;
  depth: Depth;
  project?: string;
  client?: string;
  day?: string;
  session?: string;
  lookup?: string;
  symbol?: string;
  file?: string;
  cause?: string;
  tests?: string;
  verdict?: string;
  again?: string;
  section?: string;
  /** Whose look-ups: scripts or all; agents when absent. */
  kind?: string;
  /** Hide project names, for screenshots. */
  hide?: string;
}

const TEXT_KEYS = ['project', 'client', 'day', 'session', 'lookup', 'symbol', 'file', 'cause', 'tests', 'verdict', 'again', 'section', 'kind', 'hide'] as const;
/** Kept when the page changes; everything else belongs to one page. */
const SHARED = ['project', 'client', 'kind', 'hide'] as const;

export function parseHash(hash: string): UrlState {
  const [path, query = ''] = hash.replace(/^#\/?/, '').split('?');
  const q = new URLSearchParams(query);
  const days = Number(q.get('days'));
  const depth = Number(q.get('depth'));
  const state: UrlState = {
    page: (PAGES as readonly string[]).includes(path) ? (path as Page) : 'overview',
    days: days === 7 || days === 90 ? days : 30,
    depth: depth === 1 || depth === 3 ? depth : 2,
  };
  for (const k of TEXT_KEYS) {
    const v = q.get(k);
    if (v) state[k] = v;
  }
  // Links from before Measurements had a page of its own.
  if (state.page === 'overview' && state.section) state.page = 'measurements';
  return state;
}

export function toHash(s: UrlState): string {
  const q = new URLSearchParams();
  for (const k of TEXT_KEYS) {
    const v = s[k];
    if (v) q.set(k, v);
  }
  if (s.days !== 30) q.set('days', String(s.days));
  if (s.depth !== 2) q.set('depth', String(s.depth));
  const query = q.toString();
  return `#/${s.page}${query ? `?${query}` : ''}`;
}

/** The next state for a change. Details of the old page, project or session are dropped.
 * A project switch opens the Overview unless the change names a page. */
export function patch(s: UrlState, change: Partial<UrlState>): UrlState {
  let base: UrlState = s;
  const newPage = change.page !== undefined && change.page !== s.page;
  const newProject = 'project' in change && change.project !== s.project;
  // A project switch always opens its Overview.
  if (newProject) change = { ...change, page: change.page ?? 'overview' };
  if (newPage || newProject) {
    base = { page: s.page, days: s.days, depth: s.depth };
    for (const k of SHARED) if (s[k]) base[k] = s[k];
  }
  if ('session' in change && change.session !== s.session) base = { ...base, lookup: undefined };
  const next: UrlState = { ...base, ...change };
  for (const k of TEXT_KEYS) if (!next[k]) delete next[k];
  return next;
}
