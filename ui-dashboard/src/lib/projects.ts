// Which projects are listed, and how they are named on screen.
import type { Folder, Project } from '@/api/types';
import { plural } from './format';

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

const parentOf = (p: Project) => p.path_label.split('/').slice(0, -1).join('/');

/** The name of a chosen folder; hidden, its place among the folders. */
export const folderName = (folders: Folder[], folder: Folder, hide: boolean) => (hide ? `Folder ${folders.indexOf(folder) + 1}` : folder.name);

/** The names of the repositories ids, as the selector writes them. */
export function repoNames(projects: Project[], ids: string[], hide: boolean): string {
  const choices = projectChoices(projects, hide);
  return ids.map((id) => choices.find((c) => c.id === id)?.label ?? 'Another project').join(', ');
}

// The characters the closed selector shows.
const FITS = 16;
/** A folder's entry in the selector: a long name is cut, the number stays. */
function folderLabel(name: string, repos: number): string {
  const count = ` (${repos})`;
  return name.length + count.length > FITS ? `${name.slice(0, FITS - count.length - 1)}\u2026${count}` : name + count;
}

export interface Choice { id: string; label: string; path?: string; /** The entry in full, where the label is short. */ full?: string }

/** The selector's choices under their parent folders, when there are two or more; hidden, in one unnamed group.
 * A folder of several repositories heads those it holds that no folder inside it holds. */
export function projectGroups(projects: Project[], hide: boolean, folders: Folder[] = []): { label: string; choices: Choice[] }[] {
  const choices: Choice[] = projectChoices(projects, hide);
  // Of the folders that hold a repository, the deepest has the longest path.
  const deepest = projects.map((p) => folders.filter((f) => f.repos.includes(p.id)).sort((a, b) => b.path_label.length - a.path_label.length)[0]);
  const rest = projects.flatMap((p, i) => (deepest[i] ? [] : [parentOf(p)]));
  if (!folders.length && (hide || new Set(rest).size < 2)) return [{ label: '', choices }];
  // By path, an outer folder comes before the ones inside it.
  const headed = [...folders].sort((a, b) => a.path_label.localeCompare(b.path_label)).map((f) => {
    const name = folderName(folders, f, hide);
    const entry: Choice = { id: f.id, label: folderLabel(name, f.repos.length), full: `${name}, ${plural(f.repos.length, 'repository', 'repositories')}` };
    return { label: f.path_label, choices: [entry, ...choices.filter((_, i) => deepest[i] === f)] };
  });
  const groups = [...headed, ...[...new Set(rest)].map((label) => ({ label, choices: choices.filter((_, i) => !deepest[i] && parentOf(projects[i]) === label) }))];
  return hide || groups.length < 2 ? [{ label: '', choices: groups.flatMap((g) => g.choices) }] : groups;
}

/** How current a project's index is. */
export function stateText({ state, files_changed: changed, reason }: Project['index']): string {
  if (reason && state === 'stale') return reason;
  if (state === 'stale') return changed ? `behind by ${plural(changed, 'file')}` : 'changed since the index';
  return state === 'fresh' ? 'up to date' : state.replace('_', ' ');
}

/** Shares per project with those of projects without an index as one row, unnamed. */
export function indexedShares<T extends { key: string; label: string; detail?: string; count: number; share: number }>(projects: Project[], shares: T[]): T[] {
  const known = shares.filter((x) => projects.some((p) => p.name === x.label));
  const rest = shares.filter((x) => !known.includes(x));
  if (!rest.length) return known;
  const sum = (f: (x: T) => number) => rest.reduce((n, x) => n + f(x), 0);
  return [...known, { ...rest[0], key: 'no-index', label: 'Projects without an index', detail: undefined, count: sum((x) => x.count), share: sum((x) => x.share) }];
}
