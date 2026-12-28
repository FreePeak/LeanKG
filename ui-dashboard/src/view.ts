import type { Capabilities, Project } from '@/api/types';
import type { Runs } from '@/components/projects';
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
  runs: Runs;
  addProject: () => void;
}
export const scopeOf = (v: View) => v.url.project ?? v.project?.id ?? '';
export const windowParams = (v: View) => ({ days: v.url.days, client: v.url.client, project: v.url.project });
export const windowKey = (v: View) => `${v.url.days} ${v.url.client ?? ''}`;
