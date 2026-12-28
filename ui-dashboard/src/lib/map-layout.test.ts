import { describe, expect, it } from 'vitest';
import { foldTall, layoutMap, litRoute, mapHeadline, NODE_W } from './map-layout';

const node = (id: string, level: number, extra = {}) => ({ id, name: id, path: `${id}.go`, line: 1, level, ...extra });
const nodes = [node('a', -2), node('b', -2), node('c', -1), node('d', -1), node('f', 0), node('g', 1)];
const edges = [
  { from: 'a', to: 'd' }, { from: 'b', to: 'c' }, { from: 'c', to: 'f' }, { from: 'd', to: 'f' }, { from: 'f', to: 'g' },
];

describe('map layout', () => {
  it('puts one column per level, callers left of the selected symbol', () => {
    const m = layoutMap(nodes, edges);
    expect(m.columns.map((c) => c.label)).toEqual(['2 steps before', 'Calls it', 'Selected', 'It calls']);
    expect(m.pos.a.x).toBeLessThan(m.pos.c.x);
    expect(m.pos.c.x).toBeLessThan(m.pos.f.x);
    expect(m.pos.f.x).toBeLessThan(m.pos.g.x);
    expect(m.width).toBeGreaterThanOrEqual(m.pos.g.x + NODE_W);
  });

  it('orders a column by the neighbours nearer the selected symbol', () => {
    const m = layoutMap(nodes, edges);
    expect(Math.sign(m.pos.a.y - m.pos.b.y)).toBe(Math.sign(m.pos.d.y - m.pos.c.y));
  });

  it('never overlaps two stations in a column', () => {
    const many = [node('f', 0), ...Array.from({ length: 20 }, (_, i) => node(`n${i}`, 1))];
    const m = layoutMap(many, []);
    const ys = many.slice(1).map((n) => m.pos[n.id].y).sort((x, y) => x - y);
    ys.slice(1).forEach((y, i) => expect(y - ys[i]).toBeGreaterThanOrEqual(56));
    expect(m.height).toBeGreaterThanOrEqual(ys[ys.length - 1] + 48);
  });

  it('draws only edges between adjacent levels and ignores unknown ids', () => {
    const m = layoutMap(nodes, [...edges, { from: 'a', to: 'f' }, { from: 'zz', to: 'f' }]);
    expect(m.edges).toHaveLength(edges.length);
    expect(m.edges.every((e) => e.d.startsWith('M'))).toBe(true);
  });

  it('keeps a column for levels that are only folded', () => {
    const m = layoutMap([node('f', 0)], [], [{ level: -1, hidden: 12 }]);
    expect(m.columns.map((c) => [c.label, c.hidden])).toEqual([['Calls it', 12], ['Selected', 0]]);
  });

  it('folds a tall column and keeps what leads to a drawn node', () => {
    const near = Array.from({ length: 12 }, (_, i) => node(`n${i}`, -1));
    const far = Array.from({ length: 10 }, (_, i) => node(`m${i}`, -2));
    const calls = [...near.map((n) => ({ from: n.id, to: 'f' })), { from: 'm0', to: 'n11' }, { from: 'm9', to: 'n0' }];
    const m = foldTall([node('f', 0), ...near, ...far], calls, [{ level: -1, hidden: 5 }]);
    const at = (k: number) => m.nodes.filter((n) => n.level === k).map((n) => n.id);
    expect(at(-1)).toHaveLength(8);
    expect(at(-2)).toHaveLength(8);
    expect(at(-2)).toContain('m9');
    expect(m.folds).toEqual([{ level: -1, hidden: 5 }, { level: -1, hidden: 4 }, { level: -2, hidden: 2 }]);
    expect(m.hidden).toBe(6);
    expect(foldTall(nodes, edges)).toEqual({ nodes, folds: [], hidden: 0 });
  });

  it('lights the route from a station to the selected symbol', () => {
    const lit = litRoute('a', nodes, edges);
    expect([...lit.nodes].sort()).toEqual(['a', 'd']);
    expect([...lit.edges].sort()).toEqual(['a>d', 'd>f']);
    expect(litRoute('f', nodes, edges).edges.size).toBe(0);
  });

  it('writes the conclusion from the reach', () => {
    expect(mapHeadline('Q', false, { functions: 4, entry_points: 4 })).toBe('Changing Q reaches 4 functions and 4 entry points');
    // A cut map counted only part of the callers: the count is a lower bound.
    expect(mapHeadline('Q', false, { functions: 200, entry_points: 1 }, 0, true)).toBe('Changing Q reaches at least 200 functions and 1 entry point');
    expect(mapHeadline('Q', false, { functions: 0, entry_points: 0 }, 0, true)).toBe('No caller of Q is shown, and the map is cut');
    expect(mapHeadline('Q', false, { functions: 1, entry_points: 0 })).toBe('Changing Q reaches 1 function');
    expect(mapHeadline('Q', false, { functions: 0, entry_points: 0 })).toBe('Nothing calls Q');
    expect(mapHeadline('Q', true, { functions: 0, entry_points: 0 })).toBe('Q is an entry point');
    expect(mapHeadline('Q', false, { functions: 0, entry_points: 0 }, 3)).toBe('No caller of Q was resolved, and 3 call sites are unresolved');
  });
});
