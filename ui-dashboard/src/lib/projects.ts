// Which projects are listed, and how they are named on screen.
import type { Project } from '@/api/types';

const indexed = (p: Project) => p.index.state === 'fresh' || p.index.state === 'stale';

/** Projects with an index or a recorded look-up: indexed first, then by use. */
export function indexRows(projects: Project[]): Project[] {
  return projects.filter((p) => indexed(p) || p.lookups > 0).sort((a, b) => Number(indexed(b)) - Number(indexed(a)) || b.lookups - a.lookups);
}

/** The name to show for name; hidden, it is its place in the project list. */
export function projectName(projects: Project[], name: string, hide: boolean): string {
  if (!hide) return name;
  const i = projects.findIndex((p) => p.name === name);
  return i < 0 ? 'Another project' : `Project ${i + 1}`;
}

/**
 * The choices of the project selector: the indexed projects, then those known
 * only from recorded look-ups. Two of one name also carry their folder.
 */
export function projectChoices(projects: Project[], hide: boolean) {
  const label = (p: Project) => {
    if (hide) return `Project ${projects.indexOf(p) + 1}`;
    const twin = projects.some((q) => q !== p && q.name === p.name);
    const folder = p.path_label.split('/').slice(-2, -1)[0];
    return twin && folder ? `${p.name} (in ${folder})` : p.name;
  };
  const group = (title: string, list: Project[]) => ({ title, items: list.map((p) => ({ id: p.id, label: label(p), path: hide ? undefined : p.path_label })) });
  return [group('Indexed', projects.filter(indexed)), group('Recorded look-ups, no index open here', projects.filter((p) => !indexed(p)))].filter((g) => g.items.length);
}
