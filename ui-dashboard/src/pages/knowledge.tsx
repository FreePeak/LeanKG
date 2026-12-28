import { useState } from 'react';
import { apiGet } from '@/api/client';
import type { Knowledge, Memory, SyncState } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Stroke } from '@/components/line';
import { Copy, Loading, Seg } from '@/components/ui';
import { bankNames, bankRows } from '@/lib/banks';
import { clientName, fmtInt, plural } from '@/lib/format';
import { knowledgeHeadline } from '@/lib/knowledge';
import { projectName } from '@/lib/projects';
import { scopeOf, type View } from '@/view';

// How far the copy on this computer can be trusted, in the line code.
const STATE: Record<SyncState, [string, string]> = { in_sync: ['In sync', 'full'], differs: ['Differs', 'partial'], missing: ['Missing', 'none'], unsupported: ['Not supported', 'unknown'] };
const KINDS: [string, string][] = [['all', 'All'], ['problems', 'Problems'], ['rule', 'Rules'], ['skill', 'Skills'], ['memory', 'Memories']];

function Rules({ view, k }: { view: View; k: Knowledge }) {
  const [filter, setFilter] = useState('all');
  const rows = k.items.filter((i) => filter === 'all' || (filter === 'problems' ? Object.values(i.state).some((s) => s === 'differs' || s === 'missing') : i.kind === filter));
  const command = view.url.hide ? k.command.replace(/--source \S+/g, '--source <project>') : k.command;
  if (!k.items.length) {
    return <p className="nothing">{k.hint || 'No rules or skills are compared yet.'} See what each agent is missing with <Copy text={command || 'leankg harness status'} /></p>;
  }
  return (
    <>
      <p className="muted">{k.sources.length ? `From ${k.sources.map((s) => projectName(view.caps?.projects ?? [], s.name, !!view.url.hide)).join(', ')}. ` : ''}Nothing changes on this computer until you approve a preview.</p>
      <div className="filters">
        <Seg label="Show" value={filter} options={KINDS} onPick={setFilter} />
        {command ? <Copy primary text={command} /> : null}
      </div>
      {rows.length ? (
        <table className="stack">
          <thead><tr><th scope="col">Name</th><th scope="col">Kind</th>{k.harnesses.map((h) => <th key={h.name} scope="col">{clientName(h.name)}</th>)}<th scope="col">Used in 30 days</th></tr></thead>
          <tbody>{rows.map((r) => (
            <tr key={`${r.kind} ${r.name}`}>
              <td>{r.name}</td><td className="muted" data-label="Kind">{r.kind.charAt(0).toUpperCase() + r.kind.slice(1)}</td>
              {k.harnesses.map((h) => { const [text, line] = STATE[r.state[h.name] ?? 'unsupported']; return <td key={h.name} data-label={clientName(h.name)}><span className="state"><Stroke kind={line} />{text}</span></td>; })}
              <td data-label="Used">{r.used === null ? <span className="muted">Not measured</span> : fmtInt(r.used)}</td>
            </tr>
          ))}</tbody>
        </table>
      ) : <p>Nothing of this kind.</p>}
    </>
  );
}

function Banks({ view, banks }: { view: View; banks: Memory['banks'] }) {
  const projects = view.caps?.projects ?? [];
  const names = useLoad(`banks ${projects.length}`, scopeOf(view), () => bankNames(projects)).data ?? {};
  const { rows, idle } = bankRows([...banks], names);
  return (
    <>
      {rows.length ? (
        <table className="stack">
          <thead><tr><th scope="col">Bank</th><th scope="col">Recalls</th><th scope="col">Recall hit rate</th><th scope="col">Written</th></tr></thead>
          <tbody>{rows.map((b) => (
            <tr key={b.bank}>
              <td>{b.project ? projectName(projects, b.project, !!view.url.hide) : b.name}{b.short ? <span className="muted code"> {b.short}</span> : null}</td>
              <td data-label="Recalls">{fmtInt(b.recalls)}</td><td data-label="Hit rate">{b.recalls ? `${Math.round(b.hit_rate * 100)}%` : 'No recalls'}</td><td data-label="Written">{fmtInt(b.written)}</td>
            </tr>
          ))}</tbody>
        </table>
      ) : null}
      {idle ? <p className="muted">{plural(idle, 'bank has', 'banks have')} no recalls and nothing written.</p> : null}
    </>
  );
}

export function KnowledgePage({ view }: { view: View }) {
  const state = useLoad('knowledge', scopeOf(view), (signal) => apiGet<Knowledge>('knowledge', { project: view.url.project }, signal));
  const memory = useLoad(`memory ${view.url.days}`, scopeOf(view), (signal) => apiGet<Memory>('memory', { project: view.url.project }, signal));
  return (
    <Loading state={state} what="memory and rules">
      {(k) => (
        <>
          <h1>{knowledgeHeadline(k)}</h1>
          <Rules view={view} k={k} />
          <section className="group">
            <h2>Memory use</h2>
            <Loading state={memory} what="memory use">
              {(m) => (m.banks?.length ? <Banks view={view} banks={m.banks} /> : <p className="nothing">No memory use was recorded. An agent recalls with <code>leankg memory recall</code>.</p>)}
            </Loading>
          </section>
        </>
      )}
    </Loading>
  );
}
