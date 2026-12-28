export const fmtInt = (n: number) => n.toLocaleString('en');

export function compact(n: number): string {
  return n >= 1e6 ? `${(n / 1e6).toFixed(2)}M` : fmtInt(n);
}

export function plural(n: number, one: string, many = `${one}s`): string {
  return `${fmtInt(n)} ${n === 1 ? one : many}`;
}

const DAY: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short' };

/** A YYYY-MM-DD day is a calendar day: it must not shift with the time zone. */
export function fmtDay(day: string): string {
  const d = new Date(day.length === 10 ? `${day}T12:00:00` : day);
  return Number.isNaN(d.getTime()) ? day : d.toLocaleDateString('en-GB', DAY);
}

export function fmtWhen(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString('en-GB', { ...DAY, hour: '2-digit', minute: '2-digit' });
}

/** A wait as people write it. */
export function fmtMs(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 10000) return `${(ms / 1000).toFixed(1).replace(/\.0$/, '')} s`;
  return ms < 90000 ? `${Math.round(ms / 1000)} s` : `${Math.round(ms / 60000)} min`;
}

/** The change against the period before; empty when either figure is missing. */
export function changeText(value: number | null, previous: number | null, unit: string): string {
  if (value === null || previous === null) return '';
  if (value === previous) return 'same as before';
  return `${value > previous ? 'up' : 'down'} from ${fmtValue(previous, unit)}`;
}

export function fmtValue(value: number | null, unit: string): string {
  if (value === null) return 'Not measured';
  const n = Math.round(value * 100) / 100;
  if (unit === 'percent') return `${n}%`;
  if (unit === 'ms') return fmtMs(value);
  if (unit === 'usd') return `$${n.toFixed(2)}`;
  if (unit === 'bytes') return n < 1024 ? `${n} B` : n < 1048576 ? `${Math.round(n / 1024)} KB` : `${(n / 1048576).toFixed(1)} MB`;
  if (unit === 'days') return `${n} ${n === 1 ? 'day' : 'days'}`;
  return unit === 'tokens' ? `${compact(n)} tokens` : compact(n);
}

const CLIENTS: Record<string, string> = { 'claude-code': 'Claude Code', claude: 'Claude Code', opencode: 'opencode', agy: 'agy', antigravity: 'agy', codex: 'Codex', scripts: 'Scripts' };
export const clientName = (id: string) => CLIENTS[id] ?? (id || 'Unknown agent');
