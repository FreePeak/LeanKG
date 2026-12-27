import { apiGet } from '@/api/client';
import type { Failures } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Copy, Loading } from '@/components/ui';
import { clientName, fmtInt } from '@/lib/format';
import { causeHeadline } from '@/lib/verdict';
import { scopeOf, windowKey, windowParams, type View } from '@/view';
import { WindowFilters } from './overview';

export function FailuresPage({ view }: { view: View }) {
  const state = useLoad(`failures ${windowKey(view)}`, scopeOf(view), (signal) => apiGet<Failures>('failures', windowParams(view), signal));
  return (
    <Loading state={state} what="the failures">
      {(data) => {
        const causes = [...data.causes].sort((a, b) => b.count - a.count);
        const current = causes.find((c) => c.key === view.url.cause) ?? causes[0];
        return (
          <>
            <h1>{view.caps?.recording === 'off' && !data.total ? 'No data yet: recording is off' : causeHeadline(data.total, causes)}</h1>
            <p className="sub">{current ? 'Select a reason to see the look-ups behind it and how to fix it.' : <a href={view.href({ page: 'overview' })}>Back to the overview</a>}</p>
            <div className="filters"><WindowFilters view={view} clients={data.causes.flatMap((c) => c.calls.map((x) => x.client))} /></div>
            {current ? (
              <div className="row fail">
                <div>
                  {causes.map((c) => (
                    <a key={c.key} className="pick" aria-current={c === current || undefined} href={view.href({ cause: c.key })}>
                      <span className="t"><span>{c.title}</span><span>{fmtInt(c.count)}</span></span>
                      <i style={{ width: `${(c.count / causes[0].count) * 100}%` }} />
                    </a>
                  ))}
                </div>
                <section className="plate">
                  <h2>{current.title}</h2>
                  <div className="muted">{current.explanation}</div>
                  <div className="fix"><span>{current.fix.text}</span>{current.fix.command ? <Copy primary text={current.fix.command} /> : null}</div>
                  <div className="scroll">
                    <table className="stack">
                      <thead><tr><th scope="col">What was asked</th><th scope="col">Agent</th><th scope="col">What LeanKG saw</th></tr></thead>
                      <tbody>{current.calls.map((c) => (
                        <tr key={c.id}><td><a href={view.href({ page: 'sessions', session: c.session_id, lookup: c.id })}>{c.question}</a></td><td data-label="Agent">{clientName(c.client)}</td><td data-label="LeanKG saw">{c.saw}</td></tr>
                      ))}</tbody>
                    </table>
                  </div>
                  <p className="muted">Showing {current.calls.length} of {fmtInt(current.count)}</p>
                </section>
              </div>
            ) : null}
          </>
        );
      }}
    </Loading>
  );
}
