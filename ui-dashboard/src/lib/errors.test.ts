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

  it('says the reason in one plain sentence', () => {
    expect(plainReason('unknown action "find_all"')).toBe('LeanKG has no action with that name.');
    expect(plainReason('context deadline exceeded')).toBe('The call ran out of time.');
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

  it('splits one cause into its real reasons, largest first', () => {
    const data: Failures = { total: 4, causes: [cause('error', [call('a', 'unknown action "x"', '2026-01-15T08:00:00Z'), call('b', 'context deadline exceeded'), call('c', 'unknown action "y"', '2026-01-16T08:00:00Z')]), cause('not_found', [call('d', 'no hits')])] };
    const g = groupFailures(data);
    expect(g.map((x) => [x.title, x.count])).toEqual([['LeanKG has no action with that name.', 2], ['Nothing found', 1], ['The call ran out of time.', 1]]);
    expect(g[0]).toMatchObject({ cause: 'error', last: '2026-01-16T08:00:00Z', example: { id: 'c' }, fix: { command: 'leankg status' }, sampled: false });
    expect(g[0].calls.map((c) => c.id)).toEqual(['c', 'a']);
  });

  it('keeps the exact count of a cause with one reason and says when groups come from a sample', () => {
    const one = groupFailures({ total: 80, causes: [cause('not_found', [call('a', 'no hits')], 80)] });
    expect(one[0]).toMatchObject({ count: 80, sampled: false, sentence: 'No indexed element matched the question.' });
    const two = groupFailures({ total: 80, causes: [cause('error', [call('a', 'context deadline exceeded'), call('b', 'unknown action "x"')], 80)] });
    expect(two.every((g) => g.sampled && g.count === 1)).toBe(true);
  });
});
