// The switch between agents and scripts, and what it leaves out.
import { apiGet } from '@/api/client';
import type { Overview } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { hiddenLine, kindOf, type Kind } from '@/lib/kind';
import type { UrlState } from '@/lib/url';
import { scopeOf, windowKey, windowParams, type View } from '@/view';
import { Seg } from './ui';

/** `drop` names what belongs to the old choice, such as the open session. */
export function KindSwitch({ view, drop }: { view: View; drop?: Partial<UrlState> }) {
  return (
    <Seg<Kind> label="Asked by" value={kindOf(view.url)} options={[['agents', 'Agents'], ['scripts', 'Scripts'], ['all', 'All']]}
      onPick={(kind) => view.go({ ...drop, kind: kind === 'agents' ? undefined : kind, client: undefined })} />
  );
}

/** `shown` counts the look-ups the choice kept. */
export function HiddenNote({ view, shown }: { view: View; shown: number }) {
  const kind = kindOf(view.url);
  const all = useLoad(kind === 'all' ? null : `every kind ${windowKey(view)}`, scopeOf(view), (signal) => apiGet<Overview>('overview', { ...windowParams(view), kind: 'all' }, signal));
  const line = hiddenLine((all.data?.totals.lookups ?? 0) - shown, kind);
  return line ? <p className="s dim">{line} <a href={view.href({ kind: 'all', client: undefined })}>Show all</a></p> : null;
}
