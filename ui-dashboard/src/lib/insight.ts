// Wording of the session insight. The server sends numbers from fixed rules; no sentence without them.
import type { Insight } from '@/api/types';
import { fmtInt, fmtMs, plural } from './format';

const join = (parts: string[]) => (parts.length > 1 ? `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}` : (parts[0] ?? ''));

export function insightSentence(i: Insight): string {
  const v = i.text_values;
  const num = (k: string) => (typeof v[k] === 'number' ? (v[k] as number) : undefined);
  if (i.key === 'result') {
    const parts = ([['full', 'in full'], ['partial', 'in part'], ['none', 'not at all'], ['unknown', 'not checked']] as const).filter(([k]) => num(k)).map(([k, t]) => [num(k)!, t] as const);
    if (!parts.length) return '';
    return `LeanKG answered ${join(parts.map(([n, t], j) => (j ? `${fmtInt(n)} ${t}` : `${plural(n, 'question')} ${t}`)))}.`;
  }
  if (i.key === 'effect') {
    const used = num('used'), again = num('searched_again'), out = num('searched_elsewhere');
    if (used === undefined || again === undefined || out === undefined) return '';
    return `The agent used the answer directly ${plural(used, 'time')}, searched again ${plural(again, 'time')} and read files outside the answer ${plural(out, 'time')}.`;
  }
  if (i.key === 'cost') {
    const ms = num('time_ms'), tokens = num('tokens'), plain = num('plain_tokens');
    if (ms === undefined || tokens === undefined) return '';
    const tail = plain ? ` The plain searches that followed cost about ${plural(plain, 'token')} (estimate).` : '';
    return `It spent ${fmtMs(ms)} in LeanKG and received ${plural(tokens, 'token')}.${tail}`;
  }
  if (i.key === 'action' && v.title) return `Most frequent problem, ${plural(num('count') ?? 1, 'time')}: ${v.title}. ${v.text ?? ''}`.trim();
  return '';
}
