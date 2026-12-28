// Which projects are listed, and how they are named on screen.
import type { Project } from '@/api/types';

// The server lists only projects that have an index.
const newest = (projects: Project[]) => [...projects].sort((a, b) => (b.index.indexed_at ?? '').localeCompare(a.index.indexed_at ?? ''));

/** The panel's order: the most recently indexed first. */
export const indexRows = newest;

/** The project the pages show: the one in the URL, else the one chosen last, else the most recently indexed. */
export function chosenProject(projects: Project[], url: string | undefined, last: string): Project | undefined {
  return projects.find((p) => p.id === url) ?? projects.find((p) => p.id === last) ?? newest(projects)[0];
}

/** How the code API is asked for a project: by its folder where the server says it, else by id. */
export const codeSelector = (p: Project | undefined) => p?.local_root ?? p?.id;

const LAST = 'leankg-project';
export const lastProject = () => {
  try { return window.localStorage.getItem(LAST) ?? ''; } catch { return ''; }
};
export const keepProject = (id: string) => {
  try { window.localStorage.setItem(LAST, id); } catch { /* storage blocked */ }
};

/** The name to show for name; hidden, it is its place in the project list. */
export function projectName(projects: Project[], name: string, hide: boolean): string {
  if (!hide) return name;
  const i = projects.findIndex((p) => p.name === name);
  return i < 0 ? 'Another project' : `Project ${i + 1}`;
}

/** The choices of the project selector. Two of one name also carry their folder. */
export function projectChoices(projects: Project[], hide: boolean) {
  return projects.map((p, i) => {
    const twin = projects.some((q) => q !== p && q.name === p.name);
    const folder = p.path_label.split('/').slice(-2, -1)[0];
    const label = hide ? `Project ${i + 1}` : twin && folder ? `${p.name} (in ${folder})` : p.name;
    return { id: p.id, label, path: hide ? undefined : p.path_label };
  });
}

/** Shares per project with those of projects without an index as one row, unnamed. */
export function indexedShares<T extends { key: string; label: string; detail?: string; count: number; share: number }>(projects: Project[], shares: T[]): T[] {
  const known = shares.filter((x) => projects.some((p) => p.name === x.label));
  const rest = shares.filter((x) => !known.includes(x));
  if (!rest.length) return known;
  const sum = (f: (x: T) => number) => rest.reduce((n, x) => n + f(x), 0);
  return [...known, { ...rest[0], key: 'no-index', label: 'Projects without an index', detail: undefined, count: sum((x) => x.count), share: sum((x) => x.share) }];
}
