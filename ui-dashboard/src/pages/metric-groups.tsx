// Every metric LeanKG measures, below the approved Overview (spec, amendment 1).
import { useEffect, useState } from 'react';
import type { ActionRow, Metric, Overview, Share } from '@/api/types';
import { BenchPairs, BenchVerdict, LineChart } from '@/components/charts';
import { Consent } from '@/components/consent';
import { HBars } from '@/components/ui';
import { clientName, compact, fmtInt, fmtWhen, plural } from '@/lib/format';
import { indexRows, projectName } from '@/lib/projects';
import { BENCH_COMMAND, fmtValue, GROUPS, linkState, notMeasuredHint } from '@/lib/metrics';
import type { View } from '@/view';

const metricHref = (v: View, link: string) => {
  const to = linkState(link);
  return v.href({ page: to.page, section: to.section, verdict: to.verdict, again: to.again });
};

function MetricTable({ view, rows }: { view: View; rows: Metric[] }) {
  if (!rows.length) return null;
  return (
    <div className="scroll">
      <table className="metrics stack">
        <thead><tr><th scope="col">Measure</th><th scope="col">Value</th><th scope="col">Before</th><th scope="col">How it is known</th></tr></thead>
        <tbody>
          {rows.map((m) => (
            <tr key={m.key} data-metric={m.key}>
              <td><a href={metricHref(view, m.link)}>{m.label}</a></td>
              <td data-label="Value">{fmtValue(m.value, m.unit)}</td>
              <td data-label="Before">{m.previous === null ? <span className="muted">Not recorded</span> : fmtValue(m.previous, m.unit)}</td>
              <td data-label="How">
                {m.value === null ? notMeasuredHint(m, view.caps?.recording ?? 'off') : (
                  <>{m.basis === 'estimate' ? <span className="tag">Estimate</span> : null}{m.method || (m.n && m.unit !== 'bytes' && m.unit !== 'days' ? `From ${plural(m.n, 'record')}` : 'Measured')}{m.method && m.unit === 'percent' ? `, from ${fmtInt(m.n)}` : ''}</>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const ACTION_COLS: [keyof ActionRow, string][] = [
  ['action', 'Action'], ['lookups', 'Look-ups'], ['full', 'Full'], ['partial', 'Part'], ['none', 'Failed'], ['unknown', 'Not checked'],
  ['p50_ms', 'p50 ms'], ['p95_ms', 'p95 ms'], ['out_tokens', 'Tokens returned'], ['tokens_saved', 'Saving (estimate)'],
];
function Actions({ rows }: { rows: ActionRow[] }) {
  const [sort, setSort] = useState<{ key: keyof ActionRow; up: boolean }>({ key: 'lookups', up: false });
  const sorted = [...rows].sort((a, b) => ((a[sort.key] ?? -1) < (b[sort.key] ?? -1) ? -1 : 1) * (sort.up ? 1 : -1));
  return (
    <div className="scroll" id="actions">
      <h3>By action</h3>
      <table>
        <thead><tr>{ACTION_COLS.map(([k, t]) => (
          <th key={k} scope="col" aria-sort={sort.key === k ? (sort.up ? 'ascending' : 'descending') : undefined}>
            <button type="button" onClick={() => setSort({ key: k, up: sort.key === k ? !sort.up : k === 'action' })}>{t}</button>
          </th>
        ))}</tr></thead>
        <tbody>{sorted.map((r) => <tr key={r.action}>{ACTION_COLS.map(([k]) => <td key={k}>{r[k] === null ? 'Not measured' : typeof r[k] === 'number' ? compact(r[k] as number) : r[k]}</td>)}</tr>)}</tbody>
      </table>
    </div>
  );
}

const BREAKDOWNS: Record<string, [string, string][]> = {
  usage: [['by_client', 'By client'], ['by_project', 'By project'], ['by_action', 'By action'], ['by_transport', 'By transport']],
  quality: [['rung', 'How the answer was found'], ['confidence', 'Confidence'], ['freshness', 'Freshness'], ['outcome_reason', 'Outcome reasons'], ['error_code', 'Error codes'], ['correlation', 'Link between call and session'], ['link_status', 'Session link']],
  memory: [['by_bank', 'By bank'], ['memory_verb', 'By operation']],
  recording: [['transcripts', 'Sessions read per client']],
};

const ROWS = 8;
function IndexTable({ view }: { view: View }) {
  const [all, setAll] = useState(false);
  const projects = view.caps?.projects ?? [];
  const rows = indexRows(projects);
  const hide = !!view.url.hide;
  if (!rows.length) return <p className="muted">No project has an index or a recorded look-up.</p>;
  return (
    <>
      <table className="stack">
        <thead><tr><th scope="col">Project</th><th scope="col">State</th><th scope="col">Last indexed</th><th scope="col">Files changed since</th></tr></thead>
        <tbody>{(all ? rows : rows.slice(0, ROWS)).map((p) => (
          <tr key={p.id}><td title={hide ? undefined : p.path_label}>{projectName(projects, p.name, hide)}</td><td data-label="State">{p.index.state.replace('_', ' ')}</td><td data-label="Last indexed">{p.index.indexed_at ? fmtWhen(p.index.indexed_at) : 'Not measured'}</td><td data-label="Files changed">{p.index.files_changed ?? 'Not measured'}</td></tr>
        ))}</tbody>
      </table>
      {!all && rows.length > ROWS ? <button type="button" className="quiet" onClick={() => setAll(true)}>Show all {rows.length}</button> : null}
    </>
  );
}

export function MetricGroups({ view, data }: { view: View; data: Overview }) {
  const metrics = data.metrics ?? [];
  const extra = [...new Set(metrics.map((m) => m.group))].filter((g) => !GROUPS.some(([k]) => k === g)).map((g): [string, string] => [g, g]);
  const groups = [...GROUPS, ...extra];
  const days = data.daily_metrics ?? [];
  const line = (title: string, unit: string, key: 'p50_ms' | 'p95_ms' | 'out_tokens' | 'tokens_saved' | 'sessions') => (
    <LineChart title={title} unit={unit} points={days.map((d) => ({ date: d.date, value: d[key] }))} />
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
          <div className="plate">
            {key === 'answers' ? (
              <HBars rows={([['full', ''], ['partial', 'again'], ['none', 'failed'], ['unknown', 'unknown']] as const).flatMap(([k, tone]) => {
                const m = metrics.find((x) => x.key === k);
                return m && m.value !== null ? [{ key: k, label: m.label, value: m.value, tone, href: metricHref(view, m.link) }] : [];
              })} />
            ) : null}
            {key === 'speed' ? <div className="cols">{line('p50 latency per day', 'ms', 'p50_ms')}{line('p95 latency per day', 'ms', 'p95_ms')}</div> : null}
            {key === 'usage' ? <div className="cols">{line('Sessions per day', 'sessions', 'sessions')}</div> : null}
            {key === 'tokens' ? <div className="cols">{line('Tokens returned per day', 'tokens', 'out_tokens')}{line('Estimated saving per day', 'tokens', 'tokens_saved')}</div> : null}
            <MetricTable view={view} rows={metrics.filter((m) => m.group === key)} />
            {key === 'tokens' ? <p className="muted">The saving is an estimate against reading whole files. The <a href={view.href({ section: 'benchmark' })}>controlled benchmark</a> can contradict it.</p> : null}
            {key === 'speed' && data.actions?.length ? <Actions rows={data.actions} /> : null}
            {BREAKDOWNS[key] ? (
              <div className="cols">
                {BREAKDOWNS[key].map(([b, t]) => {
                  const shares = data.breakdowns?.[b] ?? [];
                  const label = (x: Share) => {
                    if (b === 'by_client' || b === 'transcripts') return clientName(x.key);
                    return b === 'by_project' ? projectName(view.caps?.projects ?? [], x.label, !!view.url.hide) : x.label;
                  };
                  return (
                    <div key={b}>
                      <h3>{t}</h3>
                      <HBars empty="No data yet" rows={shares.map((x) => ({ key: x.key, label: label(x), title: b === 'by_project' && !view.url.hide ? x.detail : undefined, value: x.count, shown: `${fmtInt(x.count)} (${Math.round(x.share * 100)}%)` }))} />
                      {b === 'outcome_reason' && shares.some((x) => x.detail && x.detail !== x.label) ? (
                        <details className="astable"><summary>Show the full texts</summary>{shares.map((x) => <p key={x.key}><b>{x.label}:</b> <code>{x.detail}</code></p>)}</details>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            ) : null}
            {key === 'index' && view.caps ? <IndexTable view={view} /> : null}
            {key === 'benchmark' ? (data.benchmark ? (
              <>
                <p className="muted">{data.benchmark.date ? `Latest import ${fmtWhen(data.benchmark.date)}.` : ''}</p>
                <BenchVerdict bench={data.benchmark} />
                <BenchPairs bench={data.benchmark} />
              </>
            ) : <p>No benchmark imported. <code>{BENCH_COMMAND}</code></p>) : null}
            {key === 'recording' ? <details className="astable"><summary>Recording settings</summary><Consent onSaved={view.reloadCaps} /></details> : null}
          </div>
        </section>
      ))}
    </>
  );
}
