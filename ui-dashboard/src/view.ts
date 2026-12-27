import type { Capabilities } from '@/api/types';
import type { UrlState } from '@/lib/url';

/** What every page gets: the URL state and the server's capabilities. */
export interface View {
  url: UrlState;
  go: (change: Partial<UrlState>) => void;
  href: (change: Partial<UrlState>) => string;
  caps?: Capabilities;
  reloadCaps: () => void;
}
export const scopeOf = (v: View) => v.url.project ?? '';
export const windowParams = (v: View) => ({ days: v.url.days, client: v.url.client, project: v.url.project });
export const windowKey = (v: View) => `${v.url.days} ${v.url.client ?? ''}`;
