/**
 * Pure graph helpers — no React, no network, no i18n. Everything the panel
 * and the visual view need to reason about a payload lives here so it can be
 * tested as plain functions.
 */
import type { LineageGraph, LineageNode } from '../types';

/** Structure, not impact: never listed as "something that would break". */
export const STRUCTURAL_TYPES = new Set(['field', 'metric', 'table']);

/**
 * Group order for both panel sections. Downstream ("usado por") drops the
 * structural tail entirely; upstream ("depende de") keeps it, because the
 * tables and fields an object reads ARE the answer to that question.
 */
export const IMPACT_ORDER = [
  'widget',
  'dashboard',
  'subscription',
  'alert',
  'outlet',
  'publicLink',
  'embedToken',
  'share',
  'dataset',
  'datasource',
  'table',
  'field',
  'metric',
] as const;

/**
 * Node ids reachable from `rootId` following edges in one direction.
 *
 * The server already bounded the payload, so this is a walk over a small,
 * finite edge list; the `seen` set is what keeps a cyclic payload (a dashboard
 * that somehow feeds itself) from looping.
 */
export function reachable(
  graph: Pick<LineageGraph, 'edges'>,
  rootId: string,
  direction: 'upstream' | 'downstream',
): Set<string> {
  const adjacency = new Map<string, string[]>();
  for (const edge of graph.edges) {
    const [from, to] = direction === 'downstream' ? [edge.from, edge.to] : [edge.to, edge.from];
    const list = adjacency.get(from);
    if (list) list.push(to);
    else adjacency.set(from, [to]);
  }

  const seen = new Set<string>([rootId]);
  const found = new Set<string>();
  const queue = [rootId];

  for (const current of queue) {
    for (const next of adjacency.get(current) ?? []) {
      if (seen.has(next)) continue;
      seen.add(next);
      found.add(next);
      queue.push(next);
    }
  }

  return found;
}

/**
 * Nodes grouped by type in IMPACT_ORDER. Structural types (table, field,
 * metric) are dropped unless asked for — they are what an object DEPENDS on,
 * never something that "breaks". Types the order does not name are appended so
 * a new node type is still visible before anyone gets round to placing it.
 */
export function groupForImpact(
  nodes: LineageNode[],
  { structural = false }: { structural?: boolean } = {},
): { type: string; items: LineageNode[] }[] {
  const buckets = new Map<string, LineageNode[]>();
  for (const node of nodes) {
    if (!structural && STRUCTURAL_TYPES.has(node.type)) continue;
    const bucket = buckets.get(node.type);
    if (bucket) bucket.push(node);
    else buckets.set(node.type, [node]);
  }

  const ordered: { type: string; items: LineageNode[] }[] = [];
  for (const type of IMPACT_ORDER) {
    const items = buckets.get(type);
    if (items) {
      ordered.push({ type, items });
      buckets.delete(type);
    }
  }
  for (const [type, items] of buckets) ordered.push({ type, items });

  return ordered;
}

/** Case-insensitive, accent-tolerant name match for the view's search box. */
export function matches(node: LineageNode, term: string): boolean {
  if (term === '') return true;
  const normalize = (value: string) =>
    value
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .toLowerCase();

  return normalize(node.name).includes(normalize(term));
}
