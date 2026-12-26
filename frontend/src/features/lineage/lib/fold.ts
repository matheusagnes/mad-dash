/**
 * What is on the map of the lineage. Two thousand objects cannot be read at once, so the
 * parts of an object are inside of it until somebody opens it: fields and metrics in their
 * model, tables in their connection, analyses in their dashboards, and what is sent or
 * shared in the dashboard or the analysis that it is of.
 */
import type { LineageEdge, LineageLayer, LineageNode } from '../types';
import { LINEAGE_LAYERS } from '../types';
import { matches, reachable } from './graph';

/** The analyses that are in no dashboard, as one more object to open. */
export const LOOSE = 'loose:widgets';

export interface Row {
  id: string;
  /** Null for the group of the loose analyses. */
  node: LineageNode | null;
  layer: LineageLayer;
  /** How deep it is inside of others. */
  depth: number;
  /** How many objects are right inside of it. */
  size: number;
  isOpen: boolean;
}

export interface Lineage {
  nodes: Map<string, LineageNode>;
  edges: LineageEdge[];
  parents: Map<string, string[]>;
  children: Map<string, string[]>;
  layers: Map<string, LineageLayer>;
}

const INSIDE = new Set<LineageEdge['kind']>(['defines', 'places', 'distributes']);

/** Reads which object is inside of which, once for each answer of the server. */
export function nest(nodes: LineageNode[], edges: LineageEdge[]): Lineage {
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const parents = new Map<string, string[]>();
  const children = new Map<string, string[]>();
  const put = (child: string, parent: string) => {
    const known = parents.get(child);
    if (known?.includes(parent)) return; // of the draft and of the published one
    if (known) known.push(parent);
    else parents.set(child, [parent]);
    const siblings = children.get(parent);
    if (siblings) siblings.push(child);
    else children.set(parent, [child]);
  };
  for (const edge of edges) {
    if (!INSIDE.has(edge.kind) || !byId.has(edge.from) || !byId.has(edge.to)) continue;
    // A dashboard comes after its analyses, and everything else after what it is inside of.
    if (edge.kind === 'places') put(edge.from, edge.to);
    else put(edge.to, edge.from);
  }
  for (const node of nodes) {
    if (node.type === 'widget' && !parents.has(node.id)) put(node.id, LOOSE);
  }
  const layers = new Map(nodes.map((node) => [node.id, node.layer]));
  layers.set(LOOSE, 'visual');

  return { nodes: byId, edges, parents, children, layers };
}

/** What has to be open for an object to be seen: what it is inside of, all the way up. */
export function around(lineage: Lineage, id: string): string[] {
  const found: string[] = [];
  let next = lineage.parents.get(id)?.[0];
  while (next !== undefined && !found.includes(next)) {
    found.push(next);
    next = lineage.parents.get(next)?.[0];
  }
  return found;
}

/** The chosen object with everything before and after it. */
export function pathOf(lineage: Lineage, id: string): Set<string> {
  return new Set([
    id,
    ...reachable(lineage, id, 'upstream'),
    ...reachable(lineage, id, 'downstream'),
  ]);
}

export interface Seen {
  columns: { layer: LineageLayer; rows: Row[] }[];
  /** Lines between what is seen, each one once. */
  lines: { from: string; to: string; inferred: boolean; onPath: boolean }[];
  /** What is on the path of the chosen object, or null when none is chosen. */
  lit: Set<string> | null;
}

export function seen(
  lineage: Lineage,
  { open, term = '', chosen = null }: { open: Set<string>; term?: string; chosen?: string | null },
): Seen {
  const { nodes, parents, children, layers } = lineage;

  // A search shows what it finds, wherever it is.
  let found: Set<string> | null = null;
  let isOpen = (id: string) => open.has(id);
  if (term !== '') {
    found = new Set();
    const holders = new Set<string>();
    for (const node of nodes.values()) {
      if (!matches(node, term)) continue;
      found.add(node.id);
      for (const id of around(lineage, node.id)) holders.add(id);
    }
    for (const id of holders) found.add(id);
    isOpen = (id) => holders.has(id);
  }

  const visible = new Set<string>();
  const columns = new Map<LineageLayer, Row[]>(LINEAGE_LAYERS.map((layer) => [layer, []]));
  const show = (id: string, depth: number) => {
    if (visible.has(id) || (found && !found.has(id))) return;
    visible.add(id);
    const layer = layers.get(id) ?? 'model';
    const inside = children.get(id) ?? [];
    columns.get(layer)!.push({
      id,
      node: nodes.get(id) ?? null,
      layer,
      depth,
      size: inside.length,
      isOpen: isOpen(id),
    });
    if (isOpen(id)) {
      for (const child of inside) show(child, layers.get(child) === layer ? depth + 1 : 0);
    }
  };
  for (const id of nodes.keys()) if (!parents.has(id)) show(id, 0);
  if (children.has(LOOSE)) show(LOOSE, 0);

  // Whoever stands for an object that is not seen: what it is inside of.
  const standing = new Map<string, string[]>();
  const standIns = (id: string, trail: string[] = []): string[] => {
    if (visible.has(id)) return [id];
    const known = standing.get(id);
    if (known) return known;
    const all = new Set<string>();
    for (const parent of parents.get(id) ?? []) {
      if (!trail.includes(parent)) for (const one of standIns(parent, [...trail, id])) all.add(one);
    }
    const result = [...all];
    standing.set(id, result);
    return result;
  };

  const path = chosen !== null && nodes.has(chosen) ? pathOf(lineage, chosen) : null;
  const lines = new Map<string, Seen['lines'][number]>();
  for (const edge of lineage.edges) {
    const onPath = path !== null && path.has(edge.from) && path.has(edge.to);
    for (const from of standIns(edge.from)) {
      for (const to of standIns(edge.to)) {
        // In one column the place already tells it, but not of a table that is a copy of another.
        const isBeside = layers.get(from) === layers.get(to);
        if (from === to || (isBeside && edge.kind !== 'reads')) continue;
        const inferred = edge.confidence === 'inferred';
        const lights =
          onPath && (path.has(from) || from === LOOSE) && (path.has(to) || to === LOOSE);
        const line = lines.get(`${from}>${to}`);
        if (line) {
          line.inferred &&= inferred;
          line.onPath ||= lights;
        } else lines.set(`${from}>${to}`, { from, to, inferred, onPath: lights });
      }
    }
  }

  let lit: Set<string> | null = null;
  if (path) {
    lit = new Set([...visible].filter((id) => path.has(id)));
    if ((children.get(LOOSE) ?? []).some((id) => path.has(id))) lit.add(LOOSE);
  }
  return {
    columns: LINEAGE_LAYERS.map((layer) => ({ layer, rows: columns.get(layer)! })).filter(
      ({ rows }) => rows.length > 0,
    ),
    lines: [...lines.values()],
    lit,
  };
}

/**
 * The columns with the objects near what they come from, for fewer lines to cross. What is
 * inside of an object goes with it.
 */
export function tidy({ columns, lines }: Seen): Seen['columns'] {
  const at = new Map<string, number>();
  const before = new Map<string, string[]>();
  for (const { from, to } of lines) {
    const known = before.get(to);
    if (known) known.push(from);
    else before.set(to, [from]);
  }

  return columns.map(({ layer, rows }, column) => {
    const blocks: Row[][] = [];
    for (const row of rows) {
      if (row.depth === 0) blocks.push([row]);
      else blocks.at(-1)!.push(row);
    }
    if (column > 0) {
      const middle = (block: Row[]) => {
        const places = block.flatMap((row) =>
          (before.get(row.id) ?? []).flatMap((id) => at.get(id) ?? []),
        );
        return places.length ? places.reduce((a, b) => a + b, 0) / places.length : Infinity;
      };
      const middles = new Map(blocks.map((block) => [block, middle(block)]));
      blocks.sort((a, b) => {
        const [x, y] = [middles.get(a)!, middles.get(b)!];
        return x === y ? 0 : x - y;
      });
    }
    const sorted = blocks.flat();
    sorted.forEach((row, i) => at.set(row.id, i));
    return { layer, rows: sorted };
  });
}
