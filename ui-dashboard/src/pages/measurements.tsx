// Every metric LeanKG measures, group by group.
import { useEffect, useState } from 'react';
import { apiGet } from '@/api/client';
import type { ActionRow, Metric, Overview, Share } from '@/api/types';
import { useLoad } from '@/api/use-load';
import { BenchPairs, BenchVerdict, Trend } from '@/components/charts';
import { Consent } from '@/components/consent';
import { WindowFilters } from '@/components/filters';
import { HBars, Loading } from '@/components/ui';
import { changeText, clientName, compact, fmtInt, fmtMs, fmtValue, fmtWhen } from '@/lib/format';
import { indexRows, projectName } from '@/lib/projects';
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
          <thead><tr><th scope="col">Measure</th><th scope="col">Value</th><th scope="col">Against the period before</th></tr></thead>
          <tbody>
            {known.map((m) => (
              <tr key={m.key} data-metric={m.key}>
                <td><a href={metricHref(view, m.link)} title={m.method || undefined}>{m.label}</a>{m.basis === 'estimate' ? <span className="sub">Estimate{m.method ? `: ${m.method}` : ''}</span> : null}</td>
                <td>{fmtValue(m.value, m.unit)}</td>
                <td className="muted">{changeText(m.value, m.previous, m.unit)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      {missing.length ? (
        <details className="astable missing">
          <summary>{missingText(missing.map(hint))}</summary>
          <ul>{missing.map((m) => <li key={m.key} data-metric={m.key}>{m.label}<span className="sub">{hint(m)}</span></li>)}</ul>
        </details>
      ) : null}
    </>
  );
}

const ACTION_COLS: [keyof ActionRow, string][] = [
  ['action', 'Action'], ['lookups', 'Look-ups'], ['full', 'Full'], ['partial', 'Incomplete'], ['none', 'Failed'], ['unknown', 'Not checked'],
  ['p50_ms', 'Typical wait'], ['p95_ms', 'Slowest 5%'], ['out_tokens', 'Tokens returned'], ['tokens_saved', 'Saving (estimate)'],
];
function Actions({ rows }: { rows: ActionRow[] }) {
  const [sort, setSort] = useState<{ key: keyof ActionRow; up: boolean }>({ key: 'lookups', up: false });
  const sorted = [...rows].sort((a, b) => ((a[sort.key] ?? -1) < (b[sort.key] ?? -1) ? -1 : 1) * (sort.up ? 1 : -1));
  const cell = (k: keyof ActionRow, v: ActionRow[keyof ActionRow]) => (v === null ? 'Not measured' : typeof v !== 'number' ? v || 'search' : k.endsWith('_ms') ? fmtMs(v) : compact(v));
  return (
    <div className="scroll" id="actions">
      <h3>By action</h3>
      <table>
        <thead><tr>{ACTION_COLS.map(([k, t]) => (
          <th key={k} scope="col" aria-sort={sort.key === k ? (sort.up ? 'ascending' : 'descending') : undefined}>
            <button type="button" onClick={() => setSort({ key: k, up: sort.key === k ? !sort.up : k === 'action' })}>{t}</button>
          </th>
        ))}</tr></thead>
        <tbody>{sorted.map((r) => <tr key={r.action}>{ACTION_COLS.map(([k]) => <td key={k}>{cell(k, r[k])}</td>)}</tr>)}</tbody>
      </table>
    </div>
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
  if (!rows.length) return <p className="muted">No project has an index or a recorded look-up. Run <code>leankg index</code> in one.</p>;
  return (
    <>
      <table className="stack">
        <thead><tr><th scope="col">Project</th><th scope="col">State</th><th scope="col">Last indexed</th><th scope="col">Files changed since</th></tr></thead>
        <tbody>{(all ? rows : rows.slice(0, ROWS)).map((p) => (
          <tr key={p.id}><td title={hide ? undefined : p.path_label}>{projectName(projects, p.name, hide)}</td><td data-label="State">{p.index.state.replace('_', ' ')}</td><td data-label="Last indexed">{p.index.indexed_at ? fmtWhen(p.index.indexed_at) : 'Not measured'}</td><td data-label="Files changed">{p.index.files_changed ?? 'Not measured'}</td></tr>
        ))}</tbody>
      </table>
      {!all && rows.length > ROWS ? <button type="button" className="link" onClick={() => setAll(true)}>Show all {rows.length}</button> : null}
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
          return b === 'by_project' ? projectName(view.caps?.projects ?? [], x.label, !!view.url.hide) : x.label;
        };
        return (
          <div key={b}>
            <h3>{t}</h3>
            <HBars rows={shares.map((x) => ({ key: x.key, label: label(x), title: b === 'by_project' && !view.url.hide ? x.detail : undefined, value: x.count, shown: `${fmtInt(x.count)} (${Math.round(x.share * 100)}%)` }))} />
            {b === 'outcome_reason' && !view.url.hide && shares.some((x) => x.detail && x.detail !== x.label) ? (
              <details className="astable"><summary>Show the full texts</summary>{shares.map((x) => <p key={x.key}><b>{x.label}:</b> <code>{x.detail}</code></p>)}</details>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

function Groups({ view, data }: { view: View; data: Overview }) {
  const metrics = data.metrics ?? [];
  const extra = [...new Set(metrics.map((m) => m.group))].filter((g) => !GROUPS.some(([k]) => k === g)).map((g): [string, string] => [g, g]);
  const groups = [...GROUPS, ...extra];
  const days = data.daily_metrics ?? [];
  const trend = (title: string, unit: string, key: 'p50_ms' | 'p95_ms' | 'out_tokens' | 'tokens_saved' | 'sessions') => (
    <Trend title={title} unit={unit} points={days.map((d) => ({ date: d.date, value: d[key] }))} />
  );
  useEffect(() => {
    if (view.url.section) document.getElementById(view.url.section)?.scrollIntoView();
  }, [view.url.section]);
  return (
    <>
      <nav className="index" aria-label="On this page">{groups.map(([k, t]) => <a key={k} href={view.href({ section: k })}>{t}</a>)}</nav>
      {groups.map(([key, title]) => (
        <section className="group" id={key} key={key} aria-label={title}>
          <h2>{title}</h2>
          <Measured view={view} rows={metrics.filter((m) => m.group === key)} />
          {key === 'speed' ? <div className="cols">{trend('Typical wait per day', 'ms', 'p50_ms')}{trend('Slowest 5% per day', 'ms', 'p95_ms')}</div> : null}
          {key === 'usage' ? <div className="cols">{trend('Sessions per day', 'sessions', 'sessions')}</div> : null}
          {key === 'tokens' ? <div className="cols">{trend('Tokens returned per day', 'tokens', 'out_tokens')}{trend('Estimated saving per day', 'tokens', 'tokens_saved')}</div> : null}
          {key === 'tokens' ? <p className="muted">The saving is an estimate against reading whole files. The <a href={view.href({ section: 'benchmark' })}>controlled benchmark</a> can contradict it.</p> : null}
          {key === 'speed' && data.actions?.length ? <Actions rows={data.actions} /> : null}
          <Breakdowns view={view} data={data} group={key} />
          {key === 'index' && view.caps ? <IndexTable view={view} /> : null}
          {key === 'benchmark' ? (data.benchmark ? (
            <>
              <p className="muted">{data.benchmark.date ? `Latest import ${fmtWhen(data.benchmark.date)}.` : ''}</p>
              <BenchVerdict bench={data.benchmark} />
              <BenchPairs bench={data.benchmark} />
            </>
          ) : <p>No benchmark imported. <code>{BENCH_COMMAND}</code></p>) : null}
          {key === 'recording' ? <details className="astable" open={view.url.section === 'recording' || undefined}><summary>Recording settings</summary><Consent onSaved={view.reloadCaps} /></details> : null}
        </section>
      ))}
    </>
  );
}

export function MeasurementsPage({ view }: { view: View }) {
  const state = useLoad(`overview ${windowKey(view)} ${view.caps?.recording}`, scopeOf(view), (signal) => apiGet<Overview>('overview', windowParams(view), signal));
  return (
    <>
      <h1>Measurements</h1>
      <Loading state={state} what="the measurements">
        {(data) => (
          <>
            <WindowFilters view={view} clients={data.clients.map((c) => c.client)} />
            <Groups view={view} data={data} />
          </>
        )}
      </Loading>
    </>
  );
}
