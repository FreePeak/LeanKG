// The line code, the same everywhere: how far an answer can be trusted is told by the line.
// Full answer: solid. Incomplete: dashed. Failed: broken, with a cross. Not checked: dotted and light.
import { VERDICTS, verdictKind, verdictLabel } from '@/lib/verdict';

export function LinePath({ kind, x, y, w }: { kind: string; x: number; y: number; w: number }) {
  const k = verdictKind(kind);
  if (k !== 'none') return <path className={`ln ${k}`} d={`M${x} ${y}H${x + w}`} />;
  const mid = x + w / 2;
  const gap = Math.min(5, w / 3);
  return <path className="ln none" d={`M${x} ${y}H${mid - gap}M${mid + gap} ${y}H${x + w}M${mid - 3} ${y - 3}l6 6M${mid + 3} ${y - 3}l-6 6`} />;
}

export function Stroke({ kind, label }: { kind: string; label?: boolean }) {
  return (
    <svg className="stroke" viewBox="0 0 24 10" width="24" height="10" role={label ? 'img' : undefined} aria-label={label ? verdictLabel(kind) : undefined} aria-hidden={label ? undefined : true}>
      <LinePath kind={kind} x={1} y={5} w={22} />
    </svg>
  );
}

export function Legend() {
  return (
    <ul className="legend">
      {VERDICTS.map((v) => <li key={v}><Stroke kind={v} />{verdictLabel(v)}</li>)}
    </ul>
  );
}
