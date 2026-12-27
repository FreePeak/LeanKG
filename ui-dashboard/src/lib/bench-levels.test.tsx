// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { Benchmark } from '@/api/types';
import { BenchVerdict } from '@/components/charts';

afterEach(cleanup);

const bench: Benchmark = { enough_runs: true, runs: 24, questions: 7, note: '', metrics: [], rules: [] };

describe('BenchVerdict by difficulty', () => {
  it('shows token change, score and verdict per level, and marks a small level', () => {
    render(<BenchVerdict bench={{ ...bench, levels: [
      { level: 'easy', questions: 6, direction_only: false, token_change_pct: -50, score: null, score_target: null, met: null },
      { level: 'hard', group: 'relations', questions: 1, direction_only: true, token_change_pct: -30, score: 0.9, score_target: 0.8, met: true },
    ] }} />);
    const rows = screen.getAllByRole('row').slice(1).map((r) => [...r.querySelectorAll('td')].map((c) => c.textContent));
    expect(rows).toEqual([
      ['Easy', '6', '-50%', 'Not scored', 'no pass rule result'],
      ['Hard: relations', '1', '-30%', '0.9 of 0.8 needed', 'met, direction only'],
    ]);
    expect(screen.queryByText(/No pass rule result was imported/)).toBeNull();
  });
  it('without levels adds nothing', () => {
    render(<BenchVerdict bench={bench} />);
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByText(/No pass rule result was imported/)).toBeTruthy();
  });
});
