import { useEffect, useState } from 'react';
import type { GraphMap } from '@/api/types';
import { plural } from '@/lib/format';
import { layoutMap, levelLabel, litRoute, NODE_H, NODE_W } from '@/lib/map-layout';

const short = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);
const place = (path: string, line: number) => `${path}:${line}`;

export function TrackMap({ map, onFocus, height }: { map: GraphMap; onFocus: (id: string) => void; height?: number }) {
  const [hover, setHover] = useState<string | null>(null);
  const layout = layoutMap(map.nodes, map.edges, map.folded, height);
  const lit = hover ? litRoute(hover, map.nodes, map.edges) : { nodes: new Set<string>(), edges: new Set<string>() };
  const focus = new Set(map.nodes.filter((n) => n.level === 0).map((n) => n.id));
  return (
    <svg viewBox={`-6 0 ${layout.width + 12} ${layout.height}`} role="group" aria-label="Call map, calls run left to right">
      {layout.columns.map((c) => <text key={c.level} className="col" x={c.x} y="18">{c.label}</text>)}
      {layout.edges.map((e) => <path key={e.key} d={e.d} className={lit.edges.has(e.key) ? 'tk lit' : focus.has(e.from) || focus.has(e.to) ? 'tk near' : 'tk'} />)}
      {map.nodes.map((n) => {
        const p = layout.pos[n.id];
        const x = p.x + (n.entry_point ? 20 : 12);
        const cls = ['st', n.level === 0 && 'focus', n.entry_point && 'entry', lit.nodes.has(n.id) && 'lit'].filter(Boolean).join(' ');
        return (
          <g key={n.id} className={cls} tabIndex={0} role="button"
            onClick={() => onFocus(n.id)} onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onFocus(n.id); } }}
            onPointerEnter={() => setHover(n.id)} onPointerLeave={() => setHover(null)} onFocus={() => setHover(n.id)} onBlur={() => setHover(null)}>
            <rect x={p.x} y={p.y} width={NODE_W} height={NODE_H} rx={n.entry_point ? NODE_H / 2 : 4} />
            <text className="nm" x={x} y={p.y + 21}>{short(n.name, 21)}</text>
            <text className="fl" x={x} y={p.y + 38}>{short(place(n.path.replace(/^internal\//, ''), n.line), 27)}</text>
            <title>{`${n.name}, ${place(n.path, n.line)}${n.entry_point ? ', entry point' : ''}`}</title>
          </g>
        );
      })}
      {map.unresolved ? [...focus].map((id) => {
        const p = layout.pos[id];
        const x = p.x + NODE_W / 2;
        return (
          <g key={id} className="open">
            <path className="tk unsure" d={`M${x} ${p.y + NODE_H}v22`} />
            <text className="col" x={x} y={p.y + NODE_H + 38} textAnchor="middle">{plural(map.unresolved, 'call site')} unresolved</text>
          </g>
        );
      }) : null}
      {layout.columns.filter((c) => c.hidden).map((c) => {
        const last = c.ids.length ? layout.pos[c.ids[c.ids.length - 1]].y + 84 : layout.height / 2;
        return <text key={c.level} className="col" x={c.x + 12} y={last + 20}>{c.hidden} more not drawn</text>;
      })}
    </svg>
  );
}

/** The frame of the map while it is read, with how long that has taken. */
export function MapFrame({ reading }: { reading: string }) {
  const [seconds, setSeconds] = useState(0);
  useEffect(() => {
    const t = setInterval(() => setSeconds((s) => s + 1), 1000);
    return () => clearInterval(t);
  }, []);
  return (
    <div className="mapframe">
      {[levelLabel(-1), levelLabel(0), levelLabel(1)].map((l, i) => <div key={l}><span className="muted">{l}</span><i className={i === 1 ? 'mid' : undefined} /></div>)}
      <p role="status">Reading {reading}{seconds ? `, ${seconds} s so far` : ''}</p>
    </div>
  );
}

/** The same map as a list by level, for narrow screens. */
export function LevelList({ map, href }: { map: GraphMap; href: (id: string) => string }) {
  const levels = [...new Set(map.nodes.map((n) => n.level).concat((map.folded ?? []).map((f) => f.level)))].sort((a, b) => a - b);
  return (
    <div className="levels">
      {levels.map((l) => {
        const hidden = (map.folded ?? []).filter((f) => f.level === l).reduce((a, f) => a + f.hidden, 0);
        return (
          <section key={l}>
            <h3>{levelLabel(l)}</h3>
            <ul>
              {map.nodes.filter((n) => n.level === l).map((n) => (
                <li key={n.id}><a href={href(n.id)}><b>{n.name}</b>{n.entry_point ? ' (entry point)' : ''}<br /><span className="muted">{place(n.path, n.line)}</span></a></li>
              ))}
            </ul>
            {hidden ? <p className="muted">{hidden} more not listed</p> : null}
          </section>
        );
      })}
    </div>
  );
}
