import { describe, expect, it } from 'vitest';
import { ApiError } from '@/api/client';
import { benchValue, costs, measured, metricName } from './bench';
import { noCompare } from './compare';
import { clientName } from './format';
import { indexRows, projectName } from './projects';
import { overviewHeadline } from './verdict';

const project = (name: string, lookups: number, state = 'unknown') => ({ id: name, name, path_label: `~/synthetic/${name}`, lookups, index: { state: state as 'unknown', indexed_at: null, files_changed: null } });

describe('real shaped data', () => {
  it('never counts a look-up that was not checked as answered', () => {
    expect(overviewHeadline({ lookups: 52, first_time: 0, second_search: 2, failed: 14, unknown: 36 }))
      .toBe('Agents looked things up 52 times. 0% were answered the first time, 36 were not checked.');
  });

  it('labels and rounds benchmark figures', () => {
    expect(['tool_calls', 'file_reads', 'judge_score', 'duration_s', 'cost_usd'].map(metricName))
      .toEqual(['Tool calls', 'Files read', 'Judge score', 'Seconds', 'Cost']);
    expect(benchValue('duration_s', 25.175)).toBe('25.2 s');
    expect(benchValue('cost_usd', 0.152)).toBe('$0.15');
    expect(benchValue('tokens', 4000.5)).toBe('4,001');
    expect(benchValue('judge_score', 0.875)).toBe('0.88');
  });

  it('says calmly that no question was recorded', () => {
    expect(noCompare(new ApiError(422, 'the question was not recorded; capture level bodies records it')))
      .toBe('No question was recorded for this look-up, so there is nothing to compare. To keep questions, set the capture level to Bodies under Recording.');
    expect(noCompare(new ApiError(409, "the code of this look-up's project is not served here"))).toBe("Nothing to compare: the code of this look-up's project is not served here.");
    expect(noCompare(new ApiError(500, 'boom'))).toBeNull();
  });

  it('names scripts, leaves out empty projects and hides names', () => {
    expect(clientName('scripts')).toBe('Scripts');
    const all = [project('empty', 0), project('asked', 3), project('indexed', 0, 'fresh'), project('busy', 9)];
    expect(indexRows(all).map((p) => p.name)).toEqual(['indexed', 'busy', 'asked']);
    expect(projectName(all, 'asked', false)).toBe('asked');
    expect(projectName(all, 'asked', true)).toBe('Project 2');
    expect(projectName(all, 'elsewhere', true)).toBe('Another project');
  });
});

describe('benchmark figures that were not measured', () => {
  it('are left out, and a score is never drawn as a cost', () => {
    const q = (n: number) => ({ n, mean: n, median: n, p25: n, p75: n });
    const metrics = [['tokens', 2], ['judge_score', 0], ['score', 2]].map(([metric, n]) => ({ metric: String(metric), unit: '', with: q(Number(n)), without: q(Number(n)) }));
    expect(measured(metrics).map((m) => m.metric)).toEqual(['tokens', 'score']);
    expect(costs(metrics).map((m) => m.metric)).toEqual(['tokens']);
  });
});
