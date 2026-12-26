// Drill-down contract helpers (no deps, no DOM).
//
// Mirrors the server side (engine/dashboard):
//   meta.drill = {mode, emit: [{as}], autoBind, href?, params?, urlTemplate?, newTab?}
// and the block-level drill keys attached by engine/block:
//   per-item `k` (bar/donut/funnel), block-level `k[]` (bars/line/area/table),
//   `kRowKeys`/`kColKeys` (pivot — header tuples already carry the values).
//
// Security (v1, mirrored from the server): a click may only apply values to
// EXISTING dashboard filter keys — resolveDrill filters the emitted keys
// against the surrounding dashboard's filter definitions, and the server only
// ever reads declared params anyway.

import type { Block, DrillKeyRecord, PivotBlock, TableBlock } from './types';

export const DRILL_MODES = ['filter', 'dashboard', 'url', 'none'] as const;
export type DrillMode = (typeof DRILL_MODES)[number];

export interface DrillMeta {
  mode: DrillMode;
  emit: Array<{ as: string }>;
  autoBind: boolean;
  /** mode=dashboard: '/dashboards/<ulid>' (server-validated target). */
  href?: string;
  /** mode=dashboard: target filter key → '{{as}}' token or literal. */
  params?: Record<string, string>;
  /** mode=url: http(s) template with {{as}} placeholders. */
  urlTemplate?: string;
  newTab?: boolean;
  /** What a click on one column of a table does in place of it, by its key. */
  columns?: Record<string, DrillMeta>;
}

/** The clicked data point's drill values, stringified (filter values are strings). */
export type DrillHit = Record<string, string>;

export type DrillAction =
  | { kind: 'filter'; entries: Array<[key: string, value: string]> }
  | { kind: 'navigate'; href: string; newTab: boolean };

function isObj(x: unknown): x is Record<string, unknown> {
  return typeof x === 'object' && x !== null && !Array.isArray(x);
}

/** Narrow a render response's `meta.drill` (untyped index signature) into a DrillMeta. */
export function drillMetaOf(meta: Record<string, unknown> | undefined | null): DrillMeta | null {
  return meta ? drillOf(meta.drill) : null;
}

function drillOf(raw: unknown): DrillMeta | null {
  if (!isObj(raw)) return null;
  const mode = DRILL_MODES.find((one) => one === raw.mode);
  if (!mode) return null;
  const columns: Record<string, DrillMeta> = {};
  for (const [key, column] of Object.entries(isObj(raw.columns) ? raw.columns : {})) {
    const drill = drillOf(column);
    if (drill) columns[key] = drill;
  }
  const hasColumns = Object.keys(columns).length > 0;
  const emit = Array.isArray(raw.emit)
    ? raw.emit
        .map((e) => (isObj(e) && typeof e.as === 'string' ? { as: e.as } : null))
        .filter((e): e is { as: string } => e !== null)
    : [];
  if (!emit.length && !hasColumns) return null;

  const drill: DrillMeta = { mode, emit, autoBind: raw.autoBind === true };
  if (typeof raw.href === 'string') drill.href = raw.href;
  if (isObj(raw.params)) {
    const params: Record<string, string> = {};
    for (const [key, value] of Object.entries(raw.params)) {
      if (typeof value === 'string') params[key] = value;
    }
    drill.params = params;
  }
  if (typeof raw.urlTemplate === 'string') drill.urlTemplate = raw.urlTemplate;
  if (raw.newTab === true) drill.newTab = true;
  if (hasColumns) drill.columns = columns;
  return drill;
}

/** External scopes offer actions only when a permitted filter can receive them. */
export function filterDrillForKeys(
  drill: DrillMeta | null,
  filterKeys: string[],
): DrillMeta | null {
  if (!drill) return null;
  const isOpen = ({ mode, emit }: DrillMeta) =>
    mode === 'filter' && emit.some(({ as }) => filterKeys.includes(as));
  if (!drill.columns) return isOpen(drill) ? drill : null;
  const columns = Object.entries(drill.columns).filter(([, column]) => isOpen(column));
  if (!isOpen(drill) && columns.length === 0) return null;
  return {
    ...(isOpen(drill) ? drill : { mode: 'none', emit: [], autoBind: false }),
    columns: columns.length > 0 ? Object.fromEntries(columns) : undefined,
  };
}

function toHit(k: DrillKeyRecord | undefined): DrillHit | null {
  if (!k) return null;
  const hit: DrillHit = {};
  for (const [key, value] of Object.entries(k)) {
    // The others say which point it is (see shared/points).
    if (value !== null && !key.startsWith('@') && key !== '#') hit[key] = String(value);
  }
  return Object.keys(hit).length ? hit : null;
}

/**
 * Drill hit for an ECharts data-point click: `dataIndex` indexes the item, the
 * category or the x position.
 */
export function chartHit(
  block: Block,
  { dataIndex, data }: { dataIndex: number; data?: unknown },
): DrillHit | null {
  switch (block.type) {
    case 'bar':
    case 'donut':
    case 'pie':
    case 'map_br':
      return toHit(block.data[dataIndex]?.k);
    case 'map_points':
      return toHit(block.pins[dataIndex]?.k);
    case 'funnel':
    case 'waterfall':
      return toHit(block.steps[dataIndex]?.k);
    case 'bars':
    case 'line':
    case 'area':
      return toHit(block.k?.[dataIndex]);
    // These have no list of points: each one carries its own keys.
    case 'heatmap':
    case 'calendar':
    case 'boxplot':
    case 'treemap':
    case 'sunburst':
    case 'sankey':
      return isObj(data) && isObj(data.k) ? toHit(data.k as DrillKeyRecord) : null;
    case 'gantt':
      return toHit(block.tasks[dataIndex]?.k);
    default:
      return null;
  }
}

/** Drill hit for a table row click (block-level k aligned with rows). */
export function tableRowHit(block: TableBlock, rowIndex: number): DrillHit | null {
  return toHit(block.k?.[rowIndex]);
}

/** The sentinel of engine/block for a NULL dimension value inside header tuples. */
const PIVOT_NULL = '∅';

/**
 * Drill hit for a pivot cell click: pair each path entry (the stringified raw
 * value) with the axis' drill key name at that depth. Subtotal cells carry a
 * PREFIX rowPath — only the covered depths emit.
 */
export function pivotHit(
  block: PivotBlock,
  info: { rowPath: string[]; colPath: string[] },
): DrillHit | null {
  const hit: DrillHit = {};
  const take = (path: string[], names: Array<string | null> | undefined) => {
    if (!names) return;
    path.forEach((value, depth) => {
      const name = names[depth];
      if (name != null && value !== PIVOT_NULL) hit[name] = value;
    });
  };
  take(info.rowPath, block.kRowKeys);
  take(info.colPath, block.kColKeys);
  return Object.keys(hit).length ? hit : null;
}

const TOKEN = /\{\{([A-Za-z_][A-Za-z0-9_]*)\}\}/g;

/** Replace every {{as}} token; returns null when a referenced key is missing. */
function substitute(template: string, hit: DrillHit, encode: boolean): string | null {
  let complete = true;
  const out = template.replace(TOKEN, (_, name: string) => {
    const value = hit[name];
    if (value === undefined) {
      complete = false;
      return '';
    }
    return encode ? encodeURIComponent(value) : value;
  });
  return complete ? out : null;
}

/**
 * Turn a click into the action to perform, or null when nothing applies.
 *
 * @param filterKeys the surrounding dashboard's filter keys — mode=filter only
 *                   ever touches these (v1 security rule).
 */
export function resolveDrill(
  drill: DrillMeta,
  hit: DrillHit,
  filterKeys: string[],
): DrillAction | null {
  if (drill.mode === 'filter') {
    const entries = drill.emit
      .map((e) => e.as)
      .filter((as) => filterKeys.includes(as) && hit[as] !== undefined)
      .map((as): [string, string] => [as, hit[as]]);
    return entries.length ? { kind: 'filter', entries } : null;
  }

  if (drill.mode === 'dashboard') {
    if (!drill.href) return null;
    const params: Record<string, string> = {};
    for (const [key, template] of Object.entries(drill.params ?? {})) {
      const value = substitute(template, hit, false);
      if (value !== null) params[key] = value; // an unresolvable template drops its param
    }
    const query = Object.keys(params).length
      ? `?filters=${encodeURIComponent(JSON.stringify(params))}`
      : '';
    return { kind: 'navigate', href: `${drill.href}${query}`, newTab: false };
  }

  // mode === 'url'
  if (!drill.urlTemplate || !/^https?:\/\//i.test(drill.urlTemplate)) return null;
  const href = substitute(drill.urlTemplate, hit, true);
  return href === null ? null : { kind: 'navigate', href, newTab: drill.newTab === true };
}

/**
 * Parse the `?filters=` landing payload a dashboard-mode drill produced
 * (JSON object of filter key → value). Unknown shapes yield {}.
 */
export function parseDrillLanding(raw: string | null): Record<string, string> {
  if (!raw) return {};
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isObj(parsed)) return {};
    const out: Record<string, string> = {};
    for (const [key, value] of Object.entries(parsed)) {
      if (typeof value === 'string') out[key] = value;
    }
    return out;
  } catch {
    return {};
  }
}
