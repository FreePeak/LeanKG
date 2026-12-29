import { useState } from 'react';
import { apiGet } from '@/api/client';
import type { Failures, Overview } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { Columns } from '@/components/columns';
import { setCapture } from '@/components/consent';
import { Latency } from '@/components/latency';
import { Bars, Box, Command, DataTable, Head, Loading, Period } from '@/components/ui';
import { groupFailures } from '@/lib/errors';
import { clientName, fmtDay, fmtInt, fmtValue } from '@/lib/format';
import { dayTotal } from '@/lib/metrics';
import { cannotReasons, dayCounts, overviewHeadline, VERDICTS, verdictLabel, type Verdict } from '@/lib/verdict';
import { HiddenNote, KindSwitch } from '@/components/kind';
import { askedKey, askedParams, scopeOf, type View } from '@/view';
import { ProjectsPanel } from '@/components/projects';
import { folderName } from '@/lib/projects';

/** Under this many days with look-ups a tall chart is mostly empty. */
const FEW_DAYS = 5;

function RecordingNotice({ view, data }: { view: View; data: Overview }) {
  const [error, setError] = useState('');
  const [started, setStarted] = useState(false);
  if (view.caps?.recording !== 'off') {
    return started ? <div className="alert" role="status"><p>Recording is on. New look-ups appear here.</p></div> : null;
  }
  const last = [...data.daily].reverse().find(dayTotal);
  const start = () => setCapture('metadata').then(() => { setStarted(true); view.reloadCaps(); }, (e: Error) => setError(`Recording did not start. ${e.message}. Reload the page and try again.`));
  return (
    <div className="alert">
      <p>
        Recording is off{last ? `. The last recorded look-up was on ${fmtDay(last.date)}, and these figures no longer change` : ''}. Starting it keeps the action, outcome, wait and token counts of each call on this computer, without the questions.
      </p>
      <button type="button" className="btn k" onClick={start}>Start recording</button>
      {error ? <p className="problem" role="alert">{error}</p> : null}
    </div>
  );
}

function Days({ view, data }: { view: View; data: Overview }) {
  const [only, setOnly] = useState<Verdict>();
  const days = data.daily.map((d) => ({ date: d.date, values: dayCounts(d.lookups ?? []) }));
  const { judged, full, partial, failed } = data.judgement;
  const cannot = data.totals.lookups - judged;
  const totals = [full, partial, failed, cannot];
  // With nothing judged, three zeros would read as bad answers.
  const shown = VERDICTS.flatMap((v, i) => (judged || (v === 'unknown' && cannot) ? [i] : []));
  const busy = days.filter((d) => d.values.some(Boolean));
  const few = busy.length < FEW_DAYS;
  return (
    <Box title="Look-ups per day" act={<><Period view={view} /> <KindSwitch view={view} /></>}>
      <div className="kpi">
        {shown.map((i) => {
          const v = VERDICTS[i];
          return (
            <button key={v} type="button" aria-pressed={only === v} onClick={() => setOnly(only === v ? undefined : v)}>
              <span className="v">{fmtInt(totals[i])}</span>
              <span className="k"><i className={`sq ${v}`} />{verdictLabel(v)}</span>
              {v === 'unknown' && cannot ? <span className="why s dim">{cannotReasons(data.judgement.cannot_judge)}</span> : null}
            </button>
          );
        })}
      </div>
      <Columns days={days} height={few ? 112 : 236} only={only} />
      {few && busy.length ? <p className="s dim">Look-ups on {fmtInt(busy.length)} of {fmtInt(days.length)} days.</p> : null}
      {data.totals.lookups ? (
        <DataTable caption="Look-ups per day" head={['Day', ...shown.map((i) => verdictLabel(VERDICTS[i]))]}
          rows={busy.map((d) => [<a key={d.date} href={view.href({ page: 'sessions', day: d.date })}>{fmtDay(d.date)}</a>, ...shown.map((i) => d.values[i])])} />
      ) : <p className="dim">No look-ups in this period. Ask your agent about this code, or choose a longer period.</p>}
    </Box>
  );
}

function Why({ view, unjudged }: { view: View; unjudged: number }) {
  const state = useLoad(`failures ${askedKey(view)}`, scopeOf(view), (signal) => apiGet<Failures>('failures', askedParams(view), signal));
  return (
    <Box title="Why look-ups failed" act={state.data?.total ? <a href={view.href({ page: 'failures' })}>all {fmtInt(state.data.total)}</a> : undefined}>
      <Loading state={state} what="the failures">
        {(data) => data.total ? (
          <>
          {unjudged > 0 ? <p className="s dim">{fmtInt(Math.min(unjudged, data.total))} of these cannot be judged, so the heading does not count {Math.min(unjudged, data.total) === 1 ? 'it' : 'them'}.</p> : null}
          <Bars rows={groupFailures(data, !!view.url.hide).slice(0, 5).map((g) => ({
            key: g.key, label: g.title, value: g.count, shown: fmtInt(g.count), href: view.href({ page: 'failures', cause: g.key }),
            extra: g.command ? <Command text={g.command} /> : <p className="dim s help">{g.help}</p>,
          }))} />
          </>
        ) : <p className="dim">No look-up failed in this period.</p>}
      </Loading>
    </Box>
  );
}

function Tokens({ data }: { data: Overview }) {
  const value = (key: string) => data.metrics?.find((m) => m.key === key)?.value ?? null;
  const back = value('out_tokens'), saved = value('tokens_saved');
  const show = (v: number | null) => (v === null ? 'Not measured' : fmtValue(v, 'count'));
  return (
    <Box title="Tokens">
      {back || saved ? <div className="ratio" aria-hidden="true"><i style={{ flex: back ?? 0 }} /><i className="rest" style={{ flex: saved ?? 0 }} /></div> : null}
      <div className="sides">
        <div><div className="big">{show(back)}</div><div className="s dim">returned to agents</div></div>
        <div className="r"><div className="big">{show(saved)}</div><div className="s dim">saved against reading files, estimate</div></div>
      </div>
    </Box>
  );
}

function Who({ view, data }: { view: View; data: Overview }) {
  const all = data.clients.reduce((n, c) => n + c.lookups, 0);
  return (
    <Box title="Who asked">
      {all ? (
        <Bars rows={data.clients.map((c) => ({ key: c.client, label: clientName(c.client), value: c.lookups, shown: `${Math.round((100 * c.lookups) / all)}%`, href: view.href({ client: c.client }) }))} />
      ) : <p className="dim">No agent asked anything in this period.</p>}
    </Box>
  );
}

export function OverviewPage({ view }: { view: View }) {
  const state = useLoad(`overview ${askedKey(view)} ${view.caps?.recording}`, scopeOf(view), (signal) => apiGet<Overview>('overview', askedParams(view), signal));
  return (
    <Loading state={state} what="the overview" frame={<Box title="Look-ups per day"><p className="dim wait" role="status">Loading the overview</p></Box>}>
      {(data) => (
        <>
          <Head {...overviewHeadline(data.judgement)} />
          {view.folder ? (
            <p className="s dim">Figures of the {view.folder.repos.length} repositories in {folderName(view.caps?.folders ?? [], view.folder, !!view.url.hide)}. <a href={view.href({ project: undefined })}>Show all look-ups</a></p>
          ) : view.url.project ? (
            <p className="s dim">Figures of the chosen project only. <a href={view.href({ project: undefined })}>Show all look-ups</a></p>
          ) : view.caps?.filtered ? null : (
            <p className="s dim">Figures cover the look-ups recorded on this computer.{view.project ? <> <a href={view.href({ project: view.project.id })}>Show only the chosen project</a></> : null}</p>
          )}
          <HiddenNote view={view} shown={data.totals.lookups} />
          <RecordingNotice view={view} data={data} />
          {view.folder ? <ProjectsPanel view={view} /> : null}
          <Days view={view} data={data} />
          <div className="two">
            <Why view={view} unjudged={data.totals.failed - data.judgement.failed} />
            <Box title="How long an answer took"><Latency least={3} lookups={data.daily.flatMap((d) => d.lookups ?? [])} /></Box>
          </div>
          <div className="two">
            <Tokens data={data} />
            <Who view={view} data={data} />
          </div>
        </>
      )}
    </Loading>
  );
}
