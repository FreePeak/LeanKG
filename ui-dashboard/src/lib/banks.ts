// Memory banks named for people.
import type { Memory, Project } from '@/api/types';

/** The server's bank of a project: a hash of the slug Claude Code gives its folder. */
export async function projectBank(root: string): Promise<string> {
  if (!globalThis.crypto?.subtle) return '';
  const sum = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(root.replace(/[^A-Za-z0-9]/g, '-')));
  return `cc-p-${[...new Uint8Array(sum)].map((b) => b.toString(16).padStart(2, '0')).join('').slice(0, 16)}`;
}

export async function bankNames(projects: Project[]): Promise<Record<string, string>> {
  const known = projects.filter((p) => p.local_root);
  const banks = await Promise.all(known.map((p) => projectBank(p.local_root!)));
  return Object.fromEntries(known.map((p, i) => [banks[i], p.name]));
}

const HASHED = /^cc[a-z]*-p-([0-9a-f]{8})[0-9a-f]*$/;

/** Banks that belong to no single project. */
const SHARED: Record<string, string> = { 'cc-global': 'All projects', ccarchive: 'Archive', 'cci-archive': 'Archive of isolated projects' };

export function bankRows(banks: Memory['banks'], names: Record<string, string>) {
  const used = banks.filter((b) => b.recalls || b.written);
  const rows = used
    .sort((a, b) => b.recalls - a.recalls)
    .map((b) => {
      const hashed = HASHED.exec(b.bank);
      const known = names[b.bank];
      return { ...b, name: known ?? (hashed ? 'Unnamed project' : SHARED[b.bank] ?? b.bank), isolated: b.bank.startsWith('cci-p-'), short: !known && hashed ? hashed[1] : '', project: known };
    });
  return { rows, idle: banks.length - used.length };
}
