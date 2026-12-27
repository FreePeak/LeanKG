import { projectName } from '@/lib/projects';
import { useState } from 'react';
import { apiGet } from '@/api/client';
import type { Knowledge, Memory, SyncState } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Copy, Icon, Loading, Seg } from '@/components/ui';
import { clientName } from '@/lib/format';
import { knowledgeHeadline } from '@/lib/knowledge';
import { scopeOf, type View } from '@/view';

const STATE: Record<SyncState, [string, 'ok' | 'diff' | 'miss' | 'no']> = { in_sync: ['In sync', 'ok'], differs: ['Differs', 'diff'], missing: ['Missing', 'miss'], unsupported: ['Not supported', 'no'] };
const KINDS: [string, string][] = [['all', 'All'], ['problems', 'Problems'], ['rule', 'Rules'], ['skill', 'Skills'], ['memory', 'Memories']];

export function KnowledgePage({ view }: { view: View }) {
  const [filter, setFilter] = useState('all');
  const state = useLoad('knowledge', scopeOf(view), (signal) => apiGet<Knowledge>('knowledge', { project: view.url.project }, signal));
  const memory = useLoad(`memory ${view.url.days}`, scopeOf(view), (signal) => apiGet<Memory>('memory', { project: view.url.project }, signal));
  return (
    <Loading state={state} what="the knowledge status">
      {(k) => {
        const rows = k.items.filter((i) => filter === 'all' || (filter === 'problems' ? Object.values(i.state).some((s) => s === 'differs' || s === 'missing') : i.kind === filter));
        const most = Math.max(1, ...k.items.map((i) => i.used ?? 0));
        return (
          <>
            <h1>{knowledgeHeadline(k)}</h1>
            <p className="sub">{k.sources.length ? `From ${k.sources.map((s) => projectName(view.caps?.projects ?? [], s.name, !!view.url.hide)).join(', ')}. ` : ''}Nothing changes on this computer until you approve a preview.</p>
            {!k.sources.length ? <p className="plate">{k.hint || 'Add a harness source to compare your rules and skills across agents.'}</p> : null}
            <div className="cards">
              {k.harnesses.map((h) => (
                <div className="plate" key={h.name}>
                  <h2>{clientName(h.name)}</h2>
                  <div className="meter" aria-hidden="true">{([['', h.in_sync], ['diff', h.differs], ['miss', h.missing]] as const).filter(([, n]) => n).map(([c, n]) => <i key={c} className={c} style={{ flex: `${n} 0 6px` }} />)}</div>
                  <span className="muted">{[h.in_sync && `${h.in_sync} in sync`, h.differs && `${h.differs} to replace`, h.missing && `${h.missing} missing`, h.unsupported && `${h.unsupported} not supported`].filter(Boolean).join(', ') || 'No data yet'}</span>
                </div>
              ))}
            </div>
            <div className="filters">
              <Seg label="Show" value={filter} options={KINDS} onPick={setFilter} />
              {k.command ? <Copy primary text={view.url.hide ? k.command.replace(/--source \S+/g, '--source <project>') : k.command} /> : null}
            </div>
            <section className="plate scroll">
              <table className="stack">
                <thead><tr><th scope="col">Name</th><th scope="col">Kind</th>{k.harnesses.map((h) => <th key={h.name} scope="col">{clientName(h.name)}</th>)}<th scope="col">Used in 30 days</th></tr></thead>
                <tbody>{rows.map((r) => (
                  <tr key={`${r.kind} ${r.name}`}>
                    <td className="strong">{r.name}</td><td className="muted" data-label="Kind">{r.kind.charAt(0).toUpperCase() + r.kind.slice(1)}</td>
                    {k.harnesses.map((h) => { const [text, icon] = STATE[r.state[h.name] ?? 'unsupported']; return <td key={h.name} data-label={clientName(h.name)}><span className="state"><Icon kind={icon} />{text}</span></td>; })}
                    <td data-label="Used">{r.used === null ? <span className="muted">Not measured</span> : <span className="state"><i className="usebar" style={{ width: (r.used / most) * 130 }} />{r.used}</span>}</td>
                  </tr>
                ))}</tbody>
              </table>
              {!rows.length ? <p>Nothing to show here.</p> : null}
            </section>
            <section className="group">
              <h2>Memory use</h2>
              <Loading state={memory} what="memory use">
                {(m) => m.banks?.length ? (
                  <div className="plate scroll">
                    <table className="stack">
                      <thead><tr><th scope="col">Bank</th><th scope="col">Recalls</th><th scope="col">Recall hit rate</th><th scope="col">Written</th><th scope="col">Never recalled</th></tr></thead>
                      <tbody>{m.banks.map((b) => <tr key={b.bank}><td className="strong">{b.bank}</td><td data-label="Recalls">{b.recalls}</td><td data-label="Hit rate">{b.recalls ? `${Math.round(b.hit_rate * 100)}%` : 'No data yet'}</td><td data-label="Written">{b.written}</td><td data-label="Never recalled">{Math.round(b.never_recalled_share * 100)}% (estimate)</td></tr>)}</tbody>
                    </table>
                  </div>
                ) : <p className="muted">No data yet: no memory use was recorded.</p>}
              </Loading>
            </section>
          </>
        );
      }}
    </Loading>
  );
}
