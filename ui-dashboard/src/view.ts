import type { Capabilities, Folder, Project } from '@/api/types';
import type { Runs } from '@/components/projects';
import { kindOf } from '@/lib/kind';
import type { UrlState } from '@/lib/url';

/** What every page gets: the URL state and the server's capabilities. */
export interface View {
  url: UrlState;
  go: (change: Partial<UrlState>) => void;
  href: (change: Partial<UrlState>) => string;
  caps?: Capabilities;
  reloadCaps: () => void;
  /** The project the pages show; the figures are limited to it only when the URL names it. */
  project?: Project;
  /** The folder of several repositories the URL names; no one project is shown then. */
  folder?: Folder;
  runs: Runs;
  addProject: () => void;
}
/** The listed projects that are repositories of the chosen folder. */
export const folderRepos = (v: View) => (v.caps?.projects ?? []).filter((p) => v.folder?.repos.includes(p.id));
export const scopeOf = (v: View) => v.url.project ?? v.project?.id ?? '';
export const windowParams = (v: View) => ({ days: v.url.days, client: v.url.client, project: v.url.project });
export const windowKey = (v: View) => `${v.url.days} ${v.url.client ?? ''}`;
/** The same for the pages that show one kind of client. */
export const askedParams = (v: View) => ({ ...windowParams(v), kind: kindOf(v.url) });
export const askedKey = (v: View) => `${windowKey(v)} ${kindOf(v.url)}`;
