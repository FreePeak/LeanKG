import type { Knowledge } from '@/api/types';
import { clientName } from './format';

export function knowledgeHeadline(k: Pick<Knowledge, 'sources' | 'harnesses'>): string {
  if (!k.sources.length) return 'No knowledge source is set up yet';
  if (!k.harnesses.length) return 'No data yet: no agent was found';
  const bad = (h: Knowledge['harnesses'][number]) => h.missing + h.differs;
  const ranked = [...k.harnesses].sort((a, b) => bad(a) - bad(b));
  const best = ranked[0], worst = ranked[ranked.length - 1];
  if (!bad(worst)) return 'Every agent has your rules and skills.';
  const first = !bad(best) ? `${clientName(best.name)} has your rules and skills. ` : '';
  const rest = !worst.in_sync && !worst.differs ? 'has none of them yet.' : `has ${[worst.missing && `${worst.missing} missing`, worst.differs && `${worst.differs} to replace`].filter(Boolean).join(' and ')}.`;
  return `${first}${clientName(worst.name)} ${rest}`;
}
