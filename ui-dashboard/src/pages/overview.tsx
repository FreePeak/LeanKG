import { useState } from 'react';
import { apiGet, codeGet } from '@/api/client';
import type { Failures, GraphMap, Overview, SearchHit } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Consent, saveConsent } from '@/components/consent';
import { WindowFilters } from '@/components/filters';
import { Strip } from '@/components/strip';
import { TrackMap } from '@/components/track';
import { Copy, Loading } from '@/components/ui';
import { groupFailures, safePaths } from '@/lib/errors';
import { clientName, fmtInt, fmtValue, plural } from '@/lib/format';
import { judgedSentence, waitSentence } from '@/lib/verdict';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

function useStart(view: View) {
  const [error, setError] = useState('');
  const start = () => saveConsent({ capture: 'metadata', sessions: [], purge: false }).then(view.reloadCaps, (e: Error) => setError(`Recording did not start. ${e.message}. Reload the page and try again.`));
  return { start, problem: error ? <p className="problem" role="alert">{error}</p> : null };
}

function FirstRun({ view }: { view: View }) {
  const { start, problem } = useStart(view);
  const picture = useLoad(view.caps?.code ? 'picture' : null, scopeOf(view), async (signal) => {
    const hits = await codeGet<SearchHit[]>('search', { q: 'main', project: view.url.project }, signal);
    const first = hits.find((h) => h.kind === 'function');
    return first ? codeGet<GraphMap>('graph/map', { symbol: first.id, depth: 1, project: view.url.project }, signal) : null;
  });
  return (
    <section className="first">
      <div>
        <h1>Recording is off, so there is nothing to show yet</h1>
        <p>Turn it on to see how often your agents use LeanKG, what fails and why.</p>
        <ul>
          <li>Records stay on this computer</li>
          <li>Sizes, times and results only; questions are kept out unless you allow it</li>
          <li>You can stop and delete everything at any time</li>
        </ul>
        <div className="acts">
          <button type="button" className="go" onClick={start}>Start recording</button>
          <a href={view.href({ page: 'map' })}>Explore the code map</a>
        </div>
        {problem}
        <details className="astable"><summary>Choose exactly what is recorded</summary><Consent onSaved={view.reloadCaps} /></details>
      </div>
      {picture.data && picture.data.nodes.length > 1 ? (
        <div>
          <TrackMap map={picture.data} height={230} onFocus={(symbol) => view.go({ page: 'map', symbol })} />
          <p className="muted">The code map works without recording.</p>
        </div>
      ) : null}
    </section>
  );
}

/** At most three reasons for failures, the costliest first, each with its way out. */
function FixFirst({ view }: { view: View }) {
  const state = useLoad(`failures ${windowKey(view)}`, scopeOf(view), (signal) => apiGet<Failures>('failures', windowParams(view), signal));
  return (
    <Loading state={state} what="the failures">
      {(data) => {
        const groups = groupFailures(data, !!view.url.hide);
        if (!data.total) return <p className="nothing">No look-up failed in this period, so there is nothing to fix.</p>;
        return (
          <section className="panel fixfirst" aria-labelledby="fix-first">
            <h2 id="fix-first">Fix first</h2>
            <ol>
              {groups.slice(0, 3).map((g) => (
                <li key={g.key}>
                  <div>
                    <a className="reason" href={view.href({ page: 'failures', cause: g.cause })}>{g.title}</a>
                    <span className="cost">{plural(g.count, 'look-up')}{g.sampled ? ' among the latest listed' : ''}</span>
                  </div>
                  <div>
                    <span>{safePaths(g.fix.text, !!view.url.hide)}</span>
                    {g.fix.command ? <Copy text={g.fix.command} /> : null}
                  </div>
                </li>
              ))}
            </ol>
            {groups.length > 3 ? <p><a href={view.href({ page: 'failures' })}>All {groups.length} reasons</a></p> : null}
          </section>
        );
      }}
    </Loading>
  );
}

function Facts({ view, data }: { view: View; data: Overview }) {
  const value = (key: string) => data.metrics?.find((m) => m.key === key)?.value ?? null;
  const wait = waitSentence(value('p50_ms'), value('p95_ms'));
  const tokens = (key: string) => (value(key) === null ? 'Not measured' : fmtValue(value(key), 'count'));
  return (
    <dl className="facts">
      <div><dt>Typical wait</dt><dd><b>{wait.value}</b><span>{wait.note}</span></dd></div>
      <div><dt>Tokens returned</dt><dd><b>{tokens('out_tokens')}</b></dd></div>
      <div><dt>Estimated saving</dt><dd><b>{tokens('tokens_saved')}</b><span>tokens, an estimate against reading whole files</span></dd></div>
      <div>
        <dt>Agents</dt>
        <dd className="agents">{data.clients.length ? data.clients.map((c) => <a key={c.client} href={view.href({ client: c.client })}>{clientName(c.client)} {fmtInt(c.lookups)}</a>) : <span>None yet</span>}</dd>
      </div>
    </dl>
  );
}

export function OverviewPage({ view }: { view: View }) {
  const state = useLoad(`overview ${windowKey(view)} ${view.caps?.recording}`, scopeOf(view), (signal) => apiGet<Overview>('overview', windowParams(view), signal));
  const { start, problem } = useStart(view);
  const off = view.caps?.recording === 'off';
  return (
    <Loading state={state} what="the overview">
      {(data) => {
        if (off && !data.totals.lookups) return <FirstRun view={view} />;
        return (
          <div className="overview">
            <h1>{judgedSentence(data.totals)}</h1>
            {off ? (
              <div className="notice">
                <p><b>Recording is off, so these figures no longer change.</b> Starting it records the action, outcome, wait and token counts of each call on this computer. Questions and answers are not stored.</p>
                <button type="button" className="go" onClick={start}>Start recording</button>
                {problem}
              </div>
            ) : null}
            <WindowFilters view={view} clients={data.clients.map((c) => c.client)} />
            {data.totals.lookups ? (
              <>
                <section aria-labelledby="strip-title">
                  <h2 id="strip-title">Every look-up</h2>
                  <Strip view={view} days={data.daily} />
                </section>
                <FixFirst view={view} />
                <Facts view={view} data={data} />
              </>
            ) : <p className="nothing">Ask your agent about this code, or choose a longer period.</p>}
          </div>
        );
      }}
    </Loading>
  );
}
