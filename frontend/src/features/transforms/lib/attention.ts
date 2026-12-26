import type { InspectedJoin, Inspection } from '../types';

/** What somebody has to look at first, in the order of the page. */
export type Attention =
  | { kind: 'changed' | 'unread' }
  | { kind: 'repeats'; join: InspectedJoin; many: number; most: number; after: number }
  | { kind: 'noPairs'; join: InspectedJoin }
  | { kind: 'allEmpty'; column: string }
  | { kind: 'newer'; table: string };

export function attentionOf(seen: Inspection): Attention[] {
  const all: Attention[] = [];
  if (seen.query !== 'read') all.push({ kind: seen.query });
  for (const join of seen.joins) {
    if (!join.found) continue;
    const { left, right, after } = join.found;
    if (left.many > 0) all.push({ kind: 'repeats', join, many: left.many, most: left.most, after });
    if (left.rows > 0 && right.rows > 0 && left.matched === 0) all.push({ kind: 'noPairs', join });
  }
  for (const { name, rows, emptyPercent } of seen.columns) {
    if (rows > 0 && emptyPercent === 100) all.push({ kind: 'allEmpty', column: name });
  }
  for (const { label, newer } of seen.from) if (newer) all.push({ kind: 'newer', table: label });
  return all;
}

/** Whether the rows of a side that found no pair are in the result, without the other side. */
export const staysWithout = (kind: InspectedJoin['kind'], side: 'left' | 'right') =>
  kind === 'full' || kind === side;
