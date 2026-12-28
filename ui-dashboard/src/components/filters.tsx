import { Seg } from '@/components/ui';
import { clientName } from '@/lib/format';
import type { View } from '@/view';

export function WindowFilters({ view, clients }: { view: View; clients: string[] }) {
  // Only clients with look-ups in the range, and the one selected.
  const all = [...new Set([...clients, ...(view.url.client ? [view.url.client] : [])])];
  return (
    <div className="filters">
      <Seg label="Period" value={view.url.days} options={[[7, '7 days'], [30, '30 days'], [90, '90 days']]} onPick={(days) => view.go({ days, day: undefined })} />
      <Seg label="Agent" value={view.url.client ?? ''} options={[['', 'All agents'], ...all.map((c): [string, string] => [c, clientName(c)])]} onPick={(c) => view.go({ client: c || undefined })} />
    </div>
  );
}
