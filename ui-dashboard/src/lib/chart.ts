// The arithmetic of the two charts.
import { localDay } from './sessions';
import { actionWord } from './words';

/** Round ticks, at most four steps, that hold the highest column. */
export function ticks(max: number) {
  const unit = 10 ** Math.max(0, Math.floor(Math.log10(Math.max(1, max / 4))));
  const step = [1, 2, 5, 10].map((m) => m * unit).find((s) => max / s <= 4)!;
  return { step, top: Math.max(step, Math.ceil(max / step) * step) };
}

/** Every how many days a label stands: about every fourth day of a month, fewer on a narrow chart. */
export const labelEvery = (slot: number, days: number) => Math.max(1, Math.ceil((slot * days > 600 ? 120 : 64) / slot));

export function perDay(dates: string[], calls: { at: string }[]): number[] {
  const count = new Map<string, number>();
  for (const c of calls) count.set(localDay(c.at), (count.get(localDay(c.at)) ?? 0) + 1);
  return dates.map((d) => count.get(d) ?? 0);
}

/** From this many look-ups the single marks give way to a band. */
export const BAND_FROM = 500;

const at = (sorted: number[], p: number) => sorted[Math.max(0, Math.ceil(sorted.length * p) - 1)];

/** The waits by kind of look-up, the most asked first. Kinds with fewer than `least` share a last row. */
export function latencyRows(lookups: { action?: string; latency_ms?: number }[], least = 1) {
  const by = new Map<string, number[]>();
  for (const q of lookups) {
    if (q.latency_ms === undefined) continue;
    const kind = q.action || 'search';
    by.set(kind, [...(by.get(kind) ?? []), q.latency_ms]);
  }
  const all = [...by].sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]));
  const other = all.filter(([, v]) => v.length < least).flatMap(([, v]) => v);
  const kept = all.filter(([, v]) => v.length >= least);
  return (other.length ? [...kept, ['other', other] as [string, number[]]] : kept).map(([kind, values]) => {
    const sorted = [...values].sort((a, b) => a - b);
    const word = actionWord(kind);
    return { label: word.charAt(0).toUpperCase() + word.slice(1), values, median: at(sorted, 0.5), p5: at(sorted, 0.05), p95: at(sorted, 0.95) };
  });
}

/** Where a time stands between 1 ms (0) and max (1) on a log axis. */
export const logAt = (ms: number, max: number) => Math.log10(Math.max(1, ms)) / Math.log10(Math.max(10, max));
