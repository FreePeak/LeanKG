import { describe, expect, it } from 'vitest';
import type { Failures } from '@/api/types';
import { errorKey, groupFailures, plainReason, safePaths } from './errors';

const call = (id: string, saw: string, at = '2026-01-15T09:00:00Z') => ({ id, session_id: 's', at, question: `Find ${id}`, client: 'codex', saw });
const cause = (key: string, calls: ReturnType<typeof call>[], count = calls.length) => ({ key, title: key === 'error' ? 'Error' : 'Nothing found', explanation: 'No indexed element matched the question.', fix: { text: 'Fix it.', command: 'leankg status' }, count, calls });

describe('error grouping', () => {
  it('uses the error code when there is one', () => {
    expect(errorKey('PROJECT_NOT_FOUND: no project at /srv/a')).toBe('PROJECT_NOT_FOUND');
    expect(errorKey('failed: PROJECT_NOT_FOUND for "b"')).toBe('PROJECT_NOT_FOUND');
  });

  it('takes paths, numbers and quoted parts out otherwise', () => {
    const a = errorKey('cannot open /home/sam/shop/db.sqlite: attempt 3 of "main"');
    const b = errorKey("cannot open ~/other/x.db: attempt 12 of 'dev'");
    expect(a).toBe(b);
    expect(errorKey('cannot read internal/a/b.go at line 4')).toBe(errorKey('cannot read cmd/x.go at line 90'));
    expect(errorKey('unknown action "x"')).not.toBe(errorKey('unknown symbol "x"'));
  });

  it('says an unknown reason in one plain sentence', () => {
    expect(plainReason('error:unclassified')).toBe('The call ended with an error and left no message.');
    expect(plainReason('BAD_THING: widget is not square. More words follow')).toBe('Widget is not square.');
    expect(plainReason('cannot open /home/sam/shop/x.db {"a":1}')).toBe('Cannot open ~/shop/x.db.');
    expect(plainReason('cannot open /home/sam/shop/x.db', true)).toBe('Cannot open <path>.');
  });

  it('hides absolute paths, or writes the home folder as ~', () => {
    expect(safePaths('see /Users/sam/app/a.go:3 and /etc/hosts', false)).toBe('see ~/app/a.go:3 and /etc/hosts');
    expect(safePaths('see /Users/sam/app/a.go:3, "/etc/hosts" and C:\\work\\a', true)).toBe('see <path>, "<path>" and <path>');
    expect(safePaths('internal/a.go and and/or', true)).toBe('internal/a.go and and/or');
    expect(safePaths('at=/srv/x project=~/y', true)).toBe('at=<path> project=<path>');
  });

  it('puts calls with one real reason together, whatever the server called them', () => {
    const data: Failures = { total: 5, causes: [
      cause('error', [call('a', 'ccmemory: recall: query is required', '2026-01-15T08:00:00Z'), call('b', 'unknown project "x" - pass the absolute path'), call('c', 'LEANKG_ERROR_MISSING_PARAM: this server serves multiple projects', '2026-01-16T08:00:00Z')]),
      cause('not_indexed', [call('d', 'cold')]),
      cause('not_found', [call('e', 'zero_hit')]),
    ] };
    const g = groupFailures(data);
    expect(g.map((x) => [x.title, x.count, x.command])).toEqual([
      ['The project was not named, or not known', 2, 'leankg index'],
      ['Nothing was found', 1, 'leankg status'],
      ['The project was not indexed', 1, 'leankg index'],
      ['Memory was searched without a question', 1, ''],
    ]);
    expect(g.map((x) => x.help)).toContain('The agent has to send a question with memory recall.');
    expect(g.every((x) => x.command || x.help)).toBe(true);
    expect(g[0]).toMatchObject({ causes: ['error'], last: '2026-01-16T08:00:00Z', example: { id: 'c' }, sampled: false });
    expect(g[0].calls.map((c) => c.id)).toEqual(['c', 'b']);
  });

  it('keeps the server words and fix for an error it does not know', () => {
    const [g] = groupFailures({ total: 1, causes: [cause('error', [call('a', 'widget is not square')])] });
    expect(g).toMatchObject({ title: 'Widget is not square', command: 'leankg status' });
  });

  it('keeps the exact count of a cause with one reason and says when groups come from a sample', () => {
    const one = groupFailures({ total: 80, causes: [cause('not_found', [call('a', 'zero_hit')], 80)] });
    expect(one[0]).toMatchObject({ count: 80, sampled: false, explanation: 'No indexed element matched the question.' });
    const two = groupFailures({ total: 80, causes: [cause('error', [call('a', 'context deadline exceeded'), call('b', 'unknown action "x"')], 80)] });
    expect(two.every((g) => g.sampled && g.count === 1)).toBe(true);
  });
});
