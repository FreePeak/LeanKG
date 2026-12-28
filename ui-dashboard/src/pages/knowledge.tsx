import { apiGet } from '@/api/client';
import type { Knowledge, Memory, SyncState } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Box, Command, Head, Loading, Period } from '@/components/ui';
import { bankNames, bankRows } from '@/lib/banks';
import { clientName, fmtInt, plural } from '@/lib/format';
import { memoryHeadline } from '@/lib/knowledge';
import { projectName } from '@/lib/projects';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

const STATE: Record<SyncState, [string, string]> = { in_sync: ['In sync', 'full'], differs: ['Differs', 'partial'], missing: ['Missing', 'none'], unsupported: ['Not supported', 'unknown'] };

function Rules({ view, k }: { view: View; k: Knowledge }) {
  const command = view.url.hide ? k.command.replace(/--source \S+/g, '--source <project>') : k.command;
  if (!k.items.length) {
    return (
      <>
        <p>{k.hint || 'No rules or skills are compared yet.'}</p>
        <p>To see what each agent is missing, run:</p>
        <Command text={command || 'leankg harness status'} />
      </>
    );
  }
  return (
    <>
      <p className="s dim">{k.sources.length ? `From ${k.sources.map((s) => projectName(view.caps?.projects ?? [], s.name, !!view.url.hide)).join(', ')}. ` : ''}Nothing changes on this computer until you approve a preview.</p>
      <div className="scroll" tabIndex={0} role="group" aria-label="Rules and skills">
        <table>
          <thead><tr><th scope="col">Name</th><th scope="col">Kind</th>{k.harnesses.map((h) => <th key={h.name} scope="col">{clientName(h.name)}</th>)}<th scope="col" className="r">Used in 30 days</th></tr></thead>
          <tbody>{k.items.map((r) => (
            <tr key={`${r.kind} ${r.name}`}>
              <td>{r.name}</td><td className="dim">{r.kind}</td>
              {k.harnesses.map((h) => { const [text, mark] = STATE[r.state[h.name] ?? 'unsupported']; return <td key={h.name}><span className="state"><i className={`sq ${mark}`} />{text}</span></td>; })}
              <td className="r">{r.used === null ? <span className="dim">not measured</span> : fmtInt(r.used)}</td>
            </tr>
          ))}</tbody>
        </table>
      </div>
      {command ? <Command text={command} /> : null}
    </>
  );
}

function Banks({ view, banks }: { view: View; banks: Memory['banks'] }) {
  const projects = view.caps?.projects ?? [];
  const names = useLoad(`banks ${projects.length}`, scopeOf(view), () => bankNames(projects)).data ?? {};
  const { rows, idle } = bankRows([...banks], names);
  const most = Math.max(1, ...rows.map((r) => r.recalls));
  return (
    <>
      {rows.length ? (
        <div className="scroll" tabIndex={0} role="group" aria-label="Memory by project">
          <table>
            <thead><tr><th scope="col">Memory of</th><th scope="col" className="wide"><span className="sr">Share of recalls</span></th><th scope="col" className="r">Recalls</th><th scope="col" className="r">Found something</th><th scope="col" className="r">Written</th></tr></thead>
            <tbody>{rows.map((b) => (
              <tr key={b.bank}>
                <td>{b.project ? projectName(projects, b.project, !!view.url.hide) : b.name}{b.short ? <span className="dim"> {b.short}</span> : null}{b.isolated ? <span className="dim">, isolated</span> : null}</td>
                <td className="wide"><div className="mb" style={{ width: `${(b.recalls / most) * 100}%` }} /></td>
                <td className="r">{fmtInt(b.recalls)}</td><td className="r">{b.recalls ? `${Math.round(b.hit_rate * 100)}%` : 'no recalls'}</td><td className="r">{fmtInt(b.written)}</td>
              </tr>
            ))}</tbody>
          </table>
        </div>
      ) : <p>No memory use was recorded. An agent recalls with <code>leankg memory recall</code>.</p>}
      {rows.length ? <p className="s dim">One recall can read several memories, so the rows can add up to more than the total.</p> : null}
      {idle ? <p className="s dim">{plural(idle, 'more bank has', 'more banks have')} no recalls and nothing written.</p> : null}
    </>
  );
}

export function KnowledgePage({ view }: { view: View }) {
  const rules = useLoad('knowledge', scopeOf(view), (signal) => apiGet<Knowledge>('knowledge', { project: view.url.project }, signal));
  const memory = useLoad(`memory ${windowKey(view)}`, scopeOf(view), (signal) => apiGet<Memory>('memory', windowParams(view), signal));
  return (
    <>
      <Head {...(memory.data ? memoryHeadline(memory.data, rules.data) : { lead: 'Memory and rules.', rest: '' })} />
      <Box title="Memory by project" act={<Period view={view} />}>
        <Loading state={memory} what="memory use">{(m) => <Banks view={view} banks={m.banks ?? []} />}</Loading>
      </Box>
      <Box title="Shared rules">
        <Loading state={rules} what="the shared rules">{(k) => <Rules view={view} k={k} />}</Loading>
      </Box>
    </>
  );
}
