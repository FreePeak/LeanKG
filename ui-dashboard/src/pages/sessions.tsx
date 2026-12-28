import { useState } from 'react';
import { apiGet } from '@/api/client';
import type { Compare, Lookup, Overview, SessionDetail, SessionRow, Transcript } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Stroke } from '@/components/line';
import { Loading, Pair, Seg } from '@/components/ui';
import { compareView, noCompare, nothingToCompare, type RowFilter } from '@/lib/compare';
import { safePaths } from '@/lib/errors';
import { clientName, fmtDay, fmtInt, fmtMs, fmtWhen, plural } from '@/lib/format';
import { insightSentence } from '@/lib/insight';
import { actionsBySession, foldSessions, localDay } from '@/lib/sessions';
import { basisText, sessionHeadline, sessionSummary, verdictKind, verdictLabel } from '@/lib/verdict';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

const PAGE = 50;
const NEXT: Record<string, string> = { searched_again: 'Searched again', searched_elsewhere: 'Searched elsewhere', used_result: 'Used the result', moved_on: 'Moved on' };

/** The comparison of one look-up. The server is not asked for one it has said it cannot make. */
export function Comparison({ view, lookup }: { view: View; lookup: Pick<Lookup, 'id' | 'no_compare' | 'verdict'> }) {
  return lookup.no_compare ? <NothingToCompare view={view} why={nothingToCompare(lookup.no_compare)} /> : <CompareBlock view={view} id={lookup.id} verdict={lookup.verdict} />;
}

function NothingToCompare({ view, why }: { view: View; why: string }) {
  return <p className="muted">{why} <a href={view.href({ page: 'measurements', section: 'recording' })}>Recording</a></p>;
}

function CompareBlock({ view, id, verdict }: { view: View; id: string; verdict: string }) {
  const [filter, setFilter] = useState<RowFilter>('all');
  const [all, setAll] = useState(false);
  const state = useLoad(`compare ${id}`, scopeOf(view), (signal) => apiGet<Compare>(`calls/${encodeURIComponent(id)}/compare`, { project: view.url.project }, signal));
  const why = state.error ? noCompare(state.error) : null;
  if (why) return <NothingToCompare view={view} why={why} />;
  return (
    <Loading state={state} what="the comparison with a plain search">
      {(c) => {
        const t = compareView(c, filter, verdict);
        const shown = all ? t.rows : t.rows.slice(0, 8);
        const found = (yes: boolean) => <span className="state"><Stroke kind={yes ? 'full' : 'none'} />{yes ? 'Found' : 'Missed'}</span>;
        return (
          <>
            <h2>{t.heading}</h2>
            <div className="pairs">
              <Pair title={t.unit} a={c.leankg.found} b={c.plain.found} note={c.leankg.source === 'run again' ? 'LeanKG was asked again for this comparison' : 'From the recorded answer'} />
              <Pair title="Lines to read" a={c.leankg.lines} b={c.plain.lines} note={c.noise_lines ? `${plural(c.noise_lines, 'plain search line is', 'plain search lines are')} not a match` : 'Every line is relevant'} />
              <Pair title="Tokens" a={c.leankg.tokens} b={c.plain.tokens} note="Estimated from the size of the answer" />
            </div>
            <div className="filters"><Seg label="Rows" value={filter} options={[['all', `All ${t.total}`], ['missed', `Missed by LeanKG ${t.missed}`]]} onPick={setFilter} /></div>
            {shown.length ? (
              <div className="scroll">
                <table className="stack">
                  <thead><tr>{['Place', 'Code', 'LeanKG', 'Plain search'].map((h) => <th key={h} scope="col">{h}</th>)}</tr></thead>
                  <tbody>{shown.map((r) => (
                    <tr key={`${r.path}:${r.line}`}><td className="code">{r.path}{r.line ? `:${r.line}` : ''}</td><td data-label="Code"><code>{r.text}</code></td><td data-label="LeanKG">{found(r.leankg)}</td><td data-label="Plain search">{found(r.plain)}</td></tr>
                  ))}</tbody>
                </table>
              </div>
            ) : <p>Plain search found no further places here.</p>}
            <p className="muted">Showing {shown.length} of {t.rows.length}. {c.truncated ? 'The plain search stopped at its limit. ' : ''}{t.rows.length > shown.length ? <button type="button" className="link" onClick={() => setAll(true)}>Show all</button> : null}</p>
          </>
        );
      }}
    </Loading>
  );
}

function Conversation({ view, session }: { view: View; session: SessionRow }) {
  const [open, setOpen] = useState(false);
  const state = useLoad(open ? `transcript ${session.id}` : null, scopeOf(view), (signal) => apiGet<Transcript>(`sessions/${encodeURIComponent(session.id)}/transcript`, { project: view.url.project }, signal));
  return (
    <details className="astable" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>Full conversation</summary>
      {view.caps && !view.caps.transcripts[session.client] ? <p className="muted">Allow reading {clientName(session.client)} sessions under <a href={view.href({ page: 'measurements', section: 'recording' })}>Recording</a> to see the conversation.</p> : (
        <Loading state={state} what="the conversation">
          {(t) => t.messages.length ? (
            <>{t.messages.map((m) => (
              <div className="turn" key={m.id}>
                <b>{m.role === 'user' ? 'You' : clientName(session.client)}</b>{' '}
                {m.content.map((p, i) => p.tool ? <div key={i}><code>{p.tool.toolName} {p.tool.argsText}</code><div className="muted">{p.tool.isError ? 'Failed: ' : ''}{typeof p.tool.result === 'string' ? p.tool.result : JSON.stringify(p.tool.result ?? '')}</div></div> : <div key={i}>{p.text}</div>)}
              </div>
            ))}</>
          ) : <p>No conversation was recorded.</p>}
        </Loading>
      )}
    </details>
  );
}

const nextStep = (l: Lookup, hide: boolean) => `${NEXT[l.next_step.kind] ?? 'Next step not known'}${l.next_step.detail ? `: ${safePaths(l.next_step.detail, hide)}` : ''}`;

function Detail({ view, detail }: { view: View; detail: SessionDetail }) {
  const [picked, setPicked] = useState<string[]>([]);
  const { session, lookups, prompts } = detail;
  const current = lookups.find((l) => l.id === view.url.lookup) ?? lookups[0];
  const sentences = (detail.insight ?? []).map((i) => ({ ...i, text: insightSentence(i) })).filter((i) => i.text).slice(0, 4);
  const asked = prompts[0]?.text || session.title;
  return (
    <section className="detail" aria-label="The session">
      {asked ? <div className="said"><span className="muted">You asked the agent</span><p className="own">{asked}</p></div> : <p className="muted">The question was not recorded.</p>}
      {sentences.length ? (
        <div className="insight">
          <h2>What happened in this session</h2>
          {sentences.map((s) => (
            <p key={s.key}>
              <button type="button" aria-pressed={picked === s.lookup_ids} onClick={() => { setPicked(s.lookup_ids); if (s.lookup_ids[0]) view.go({ session: session.id, lookup: s.lookup_ids[0] }); }}>{s.text}</button>
              {s.key === 'action' && s.text_values.command ? <code>{s.text_values.command}</code> : null}
            </p>
          ))}
          {view.caps && !view.caps.transcripts[session.client] ? <p className="muted">Allow reading {clientName(session.client)} sessions to also see what the agent did with each answer.</p> : null}
        </div>
      ) : null}
      {lookups.length ? (
        <ol className="steps" aria-label="Look-ups in this session">
          {lookups.map((l) => (
            <li key={l.id} className={[verdictKind(l.verdict), picked.includes(l.id) && 'picked'].filter(Boolean).join(' ')}>
              <a aria-current={l.id === current?.id || undefined} href={view.href({ session: session.id, lookup: l.id })}>
                <span className="q own">{l.question}</span>
                <span className="result"><Stroke kind={l.verdict} /><b>{verdictLabel(l.verdict)}</b> {l.result.summary}</span>
                <span className="muted">{fmtMs(l.latency_ms)}, {plural(l.tokens, 'token')}. {nextStep(l, !!view.url.hide)}</span>
              </a>
            </li>
          ))}
        </ol>
      ) : <p>No look-ups were recorded in this session.</p>}
      {current ? (
        <>
          <p className="muted">{basisText(current.verdict_basis)}{verdictKind(current.verdict) === 'unknown' ? ', so it is not counted as answered' : ''}. Asked {fmtWhen(current.at)}.</p>
          <Comparison key={current.id} view={view} lookup={current} />
        </>
      ) : null}
      {detail.answer ? <><h3>What the agent answered</h3><p className="own">{detail.answer}</p></> : null}
      <Conversation key={session.id} view={view} session={session} />
    </section>
  );
}

const MARKS = 12;

function Row({ view, session, name, current }: { view: View; session: SessionRow; name: string; current: boolean }) {
  return (
    <a className="pick" aria-current={current || undefined} href={view.href({ session: session.id })}>
      <span className={session.title ? 'name own' : 'name'}>{name}</span>
      <span className="muted">{clientName(session.client)}, {fmtWhen(session.started_at)}</span>
      <span className="marks" title={sessionSummary(session.lookups)}>
        {session.lookups.slice(0, MARKS).map((v, i) => <Stroke key={i} kind={v} />)}
        {session.lookups.length > MARKS ? <span className="muted">and {fmtInt(session.lookups.length - MARKS)} more</span> : null}
        <span className="sr">{sessionSummary(session.lookups)}</span>
      </span>
    </a>
  );
}

export function SessionsPage({ view }: { view: View }) {
  const { verdict, again, day } = view.url;
  const scope = scopeOf(view);
  const [pages, setPages] = useState(1);
  const limit = day || verdict || again ? 200 : PAGE * pages;
  const list = useLoad(`sessions ${windowKey(view)} ${limit}`, scope, (signal) => apiGet<SessionRow[]>('sessions', { ...windowParams(view), limit }, signal));
  const shown = (list.data ?? []).filter((s) => (!day || localDay(s.started_at) === day) && (!verdict || s.lookups.includes(verdict)) && (!again || s.searched_again > 0));
  const id = view.url.session ?? shown[0]?.id;
  const detail = useLoad(id ? `session ${id}` : null, scope, (signal) => apiGet<SessionDetail>(`sessions/${encodeURIComponent(id!)}`, { project: view.url.project }, signal));
  const overview = useLoad(`day lookups ${windowKey(view)}`, scope, (signal) => apiGet<Overview>('overview', windowParams(view), signal));
  const actions = actionsBySession(overview.data?.daily ?? []);
  const clients = [...new Set([...(list.data ?? []).map((s) => s.client), ...(view.url.client ? [view.url.client] : [])])];
  const filtered = verdict || again || day;
  const matches = verdict ? shown.reduce((a, s) => a + s.lookups.filter((v) => v === verdict).length, 0) : again ? shown.reduce((a, s) => a + s.searched_again, 0) : 0;
  return (
    <>
      <h1>{detail.data && detail.data.session.id === id ? sessionHeadline(detail.data.lookups.map((l) => l.verdict)) : list.data && !shown.length ? 'No data yet: no sessions in this period' : 'Sessions'}</h1>
      <div className="split">
        <div>
          <div className="filters"><Seg label="Agent" value={view.url.client ?? ''} options={[['', 'All agents'], ...clients.map((c): [string, string] => [c, clientName(c)])]} onPick={(c) => view.go({ client: c || undefined, session: undefined })} /></div>
          {filtered ? (
            <p className="muted">
              {verdict ? `${plural(matches, 'look-up')} with "${verdictLabel(verdict)}" in ` : again ? `${plural(matches, 'repeated search', 'repeated searches')} in ` : ''}{plural(shown.length, 'session')}{day ? ` on ${fmtDay(day)}` : ''}.{' '}
              <a href={view.href({ verdict: undefined, again: undefined, day: undefined })}>Show all</a>
            </p>
          ) : null}
          <Loading state={list} what="the sessions">
            {() => (
              <>
                {foldSessions(shown, actions).map((d) => (
                  <section key={d.day} className="daygroup">
                    <h2>{fmtDay(d.day)}</h2>
                    {d.rows.map((r) => r.sessions.length === 1 ? (
                      <Row key={r.sessions[0].id} view={view} session={r.sessions[0]} name={r.name} current={r.sessions[0].id === id} />
                    ) : (
                      <details key={r.sessions[0].id} className="fold" open={r.sessions.some((s) => s.id === view.url.session) || undefined}>
                        <summary>{fmtInt(r.sessions.length)} times in one minute: {r.name}</summary>
                        {r.sessions.map((s) => <Row key={s.id} view={view} session={s} name={r.name} current={s.id === id} />)}
                      </details>
                    ))}
                  </section>
                ))}
                {!shown.length ? <p>Ask your agent about this code, or choose a longer period.</p> : null}
                {!filtered && list.data?.length === limit ? <button type="button" className="link" onClick={() => setPages(pages + 1)}>Load more</button> : null}
              </>
            )}
          </Loading>
        </div>
        {id ? <Loading state={detail} what="this session">{(d) => <Detail key={d.session.id} view={view} detail={d} />}</Loading> : null}
      </div>
    </>
  );
}
