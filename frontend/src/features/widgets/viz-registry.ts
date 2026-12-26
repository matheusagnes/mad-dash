/**
 * Declarative viz registry — one VizMeta per backend-supported block type
 * (engine/block). Drives the VizTypeSwitcher recommendations and complete gallery, the
 * mapping wells arity and the display-type defaults.
 *
 * Family switching (same `shape`) is Tier B: pure client-side conversion via
 * apply-display, zero network (see lib/spec-hash.ts blockShape()).
 */
import type { LucideIcon } from 'lucide-react';
import {
  Calendar,
  ChartArea,
  ChartBar,
  ChartColumn,
  ChartColumnBig,
  ChartColumnStacked,
  ChartLine,
  ChartNoAxesCombined,
  ChartPie,
  ChartGantt,
  ChartNoAxesGantt,
  ChartScatter,
  Funnel,
  Gauge,
  Hash,
  Grid3x3,
  LayoutDashboard,
  List,
  MapPin,
  MapPinned,
  Radar,
  Shapes,
  SquareSplitVertical,
  Sun,
  Table,
  TrendingUp,
  Waypoints,
} from 'lucide-react';
import { blockShape } from './lib/spec-hash';
import type { BlockType, DisplayStyle, ResultColumn, WellMapping } from './types';

export type VizAccept = { ok: true } | { ok: false; reasonKey: string };

export interface VizMeta {
  id: BlockType;
  icon: LucideIcon;
  labelKey: string;
  /** Conversion family (= server build shape); same family ⇒ Tier B switch. */
  family: string;
  /** Dimension well arity. */
  dims: { min: number; max: number };
  /** Metric well arity; max null = unbounded. */
  metrics: { min: number; max: number | null };
  /** What the dimension must be: a date for a trend, a number for a histogram. */
  dimension?: 'temporal' | 'number';
  /** Its calculations go under the number, and take no place among the metrics. */
  comparisons?: boolean;
  /** Style defaults applied when this type is picked. */
  defaults?: Partial<DisplayStyle>;
  accepts: (mapping: WellMapping, columns?: ResultColumn[]) => VizAccept;
}

function arityAccepts(meta: Pick<VizMeta, 'dims' | 'metrics' | 'dimension' | 'comparisons'>) {
  return (mapping: WellMapping, columns: ResultColumn[] = []): VizAccept => {
    const dimCount = (mapping.labelCol ? 1 : 0) + (mapping.groupCols?.length ?? 0);
    const metricCount =
      mapping.valueCols.length + (meta.comparisons ? 0 : (mapping.calculations?.length ?? 0));
    if (dimCount < meta.dims.min) {
      const need = ['needDimension', 'needTwoDimensions', 'needTask'][meta.dims.min - 1];
      return { ok: false, reasonKey: `builder:viz.reasons.${need}` };
    }
    if (metricCount < meta.metrics.min) {
      // ≥2 is a different sentence from "at least one" — combo/scatter fill
      // two wells from the metric list and cannot do it with one column.
      return {
        ok: false,
        reasonKey:
          meta.metrics.min >= 2
            ? 'builder:viz.reasons.needTwoMetrics'
            : 'builder:viz.reasons.needMetric',
      };
    }
    if (meta.metrics.max !== null && metricCount > meta.metrics.max) {
      return { ok: false, reasonKey: 'builder:viz.reasons.singleMetric' };
    }
    if (meta.dimension !== undefined) {
      // Mirror of engine/widget — the picker must
      // not offer a type the server would reject at save time. Columns are
      // unknown for a not-yet-run SQL query: stay permissive there.
      const dim = columns.find((c) => c.name === mapping.labelCol);
      const temporal = dim?.type === 'date' || dim?.type === 'datetime';
      if (dim && meta.dimension === 'temporal' && !temporal) {
        return { ok: false, reasonKey: 'builder:viz.reasons.needTemporal' };
      }
      if (dim && meta.dimension === 'number' && dim.type !== 'number') {
        return { ok: false, reasonKey: 'builder:viz.reasons.needNumber' };
      }
    }
    return { ok: true };
  };
}

function meta(
  id: BlockType,
  icon: LucideIcon,
  dims: VizMeta['dims'],
  metrics: VizMeta['metrics'],
  defaults?: Partial<DisplayStyle>,
  dimension?: VizMeta['dimension'],
): VizMeta {
  const comparisons = id === 'kpis' || id === 'trend';
  const base = { dims, metrics, dimension, comparisons };
  return {
    id,
    icon,
    labelKey: `builder:viz.${id}`,
    family: blockShape(id),
    dims,
    metrics,
    dimension,
    comparisons,
    defaults,
    accepts: arityAccepts(base),
  };
}

/** Display order in the switcher. */
export const VIZ_REGISTRY: readonly VizMeta[] = [
  meta('table', Table, { min: 0, max: 1 }, { min: 0, max: null }),
  meta('kpis', Hash, { min: 0, max: 0 }, { min: 1, max: null }),
  meta('bar', ChartColumn, { min: 1, max: 1 }, { min: 1, max: 1 }),
  meta('bars', ChartColumnStacked, { min: 1, max: 2 }, { min: 1, max: null }),
  meta('line', ChartLine, { min: 1, max: 2 }, { min: 1, max: null }),
  meta('area', ChartArea, { min: 1, max: 2 }, { min: 1, max: null }),
  meta('donut', ChartPie, { min: 1, max: 1 }, { min: 1, max: 1 }),
  meta('gauge', Gauge, { min: 0, max: 0 }, { min: 1, max: 1 }, { max: 100 }),
  meta('funnel', Funnel, { min: 1, max: 1 }, { min: 1, max: 1 }),
  // A DESIGNED ladder of named steps with the movement between them called
  // out. Same family as bar/funnel, so switching in and out is Tier B; the
  // 'ratio' default makes a freshly picked stages block read correctly at
  // once (an annotation-less staircase looks broken).
  meta(
    'stages',
    ChartNoAxesGantt,
    { min: 1, max: 1 },
    { min: 1, max: 1 },
    {
      annotate: 'ratio',
      widthMode: 'ladder',
    },
  ),
  meta('list', List, { min: 1, max: 1 }, { min: 0, max: 1 }),
  meta('progress', ChartBar, { min: 1, max: 1 }, { min: 1, max: 1 }),
  // x and y both come out of the metric well; the dimension names the points.
  meta('scatter', ChartScatter, { min: 0, max: 1 }, { min: 2, max: 3 }),
  // One metric becomes the bars, the rest overlay as lines.
  meta('combo', ChartNoAxesCombined, { min: 1, max: 1 }, { min: 2, max: null }),
  // A period-over-period delta only means something over a temporal axis.
  meta('trend', TrendingUp, { min: 1, max: 1 }, { min: 1, max: 1 }, undefined, 'temporal'),
  // Counts how many there are in each range of a number, also in the empty ones.
  meta('histogram', ChartColumnBig, { min: 1, max: 1 }, { min: 1, max: 1 }, undefined, 'number'),
  meta('pie', ChartPie, { min: 1, max: 1 }, { min: 1, max: 1 }),
  meta('waterfall', SquareSplitVertical, { min: 1, max: 1 }, { min: 1, max: 1 }),
  meta('heatmap', Grid3x3, { min: 2, max: 2 }, { min: 1, max: 1 }),
  meta('calendar', Calendar, { min: 1, max: 1 }, { min: 1, max: 1 }, undefined, 'temporal'),
  meta('map_br', MapPinned, { min: 1, max: 1 }, { min: 1, max: 1 }),
  // By a latitude and a longitude, or by a postal code, and the name of each point.
  meta('map_points', MapPin, { min: 1, max: 4 }, { min: 0, max: 1 }),
  meta('radar', Radar, { min: 1, max: 2 }, { min: 1, max: null }),
  meta('treemap', LayoutDashboard, { min: 1, max: 4 }, { min: 1, max: 1 }),
  meta('sunburst', Sun, { min: 1, max: 4 }, { min: 1, max: 1 }),
  meta('sankey', Waypoints, { min: 2, max: 2 }, { min: 1, max: 1 }),
  meta('boxplot', Shapes, { min: 1, max: 4 }, { min: 1, max: 1 }),
  // A name and two dates; the numbers have no place in it.
  meta('gantt', ChartGantt, { min: 3, max: 4 }, { min: 0, max: null }),
];

export function vizMeta(id: BlockType): VizMeta {
  const found = VIZ_REGISTRY.find((v) => v.id === id);
  if (!found) throw new Error(`Unknown viz type "${id}"`);
  return found;
}
