import { useState } from 'react';
import { apiGet } from '@/api/client';
import type { Compare, Lookup, Overview, SessionDetail, SessionRow, Transcript } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { BenchPairs } from '@/components/charts';
import { Icon, Loading, Pair, Seg, verdictIcon } from '@/components/ui';
import { compareView, noCompare, nothingToCompare, type RowFilter } from '@/lib/compare';
import { clientName, fmtDay, fmtInt, fmtWhen, plural } from '@/lib/format';
import { insightSentence } from '@/lib/insight';
import { basisText, sessionHeadline, sessionSummary, verdictKind, verdictLabel } from '@/lib/verdict';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

const PAGE = 50;
const NEXT: Record<string, string> = { searched_again: 'Searched again', searched_elsewhere: 'Searched elsewhere', used_result: 'Used the result', moved_on: 'Moved on' };

/** The comparison of one look-up. The server is not asked for one it has said it cannot make. */
export function Comparison({ view, lookup }: { view: View; lookup: Pick<Lookup, 'id' | 'no_compare' | 'verdict'> }) {
  return lookup.no_compare ? <NothingToCompare view={view} why={nothingToCompare(lookup.no_compare)} /> : <CompareBlock view={view} id={lookup.id} verdict={lookup.verdict} />;
}

function NothingToCompare({ view, why }: { view: View; why: string }) {
  return <p className="muted">{why} <a href={view.href({ page: 'overview', section: 'recording' })}>Recording</a></p>;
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
        const found = (yes: boolean) => <span className="state"><Icon kind={yes ? 'ok' : 'miss'} />{yes ? 'Found' : 'Missed'}</span>;
        return (
          <>
            <h2 style={{ marginTop: 22 }}>{t.heading}</h2>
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
                    <tr key={`${r.path}:${r.line}`}><td className="strong">{r.path}{r.line ? `:${r.line}` : ''}</td><td data-label="Code"><code>{r.text}</code></td><td data-label="LeanKG">{found(r.leankg)}</td><td data-label="Plain search">{found(r.plain)}</td></tr>
                  ))}</tbody>
                </table>
              </div>
            ) : <p>Plain search found no further places here.</p>}
            <p className="muted">Showing {shown.length} of {t.rows.length}. {c.truncated ? 'The plain search stopped at its limit. ' : ''}{t.rows.length > shown.length ? <button type="button" className="quiet" onClick={() => setAll(true)}>Show all</button> : null}</p>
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
      {view.caps && !view.caps.transcripts[session.client] ? <p className="muted">Allow reading {clientName(session.client)} sessions under <a href={view.href({ page: 'overview', section: 'recording' })}>Recording</a> to see the conversation.</p> : (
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

function Detail({ view, detail }: { view: View; detail: SessionDetail }) {
  const [picked, setPicked] = useState<string[]>([]);
  const { session, lookups, prompts } = detail;
  const current = lookups.find((l) => l.id === view.url.lookup) ?? lookups[0];
  const sentences = (detail.insight ?? []).map((i) => ({ ...i, text: insightSentence(i) })).filter((i) => i.text).slice(0, 4);
  const card = (l: Lookup) => (
    <a key={l.id} aria-current={l.id === current?.id || undefined} className={picked.includes(l.id) ? 'picked' : undefined} href={view.href({ session: session.id, lookup: l.id })}>
      <span className="state"><Icon kind={verdictIcon(l.verdict)} /><b>{verdictLabel(l.verdict)}</b></span>
      <span className="q">{l.question}</span>
      <span>{l.result.summary}</span>
      <span className="muted">{NEXT[l.next_step.kind] ?? 'Next step not known'}{l.next_step.detail ? `: ${l.next_step.detail}` : ''}</span>
    </a>
  );
  return (
    <section className="plate">
      <div className="said"><span className="muted">You asked the agent</span><div>{prompts[0]?.text || session.title || 'The question was not recorded'}</div></div>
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
      <div className="steps" role="group" aria-label="Look-ups in this session">{lookups.map(card)}</div>
      {current ? (
        <>
          <p className="muted">{basisText(current.verdict_basis)}{verdictKind(current.verdict) === 'unknown' ? ', so it is not counted as answered' : ''}. Asked {fmtWhen(current.at)}, answered in {fmtInt(current.latency_ms)} ms.</p>
          <Comparison key={current.id} view={view} lookup={current} />
        </>
      ) : <p>No look-ups were recorded in this session.</p>}
      {detail.answer ? <><h3>What the agent answered</h3><p>{detail.answer}</p></> : null}
      <Conversation key={session.id} view={view} session={session} />
    </section>
  );
}

export function SessionsPage({ view }: { view: View }) {
  const { verdict, again, day } = view.url;
  const scope = scopeOf(view);
  const [pages, setPages] = useState(1);
  const limit = day || verdict || again ? 200 : PAGE * pages;
  const list = useLoad(`sessions ${windowKey(view)} ${limit}`, scope, (signal) => apiGet<SessionRow[]>('sessions', { ...windowParams(view), limit }, signal));
  const shown = (list.data ?? []).filter((s) => (!day || new Date(s.started_at).toLocaleDateString('en-CA') === day) && (!verdict || s.lookups.includes(verdict)) && (!again || s.searched_again > 0));
  const id = view.url.session ?? shown[0]?.id;
  const detail = useLoad(id ? `session ${id}` : null, scope, (signal) => apiGet<SessionDetail>(`sessions/${encodeURIComponent(id!)}`, { project: view.url.project }, signal));
  const bench = useLoad(`bench ${windowKey(view)}`, scope, (signal) => apiGet<Overview>('overview', windowParams(view), signal)).data?.benchmark;
  const clients = [...new Set([...(list.data ?? []).map((s) => s.client), ...(view.url.client ? [view.url.client] : [])])];
  const filtered = verdict || again || day;
  const matches = verdict ? shown.reduce((a, s) => a + s.lookups.filter((v) => v === verdict).length, 0) : again ? shown.reduce((a, s) => a + s.searched_again, 0) : 0;
  return (
    <>
      <h1>{detail.data && detail.data.session.id === id ? sessionHeadline(detail.data.lookups.map((l) => l.verdict)) : list.data && !shown.length ? 'No data yet: no sessions in this period' : 'Sessions'}</h1>
      <p className="sub">See what was asked, what LeanKG returned, what the agent did next, and what a plain search finds for the same question.</p>
      <div className="row ses">
        <div>
          <div className="filters"><Seg label="Agent" value={view.url.client ?? ''} options={[['', 'All'], ...clients.map((c): [string, string] => [c, clientName(c)])]} onPick={(c) => view.go({ client: c || undefined, session: undefined })} /></div>
          {filtered ? (
            <p className="muted">
              {verdict ? `${plural(matches, 'look-up')} with "${verdictLabel(verdict)}" in ` : again ? `${plural(matches, 'repeated search', 'repeated searches')} in ` : ''}{plural(shown.length, 'session')}{day ? ` on ${fmtDay(day)}` : ''}.{' '}
              <a href={view.href({ verdict: undefined, again: undefined, day: undefined })}>Show all</a>
            </p>
          ) : null}
          <Loading state={list} what="the sessions">
            {() => (
              <>
                {shown.map((s) => (
                  <a key={s.id} className="pick" aria-current={s.id === id || undefined} href={view.href({ session: s.id })}>
                    <span className="strong" style={{ display: 'block' }}>{s.title || 'No question recorded'}</span>
                    <span className="muted">{clientName(s.client)}, {fmtWhen(s.started_at)}</span>
                    <span className="vs">{s.lookups.map((v, i) => <span key={i} title={verdictLabel(v)}><Icon kind={verdictIcon(v)} /><span className="sr">{verdictLabel(v)}</span></span>)}<span className="sum">{sessionSummary(s.lookups)}</span></span>
                  </a>
                ))}
                {!shown.length ? <p>No data yet.</p> : null}
                {!filtered && list.data?.length === limit ? <button type="button" className="quiet" onClick={() => setPages(pages + 1)}>Load more</button> : null}
              </>
            )}
          </Loading>
        </div>
        {id ? <Loading state={detail} what="this session">{(d) => <Detail key={d.session.id} view={view} detail={d} />}</Loading> : <div />}
      </div>
      {bench ? (
        <section style={{ marginTop: 30 }}>
          <h2>The same questions, with and without LeanKG</h2>
          <div className="muted">Benchmark{bench.date ? ` of ${fmtDay(bench.date)}` : ''}, {plural(bench.questions, 'question')}, {plural(bench.runs, 'run')}. It shows cost only.</div>
          {bench.enough_runs ? null : <p className="warn">Too few runs to conclude anything.</p>}
          <BenchPairs bench={bench} />
        </section>
      ) : null}
    </>
  );
}
