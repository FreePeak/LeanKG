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

export function fmtDuration(s: number): string {
  if (s < 90) return `${Math.round(s)} seconds`;
  return s < 5400 ? `${Math.round(s / 60)} minutes` : `${(s / 3600).toFixed(1)} hours`;
}

const CLIENTS: Record<string, string> = { 'claude-code': 'Claude Code', claude: 'Claude Code', opencode: 'opencode', agy: 'agy', antigravity: 'agy', codex: 'Codex', scripts: 'Scripts' };
export const clientName = (id: string) => CLIENTS[id] ?? (id || 'Unknown agent');
