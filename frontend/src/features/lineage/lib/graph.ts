/**
 * Pure graph helpers — no React, no network, no i18n. Everything the panel
 * and the visual view need to reason about a payload lives here so it can be
 * tested as plain functions.
 */
import { LINEAGE_LAYERS, type LineageGraph, type LineageLayer, type LineageNode } from '../types';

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

  while (queue.length > 0) {
    const current = queue.shift() as string;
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

export interface LaidOutNode {
  node: LineageNode;
  x: number;
  y: number;
}

export interface GraphLayout {
  width: number;
  height: number;
  columns: { layer: LineageLayer; x: number; nodes: LaidOutNode[] }[];
  positions: Map<string, LaidOutNode>;
}

export const NODE_WIDTH = 168;
export const NODE_HEIGHT = 34;
const COLUMN_GAP = 96;
const ROW_GAP = 12;
const PADDING = 16;

/**
 * Layered left-to-right layout: one column per layer (source → model →
 * visual → distribution), nodes stacked in the order they arrive.
 *
 * Deliberately NOT a force simulation. A dependency graph read by a human is
 * a flow, and a flow with fixed columns stays readable at 400 nodes, is
 * stable between renders (no jitter on refetch) and costs no animation frame
 * budget — which is also why this view needs no graph library at all.
 */
export function layout(nodes: LineageNode[]): GraphLayout {
  const byLayer = new Map<LineageLayer, LineageNode[]>();
  for (const layer of LINEAGE_LAYERS) byLayer.set(layer, []);
  for (const node of nodes) byLayer.get(node.layer)?.push(node);

  const columns: GraphLayout['columns'] = [];
  const positions = new Map<string, LaidOutNode>();
  let x = PADDING;
  let tallest = 0;

  for (const layer of LINEAGE_LAYERS) {
    const layerNodes = byLayer.get(layer) ?? [];
    if (layerNodes.length === 0) continue;

    const laidOut = layerNodes.map((node, index) => {
      const placed = { node, x, y: PADDING + index * (NODE_HEIGHT + ROW_GAP) };
      positions.set(node.id, placed);
      return placed;
    });

    columns.push({ layer, x, nodes: laidOut });
    tallest = Math.max(tallest, laidOut.length);
    x += NODE_WIDTH + COLUMN_GAP;
  }

  return {
    width: Math.max(x - COLUMN_GAP + PADDING, NODE_WIDTH + PADDING * 2),
    height: Math.max(PADDING * 2 + tallest * (NODE_HEIGHT + ROW_GAP) - ROW_GAP, NODE_HEIGHT + PADDING * 2),
    columns,
    positions,
  };
}

/** Cubic bezier from the right edge of `from` to the left edge of `to`. */
export function edgePath(from: LaidOutNode, to: LaidOutNode): string {
  const x1 = from.x + NODE_WIDTH;
  const y1 = from.y + NODE_HEIGHT / 2;
  const x2 = to.x;
  const y2 = to.y + NODE_HEIGHT / 2;
  const bend = Math.max(24, (x2 - x1) / 2);

  return `M ${x1} ${y1} C ${x1 + bend} ${y1}, ${x2 - bend} ${y2}, ${x2} ${y2}`;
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
