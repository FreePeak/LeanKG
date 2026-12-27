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
