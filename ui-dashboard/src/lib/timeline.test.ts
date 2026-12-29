import { describe, expect, it } from 'vitest';
import type { Lookup, Transcript } from '@/api/types';
import { timeline } from './timeline';

const lookup = (id: string, at: string, latency_ms: number) => ({ id, at, latency_ms, question: `Find ${id}`, verdict: 'full', result: { count: 1, unit: 'result', summary: '1 result' } }) as Lookup;
const message = (createdAt: string, toolName: string, argsText = '') => ({ id: createdAt, role: 'assistant', createdAt, content: [{ type: 'tool-call', tool: { toolName, argsText } }] });

describe('session time line', () => {
  it('places look-ups on the time of the session', () => {
    const t = timeline([lookup('a', '2026-01-15T10:00:00Z', 1000), lookup('b', '2026-01-15T10:00:09Z', 1000)]);
    expect(t.span).toBe(10000);
    expect(t.steps.map((s) => [s.id, s.left, s.width, s.took, s.note])).toEqual([['a', 0, 10, 1000, '1 result'], ['b', 90, 10, 1000, '1 result']]);
  });

  it('shows what the agent did only from a transcript, without a length for it', () => {
    const transcript = { session_id: 's', messages: [message('2026-01-15T09:00:00Z', 'Read'), message('2026-01-15T10:00:04Z', 'Edit', 'retry.ts'), message('2026-01-15T10:00:05Z', 'mcp__leankg__query')] } as Transcript;
    const t = timeline([lookup('a', '2026-01-15T10:00:00Z', 1000), lookup('b', '2026-01-15T10:00:09Z', 1000)], transcript);
    expect(t.steps.map((s) => [s.label, s.verdict, s.took])).toEqual([['Find a', 'full', 1000], ['Edit retry.ts', '', null], ['Find b', 'full', 1000]]);
  });

  it('survives one look-up and no time', () => {
    expect(timeline([lookup('a', '2026-01-15T10:00:00Z', 0)]).steps[0]).toMatchObject({ left: 0, width: 0 });
    expect(timeline([]).steps).toEqual([]);
  });
});
