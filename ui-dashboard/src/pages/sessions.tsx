import { useEffect, useRef, useState } from 'react';
import { apiGet } from '@/api/client';
import type { Compare, Lookup, Overview, SessionDetail, SessionRow, Transcript } from '@/api/types';
import { useLoad, type Loaded } from '@/api/use-load';
import { setCapture } from '@/components/consent';
import { Box, Head, Loading, Pair, Seg, useKept } from '@/components/ui';
import { compareView, noCompare, nothingToCompare, type RowFilter } from '@/lib/compare';
import { safePaths } from '@/lib/errors';
import { clientName, fmtDay, fmtInt, fmtMs, fmtWhen, plural } from '@/lib/format';
import { actionsBySession, foldSessions, localDay, sessionLine, sessionName } from '@/lib/sessions';
import { timeline } from '@/lib/timeline';
import { basisText, sessionSummary, verdictKind, verdictLabel } from '@/lib/verdict';
import { HiddenNote, KindSwitch } from '@/components/kind';
import { askedKey, askedParams, scopeOf, type View } from '@/view';

const PAGE = 50;

/** The comparison of one look-up. The server is not asked for one it has said it cannot make. */
export function Comparison({ view, lookup }: { view: View; lookup: Pick<Lookup, 'id' | 'no_compare' | 'verdict'> }) {
  return lookup.no_compare ? <NothingToCompare view={view} why={nothingToCompare(lookup.no_compare)} /> : <CompareBlock view={view} id={lookup.id} verdict={lookup.verdict} />;
}
import { repoNames } from '@/lib/projects';

function NothingToCompare({ view, why }: { view: View; why: string }) {
  return <p className="dim">{why} <a href={view.href({ page: 'measurements', section: 'recording' })}>Recording</a></p>;
}

function CompareBlock({ view, id, verdict }: { view: View; id: string; verdict: string }) {
  const [filter, setFilter] = useState<RowFilter>('all');
  const [all, setAll] = useState(false);
  const state = useLoad(`compare ${id}`, scopeOf(view), (signal) => apiGet<Compare>(`calls/${encodeURIComponent(id)}/compare`, { project: view.url.project }, signal), { still: true });
  const why = state.error ? noCompare(state.error) : null;
  if (why) return <NothingToCompare view={view} why={why} />;
  return (
    <Loading state={state} what="the comparison with a plain search">
      {(c) => {
        const t = compareView(c, filter, verdict);
        const shown = all ? t.rows : t.rows.slice(0, 8);
        const found = (yes: boolean) => <span className="state"><i className={`sq ${yes ? 'full' : 'none'}`} />{yes ? 'Found' : 'Missed'}</span>;
        return (
          <>
            <h3 className="cmp">{t.heading}</h3>
            <div className="pairs">
              <Pair show={fmtInt} title={t.unit} a={c.leankg.found} b={c.plain.found} note={c.leankg.source === 'run again' ? 'LeanKG was asked again for this comparison' : 'From the recorded answer'} />
              <Pair show={fmtInt} title="Lines to read" a={c.leankg.lines} b={c.plain.lines} note={c.noise_lines ? `${plural(c.noise_lines, 'plain search line is', 'plain search lines are')} not a match` : 'Every line is relevant'} />
              <Pair show={fmtInt} title="Tokens" a={c.leankg.tokens} b={c.plain.tokens} note="Estimated from the size of the answer" />
            </div>
            <div className="filters"><Seg label="Rows" value={filter} options={[['all', `All ${t.total}`], ['missed', `Missed by LeanKG ${t.missed}`]]} onPick={setFilter} /></div>
            {shown.length ? (
              <div className="scroll">
                <table>
                  <thead><tr>{['Place', 'Code', 'LeanKG', 'Plain search'].map((h) => <th key={h} scope="col">{h}</th>)}</tr></thead>
                  <tbody>{shown.map((r) => (
                    <tr key={`${r.path}:${r.line}`}><td className="path">{r.path}{r.line ? `:${r.line}` : ''}</td><td><code>{r.text}</code></td><td>{found(r.leankg)}</td><td>{found(r.plain)}</td></tr>
                  ))}</tbody>
                </table>
              </div>
            ) : <p>Plain search found no further places here.</p>}
            <p className="dim">Showing {shown.length} of {t.rows.length}. {c.truncated ? 'The plain search stopped at its limit. ' : ''}{t.rows.length > shown.length ? <button type="button" className="t" onClick={() => setAll(true)}>Show all</button> : null}</p>
          </>
        );
      }}
    </Loading>
  );
}

function Conversation({ view, session, transcript }: { view: View; session: SessionRow; transcript: Loaded<Transcript> }) {
  if (view.caps && !view.caps.transcripts[session.client]) {
    return <p className="s dim">LeanKG may not read {clientName(session.client)} sessions, so what the agent did between look-ups is not shown. <a href={view.href({ page: 'measurements', section: 'recording' })}>Recording settings</a></p>;
  }
  return (
    <details className="astable">
      <summary>Full conversation</summary>
      <Loading state={transcript} what="the conversation">
        {(t) => t.messages.length ? (
          <>{t.messages.map((m) => (
            <div className="turn" key={m.id}>
              <b>{m.role === 'user' ? 'You' : clientName(session.client)}</b>{' '}
              {m.content.map((p, i) => p.tool ? <div key={i}><code>{p.tool.toolName} {p.tool.argsText}</code><div className="dim">{p.tool.isError ? 'Failed: ' : ''}{typeof p.tool.result === 'string' ? p.tool.result : JSON.stringify(p.tool.result ?? '')}</div></div> : <div key={i}>{p.text}</div>)}
            </div>
          ))}</>
        ) : <p>No conversation was recorded.</p>}
      </Loading>
    </details>
  );
}

/** Offers to keep questions, which is the recording level that stores them. */
function KeepQuestions({ view }: { view: View }) {
  const [error, setError] = useState('');
  if (!view.caps || view.caps.recording === 'bodies') return <p className="s dim">The question of this session was not recorded.</p>;
  const keep = () => setCapture('bodies').then(view.reloadCaps, (e: Error) => setError(`The level was not changed. ${e.message}.`));
  return (
    <p className="s dim">
      Questions are not kept at this recording level. <button type="button" className="t" onClick={keep}>Keep questions and answers from now on</button>, on this computer only.
      {error ? <span role="alert"> {error}</span> : null}
    </p>
  );
}

function Detail({ view, detail, name }: { view: View; detail: SessionDetail; name: string }) {
  const { session, lookups, prompts } = detail;
  const current = lookups.find((l) => l.id === view.url.lookup) ?? lookups[0];
  const allowed = !!view.caps?.transcripts[session.client];
  const transcript = useLoad(allowed ? `transcript ${session.id}` : null, scopeOf(view), (signal) => apiGet<Transcript>(`sessions/${encodeURIComponent(session.id)}/transcript`, { project: view.url.project }, signal));
  const line = timeline(lookups, transcript.data);
  const asked = prompts[0]?.text || session.title;
  const safe = (t: string) => safePaths(t, !!view.url.hide);
  // On a narrow screen the detail takes the place of the list, so the cursor goes to it.
  const heading = useRef<HTMLHeadingElement>(null);
  const opened = !!view.url.session;
  useEffect(() => {
    if (opened && narrow()) heading.current?.focus();
  }, [opened]);
  return (
    <Box title={session.title ? `${clientName(session.client)}, ${fmtWhen(session.started_at)}` : `${fmtWhen(session.started_at)}, ${plural(lookups.length, 'look-up')}`}>
      <h3 className="asked" ref={heading} tabIndex={-1}>{asked || name}</h3>
      {asked ? null : <KeepQuestions view={view} />}
      {line.steps.length ? (
        <div className="wf">
          <span className="ax">Step</span>
          <span className="ax track-ax"><span>0 s</span><span>{fmtMs(line.span)}</span></span>
          <span className="ax r">Took</span>
          {line.steps.map((s) => (
            <div className="step" key={s.id}>
              <div className={s.verdict ? undefined : 'dim'}>
                {s.verdict ? <a aria-current={s.id === current?.id || undefined} href={view.href({ session: session.id, lookup: s.id })}>{safe(s.label)}</a> : safe(s.label)}
                {s.verdict ? <div className="s dim"><Repos view={view} ids={lookups.find((l) => l.id === s.id)?.repos} />{view.folder ? ': ' : ''}{verdictLabel(s.verdict)}{s.note ? `, ${safe(s.note)}` : ''}</div> : s.note ? <div className="s">{s.note}</div> : null}
              </div>
              <div className="tk" aria-hidden="true"><i className={s.verdict ? verdictKind(s.verdict) : 'agent'} style={{ left: `min(${s.left}%, calc(100% - 5px))`, width: `${s.width}%` }} /></div>
              <div className="r">{s.took === null ? <span className="dim">not known</span> : fmtMs(s.took)}</div>
            </div>
          ))}
        </div>
      ) : <p>No look-ups were recorded in this session.</p>}
      {current ? (
        <>
          <p className="s dim">The selected look-up: {basisText(current.verdict_basis).toLowerCase()}{verdictKind(current.verdict) === 'unknown' ? ', so it is not counted as answered' : ''}. {plural(current.tokens, 'token')} returned.</p>
          <Comparison key={current.id} view={view} lookup={current} />
        </>
      ) : null}
      {detail.answer ? <><h3>What the agent answered</h3><p>{safe(detail.answer)}</p></> : null}
      <Conversation key={session.id} view={view} session={session} transcript={transcript} />
    </Box>
  );
}

const MARKS = 12;
const narrow = () => !!window.matchMedia?.('(max-width: 960px)').matches;

/** Which repositories a row of a folder is of. */
const Repos = ({ view, ids }: { view: View; ids?: string[] }) => (ids ? <span className="s dim">{repoNames(view.caps?.projects ?? [], ids, !!view.url.hide)}</span> : null);

function Row({ view, session, name, current }: { view: View; session: SessionRow; name: string; current: boolean }) {
  return (
    <a className="pick" data-session={session.id} aria-current={current || undefined} href={view.href({ session: session.id })}>
      {name}
      <Repos view={view} ids={session.repos} />
      <span className="s dim">{sessionLine(session)}</span>
      <span className="b" title={sessionSummary(session.lookups)}>
        {session.lookups.slice(0, MARKS).map((v, i) => <i key={i} className={verdictKind(v)} />)}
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
  const list = useLoad(`sessions ${askedKey(view)} ${limit}`, scope, (signal) => apiGet<SessionRow[]>('sessions', { ...askedParams(view), limit }, signal));
  const shown = (list.data ?? []).filter((s) => (!day || localDay(s.started_at) === day) && (!verdict || s.lookups.includes(verdict)) && (!again || s.searched_again > 0));
  const first = useKept(`${askedKey(view)} ${scope} ${verdict} ${again} ${day}`, shown[0]?.id, shown.map((s) => s.id));
  const id = view.url.session ?? first;
  const detail = useLoad(id ? `session ${id}` : null, scope, (signal) => apiGet<SessionDetail>(`sessions/${encodeURIComponent(id!)}`, { project: view.url.project }, signal));
  const overview = useLoad(`day lookups ${askedKey(view)}`, scope, (signal) => apiGet<Overview>('overview', askedParams(view), signal));
  const actions = actionsBySession(overview.data?.daily ?? []);
  const filtered = verdict || again || day;
  const picked = view.url.session;
  const [last, setLast] = useState(picked);
  if (picked && picked !== last) setLast(picked);
  // Back on the list, the cursor returns to the row that was open.
  useEffect(() => {
    if (!picked && last && narrow()) document.querySelector<HTMLElement>(`[data-session="${last.replace(/["\\]/g, '\\$&')}"]`)?.focus();
  }, [picked, last]);
  return (
    <>
      <Head lead="Sessions." rest="What was asked, what came back, and what the agent did next." />
      {overview.data ? <HiddenNote view={view} shown={overview.data.totals.lookups} /> : null}
      <Loading state={list} what="the sessions">
        {() => (
          <>
            {filtered ? (
              <p className="s dim">
                {verdict ? `Sessions with a look-up "${verdictLabel(verdict)}"` : again ? 'Sessions with a repeated search' : 'Sessions'}{day ? ` on ${fmtDay(day)}` : ''}: {fmtInt(shown.length)}. <a href={view.href({ verdict: undefined, again: undefined, day: undefined })}>show all</a>
              </p>
            ) : null}
            {!shown.length && !id ? <p>No sessions in this period. Ask your agent about this code, or choose a longer period.</p> : null}
            <div className={picked ? 'split sessions open' : 'split sessions'}>
              <div className="lst">
                <div><Seg label="Period" value={view.url.days} options={[[7, '7 days'], [30, '30 days'], [90, '90 days']]} onPick={(days) => view.go({ days, session: undefined })} /> <KindSwitch view={view} drop={{ session: undefined, lookup: undefined }} /></div>
                {foldSessions(shown, actions).map((d) => (
                  <section key={d.day}>
                    <h2>{fmtDay(d.day)}</h2>
                    {d.rows.map((r) => r.sessions.length === 1 ? (
                      <Row key={r.sessions[0].id} view={view} session={r.sessions[0]} name={r.name} current={r.sessions[0].id === id} />
                    ) : (
                      <details key={r.sessions[r.sessions.length - 1].id} open={r.sessions.some((s) => s.id === last) || undefined}>
                        <summary>{r.name}, {fmtInt(r.sessions.length)} sessions within a minute</summary>
                        {r.sessions.map((s) => <Row key={s.id} view={view} session={s} name={r.name} current={s.id === id} />)}
                      </details>
                    ))}
                  </section>
                ))}
                {!filtered && list.data?.length === limit ? <button type="button" className="t" onClick={() => setPages(pages + 1)}>Load more</button> : null}
              </div>
              {id ? (
                <div className="pane" key={id}>
                  <button type="button" className="t back" onClick={() => view.go({ session: undefined, lookup: undefined })}>Back to sessions</button>
                  <Loading state={detail} what="this session">{(d) => <Detail key={d.session.id} view={view} detail={d} name={sessionName(d.session, actions[d.session.id] ?? [])} />}</Loading>
                </div>
              ) : null}
            </div>
          </>
        )}
      </Loading>
    </>
  );
}
