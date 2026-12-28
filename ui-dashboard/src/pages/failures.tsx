import { useEffect } from 'react';
import { apiGet } from '@/api/client';
import type { Failures } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { WindowFilters } from '@/components/filters';
import { Stroke } from '@/components/line';
import { Copy, Loading } from '@/components/ui';
import { groupFailures, safePaths, type Group } from '@/lib/errors';
import { clientName, fmtWhen, plural } from '@/lib/format';
import { failuresHeadline } from '@/lib/verdict';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

function Reason({ view, group, open }: { view: View; group: Group; open: boolean }) {
  const hide = !!view.url.hide;
  const safe = (t: string) => safePaths(t, hide);
  const to = (c: Group['calls'][number]) => view.href({ page: 'sessions', session: c.session_id, lookup: c.id });
  return (
    <li id={open ? 'open-cause' : undefined}>
      <h2><Stroke kind="none" />{group.title}</h2>
      <p className="muted">{plural(group.count, 'look-up')}{group.sampled ? ' among the latest listed' : ''}, last on {fmtWhen(group.last)}</p>
      {group.sentence !== group.title ? <p>{group.sentence}</p> : null}
      <p className="example">For example <a className="own" href={to(group.example)}>{safe(group.example.question)}</a><code>{safe(group.example.saw)}</code></p>
      <div className="fix"><span>{safe(group.fix.text)}</span>{group.fix.command ? <Copy text={group.fix.command} /> : null}</div>
      <details className="astable" open={open || undefined}>
        <summary>Show {plural(group.calls.length, 'call')}</summary>
        <table className="stack">
          <thead><tr><th scope="col">What was asked</th><th scope="col">Agent</th><th scope="col">When</th><th scope="col">What LeanKG saw</th></tr></thead>
          <tbody>{group.calls.map((c) => (
            <tr key={c.id}><td><a className="own" href={to(c)}>{safe(c.question)}</a></td><td data-label="Agent">{clientName(c.client)}</td><td data-label="When">{fmtWhen(c.at)}</td><td data-label="LeanKG saw"><code>{safe(c.saw)}</code></td></tr>
          ))}</tbody>
        </table>
      </details>
    </li>
  );
}

function Reasons({ view, data }: { view: View; data: Failures }) {
  const groups = groupFailures(data, !!view.url.hide);
  const wanted = groups.find((g) => g.cause === view.url.cause)?.key;
  useEffect(() => {
    if (wanted) document.getElementById('open-cause')?.scrollIntoView();
  }, [wanted]);
  return (
    <>
      <h1>{view.caps?.recording === 'off' && !data.total ? 'No data yet: recording is off' : failuresHeadline(data.total, groups[0])}</h1>
      <WindowFilters view={view} clients={data.causes.flatMap((c) => c.calls.map((x) => x.client))} />
      {groups.length ? (
        <ol className="reasons">{groups.map((g) => <Reason key={g.key} view={view} group={g} open={g.key === wanted} />)}</ol>
      ) : <p className="nothing">Nothing to fix. Look at <a href={view.href({ page: 'sessions' })}>the sessions</a> to see what was asked.</p>}
    </>
  );
}

export function FailuresPage({ view }: { view: View }) {
  const state = useLoad(`failures ${windowKey(view)}`, scopeOf(view), (signal) => apiGet<Failures>('failures', windowParams(view), signal));
  return <Loading state={state} what="the failures">{(data) => <Reasons view={view} data={data} />}</Loading>;
}
