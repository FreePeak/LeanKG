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
