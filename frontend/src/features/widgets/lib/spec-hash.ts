/**
 * Stable spec hashing for the builder.
 *
 * Two hashes with different jobs:
 * - specHash(value): full stable hash — dirty tracking against savedHash.
 * - querySpecHash(spec): hash of the QUERY-AFFECTING projection only — the
 *   preview queryKey. Display-only edits (most of the style, and type switches WITHIN a
 *   conversion family, e.g. bar → donut) do not change it, so they never
 *   refetch: Tier B (apply-display) handles them client-side. Anything the
 *   server needs to rebuild the block for (SQL, params, limit, map, or a
 *   cross-family type switch that changes the built shape) does change it.
 *
 * stableStringify is key-order independent: {a:1,b:2} and {b:2,a:1} hash
 * identically. Arrays keep their order (order is meaning there).
 */
import {
  isModelSpec,
  isPivotSpec,
  PIVOT_OPTION_DEFAULTS,
  type BlockType,
  type ModelFilterSpec,
  type ModelWidgetSpec,
  type PivotWidgetSpec,
  type SqlWidgetSpec,
  type WidgetParam,
  type WidgetSpec,
  type PivotAxisFieldSpec,
} from '../types';
import { writtenInPivot, writtenOf } from './steps';

/** JSON stringify with recursively sorted object keys; undefined pruned. */
export function stableStringify(value: unknown): string {
  if (value === null || typeof value !== 'object') {
    return JSON.stringify(value) ?? 'null';
  }
  if (Array.isArray(value)) {
    return `[${value.map((v) => stableStringify(v === undefined ? null : v)).join(',')}]`;
  }
  const entries = Object.entries(value as Record<string, unknown>)
    .filter(([, v]) => v !== undefined)
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([k, v]) => `${JSON.stringify(k)}:${stableStringify(v)}`);
  return `{${entries.join(',')}}`;
}

/** FNV-1a 32-bit over the string, as 8-char hex. */
export function hashString(input: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < input.length; i++) {
    hash ^= input.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return (hash >>> 0).toString(16).padStart(8, '0');
}

/** Full stable hash of any serializable value. */
export function specHash(value: unknown): string {
  return hashString(stableStringify(value));
}

/**
 * The server-side build shape of a display type. Types inside the same shape
 * share an identical spec.map contract AND are mutually convertible client
 * side (engine/block matrix), so switching between them is display-only.
 */
export function blockShape(type: BlockType): string {
  switch (type) {
    case 'bar':
    case 'donut':
    case 'pie':
    case 'funnel':
    case 'progress':
    case 'stages':
      return 'label-value';
    case 'line':
    case 'area':
      return 'xy-series';
    default:
      return type;
  }
}

// What affects execution: the defaults become bound values, and the rest is how each one
// compares. label/kind/required are presentation/save-time concerns.
function paramProjection(params: WidgetParam[] | undefined): Array<Record<string, unknown>> {
  return [...(params ?? [])]
    .map(({ name, default: value, type, multiple, column, op, time }) => ({
      name,
      default: value ?? null,
      ...(multiple || column ? { type, multiple, column, op, time } : {}),
    }))
    .sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
}

/**
 * combo series roles decide WHICH WELL each metric lands in, so they change
 * the built block just like the map does — Tier A, even though they ride in
 * display.style (the only channel kind=model has: its spec carries no map).
 * Sorted so key order never moves the hash.
 */
function comboRolesProjection(display: {
  type: BlockType;
  style?: Record<string, unknown>;
}): unknown {
  if (display.type !== 'combo') return null;
  const roles = display.style?.comboRoles;
  if (typeof roles !== 'object' || roles === null) return null;
  return Object.entries(roles as Record<string, unknown>).sort(([a], [b]) =>
    a < b ? -1 : a > b ? 1 : 0,
  );
}

/** What the server reads of the style to build the block. */
const SERVER_STYLE = [
  'format',
  'formats',
  'conditions',
  'goals',
  'zones',
  'mix',
  'trendLine',
  'byYear',
  'axes',
  'percent',
  'order',
  'tooltip',
  'template',
] as const;

/**
 * The style that the server draws with: the colors by rule, the goals, the trend lines and
 * the shares are calculated there, for the studio, the embed and the messages alike. The type
 * goes along, because each one takes other keys.
 */
function serverStyleProjection(display: {
  type?: BlockType;
  style?: Record<string, unknown>;
}): unknown {
  const { type, style = {} } = display;
  if (type !== undefined && SERVER_TYPES.has(type)) return { type, style };
  const used = SERVER_STYLE.filter((key) => style[key] !== undefined);
  return used.length === 0
    ? null
    : { type, ...Object.fromEntries(used.map((key) => [key, style[key]])) };
}

/** Every key of the style of these is read there. */
const SERVER_TYPES = new Set<BlockType>([
  'waterfall',
  'heatmap',
  'calendar',
  'map_br',
  'map_points',
  'radar',
  'treemap',
  'sunburst',
  'sankey',
  'boxplot',
  'gantt',
]);

/** Query-affecting projection of a SQL-kind spec (see module docblock). */
export function querySpecProjection(spec: SqlWidgetSpec): Record<string, unknown> {
  return {
    sql: spec.sql,
    ...(spec.reads ? { reads: spec.reads } : {}),
    params: paramProjection(spec.params),
    limit: spec.limit ?? null,
    map: spec.map ?? {},
    shape: blockShape(spec.display.type),
    comboRoles: comboRolesProjection(spec.display),
    style: serverStyleProjection(spec.display),
  };
}

const filterProjection = (f: ModelFilterSpec) =>
  'segment' in f
    ? { segment: f.segment }
    : { field: f.field, op: f.op, value: f.value ?? null, param: f.param ?? null };

/**
 * Query-affecting projection of a model-kind spec: everything the semantic
 * layer compiles (dimensions+buckets, metrics, filters, orderBy, limit,
 * param defaults) plus the build shape. Of display.style, only the totals of a
 * table enter: the server calculates the ones the rows do not add up to.
 */
export function modelQuerySpecProjection(spec: ModelWidgetSpec): Record<string, unknown> {
  const { query } = spec;
  return {
    goal: spec.goal ?? null,
    dimensions: query.dimensions.map((d) => ({
      field: d.field,
      bucket: d.bucket ?? null,
      step: d.step ?? null,
    })),
    metrics: [...query.metrics],
    filters: query.filters.map(filterProjection),
    orderBy: query.orderBy.map((o) => ({ ref: o.ref, dir: o.dir })),
    limit: query.limit ?? null,
    calculations: query.calculations ?? [],
    written: writtenOf(query) ?? null,
    params: paramProjection(spec.params),
    shape: blockShape(spec.display.type),
    comboRoles: comboRolesProjection(spec.display),
    style: serverStyleProjection(spec.display),
    totals:
      spec.display.type === 'table' && Array.isArray(spec.display.style?.totals)
        ? { of: spec.display.style.totals, by: spec.display.style.groupBy ?? null }
        : null,
  };
}

/**
 * Query-affecting projection of a pivot-kind spec. Pivot v1 is Tier A ONLY:
 * EVERYTHING in the spec re-queries (rows/cols/values/options/filters/param
 * defaults) — options change the server-computed totals, so they are in.
 * Absent options normalize to PIVOT_OPTION_DEFAULTS (same hash as explicit
 * defaults). Nothing is display-only yet; no shape (the block is always
 * a pivot).
 */
export function pivotQuerySpecProjection(spec: PivotWidgetSpec): Record<string, unknown> {
  const { pivot } = spec;
  const axis = (entries: PivotAxisFieldSpec[]) =>
    entries.map((e) => ({ field: e.field, bucket: e.bucket ?? null, step: e.step ?? null }));
  return {
    rows: axis(pivot.rows),
    cols: axis(pivot.cols),
    values: pivot.values.map((v) => ({ metric: v.metric })),
    options: { ...PIVOT_OPTION_DEFAULTS, ...(pivot.options ?? {}) },
    calculations: pivot.calculations ?? [],
    written: writtenInPivot(pivot) ?? null,
    style: serverStyleProjection(spec.display ?? {}),
    filters: (pivot.filters ?? []).map(filterProjection),
    params: paramProjection(spec.params),
  };
}

export function querySpecHash(spec: WidgetSpec): string {
  const projection = isPivotSpec(spec)
    ? pivotQuerySpecProjection(spec)
    : isModelSpec(spec)
      ? modelQuerySpecProjection(spec)
      : querySpecProjection(spec);
  return hashString(stableStringify(projection));
}
