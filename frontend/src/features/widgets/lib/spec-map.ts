/**
 * Two-well model ⇄ spec.map (the per-type mapping BlockBuilder consumes).
 *
 * The builder keeps a single, viz-independent mapping — one dimension column
 * + N metric columns — and derives the backend's per-type map shape from it
 * at spec-build time (labelCol/valueCol, xCol/series, items, …). Editing a
 * saved widget reverses the derivation (mappingFromSpec).
 */
import type { BlockType, SqlWidgetSpec, WellMapping, WidgetMap } from '../types';

/** Derive spec.map for the given display type; undefined → backend auto-map. */
export function deriveMap(type: BlockType, mapping: WellMapping): WidgetMap | undefined {
  const label = mapping.labelCol;
  const values = mapping.valueCols;
  const series = values.map((col) => ({ name: col, col }));

  switch (type) {
    case 'bar':
    case 'donut':
    case 'funnel':
    case 'progress':
    case 'stages':
      if (!label || values.length === 0) return undefined;
      return { labelCol: label, valueCol: values[0] };
    case 'bars':
      if (!label || values.length === 0) return undefined;
      return { labelCol: label, series };
    case 'line':
    case 'area':
      if (!label || values.length === 0) return undefined;
      return { xCol: label, series };
    case 'kpis':
      if (values.length === 0) return undefined;
      return { items: values.map((col) => ({ label: col, col })) };
    case 'gauge':
      if (values.length === 0) return undefined;
      return { valueCol: values[0] };
    case 'list':
      if (!label) return undefined;
      return {
        titleCol: label,
        ...(values.length > 0 ? { rightCol: values[0] } : {}),
      };
    case 'scatter':
      // Two metrics are the axes; a third (when present) weights the bubbles.
      // The dimension names the points and colors them by category.
      if (values.length < 2) return undefined;
      return {
        xCol: values[0],
        yCol: values[1],
        ...(values.length > 2 ? { sizeCol: values[2] } : {}),
        ...(label ? { labelCol: label, colorCol: label } : {}),
      };
    case 'combo':
      // No `role` here: the builder writes roles into display.style.comboRoles
      // so the SAME control works for kind=model, whose spec carries no map at
      // all (the server auto-maps). A hand-written map.series[].role still
      // wins server-side — see BlockBuilder's resolution order.
      if (!label || values.length < 2) return undefined;
      return { labelCol: label, series };
    case 'trend':
      if (!label || values.length === 0) return undefined;
      return { xCol: label, valueCol: values[0] };
    case 'table':
      // Auto: every result column (BlockBuilder fallback).
      return undefined;
  }
}

/** Reverse: hydrate the two-well model from a saved SQL-kind spec. */
export function mappingFromSpec(spec: SqlWidgetSpec): WellMapping {
  const map = spec.map ?? {};
  // scatter puts its x axis in xCol and NAMES points with labelCol, so its
  // dimension is labelCol — checked before the xCol fallback below.
  const scatter = typeof map.yCol === 'string';
  const labelCol = scatter
    ? (map.labelCol ?? null)
    : (map.labelCol ?? map.xCol ?? map.titleCol ?? null);
  let valueCols: string[] = [];
  if (scatter) {
    valueCols = [map.xCol, map.yCol, map.sizeCol].filter(
      (c): c is string => typeof c === 'string' && c !== '',
    );
  } else if (Array.isArray(map.series)) valueCols = map.series.map((s) => s.col).filter(Boolean);
  else if (Array.isArray(map.items)) valueCols = map.items.map((i) => i.col).filter(Boolean);
  else if (typeof map.valueCol === 'string') valueCols = [map.valueCol];
  else if (typeof map.rightCol === 'string') valueCols = [map.rightCol];
  return { labelCol, valueCols };
}

/** Whether the current mapping is enough for the server to build this type. */
export function mappingSatisfies(type: BlockType, mapping: WellMapping): boolean {
  switch (type) {
    case 'table':
      return true;
    case 'kpis':
    case 'gauge':
      return mapping.valueCols.length > 0;
    case 'list':
      return mapping.labelCol !== null;
    case 'scatter':
      // Both axes come from the metric well; the dimension is optional.
      return mapping.valueCols.length >= 2;
    case 'combo':
      return mapping.labelCol !== null && mapping.valueCols.length >= 2;
    default:
      return mapping.labelCol !== null && mapping.valueCols.length > 0;
  }
}
