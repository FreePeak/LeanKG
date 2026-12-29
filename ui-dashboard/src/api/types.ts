// Shapes of internal/dashboard/testdata/contract/*.json.
export interface Project {
  id: string;
  name: string;
  path_label: string;
  /** Present only when the server says the path is on this machine. */
  local_root?: string;
  lookups: number;
  index: { state: 'fresh' | 'stale' | 'incomplete' | 'not_indexed' | 'unknown'; reason?: string; indexed_at: string | null; files_changed: number | null };
}
/** A folder that holds several of the listed repositories. */
export interface Folder { id: string; name: string; path_label: string; repos: string[] }
export interface Capabilities {
  recording: 'off' | 'metadata' | 'bodies';
  transcripts: Record<string, boolean>;
  code: boolean;
  knowledge: boolean;
  projects: Project[];
  folders?: Folder[];
  /** The server was started for one project: the figures are limited to it. */
  filtered: boolean;
}

export interface IndexJob { project: string; name: string; root: string; rebuild: boolean; first: boolean; state: 'waiting' | 'running' | 'done' | 'failed' | 'stopped'; seconds: number; files: number; reason: string; batch?: string }
export interface IndexStatus { actions: boolean; csrf_token?: string; running: boolean; jobs: IndexJob[] }
export interface FolderListing { path: string; parent: string; entries: { name: string; git: boolean; indexed: boolean }[]; limit: number; cut: boolean }
export interface FolderFacts { path: string; git: boolean; files: number; more: boolean; indexed: boolean; refusal: string; repos?: RepoFacts[]; limits?: string[]; part_of?: string; holds?: string }
export interface RepoFacts { path: string; files: number; no_commits: boolean; indexed: boolean | null; indexed_at: string | null; part_of: string }

export interface Quartiles { n: number; mean: number; median: number; p25: number; p75: number }
export interface Benchmark {
  date?: string;
  /** Enough runs to conclude anything; not a statement that LeanKG won. */
  enough_runs: boolean;
  runs: number;
  questions: number;
  rules: { group: string; token_change_pct: number; target_pct: number; score: number | null; score_target: number | null; met: boolean }[];
  /** Absent when nothing imported carries a difficulty level. */
  levels?: { level: string; group?: string; questions: number; direction_only: boolean; token_change_pct: number | null; score: number | null; score_target: number | null; met: boolean | null }[];
  note: string;
  metrics: { metric: string; unit: string; with: Quartiles; without: Quartiles }[];
}
export interface DayLookup { repos?: string[]; id: string; session_id: string; question: string; verdict: string; action?: string; latency_ms?: number; judged?: boolean }
/** The look-ups that could have been answered in full, and why the others could not. */
export interface Judgement { judged: number; full: number; partial: number; failed: number; cannot_judge: { before_mark: number; no_claim: number } }
export interface Daily { date: string; first_time: number; second_search: number; failed: number; unknown: number; by_client: Record<string, number>; lookups?: DayLookup[] }
export interface Overview {
  totals: { lookups: number; first_time: number; second_search: number; failed: number; unknown?: number };
  judgement: Judgement;
  daily: Daily[];
  clients: { client: string; lookups: number }[];
  causes: { key: string; count: number }[];
  benchmark: Benchmark | null;
  metrics?: Metric[];
  breakdowns?: Record<string, Share[]>;
  actions?: ActionRow[];
  daily_metrics?: DailyMetric[];
}

export interface SessionRow {
  repos?: string[];
  id: string;
  title: string;
  title_source: 'prompt' | 'none';
  client: string;
  started_at: string;
  duration_s: number;
  lookups: string[];
  searched_again: number;
}
export interface Lookup {
  repos?: string[];
  id: string;
  at: string;
  question: string;
  action: string;
  query: string;
  verdict: string;
  verdict_basis: string;
  result: { count: number; unit: string; summary: string };
  next_step: { kind: string; detail: string };
  latency_ms: number;
  tokens: number;
  freshness: string;
  /** Why there is no comparison with a plain search to ask for. */
  no_compare?: string;
}
export interface SessionDetail {
  session: SessionRow;
  prompts: { at: string; text: string }[];
  lookups: Lookup[];
  answer: string | null;
}

export interface Compare {
  question: string;
  leankg: { found: number; lines: number; tokens: number; source: string };
  plain: { found: number; lines: number; tokens: number; pattern: string };
  rows: { path: string; line: number; text: string; leankg: boolean; plain: boolean }[];
  only_leankg: number;
  noise_lines: number;
  truncated: boolean;
  basis: string;
}

export interface Cause {
  key: string;
  title: string;
  explanation: string;
  fix: { text: string; command: string };
  count: number;
  calls: { id: string; session_id: string; at: string; question: string; client: string; repos?: string[]; saw: string }[];
}
export interface Failures { total: number; causes: Cause[] }

export type SyncState = 'in_sync' | 'differs' | 'missing' | 'unsupported';
export interface Knowledge {
  sources: { name: string; path_label: string }[];
  harnesses: { name: string; in_sync: number; differs: number; missing: number; unsupported: number }[];
  items: { name: string; kind: string; state: Record<string, SyncState>; used: number | null }[];
  command: string;
  hint: string;
}
export interface Memory {
  kpis: { key: string; value: number }[];
  banks: { bank: string; recalls: number; hit_rate: number; written: number; never_recalled_share: number }[];
}

export interface Settings {
  capture: 'off' | 'metadata' | 'bodies';
  clients: { client: string; found: boolean; roots: string[]; granted: boolean }[];
  retention_days: number;
  max_body_bytes: number;
  config_path: string;
  db_path: string;
  csrf_token: string;
}
export interface ConsentRequest { capture: Settings['capture']; sessions: string[]; purge: boolean }

export interface Transcript {
  session_id: string;
  messages: {
    id: string;
    role: string;
    createdAt: string;
    content: { type: string; text?: string; tool?: { toolName: string; argsText?: string; result?: unknown; isError?: boolean } }[];
  }[];
}

export interface GraphMap {
  focus: { id: string; name: string; path: string; line: number };
  depth: number;
  nodes: { id: string; name: string; path: string; line: number; level: number; entry_point?: boolean; test?: boolean }[];
  edges: { from: string; to: string }[];
  folded?: { level: number; hidden: number }[];
  reach: { functions: number; entry_points: number; files: { path: string; relation: string }[] };
  unresolved: number;
  tests_hidden?: number;
  truncated: boolean;
}
export interface SearchHit { id: string; name: string; kind: string; path: string; line: number }
export interface FileImpact {
  impact?: { qualified_name: string; depth: number }[];
  truncated?: boolean;
}

export interface Metric {
  group: string;
  key: string;
  label: string;
  value: number | null;
  unit: string;
  previous: number | null;
  basis: 'measured' | 'estimate';
  n: number;
  method: string;
  link: string;
}
export interface Share { key: string; label: string; count: number; share: number; detail?: string }
export interface ActionRow {
  action: string; lookups: number; full: number; partial: number; none: number; unknown: number;
  p50_ms: number | null; p95_ms: number | null; out_tokens: number; tokens_saved: number;
}
export interface DailyMetric { date: string; p50_ms: number | null; p95_ms: number | null; out_tokens: number; tokens_saved: number; sessions: number }
