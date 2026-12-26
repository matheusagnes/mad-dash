/**
 * Frontend mirror of the lineage contract:
 *
 *   GET /api/v1/lineage/graph?node=&direction=&depth=
 *   GET /api/v1/lineage/impact?node=
 *   GET /api/v1/lineage/counts?type=
 *   GET /api/v1/lineage/overview
 *   GET /api/v1/lineage/datasets/{ulid}/usage
 *
 * The graph is DERIVED server-side from the stored definitions on every build,
 * so there is nothing to write and no write endpoint at all.
 */

/** Everything the graph can talk about, in dependency order. */
export const LINEAGE_TYPES = [
  'datasource',
  'table',
  'dataset',
  'field',
  'metric',
  'segment',
  'widget',
  'dashboard',
  'subscription',
  'alert',
  'publicLink',
  'embedToken',
  'share',
] as const;
export type LineageType = (typeof LINEAGE_TYPES)[number];

/** The four bands the visual graph draws as columns. */
export const LINEAGE_LAYERS = ['source', 'model', 'visual', 'distribution'] as const;
export type LineageLayer = (typeof LINEAGE_LAYERS)[number];

export interface LineageNode {
  /** `"{type}:{key}"` — the only handle passed back to the API. */
  id: string;
  type: LineageType;
  ulid: string | null;
  name: string;
  layer: LineageLayer;
  /** Studio route this node opens, when it has a screen of its own. */
  href: string | null;
  meta: Record<string, unknown>;
}

/** A node as it appears in an impact list (no layer, no graph position). */
export type LineageRef = Omit<LineageNode, 'layer'>;

export type LineageEdgeKind =
  | 'reads'
  | 'usesField'
  | 'usesMetric'
  | 'usesSegment'
  | 'defines'
  | 'places'
  | 'distributes';

/**
 * `inferred` edges come from the conservative SQL table reader, which
 * under-reports on purpose. The UI always labels them — they are a hint, not
 * a fact.
 */
export type LineageConfidence = 'certain' | 'inferred';

/** Which dashboard document produced a `places` edge. */
export type LineageOrigin = 'draft' | 'published' | null;

export interface LineageEdge {
  from: string;
  to: string;
  kind: LineageEdgeKind;
  confidence: LineageConfidence;
  origin: LineageOrigin;
}

export interface LineageGraph {
  root: LineageRef;
  nodes: LineageNode[];
  edges: LineageEdge[];
  /** The walk stopped at a depth or size cap — say so, never pretend. */
  truncated: boolean;
  depth: number;
  counts: { upstream: number; downstream: number };
}

export interface LineageImpactGroup {
  type: LineageType;
  count: number;
  items: LineageRef[];
  /** More members than `items` lists. */
  truncated: boolean;
}

export interface LineageImpact {
  node: LineageRef;
  total: number;
  groups: LineageImpactGroup[];
  truncated: boolean;
}

export interface LineageOverview {
  nodes: LineageNode[];
  edges: LineageEdge[];
  truncated: boolean;
}

/** field name → widgets using it (same shape for metrics and segments). */
export interface LineageDatasetUsage {
  fields: Record<string, LineageRef[]>;
  metrics: Record<string, LineageRef[]>;
  segments: Record<string, LineageRef[]>;
}

export type LineageCountType = 'dataset' | 'widget' | 'dashboard' | 'datasource';

/** ulid → number of downstream objects the caller can see. */
export type LineageCounts = Record<string, number>;

/** Node id for an object addressed by its ulid. */
export function nodeId(type: LineageType, ulid: string): string {
  return `${type}:${ulid}`;
}
