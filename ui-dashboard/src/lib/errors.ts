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

/** `help` says what mends a reason that no command does. */
interface Reason { id: string; re: RegExp; title: string; explanation: string; command: string; help: string }

const reason = (id: string, re: RegExp, title: string, explanation: string, command = '', help = ''): Reason => ({ id, re, title, explanation, command, help });

/** Reasons recognised by their text. A command is named only when it mends that reason. */
const KNOWN: Reason[] = [
  reason('not_indexed', /no elements indexed|not indexed|has no index/i, 'The project was not indexed', 'LeanKG had no code to search when it was asked. Run this inside the repository.', 'leankg index'),
  reason('project', /unknown project|MISSING_PARAM.*(project|multiple projects)/i, 'The project was not named, or not known', 'The server holds several projects, so a call has to name the folder it works in. If that folder was never indexed, run this inside it.', 'leankg index'),
  reason('query_required', /query is required/i, 'Memory was searched without a question', 'The agent asked memory with an empty question.', '', 'The agent has to send a question with memory recall.'),
  reason('option', /unknown args? key|unknown (argument|option|flag|scope)/i, 'An unknown option was sent', 'The agent sent an option or value that the action does not take.', '', 'The agent has to leave it out, or send one the action takes.'),
  reason('action', /unknown (action|command)|unsupported action|invalid action/i, 'An unknown action was asked for', 'The agent asked for something LeanKG does not do.', '', 'The agent has to ask for an action LeanKG has.'),
  reason('argument', /INVALID_PARAM|MISSING_PARAM|must be an absolute|(required|missing) (argument|parameter|field)|is required/i, 'An argument was missing or had the wrong form', 'A call was refused because of one of its arguments.', '', 'The agent has to send the argument as the recorded message asks.'),
  reason('timeout', /deadline exceeded|timed? ?out/i, 'The call ran out of time', 'The answer did not arrive in time.', 'leankg status'),
  reason('stopped', /HTTP_499|context cancell?ed/i, 'The caller stopped waiting', 'The caller closed the request before the answer was ready.', '', 'The caller has to wait longer, or ask a narrower question.'),
  reason('web', /HTTP_404/, 'The web API was asked for something it does not have', 'A web request named a path or an item that does not exist.', '', 'The caller has to use a path the web API has.'),
  reason('busy', /database is locked|sqlite_busy/i, 'The store was busy with another writer', 'Another process was writing when the call came.', '', 'Asking again after that write has finished helps.'),
  reason('no_rows', /no rows in result set/i, 'The item asked for is not in the store', 'The call named an item that LeanKG has no record of.', '', 'The agent has to name an item that LeanKG has recorded.'),
  reason('denied', /permission denied|unauthori[sz]ed|forbidden|HTTP_40[13]/i, 'LeanKG refused the call', 'The token or the path was not accepted.', 'leankg auth token list'),
];

/** The server's one-word causes, said as a clause. */
const NAMED: Record<string, string> = { not_found: 'Nothing was found', refused: 'LeanKG refused the call', timeout: 'The call ran out of time' };

/** One sentence for what a call saw, when the reason is not a known one. */
export function plainReason(saw: string, hide = false): string {
  const text = safePaths(saw.replace(/^error:\s*/i, '').replace(new RegExp(`^${CODE.source}:?\\s*`), '').split(/[{[\n]/)[0], hide)
    .split(/\. (?=[A-Z])/)[0]
    .trim()
    .replace(/[\s.:=(]+$/, '');
  if (!text || /^unclassified$/i.test(text)) return 'The call ended with an error and left no message.';
  const cut = text.length > 120 ? `${text.slice(0, 117)}...` : text;
  return `${cut.charAt(0).toUpperCase()}${cut.slice(1)}${cut.endsWith('...') ? '' : '.'}`;
}

export interface Group {
  key: string;
  /** The server causes whose calls are in this group. */
  causes: string[];
  title: string;
  explanation: string;
  command: string;
  /** What helps, when there is no command. */
  help: string;
  count: number;
  /** The count covers only the calls the server listed, not all of its cause. */
  sampled: boolean;
  last: string;
  example: Cause['calls'][number];
  calls: Cause['calls'];
}

function classify(cause: Cause, saw: string, hide: boolean) {
  const known = cause.key === 'not_indexed' ? KNOWN[0] : KNOWN.find((r) => r.re.test(saw));
  if (known) return { key: known.id, re: known.re, title: known.title, explanation: known.explanation, command: known.command, help: known.help };
  if (NAMED[cause.key]) return { key: cause.key, title: NAMED[cause.key], explanation: cause.explanation, command: cause.fix.command, help: cause.fix.text };
  return { key: errorKey(saw), title: plainReason(saw, hide).replace(/\.$/, ''), explanation: 'The call ended with an error. The message below is what the caller got.', command: cause.fix.command, help: cause.fix.text };
}

export function groupFailures(data: Failures, hide = false): Group[] {
  const groups = new Map<string, Group>();
  const saying = new Map<string, RegExp>();
  for (const cause of data.causes) {
    const parts = new Map<string, Omit<Group, 'count' | 'sampled' | 'last' | 'example' | 'causes'> & { re?: RegExp }>();
    for (const call of cause.calls) {
      const c = classify(cause, call.saw, hide);
      const part = parts.get(c.key) ?? { ...c, calls: [] };
      part.calls.push(call);
      parts.set(c.key, part);
    }
    const split = parts.size > 1;
    for (const part of parts.values()) {
      const { re, ...shown } = part;
      if (re) saying.set(part.key, re);
      const g = groups.get(part.key) ?? { ...shown, calls: [], causes: [], count: 0, sampled: false, last: '', example: part.calls[0] };
      g.causes.push(cause.key);
      g.calls.push(...part.calls);
      // A cause with one reason keeps its exact count, beyond the calls listed.
      g.count += split ? part.calls.length : cause.count;
      g.sampled ||= split && cause.count > cause.calls.length;
      groups.set(part.key, g);
    }
  }
  for (const g of groups.values()) {
    g.calls.sort((a, b) => b.at.localeCompare(a.at));
    g.example = g.calls.find((c) => saying.get(g.key)?.test(c.saw)) ?? g.calls[0];
    g.last = g.calls[0].at;
  }
  return [...groups.values()].sort((a, b) => b.count - a.count || b.last.localeCompare(a.last) || a.title.localeCompare(b.title));
}
