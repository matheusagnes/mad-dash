import { categoryColor } from '../category-color';
// Block → ECharts option translator. The block CONTRACT does not change —
// what the backend emits (validated by validate.ts) comes in here and leaves
// as a BI-grade option: rich tooltip, legends, truncated axes without soup,
// dualAxis, visualMap. map_br stays out (own tile grid, no geojson — not
// ported in mad-dash v1).

import type {
  AreaBlock,
  BarBlock,
  BarsBlock,
  Block,
  ComboBlock,
  DonutBlock,
  FunnelBlock,
  BlockFormat,
  GaugeBlock,
  HeatmapBlock,
  ScatterBlock,
  LineBlock,
} from '../types';
import { gaps } from '../gaps';
import { markerLabel, overflowLabel, type EventMarker } from '../annotations';
import { baseOption, fmtBR, resolveColor, resolveTheme, type ResolvedTheme } from './theme';

export type EChartableBlock =
  | BarBlock
  | BarsBlock
  | LineBlock
  | AreaBlock
  | DonutBlock
  | GaugeBlock
  | FunnelBlock
  | ScatterBlock
  | HeatmapBlock
  | ComboBlock;

export const ECHARTABLE = new Set([
  'bar', 'bars', 'line', 'area', 'donut', 'gauge', 'funnel', 'scatter', 'heatmap', 'combo',
]);

/** Suggested height per type (the dashboard card stretches via ResizeObserver). */
export function heightFor(type: string): number {
  switch (type) {
    case 'donut': return 240;
    case 'gauge': return 220;
    case 'heatmap': return 260;
    default: return 260;
  }
}

const axisBase = (t: ResolvedTheme) => ({
  axisLine: { show: false },
  axisTick: { show: false },
  axisLabel: { color: t.muted, fontSize: 11, hideOverlap: true },
  splitLine: { lineStyle: { color: t.grid } },
});

const gridBase = { left: 8, right: 12, top: 30, bottom: 4, containLabel: true };

const catAxis = (t: ResolvedTheme, labels: string[], horizontal = false) => ({
  type: 'category' as const,
  data: labels,
  ...axisBase(t),
  splitLine: { show: false },
  axisLabel: {
    color: t.muted,
    fontSize: 11,
    hideOverlap: true,
    interval: horizontal ? 0 : 'auto',
    width: 96,
    overflow: 'truncate' as const,
  },
});

const valAxis = (t: ResolvedTheme, format?: BlockFormat) => ({
  type: 'value' as const,
  ...axisBase(t),
  axisLabel: { color: t.muted, fontSize: 10.5, formatter: (v: number) => fmtBR(v, format) },
});

const legendBase = (t: ResolvedTheme) => ({
  top: 0,
  left: 0,
  itemWidth: 10,
  itemHeight: 10,
  icon: 'roundRect',
  textStyle: { color: t.ink2, fontSize: 11.5 },
});

/**
 * Tooltip/label value formatter. A `format` descriptor renders the value
 * itself (currency symbol, percent, decimals); `unit` remains the free-text
 * suffix it always was, and is suppressed for currencies so "R$ 12 USD"
 * cannot happen.
 */
const money = (unit?: string, format?: BlockFormat) => (v: number) => {
  const text = fmtBR(v, format);
  return unit && format?.kind !== 'currency' ? `${text} ${unit}` : text;
};

/** The one descriptor a multi-series chart can put on a shared value axis:
 *  only when every series agrees, otherwise the axis stays neutral. */
function sharedFormat(series: Array<{ format?: BlockFormat }>): BlockFormat | undefined {
  const first = series[0]?.format;
  if (!first) return undefined;
  const same = series.every(
    (s) =>
      s.format?.kind === first.kind &&
      s.format?.currency === first.currency &&
      s.format?.decimals === first.decimals,
  );
  return same ? first : undefined;
}

/** Data item of one event markLine; `mi` routes a click back to the marker. */
interface MarkLineItem {
  xAxis: string | number;
  /** Index into the marker list the caller passed in. */
  mi: number;
  lineStyle: Record<string, unknown>;
  label: Record<string, unknown>;
}

/**
 * Event markers → an ECharts `markLine` on the first series.
 *
 * markLine (rather than a DOM overlay) because it lives in the chart's own
 * coordinate system: it survives a resize, a legend toggle and a dataZoom
 * without a single line of pixel math, and it is included in the SVG the PNG
 * export rasterizes — a marker that vanished from the export would make the
 * export a different chart from the one on screen.
 *
 * The line is anchored by the axis LABEL rather than the index: on a category
 * axis a number is ambiguous (ECharts would happily read it as a category
 * named "3"), while the labels here are dates.
 */
function eventMarkLine(
  markers: EventMarker[],
  labels: string[],
  t: ResolvedTheme,
): Record<string, unknown> | undefined {
  if (markers.length === 0) return undefined;

  const data: MarkLineItem[] = markers.map((marker, mi) => {
    const color = resolveColor(marker.color, t.muted);
    return {
      xAxis: labels[marker.x] ?? marker.x,
      mi,
      lineStyle: { color, width: 1.2, type: 'dashed' as const, opacity: 0.9 },
      label: {
        show: true,
        position: 'end' as const,
        distance: 3,
        formatter: markerLabel(marker, overflowLabel),
        color: t.surface,
        backgroundColor: color,
        borderRadius: 3,
        padding: [2, 5],
        fontSize: 10,
        align: 'center' as const,
      },
    };
  });

  return {
    // Clickable: EChart.tsx opens the hover/tap card from these.
    silent: false,
    symbol: ['none', 'none'],
    animation: false,
    emphasis: { lineStyle: { width: 2.4, opacity: 1 } },
    data,
  };
}

/** The category labels of a block whose x-axis events can be anchored to. */
function axisLabelsOf(block: EChartableBlock): string[] {
  switch (block.type) {
    case 'line':
    case 'area':
      return block.xLabels;
    case 'bars':
    case 'combo':
      return block.categories;
    case 'bar':
      return block.data.map((d) => d.label);
    default:
      return [];
  }
}

export function blockToOption(
  block: EChartableBlock,
  /** Collapsed event markers to draw (see shared/blocks/annotations.ts). */
  markers: EventMarker[] = [],
): Record<string, unknown> {
  const t = resolveTheme();
  const base = baseOption(t);
  const col = (c: string | undefined, name: string) => resolveColor(c ?? categoryColor(name), t.palette[0]);
  const markLine = eventMarkLine(markers, axisLabelsOf(block), t);
  // Markers hang their label off the TOP of the rule; without extra headroom
  // the first one would sit on the legend.
  const grid = markLine ? { ...gridBase, top: 30 + 16 } : gridBase;
  /** Attaches the markLine to the FIRST series — one per chart, not per series. */
  const withMarkLine = <T extends Array<Record<string, unknown>>>(series: T): T => {
    if (markLine && series.length > 0) series[0] = { ...series[0], markLine };
    return series;
  };

  switch (block.type) {
    case 'bar': {
      const horizontal = block.horizontal === true;
      const labels = block.data.map((d) => d.label);
      const values = block.data.map((d) => ({
        value: d.value,
        itemStyle: { color: block.histogram ? resolveColor(d.color, t.palette[0]) : col(d.color, d.label), borderRadius: horizontal ? [0, 4, 4, 0] : [4, 4, 0, 0] },
      }));
      return {
        ...base,
        tooltip: { ...(base.tooltip as object), trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: money(block.unit, block.format) },
        grid,
        [horizontal ? 'yAxis' : 'xAxis']: { ...catAxis(t, labels, horizontal), inverse: horizontal },
        [horizontal ? 'xAxis' : 'yAxis']: valAxis(t, block.format),
        series: withMarkLine([{
          type: 'bar',
          data: values,
          ...(block.histogram ? { barCategoryGap: '4%' } : { barMaxWidth: 38 }),
          label: { show: block.data.length <= 14, position: horizontal ? 'right' : 'top', color: t.ink2, fontSize: 10.5, formatter: ({ value }: { value: number }) => fmtBR(value, block.format) },
        }]),
      };
    }

    case 'bars': {
      const horizontal = block.horizontal === true;
      return {
        ...base,
        tooltip: { ...(base.tooltip as object), trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: money(block.unit, sharedFormat(block.series)) },
        legend: legendBase(t),
        grid: { ...grid, top: grid.top + 4 },
        [horizontal ? 'yAxis' : 'xAxis']: { ...catAxis(t, block.categories, horizontal), inverse: horizontal },
        [horizontal ? 'xAxis' : 'yAxis']: valAxis(t, sharedFormat(block.series)),
        series: withMarkLine(block.series.map((s) => ({
          name: s.name,
          type: 'bar',
          stack: block.stacked ? 'total' : undefined,
          data: gaps(s.values, s.missing),
          barMaxWidth: 34,
          itemStyle: { color: col(s.color, s.name), borderRadius: block.stacked ? 0 : 3 },
        }))),
      };
    }

    case 'line':
    case 'area': {
      const isArea = block.type === 'area';
      return {
        ...base,
        tooltip: { ...(base.tooltip as object), trigger: 'axis', valueFormatter: money(block.unit, sharedFormat(block.series)) },
        legend: legendBase(t),
        grid: { ...grid, top: grid.top + 4 },
        xAxis: { ...catAxis(t, block.xLabels), boundaryGap: isArea },
        yAxis: valAxis(t),
        series: withMarkLine(block.series.map((s) => {
          const c = col(s.color, s.name);
          const wantsArea = isArea || ('area' in s && s.area === true);
          return {
            name: s.name,
            type: 'line',
            data: gaps(s.points, s.missing),
            smooth: 0.25,
            symbolSize: 6,
            showSymbol: block.xLabels.length <= 20,
            stack: isArea ? 'total' : undefined,
            lineStyle: { width: 2.4, color: c, type: !isArea && 'dashed' in s && s.dashed ? 'dashed' : 'solid' },
            itemStyle: { color: c },
            areaStyle: wantsArea ? { opacity: isArea ? 0.55 : 0.16, color: c } : undefined,
          };
        })),
      };
    }

    case 'donut': {
      const total = block.data.reduce((a, d) => a + d.value, 0) || 1;
      return {
        ...base,
        tooltip: {
          ...(base.tooltip as object),
          trigger: 'item',
          formatter: ({ name, value, percent }: { name: string; value: number; percent: number }) =>
            `${name}<br/><b>${fmtBR(value, block.format)}</b> (${percent.toFixed(1).replace('.', ',')}%)`,
        },
        legend: {
          orient: 'vertical',
          right: 0,
          top: 'middle',
          itemWidth: 10,
          itemHeight: 10,
          icon: 'circle',
          textStyle: { color: t.ink2, fontSize: 11.5, width: 150, overflow: 'truncate' },
          formatter: (name: string) => {
            const d = block.data.find((x) => x.label === name);
            return d ? `${name}  ${Math.round((d.value / total) * 100)}%` : name;
          },
        },
        series: [{
          type: 'pie',
          // 72%/33%: with 82%/31% the ring touched the left edge on a wide
          // dashboard card (~2px left over) and looked "clipped".
          radius: ['52%', '72%'],
          center: ['33%', '50%'],
          avoidLabelOverlap: true,
          itemStyle: { borderColor: t.surface, borderWidth: 2 },
          label: {
            show: !!(block.centerValue || block.centerLabel),
            position: 'center',
            formatter: [block.centerValue ?? '', block.centerLabel ?? ''].filter(Boolean).join('\n'),
            color: t.ink,
            fontSize: 15,
            fontWeight: 700,
            lineHeight: 19,
          },
          emphasis: { scaleSize: 4 },
          data: block.data.map((d) => ({ name: d.label, value: d.value, itemStyle: { color: col(d.color, d.label) } })),
        }],
      };
    }

    case 'gauge': {
      const min = block.min ?? 0;
      const max = block.max || 100;
      const zones = (block.zones ?? []).slice(0, 5);
      const toneColor: Record<string, number> = { pos: 3, warn: 4, neg: 5, neutral: 0 };
      const axisColor: Array<[number, string]> = zones.length
        ? zones.map((z) => [Math.min(1, (z.upTo - min) / (max - min || 1)), t.palette[toneColor[z.tone] ?? 0]] as [number, string])
        : [[1, t.palette[0]]];
      if (zones.length && axisColor[axisColor.length - 1][0] < 1) axisColor.push([1, t.grid]);
      return {
        ...base,
        series: [{
          type: 'gauge',
          min,
          max,
          startAngle: 205,
          endAngle: -25,
          axisLine: { lineStyle: { width: 16, color: axisColor } },
          progress: zones.length ? undefined : { show: true, width: 16 },
          pointer: { length: '58%', width: 4, itemStyle: { color: t.ink2 } },
          axisTick: { show: false },
          splitLine: { show: false },
          axisLabel: { show: false },
          anchor: { show: true, size: 8, itemStyle: { color: t.ink2 } },
          title: { show: !!block.label, offsetCenter: [0, '32%'], color: t.muted, fontSize: 12 },
          detail: {
            offsetCenter: [0, '62%'],
            color: t.ink,
            fontSize: 20,
            fontWeight: 700,
            formatter: (v: number) =>
              `${fmtBR(v, block.format)}${block.unit && block.format?.kind !== 'currency' ? ` ${block.unit}` : ''}`,
          },
          data: [{ value: block.value, name: block.label ?? '' }],
        }],
      };
    }

    case 'funnel':
      return {
        ...base,
        tooltip: { ...(base.tooltip as object), trigger: 'item', valueFormatter: money(block.unit, block.format) },
        series: [{
          type: 'funnel',
          left: 6,
          right: 6,
          top: 6,
          bottom: 6,
          sort: 'none',
          gap: 3,
          minSize: '12%',
          label: { position: 'inside', color: '#fff', fontSize: 11.5, formatter: ({ name, value }: { name: string; value: number }) => `${name}  ${fmtBR(value, block.format)}` },
          itemStyle: { borderWidth: 0 },
          data: block.steps.map((s) => ({ name: s.label, value: s.value, itemStyle: { color: col(s.color, s.label) } })),
        }],
      };

    case 'scatter': {
      // Bubbles: `size` is a WEIGHT, normalized against the largest point so
      // the cloud reads the same whatever the metric's magnitude. Without a
      // size field every point keeps the base symbol size.
      const bubbles = block.points.some((p) => p.size !== undefined);
      const sMax = Math.max(...block.points.map((p) => p.size ?? 1)) || 1;
      const bpx = block.pointSize && block.pointSize > 0 ? block.pointSize : 8;
      const sizeOf = (p: (typeof block.points)[number]) =>
        bubbles ? bpx + ((p.size ?? 0) / sMax) * bpx * 2 : bpx;
      return {
        ...base,
        tooltip: {
          ...(base.tooltip as object),
          trigger: 'item',
          formatter: ({ data }: { data: { name?: string; value: [number, number] } }) =>
            `${data.name ?? ''}<br/>${block.xLabel ?? 'x'}: <b>${fmtBR(data.value[0])}</b><br/>${block.yLabel ?? 'y'}: <b>${fmtBR(data.value[1])}</b>`,
        },
        grid: { ...gridBase, top: 16 },
        xAxis: { ...valAxis(t), name: block.xLabel, nameTextStyle: { color: t.muted, fontSize: 10.5 } },
        yAxis: { ...valAxis(t), name: block.yLabel, nameTextStyle: { color: t.muted, fontSize: 10.5 } },
        series: [{
          type: 'scatter',
          data: block.points.map((p) => ({
            name: p.label,
            value: [p.x, p.y],
            symbolSize: sizeOf(p),
            // Per-point category color; falls back to the series color below.
            itemStyle: p.color ? { color: resolveColor(p.color, t.palette[0]) } : undefined,
          })),
          itemStyle: { color: t.palette[0], opacity: 0.78 },
          emphasis: { itemStyle: { opacity: 1 } },
        }],
      };
    }

    case 'heatmap': {
      const flat = block.values.flat();
      const max = Math.max(...flat) || 1;
      const data: Array<[number, number, number]> = [];
      block.yLabels.forEach((_, y) => block.xLabels.forEach((__, x) => data.push([x, y, block.values[y]?.[x] ?? 0])));
      return {
        ...base,
        tooltip: {
          ...(base.tooltip as object),
          formatter: ({ data: d }: { data: [number, number, number] }) =>
            `${block.yLabels[d[1]]} × ${block.xLabels[d[0]]}<br/><b>${fmtBR(d[2])}</b>${block.unit ? ` ${block.unit}` : ''}`,
        },
        grid: { ...gridBase, top: 8, right: 8 },
        xAxis: { ...catAxis(t, block.xLabels), splitArea: { show: true } },
        yAxis: { ...catAxis(t, block.yLabels), splitArea: { show: true } },
        visualMap: {
          min: 0,
          max,
          show: false,
          inRange: { color: [t.grid, t.palette[0]] },
        },
        series: [{
          type: 'heatmap',
          data,
          label: { show: block.xLabels.length * block.yLabels.length <= 96, color: t.ink2, fontSize: 10, formatter: ({ data: d }: { data: [number, number, number] }) => fmtBR(d[2]) },
          itemStyle: { borderColor: t.surface, borderWidth: 2, borderRadius: 3 },
        }],
      };
    }

    case 'combo': {
      const dual = block.dualAxis === true;
      return {
        ...base,
        tooltip: { ...(base.tooltip as object), trigger: 'axis', valueFormatter: money(block.unit, sharedFormat([...block.bars, ...block.lines])) },
        legend: legendBase(t),
        grid: { ...grid, top: grid.top + 4, right: dual ? 8 : 12 },
        xAxis: catAxis(t, block.categories),
        // Dual axis: each well keeps its own intent (bars in BRL, lines in %).
        yAxis: dual
          ? [valAxis(t, sharedFormat(block.bars)), { ...valAxis(t, sharedFormat(block.lines)), splitLine: { show: false } }]
          : valAxis(t, sharedFormat([...block.bars, ...block.lines])),
        series: withMarkLine([
          ...block.bars.map((s) => ({
            name: s.name,
            type: 'bar' as const,
            data: gaps(s.values, s.missing),
            barMaxWidth: 30,
            itemStyle: { color: col(s.color, s.name), borderRadius: 3 },
          })),
          ...block.lines.map((s) => ({
            name: s.name,
            type: 'line' as const,
            yAxisIndex: dual ? 1 : 0,
            data: gaps(s.points, s.missing),
            smooth: 0.25,
            symbolSize: 7,
            lineStyle: { width: 2.6, color: col(s.color, s.name), type: s.dashed ? ('dashed' as const) : ('solid' as const) },
            itemStyle: { color: col(s.color, s.name) },
          })),
        ] as Array<Record<string, unknown>>),
      };
    }
  }
}

export function isEChartable(block: Block): block is EChartableBlock {
  return ECHARTABLE.has(block.type);
}
