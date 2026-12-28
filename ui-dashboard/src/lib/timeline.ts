// The steps of one session on a shared time axis. Nothing is shown that was not recorded.
import type { Lookup, Transcript } from '@/api/types';
import { questionWords } from './words';

export interface Step {
  id: string;
  label: string;
  /** The verdict of a look-up; empty for something the agent did itself. */
  verdict: string;
  note: string;
  /** Percent of the session's time. */
  left: number;
  width: number;
  /** Null when no length was recorded. */
  took: number | null;
}

const MOST = 40;

/** What the server saw the agent do after a look-up; "unknown" is not said. */
const NEXT: Record<string, string> = { searched_again: 'then searched again', searched_elsewhere: 'then searched elsewhere', used_result: 'then used the result', moved_on: 'then moved on' };

export function timeline(lookups: Lookup[], transcript?: Transcript) {
  const asked = lookups.map((l) => ({ id: l.id, label: questionWords(l.question), verdict: l.verdict, note: [l.result.summary, NEXT[l.next_step?.kind]].filter(Boolean).join(', '), at: Date.parse(l.at), took: l.latency_ms as number | null }));
  const first = Math.min(...asked.map((s) => s.at));
  const did = (transcript?.messages ?? []).flatMap((m) =>
    m.content.flatMap((p, i) => {
      const at = Date.parse(m.createdAt);
      if (!p.tool || p.tool.toolName.includes('leankg') || !(at >= first)) return [];
      return [{ id: `${m.id} ${i}`, label: `${p.tool.toolName} ${(p.tool.argsText ?? '').slice(0, 60)}`.trim(), verdict: '', note: p.tool.isError ? 'Failed' : '', at, took: null }];
    }),
  ).slice(0, MOST);
  const all = [...asked, ...(asked.length ? did : [])].sort((a, b) => a.at - b.at);
  const span = all.length ? Math.max(...all.map((s) => s.at + (s.took ?? 0))) - first : 0;
  const share = (ms: number) => (span > 0 ? Math.round((1000 * ms) / span) / 10 : 0);
  const steps: Step[] = all.map(({ at, ...s }) => ({ ...s, left: share(at - first), width: share(s.took ?? 0) }));
  return { span, steps };
}
