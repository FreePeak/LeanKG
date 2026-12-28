// Failed look-ups grouped by their real reason, and error texts made safe to show.
import type { Cause, Failures } from '@/api/types';

const CODE = /\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\b/;
// A path that starts at a root: "/x", "~/x" or "C:\x", with an optional line and column.
const ABSOLUTE = /(^|[\s"'`(=[{:,<>])((?:~|[A-Za-z]:)?(?:[\\/][^\s"'`:,;()<>[\]{}]+)+(?::\d+)*)/g;
const HOME = /(?:[A-Za-z]:)?[\\/](?:Users|home)[\\/][^\\/\s"'`:]+/g;

/** Paths under a home folder are written with ~; hidden, no absolute path is shown. */
export function safePaths(text: string, hide: boolean): string {
  const short = text.replace(HOME, '~');
  return hide ? short.replace(ABSOLUTE, '$1<path>') : short;
}

/** Two texts with the same key are the same failure. */
export function errorKey(saw: string): string {
  const code = CODE.exec(saw)?.[0];
  if (code) return code;
  return saw
    .toLowerCase()
    .replace(/"[^"]*"|`[^`]*`|(?<=^|[\s=(:])'[^']*'/g, ' ')
    .replace(/\S*[\\/]\S*|\b[\w-]+\.[a-z]{1,4}\b/g, ' ')
    .replace(/\d+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

const KNOWN: [RegExp, string][] = [
  [/unknown (action|command)|unsupported action|invalid action/i, 'LeanKG has no action with that name.'],
  [/deadline exceeded|timed? ?out/i, 'The call ran out of time.'],
  [/database is locked|sqlite_busy/i, 'The store was busy with another writer.'],
  [/not indexed|has no index|no elements indexed/i, 'The project is not indexed.'],
  [/no such file or directory/i, 'A file or folder the call named does not exist.'],
  [/permission denied|unauthori[sz]ed|forbidden/i, 'LeanKG was not allowed to do this.'],
  [/(required|missing) (argument|parameter|field)|is required/i, 'A required argument was missing.'],
];

/** One sentence for what a call saw. */
export function plainReason(saw: string, hide = false): string {
  const known = KNOWN.find(([re]) => re.test(saw));
  if (known) return known[1];
  const text = safePaths(saw.replace(/^error:\s*/i, '').replace(new RegExp(`^${CODE.source}:?\\s*`), '').split(/[{[\n]/)[0], hide)
    .split(/\. (?=[A-Z])/)[0]
    .trim()
    .replace(/[\s.:=(]+$/, '');
  if (!text || /^unclassified$/i.test(text)) return 'The call ended with an error and left no message.';
  const cut = text.length > 140 ? `${text.slice(0, 137)}...` : text;
  return `${cut.charAt(0).toUpperCase()}${cut.slice(1)}${cut.endsWith('...') ? '' : '.'}`;
}

export interface Group {
  key: string;
  cause: string;
  title: string;
  sentence: string;
  count: number;
  /** The count covers only the calls the server listed, not all of its cause. */
  sampled: boolean;
  last: string;
  example: Cause['calls'][number];
  fix: Cause['fix'];
  calls: Cause['calls'];
}

/** Causes the server names by one word for many different things. */
const MIXED = new Set(['error', 'refused']);

export function groupFailures(data: Failures, hide = false): Group[] {
  const groups = data.causes.flatMap((cause) => {
    const by = new Map<string, Cause['calls']>();
    for (const call of [...cause.calls].sort((a, b) => b.at.localeCompare(a.at))) {
      const key = MIXED.has(cause.key) ? errorKey(call.saw) : '';
      by.set(key, [...(by.get(key) ?? []), call]);
    }
    const split = by.size > 1;
    return [...by].map(([key, calls]): Group => {
      const reason = plainReason(calls[0].saw, hide);
      const named = !MIXED.has(cause.key);
      return {
        key: `${cause.key} ${key}`,
        cause: cause.key,
        title: named ? cause.title : reason,
        sentence: named ? cause.explanation : reason,
        count: split ? calls.length : cause.count,
        sampled: split && cause.count > cause.calls.length,
        last: calls[0].at,
        example: calls[0],
        fix: cause.fix,
        calls,
      };
    });
  });
  return groups.sort((a, b) => b.count - a.count || b.last.localeCompare(a.last) || a.title.localeCompare(b.title));
}
