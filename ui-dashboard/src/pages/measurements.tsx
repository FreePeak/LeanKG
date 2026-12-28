// Every metric LeanKG measures, one group at a time.
import { useState } from 'react';
import { apiGet } from '@/api/client';
import type { Metric, Overview, Share } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { BenchPairs, BenchVerdict } from '@/components/charts';
import { Consent } from '@/components/consent';
import { Latency } from '@/components/latency';
import { Bars, Box, Head, Loading, Period, Seg } from '@/components/ui';
import { clientName, fmtInt, fmtValue, fmtWhen } from '@/lib/format';
import { indexRows, projectName } from '@/lib/projects';
import { serverWords } from '@/lib/words';
import { BENCH_COMMAND, GROUPS, linkState, missingText, notMeasuredHint } from '@/lib/metrics';
import { scopeOf, windowKey, windowParams, type View } from '@/view';

const metricHref = (v: View, link: string) => {
  const to = linkState(link);
  return v.href({ page: to.page, section: to.section, verdict: to.verdict, again: to.again });
};

function Measured({ view, rows }: { view: View; rows: Metric[] }) {
  const known = rows.filter((m) => m.value !== null);
  const missing = rows.filter((m) => m.value === null);
  const hint = (m: Metric) => notMeasuredHint(m, view.caps?.recording ?? 'off');
  return (
    <>
      {known.length ? (
        <table className="metrics">
          <thead><tr><th scope="col">Measure</th><th scope="col" className="r">Value</th><th scope="col" className="r">Known from</th></tr></thead>
          <tbody>
            {known.map((m) => (
              <tr key={m.key} data-metric={m.key}>
                <td><a href={metricHref(view, m.link)} title={m.method || undefined}>{serverWords(m.label)}</a></td>
                <td className="r">{fmtValue(m.value, m.unit)}</td>
                <td className="r dim">{m.basis}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      {missing.length ? (
        <details className="astable missing">
          <summary>{missingText(missing.map(hint))}</summary>
          <ul>{missing.map((m) => <li key={m.key} data-metric={m.key}>{serverWords(m.label)}<span className="s dim"> {hint(m)}</span></li>)}</ul>
        </details>
      ) : null}
    </>
  );
}

const BREAKDOWNS: Record<string, [string, string][]> = {
  usage: [['by_client', 'By agent'], ['by_project', 'By project'], ['by_action', 'By action'], ['by_transport', 'By transport']],
  quality: [['rung', 'How the answer was found'], ['confidence', 'Confidence'], ['freshness', 'Freshness'], ['outcome_reason', 'Outcome reasons'], ['error_code', 'Error codes'], ['correlation', 'Link between call and session'], ['link_status', 'Session link']],
  memory: [['by_bank', 'By bank'], ['memory_verb', 'By operation']],
  recording: [['transcripts', 'Sessions read per agent']],
};

const ROWS = 8;
function IndexTable({ view }: { view: View }) {
  const [all, setAll] = useState(false);
  const projects = view.caps?.projects ?? [];
  const rows = indexRows(projects);
  const hide = !!view.url.hide;
  if (!rows.length) return <p className="dim">No project has an index or a recorded look-up. Run <code>leankg index</code> in one.</p>;
  return (
    <>
      <table>
        <thead><tr><th scope="col">Project</th><th scope="col">State</th><th scope="col">Last indexed</th><th scope="col">Files changed since</th></tr></thead>
        <tbody>{(all ? rows : rows.slice(0, ROWS)).map((p) => (
          <tr key={p.id}><td title={hide ? undefined : p.path_label}>{projectName(projects, p.name, hide)}</td><td>{p.index.state.replace('_', ' ')}</td><td>{p.index.indexed_at ? fmtWhen(p.index.indexed_at) : 'Not measured'}</td><td>{p.index.files_changed ?? 'Not measured'}</td></tr>
        ))}</tbody>
      </table>
      {!all && rows.length > ROWS ? <button type="button" className="t" onClick={() => setAll(true)}>Show all {rows.length}</button> : null}
    </>
  );
}

function Breakdowns({ view, data, group }: { view: View; data: Overview; group: string }) {
  const shown = (BREAKDOWNS[group] ?? []).filter(([b]) => data.breakdowns?.[b]?.length);
  if (!shown.length) return null;
  return (
    <div className="cols">
      {shown.map(([b, t]) => {
        const shares = data.breakdowns![b];
        const label = (x: Share) => {
          if (b === 'by_client' || b === 'transcripts') return clientName(x.key);
          return b === 'by_project' ? projectName(view.caps?.projects ?? [], x.label, !!view.url.hide) : serverWords(x.label);
        };
        return (
          <div key={b}>
            <h3>{t}</h3>
            <Bars rows={shares.map((x) => ({ key: x.key, label: label(x), title: b === 'by_project' && !view.url.hide ? x.detail : undefined, value: x.count, shown: `${fmtInt(x.count)} (${Math.round(x.share * 100)}%)` }))} />
            {b === 'outcome_reason' && !view.url.hide && shares.some((x) => x.detail && x.detail !== x.label) ? (
              <details className="astable"><summary>Show the full texts</summary>{shares.map((x) => <p key={x.key}><b>{x.label}:</b> <code>{x.detail}</code></p>)}</details>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

function Group({ view, data, id }: { view: View; data: Overview; id: string }) {
  return (
    <>
      {id === 'speed' ? <Latency lookups={data.daily.flatMap((d) => d.lookups ?? [])} /> : null}
      <Measured view={view} rows={(data.metrics ?? []).filter((m) => m.group === id)} />
      {id === 'tokens' ? <p className="s dim">The saving is an estimate against reading whole files. The <a href={view.href({ section: 'benchmark' })}>controlled benchmark</a> can contradict it.</p> : null}
      <Breakdowns view={view} data={data} group={id} />
      {id === 'index' && view.caps ? <IndexTable view={view} /> : null}
      {id === 'benchmark' ? (data.benchmark ? (
        <>
          <p className="s dim">{data.benchmark.date ? `Latest import ${fmtWhen(data.benchmark.date)}.` : ''}</p>
          <BenchVerdict bench={data.benchmark} />
          <BenchPairs bench={data.benchmark} />
        </>
      ) : <p>No benchmark imported. <code>{BENCH_COMMAND}</code></p>) : null}
      {id === 'recording' ? <Consent onSaved={view.reloadCaps} /> : null}
    </>
  );
}

export function MeasurementsPage({ view }: { view: View }) {
  const state = useLoad(`overview ${windowKey(view)} ${view.caps?.recording}`, scopeOf(view), (signal) => apiGet<Overview>('overview', windowParams(view), signal));
  const extra = [...new Set((state.data?.metrics ?? []).map((m) => m.group))].filter((g) => !GROUPS.some(([k]) => k === g)).map((g): [string, string] => [g, g]);
  const groups = [...GROUPS, ...extra];
  const chosen = groups.find(([k]) => k === view.url.section) ?? groups.find(([k]) => k === 'speed')!;
  return (
    <>
      <Head lead="Measurements." rest="Every figure LeanKG has recorded." />
      <div className="tabs"><Seg label="Group" value={chosen[0]} options={groups} onPick={(section) => view.go({ section })} /><Period view={view} /></div>
      <Box title={chosen[1]} id={chosen[0]}>
        <Loading state={state} what="the measurements">{(data) => <Group view={view} data={data} id={chosen[0]} />}</Loading>
      </Box>
    </>
  );
}
