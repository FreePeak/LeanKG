// Where each day of the look-up strip stands: empty stretches are shortened, labels never touch.
import type { Daily } from '@/api/types';

export const dayTotal = (d: Daily) => d.first_time + d.second_search + d.failed + d.unknown;

export type Slot =
  | { kind: 'day'; day: Daily; x: number; w: number; label: boolean }
  | { kind: 'gap'; days: number; x: number; w: number };

/** From this many marks on a day, or over 90 days, the strip is drawn as columns. */
const MARKS = 12;
const GAP_DAYS = 3;
const GAP_W = 28;
const LABEL_W = 60;
const DAY_W = 64;

export function stripLayout(daily: Daily[], windowDays: number, width: number) {
  const runs: (Daily | number)[] = [];
  let empty: Daily[] = [];
  const flush = () => {
    if (empty.length >= GAP_DAYS) runs.push(empty.length);
    else runs.push(...empty);
    empty = [];
  };
  for (const d of daily) {
    if (dayTotal(d)) {
      flush();
      runs.push(d);
    } else empty.push(d);
  }
  flush();

  const max = Math.max(0, ...daily.map(dayTotal));
  const gaps = runs.filter((r) => typeof r === 'number').length;
  const n = runs.length - gaps;
  const widthOf = (pad: number) => Math.min(DAY_W, (width - 2 * pad - gaps * GAP_W) / Math.max(1, n));
  // Room for a label centred under the first or the last day.
  const pad = Math.max(0, LABEL_W / 2 - widthOf(0) / 2);
  const w = widthOf(pad);
  let x = pad;
  const slots: Slot[] = runs.map((r) => {
    const slot: Slot = typeof r === 'number' ? { kind: 'gap', days: r, x, w: GAP_W } : { kind: 'day', day: r, x, w, label: false };
    x += slot.w;
    return slot;
  });
  // Newest first: the last day is always named.
  let next = Infinity;
  for (let i = slots.length - 1; i >= 0; i--) {
    const s = slots[i];
    if (s.kind === 'day' && next - (s.x + s.w / 2) >= LABEL_W) {
      s.label = true;
      next = s.x + s.w / 2;
    }
  }
  return { mode: (windowDays >= 90 || max > MARKS ? 'columns' : 'marks') as 'marks' | 'columns', max, slots };
}
