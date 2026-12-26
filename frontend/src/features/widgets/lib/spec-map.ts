/**
 * Two-well model ⇄ spec.map (the per-type mapping engine/block consumes).
 *
 * The builder keeps a single, viz-independent mapping — the dimension columns
 * + N metric columns — and derives the backend's per-type map shape from it
 * at spec-build time (labelCol/valueCol, xCol/series, items, …). Editing a
 * saved widget reverses the derivation (mappingFromSpec).
 */
import type { BlockType, DisplayStyle, SqlWidgetSpec, WellMapping, WidgetMap } from '../types';

/** The mapping without the columns that are only a goal of the others. */
export function drawnMapping(mapping: WellMapping, style: DisplayStyle): WellMapping {
  const goals = new Set((style.goals ?? []).map((goal) => goal.col));
  if (goals.size === 0) return mapping;
  const isDrawn = (col: string) => !goals.has(col);
  return {
    ...mapping,
    valueCols: mapping.valueCols.filter(isDrawn),
    calculations: mapping.calculations?.filter(isDrawn),
  };
}

/** Every dimension of a mapping, in order. */
export function groupsOf(mapping: WellMapping): string[] {
  return mapping.labelCol ? [mapping.labelCol, ...(mapping.groupCols ?? [])] : [];
}

/** What people call the columns whose names are not for reading. */
export function labelsOf(map: WidgetMap | undefined): Record<string, string> {
  return Object.fromEntries((map?.columns ?? []).map(({ key, label }) => [key, label]));
}

/** Derive spec.map for the given display type; undefined → backend auto-map. */
export function deriveMap(
  type: BlockType,
  mapping: WellMapping,
  labels: Record<string, string> = {},
): WidgetMap | undefined {
  const map = mapOf(type, mapping, labels);
  const columns = Object.entries(labels).map(([key, label]) => ({ key, label }));
  return columns.length > 0 ? { ...map, columns } : map;
}

function mapOf(
  type: BlockType,
  mapping: WellMapping,
  labels: Record<string, string>,
): WidgetMap | undefined {
  const label = mapping.labelCol;
  const values = mapping.valueCols;
  const groups = groupsOf(mapping);
  const series = values.map((col) => ({ name: labels[col] ?? col, col }));
  const split = groups[1] ? { splitCol: groups[1] } : {};

  switch (type) {
    case 'bar':
    case 'donut':
    case 'pie':
    case 'funnel':
    case 'progress':
    case 'stages':
    case 'waterfall':
    case 'map_br':
    case 'boxplot':
      if (!label || values.length === 0) return undefined;
      return { labelCol: label, valueCol: values[0] };
    case 'bars':
    case 'radar':
      if (!label || values.length === 0) return undefined;
      return { labelCol: label, ...split, series };
    case 'line':
    case 'area':
      if (!label || values.length === 0) return undefined;
      return { xCol: label, ...split, series };
    case 'kpis':
      if (values.length === 0) return undefined;
      return { items: values.map((col) => ({ label: labels[col] ?? col, col })) };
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
      // wins server-side — see the order of engine/block.
      if (!label || values.length < 2) return undefined;
      return { labelCol: label, series };
    case 'trend':
    case 'calendar':
      if (!label || values.length === 0) return undefined;
      return { xCol: label, valueCol: values[0] };
    case 'heatmap':
      if (groups.length < 2 || values.length === 0) return undefined;
      return { xCol: groups[0], yCol: groups[1], valueCol: values[0] };
    case 'sankey':
      if (groups.length < 2 || values.length === 0) return undefined;
      return { labelCol: groups[0], toCol: groups[1], valueCol: values[0] };
    case 'treemap':
    case 'sunburst':
      if (groups.length === 0 || values.length === 0) return undefined;
      return { levels: groups, valueCol: values[0] };
    // Auto: every column of the answer for a table, for a gantt the name and the dates by their
    // types, and for points the names of the columns.
    case 'gantt':
    case 'map_points':
    case 'table':
      return undefined;
  }
}

/** Reverse: hydrate the two-well model from a saved SQL-kind spec. */
export function mappingFromSpec(spec: SqlWidgetSpec): WellMapping {
  const map = spec.map ?? {};
  const groups = [
    ...(map.levels ?? []),
    ...(spec.display.type === 'heatmap' ? [map.xCol, map.yCol] : []),
    ...(map.toCol ? [map.labelCol, map.toCol] : []),
    ...(map.startCol ? [map.labelCol, map.startCol, map.endCol, map.colorCol] : []),
  ].filter((col): col is string => typeof col === 'string' && col !== '');
  if (groups.length > 0) {
    return {
      labelCol: groups[0] ?? null,
      groupCols: groups.slice(1),
      valueCols: map.valueCol ? [map.valueCol] : [],
    };
  }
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
  return { labelCol, ...(map.splitCol ? { groupCols: [map.splitCol] } : {}), valueCols };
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
    case 'heatmap':
    case 'sankey':
      return groupsOf(mapping).length >= 2 && mapping.valueCols.length > 0;
    case 'gantt':
      return groupsOf(mapping).length >= 3;
    case 'scatter':
      // Both axes come from the metric well; the dimension is optional.
      return mapping.valueCols.length >= 2;
    case 'combo':
      return mapping.labelCol !== null && mapping.valueCols.length >= 2;
    default:
      return mapping.labelCol !== null && mapping.valueCols.length > 0;
  }
}
