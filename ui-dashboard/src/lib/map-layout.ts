// The call map as a track diagram: one column per level, callers on the left.
import { plural } from './format';

export interface MapNode {
  id: string;
  name: string;
  path: string;
  line: number;
  level: number;
  entry_point?: boolean;
  test?: boolean;
}
export interface MapEdge {
  from: string;
  to: string;
}
export interface Fold {
  level: number;
  hidden: number;
}

export const NODE_W = 196;
export const NODE_H = 48;
export const ROW_H = 62;
const TOP = 40;
const COL_W = 252;
/** The nodes a column draws before the rest is folded, so that the selected symbol stays in the window. */
const TALL = 8;

const LEVEL_LABEL: Record<number, string> = { [-3]: '3 steps before', [-2]: '2 steps before', [-1]: 'Calls it', 0: 'Selected', 1: 'It calls', 2: '2 steps after', 3: '3 steps after' };
export const levelLabel = (k: number) => LEVEL_LABEL[k] ?? `${Math.abs(k)} steps ${k < 0 ? 'before' : 'after'}`;

export interface Column {
  level: number;
  label: string;
  x: number;
  ids: string[];
  hidden: number;
}

/** Edges that step one level to the right: the only ones the map can draw. */
function steps(nodes: MapNode[], edges: MapEdge[]): MapEdge[] {
  const level = new Map(nodes.map((n) => [n.id, n.level]));
  return edges.filter((e) => level.has(e.from) && level.has(e.to) && level.get(e.to) === level.get(e.from)! + 1);
}

/**
 * The map with at most TALL nodes per column. A column further out keeps the
 * nodes that lead to one still drawn; the folds count the rest.
 */
export function foldTall(nodes: MapNode[], edges: MapEdge[], folds: Fold[] = []) {
  const drawn = steps(nodes, edges);
  const kept = new Set(nodes.filter((n) => n.level === 0).map((n) => n.id));
  const more: Fold[] = [];
  const levels = [...new Set(nodes.map((n) => n.level))].filter(Boolean).sort((a, b) => Math.abs(a) - Math.abs(b));
  for (const level of levels) {
    const all = nodes.filter((n) => n.level === level);
    const joined = new Set(drawn.flatMap((e) => (level < 0 ? (kept.has(e.to) ? [e.from] : []) : kept.has(e.from) ? [e.to] : [])));
    const show = all.length > TALL ? [...all.filter((n) => joined.has(n.id)), ...all.filter((n) => !joined.has(n.id))].slice(0, TALL) : all;
    show.forEach((n) => kept.add(n.id));
    if (all.length > show.length) more.push({ level, hidden: all.length - show.length });
  }
  return { nodes: nodes.filter((n) => kept.has(n.id)), folds: [...folds, ...more], hidden: nodes.length - kept.size };
}

export function layoutMap(nodes: MapNode[], edges: MapEdge[], folds: Fold[] = [], minHeight = 430) {
  const levels = [...new Set([0, ...nodes.map((n) => n.level), ...folds.map((f) => f.level)])].sort((a, b) => a - b);
  const byLevel = new Map(levels.map((k) => [k, nodes.filter((n) => n.level === k).map((n) => n.id)]));
  const hidden = (k: number) => folds.filter((f) => f.level === k).reduce((a, f) => a + f.hidden, 0);
  const width = Math.max(940, levels.length * COL_W);
  const gap = levels.length > 1 ? (width - NODE_W) / (levels.length - 1) : 0;
  const rows = Math.max(1, ...levels.map((k) => byLevel.get(k)!.length + (hidden(k) ? 1 : 0)));
  const height = Math.max(minHeight, rows * ROW_H + 60);
  const drawn = steps(nodes, edges);
  const pos: Record<string, { x: number; y: number }> = {};
  const columns: Column[] = levels.map((level, i) => ({
    level,
    label: levelLabel(level),
    x: levels.length > 1 ? i * gap : (width - NODE_W) / 2,
    ids: byLevel.get(level)!,
    hidden: hidden(level),
  }));

  // Order each column by the average position of its neighbours nearer the focus.
  const centre = (id: string, level: number) => {
    const ys = drawn.flatMap((e) => (level < 0 && e.from === id && pos[e.to] ? [pos[e.to].y] : level > 0 && e.to === id && pos[e.from] ? [pos[e.from].y] : []));
    return ys.length ? ys.reduce((a, b) => a + b, 0) / ys.length : 0;
  };
  for (const col of [...columns].sort((a, b) => Math.abs(a.level) - Math.abs(b.level))) {
    if (col.level) col.ids = [...col.ids].sort((a, b) => centre(a, col.level) - centre(b, col.level));
    const count = col.ids.length + (col.hidden ? 1 : 0);
    const y0 = TOP + (height - TOP - count * ROW_H) / 2;
    col.ids.forEach((id, i) => (pos[id] = { x: col.x, y: y0 + i * ROW_H + (ROW_H - NODE_H) / 2 }));
  }

  const paths = drawn.map((e) => {
    const x1 = pos[e.from].x + NODE_W;
    const y1 = pos[e.from].y + NODE_H / 2;
    const x2 = pos[e.to].x;
    const y2 = pos[e.to].y + NODE_H / 2;
    const m = (x1 + x2) / 2;
    const s = Math.sign(y2 - y1);
    const c = Math.min(14, Math.abs(y2 - y1) / 2);
    const d = s ? `M${x1} ${y1}H${m - c}L${m} ${y1 + s * c}V${y2 - s * c}L${m + c} ${y2}H${x2}` : `M${x1} ${y1}H${x2}`;
    return { ...e, key: `${e.from}>${e.to}`, d };
  });

  return { width, height, columns, pos, edges: paths };
}

/** The stations and track between one station and the selected symbol. */
export function litRoute(id: string, nodes: MapNode[], edges: MapEdge[]) {
  const level = nodes.find((n) => n.id === id)?.level ?? 0;
  const lit = { nodes: new Set<string>(), edges: new Set<string>() };
  if (!level) return lit;
  const drawn = steps(nodes, edges);
  const focus = new Set(nodes.filter((n) => n.level === 0).map((n) => n.id));
  lit.nodes.add(id);
  for (let frontier = [id]; frontier.length; ) {
    const next: string[] = [];
    for (const m of frontier) {
      for (const e of drawn) {
        const to = level < 0 ? (e.from === m ? e.to : undefined) : e.to === m ? e.from : undefined;
        if (!to) continue;
        lit.edges.add(`${e.from}>${e.to}`);
        if (!focus.has(to) && !lit.nodes.has(to)) {
          lit.nodes.add(to);
          next.push(to);
        }
      }
    }
    frontier = next;
  }
  return lit;
}

export function mapHeadline(name: string, entry: boolean, reach: { functions: number; entry_points: number }, unresolved = 0, cut = false): string {
  if (entry) return `${name} is an entry point`;
  const parts = [reach.functions && plural(reach.functions, 'function'), reach.entry_points && plural(reach.entry_points, 'entry point')].filter(Boolean);
  // A cut map counted part of the callers only.
  if (parts.length) return `Changing ${name} reaches ${cut ? 'at least ' : ''}${parts.join(' and ')}`;
  if (cut) return `No caller of ${name} is shown, and the map is cut`;
  if (unresolved) return `No caller of ${name} was resolved, and ${plural(unresolved, 'call site is', 'call sites are')} unresolved`;
  return `Nothing calls ${name}`;
}
