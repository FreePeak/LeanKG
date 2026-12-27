import { useState } from 'react';
import { apiGet, codeGet } from '@/api/client';
import type { Failures, GraphMap, Overview, SearchHit, SessionRow } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { ChangeChart, DayChart, dayTotal } from '@/components/charts';
import { Consent, saveConsent } from '@/components/consent';
import { TrackMap } from '@/components/track';
import { HBars, Icon, Loading, Seg, verdictIcon } from '@/components/ui';
import { clientName, fmtDay, plural } from '@/lib/format';
import { fmtValue, linkState } from '@/lib/metrics';
import { overviewHeadline, sessionSummary } from '@/lib/verdict';
import { scopeOf, windowKey, windowParams, type View } from '@/view';
import { MetricGroups } from './metric-groups';

const FIGURES = ['full', 'searched_again', 'p95_ms', 'out_tokens', 'sessions'];

export function WindowFilters({ view, clients }: { view: View; clients: string[] }) {
  // Only clients with look-ups in the range, and the one selected.
  const all = [...new Set([...clients, ...(view.url.client ? [view.url.client] : [])])];
  return (
    <>
      <Seg label="Period" value={view.url.days} options={[[7, '7 days'], [30, '30 days'], [90, '90 days']]} onPick={(days) => view.go({ days, day: undefined })} />
      <Seg label="Agent" value={view.url.client ?? ''} options={[['', 'All agents'], ...all.map((c): [string, string] => [c, clientName(c)])]} onPick={(c) => view.go({ client: c || undefined })} />
    </>
  );
}

function DayPanel({ view, data, day }: { view: View; data: Overview; day: string }) {
  const sessions = useLoad(`day ${windowKey(view)}`, scopeOf(view), (signal) => apiGet<SessionRow[]>('sessions', { ...windowParams(view), limit: 200 }, signal));
  const failures = useLoad(`failures ${windowKey(view)}`, scopeOf(view), (signal) => apiGet<Failures>('failures', windowParams(view), signal));
  const d = data.daily.find((x) => x.date === day);
  if (!d) return null;
  const on = (iso: string) => new Date(iso).toLocaleDateString('en-CA') === day;
  const failed = (failures.data?.causes ?? []).flatMap((c) => c.calls).filter((c) => on(c.at)).slice(0, 4);
  const asked = (sessions.data ?? []).filter((s) => on(s.started_at)).slice(0, 7 - failed.length);
  return (
    <section className="plate" aria-live="polite">
      <h2>{fmtDay(day)}: {plural(dayTotal(d), 'look-up')}</h2>
      <div className="muted">{d.failed} failed, {d.second_search} needed a second search{d.unknown ? `, ${d.unknown} not checked` : ''}</div>
      <ul className="daylist">
        {failed.map((c) => (
          <li key={c.id}><Icon kind="miss" /><a href={view.href({ page: 'sessions', session: c.session_id, lookup: c.id })}>{c.question}</a><span className="muted">Failed</span></li>
        ))}
        {asked.map((s) => {
          const worst = ['none', 'partial', 'unknown', 'full'].find((v) => s.lookups.includes(v)) ?? 'unknown';
          return <li key={s.id}><Icon kind={verdictIcon(worst)} /><a href={view.href({ page: 'sessions', session: s.id })}>{s.title || 'No question recorded'}</a><span className="muted">{sessionSummary(s.lookups)}</span></li>;
        })}
      </ul>
      <a className="quiet" href={view.href({ page: 'sessions', day })}>Open the sessions of this day</a>
    </section>
  );
}

export function FirstRun({ view }: { view: View }) {
  const [error, setError] = useState('');
  const picture = useLoad(view.caps?.code ? 'picture' : null, scopeOf(view), async (signal) => {
    const hits = await codeGet<SearchHit[]>('search', { q: 'main', project: view.url.project }, signal);
    const first = hits.find((h) => h.kind === 'function');
    return first ? codeGet<GraphMap>('graph/map', { symbol: first.id, depth: 1, project: view.url.project }, signal) : null;
  });
  const start = () => saveConsent({ capture: 'metadata', sessions: [], purge: false }).then(view.reloadCaps, (e: Error) => setError(`Recording did not start. ${e.message}. Reload the page and try again.`));
  return (
    <section className="plate empty">
      <div>
        <h1>Recording is off, so there is nothing to show yet</h1>
        <p className="sub">Turn it on to see how often your agents use LeanKG, what fails and why.</p>
        <ul>
          <li>Records stay on this computer</li>
          <li>Sizes, times and results only; questions are kept out unless you allow it</li>
          <li>You can stop and delete everything at any time</li>
        </ul>
        <div className="acts">
          <button type="button" className="go" onClick={start}>Start recording</button>
          <a className="quiet" href={view.href({ page: 'map' })}>Explore the code map</a>
        </div>
        {error ? <p className="problem" role="alert">{error}</p> : null}
        <details className="astable"><summary>Choose exactly what is recorded</summary><Consent onSaved={view.reloadCaps} /></details>
      </div>
      <div>
        {picture.data && picture.data.nodes.length > 1 ? <TrackMap map={picture.data} height={230} onFocus={(symbol) => view.go({ page: 'map', symbol })} /> : null}
        <p className="muted">The code map works without recording.</p>
      </div>
    </section>
  );
}

export function OverviewPage({ view }: { view: View }) {
  const scope = scopeOf(view);
  const state = useLoad(`overview ${windowKey(view)} ${view.caps?.recording}`, scope, (signal) => apiGet<Overview>('overview', windowParams(view), signal));
  const failures = useLoad(`failures ${windowKey(view)}`, scope, (signal) => apiGet<Failures>('failures', windowParams(view), signal));
  return (
    <Loading state={state} what="the overview">
      {(data) => {
        if (view.caps?.recording === 'off' && !data.totals.lookups) return <FirstRun view={view} />;
        const busy = [...data.daily].reverse().find((d) => dayTotal(d) > 0) ?? data.daily[data.daily.length - 1];
        const day = data.daily.some((d) => d.date === view.url.day) ? view.url.day! : (busy?.date ?? '');
        const metrics = data.metrics ?? [];
        const title = (key: string) => failures.data?.causes.find((c) => c.key === key)?.title ?? key.replace(/_/g, ' ');
        const used = data.clients.reduce((a, c) => a + c.lookups, 0);
        return (
          <>
            <h1>{overviewHeadline(data.totals)}</h1>
            <p className="sub">Select a day to see what was asked and what went wrong.{view.caps?.recording === 'off' ? ' Recording is off, so these figures no longer change.' : ''}</p>
            <div className="filters">
              <WindowFilters view={view} clients={data.clients.map((c) => c.client)} />
              <dl className="keys">
                {FIGURES.map((k) => {
                  const m = metrics.find((x) => x.key === k);
                  if (!m) return null;
                  const to = linkState(m.link);
                  return <div key={k}><dt>{m.label}</dt><dd><a href={view.href({ page: to.page, section: to.section, verdict: to.verdict, again: to.again })}>{fmtValue(m.value, m.unit)}</a></dd></div>;
                })}
              </dl>
            </div>
            <div className="row over">
              <section className="plate">
                <h2>Look-ups per day</h2>
                <DayChart days={data.daily} selected={day} onPick={(d) => view.go({ day: d })} />
              </section>
              <DayPanel view={view} data={data} day={day} />
            </div>
            <div className="row trio">
              <section>
                <h2>Compared with plain search</h2>
                {data.benchmark ? (<><div className="muted">Benchmark{data.benchmark.date ? ` of ${fmtDay(data.benchmark.date)}` : ''}, {plural(data.benchmark.questions, 'question')}, {plural(data.benchmark.runs, 'run')}</div>{data.benchmark.enough_runs ? null : <p className="warn">Too few runs to conclude anything.</p>}<ChangeChart bench={data.benchmark} /></>) : <p className="muted">No benchmark imported. The command is under <a href={view.href({ section: 'benchmark' })}>Benchmark</a>.</p>}
              </section>
              <section>
                <h2>Why look-ups failed</h2>
                <HBars empty="No look-up failed in this period" rows={data.causes.map((c) => ({ key: c.key, label: title(c.key), value: c.count, tone: 'failed', href: view.href({ page: 'failures', cause: c.key }) }))} />
              </section>
              <section>
                <h2>Who uses it</h2>
                <HBars rows={data.clients.map((c) => ({ key: c.client, label: clientName(c.client), value: c.lookups, shown: `${Math.round((100 * c.lookups) / Math.max(1, used))}%`, href: view.href({ client: c.client }) }))} />
              </section>
            </div>
            <MetricGroups view={view} data={data} />
          </>
        );
      }}
    </Loading>
  );
}
