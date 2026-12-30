import { apiGet } from '@/api/client';
import type { Failures, Overview } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Columns } from '@/components/columns';
import { Bars, Box, Command, Head, Loading, Period, useKept } from '@/components/ui';
import { perDay } from '@/lib/chart';
import { groupFailures, safePaths, type Group } from '@/lib/errors';
import { clientName, fmtInt, fmtWhen, plural } from '@/lib/format';
import { repoNames } from '@/lib/projects';
import { failuresHeadline } from '@/lib/verdict';
import { questionWords } from '@/lib/words';
import { HiddenNote, KindSwitch } from '@/components/kind';
import { askedKey, askedParams, scopeOf, type View } from '@/view';

function Cause({ view, group, dates }: { view: View; group: Group; dates: string[] }) {
  const safe = (t: string) => safePaths(t, !!view.url.hide);
  return (
    <Box title={group.title}>
      {dates.length ? <Columns mini height={66} days={perDay(dates, group.calls).map((n, i) => ({ date: dates[i], values: [0, 0, n, 0] }))} /> : null}
      <p className="s dim">{plural(group.count, 'look-up')}{group.sampled ? ' among the latest listed' : ''}, last on {fmtWhen(group.last)}</p>
      <p>{safe(group.explanation)}</p>
      {group.command ? <><h3>To fix it, run</h3><Command text={group.command} /></> : <p className="dim">{group.help}</p>}
      <h3>What LeanKG recorded</h3>
      <div className="term">{safe(group.example.saw)}</div>
      <details className="astable" key={group.key}>
        <summary>Show the {plural(group.calls.length, 'look-up')}</summary>
        <div className="scroll">
          <table>
            <thead><tr><th scope="col">What was asked</th>{view.folder ? <th scope="col">Repository</th> : null}<th scope="col">Agent</th><th scope="col">When</th><th scope="col">What LeanKG saw</th></tr></thead>
            <tbody>{group.calls.map((c) => (
              <tr key={c.id}><td><a href={view.href({ page: 'sessions', session: c.session_id, lookup: c.id })}>{safe(questionWords(c.question))}</a></td>{view.folder ? <td>{repoNames(view.caps?.projects ?? [], c.repos ?? [], !!view.url.hide)}</td> : null}<td>{clientName(c.client)}</td><td>{fmtWhen(c.at)}</td><td>{safe(c.saw)}</td></tr>
            ))}</tbody>
          </table>
        </div>
      </details>
    </Box>
  );
}

export function FailuresPage({ view }: { view: View }) {
  const state = useLoad(`failures ${askedKey(view)}`, scopeOf(view), (signal) => apiGet<Failures>('failures', askedParams(view), signal));
  const overview = useLoad(`days ${askedKey(view)}`, scopeOf(view), (signal) => apiGet<Overview>('overview', askedParams(view), signal));
  const dates = overview.data?.daily.map((d) => d.date) ?? [];
  const groups = state.data ? groupFailures(state.data, !!view.url.hide) : [];
  const first = useKept(`${askedKey(view)} ${scopeOf(view)}`, groups[0]?.key, groups.map((g) => g.key));
  return (
    <Loading state={state} what="the failures">
      {(data) => {
        const wanted = view.url.cause;
        const current = groups.find((g) => g.key === wanted) ?? groups.find((g) => g.causes.includes(wanted ?? '')) ?? groups.find((g) => g.key === first) ?? groups[0];
        return (
          <>
            <Head {...failuresHeadline(data.total, groups)} />
            <div><Period view={view} /> <KindSwitch view={view} drop={{ cause: undefined }} />{overview.data ? <HiddenNote view={view} shown={overview.data.totals.lookups} /> : null}</div>
            {current ? (
              <div className="split causes">
                <Box title="Causes">
                  <Bars rows={groups.map((g) => ({ key: g.key, label: g.title, value: g.count, shown: fmtInt(g.count), href: view.href({ cause: g.key }), current: g === current }))} />
                </Box>
                <Cause view={view} group={current} dates={dates} />
              </div>
            ) : <p>Nothing to fix. <a href={view.href({ page: 'sessions' })}>The sessions</a> show what was asked.</p>}
          </>
        );
      }}
    </Loading>
  );
}
