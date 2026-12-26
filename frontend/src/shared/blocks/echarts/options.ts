import { categoryColor, categoryColors } from '../category-color';
// Block → ECharts option translator. The block CONTRACT does not change —
// what the backend emits (validated by validate.ts) comes in here and leaves
// as a BI-grade option: rich tooltip, legends, truncated axes without soup,
// dualAxis, visualMap. map_br stays out (own tile grid, no geojson — not
// ported in mad-dash v1).

import type {
  AreaBlock,
  BarBlock,
  BarsBlock,
  ComboBlock,
  DonutBlock,
  FunnelBlock,
  GaugeBlock,
  ScatterBlock,
  LineBlock,
  Block,
} from '../types';
import { inkOn } from '../color';
import { formatLabel, formatNumber } from '../format';
import { nameSeries } from '../names';
import { markerLabel, overflowLabel, type EventMarker } from '../annotations';
import {
  catAxis,
  frame,
  goalMark,
  guideSeries,
  money,
  shared,
  sharedFormat,
  valAxis,
  valueLabel,
  zoom,
  ZOOM_ROOM,
} from './parts';
import { inPanels, MAX_PANELS, panelColumns, withExtras } from './extend';
import { bent, powered } from './power';
import { shapeToOption, type ShapeBlock } from './shapes';
import { lines, tip, tooltipOf } from './tip';
import { namedByUnit } from '../unit';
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
  | ComboBlock
  | ShapeBlock;

/** Every chart that ECharts draws. */
export const ECHARTABLE: ReadonlySet<string> = new Set<EChartableBlock['type']>([
  'bar',
  'bars',
  'line',
  'area',
  'donut',
  'pie',
  'gauge',
  'funnel',
  'scatter',
  'combo',
  'heatmap',
  'calendar',
  'waterfall',
  'radar',
  'treemap',
  'sunburst',
  'sankey',
  'boxplot',
]);

/** The least height of a chart (the dashboard card stretches it). */
export function heightFor(block: EChartableBlock): number {
  if (hasPanels(block)) {
    const count = Math.min(panelsOf(block), MAX_PANELS);
    return Math.max(260, 130 * Math.ceil(count / panelColumns(count)));
  }
  switch (block.type) {
    case 'donut':
      return 240;
    case 'gauge':
      return 220;
    case 'calendar':
      return 30 + 140 * new Set(block.days.map((d) => d.date.slice(0, 4))).size;
    case 'sankey':
    case 'radar':
    case 'sunburst':
      return 300;
    default:
      return 260;
  }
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
      // Two dates may be written the same way, as the same day of two years.
      xAxis: labels.indexOf(labels[marker.x] ?? '') === marker.x ? labels[marker.x] : marker.x,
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

/** Dates are drawn as the reader writes them. */
function labelsOf(block: EChartableBlock): string[] {
  return axisLabelsOf(block).map((label) => formatLabel(label, block.labelFormat));
}

/** The series that are the days of a week, or dates, arrive as the server knows them. */
function withSeriesNames(block: EChartableBlock): EChartableBlock {
  if (!block.seriesFormat || !('series' in block)) return block;
  const format = block.seriesFormat;
  return {
    ...block,
    series: nameSeries<{ name: string }>(block.series, format),
    ...('trendLines' in block && {
      trendLines: block.trendLines && nameSeries(block.trendLines, format),
    }),
  } as EChartableBlock;
}

export function blockToOption(
  given: EChartableBlock,
  /** Collapsed event markers to draw (see shared/blocks/annotations.ts). */
  markers: EventMarker[] = [],
): Record<string, unknown> {
  const block = namedByUnit(withSeriesNames(given));
  if (hasPanels(block)) {
    // A goal is of all the series together, and a trend line belongs to one of them.
    const plain = { ...block, goals: undefined, trendLines: undefined };
    return inPanels(scaled(plain, plainOption(plain, markers)), resolveTheme());
  }
  const option = scaled(block, plainOption(block, markers));
  return WITH_EXTRAS.has(block.type) && block.extras ? withExtras(option, block.extras) : option;
}

/** The charts with one number, or one of each series, for each label. */
const WITH_EXTRAS = new Set(['bar', 'bars', 'line', 'area', 'combo', 'donut', 'pie', 'funnel']);

function scaled(block: EChartableBlock, option: Record<string, unknown>): Record<string, unknown> {
  if (!('axes' in block) || block.axes?.scale !== 'power') return option;
  return powered(option, 'horizontal' in block && block.horizontal ? 'xAxis' : 'yAxis');
}

function panelsOf(block: EChartableBlock): number {
  if (!('panels' in block) || !block.panels) return 0;
  if (block.type === 'combo') return block.bars.length + block.lines.length;
  return 'series' in block ? block.series.length : 0;
}

const hasPanels = (
  block: EChartableBlock,
): block is BarsBlock | LineBlock | AreaBlock | ComboBlock => panelsOf(block) > 1;

function plainOption(block: EChartableBlock, markers: EventMarker[]): Record<string, unknown> {
  const t = resolveTheme();
  const base = baseOption(t);
  const tooltip = base.tooltip as object;
  const col = (c: string | undefined, name: string) =>
    resolveColor(c ?? categoryColor(name), t.palette[0]);
  const labels = labelsOf(block);
  const markLine = eventMarkLine(markers, labels, t);
  /** Attaches the markLine to the FIRST series — one per chart, not per series. */
  const withMarkLine = <T extends Array<Record<string, unknown>>>(series: T): T => {
    if (markLine && series.length > 0) series[0] = { ...series[0], markLine };
    return series;
  };
  // Markers hang their label off the TOP of the rule; without extra headroom
  // the first one would sit on the legend.
  const headroom = markLine ? 16 : 0;

  switch (block.type) {
    case 'bar': {
      const horizontal = block.horizontal === true;
      const colors = categoryColors(block.data.map((d) => d.label));
      const values = block.data.map((d, i) => ({
        value: d.value,
        itemStyle: {
          color: block.histogram
            ? resolveColor(d.color, t.palette[0])
            : col(d.color ?? colors[i], d.label),
          borderRadius: horizontal ? [0, 4, 4, 0] : [4, 4, 0, 0],
        },
      }));
      const say = money(block.unit, block.format);
      const { grid } = frame(t, { legend: 'off', axes: block.axes }, { top: 18 + headroom });
      return {
        ...base,
        tooltip: {
          ...tooltip,
          trigger: 'axis',
          axisPointer: { type: 'shadow' },
          valueFormatter: say,
        },
        grid,
        [horizontal ? 'yAxis' : 'xAxis']: {
          ...catAxis(t, labels, horizontal, block.axes),
          inverse: horizontal,
        },
        [horizontal ? 'xAxis' : 'yAxis']: valAxis(t, block.format, block.axes),
        series: withMarkLine([
          {
            type: 'bar',
            data: values,
            ...(block.histogram ? { barCategoryGap: '4%' } : { barMaxWidth: 38 }),
            label: {
              show: block.showValues === true || block.data.length <= 14,
              position: horizontal ? 'right' : 'top',
              color: t.ink2,
              fontSize: 10.5,
              formatter: ({ value }: { value: number }) => fmtBR(value, block.format),
            },
            labelLayout: { hideOverlap: true },
          },
          ...guideSeries(t, block, labels.length, { horizontal, format: block.format }),
        ]),
      };
    }

    case 'bars': {
      const horizontal = block.horizontal === true;
      const format = block.percent ? PERCENT : sharedFormat(block.series);
      const zooms = horizontal ? undefined : zoom(t, labels, block.categories);
      const { legend, grid } = frame(t, block, { top: headroom, bottom: zooms ? ZOOM_ROOM : 0 });
      const stacked = block.stacked || block.percent;
      return {
        ...base,
        tooltip: { ...tooltip, trigger: 'axis', axisPointer: { type: 'shadow' } },
        legend,
        grid,
        dataZoom: zooms,
        [horizontal ? 'yAxis' : 'xAxis']: {
          ...catAxis(t, labels, horizontal, block.axes),
          inverse: horizontal,
        },
        [horizontal ? 'xAxis' : 'yAxis']: {
          ...valAxis(t, format, block.axes),
          ...(block.percent && WHOLE),
        },
        series: withMarkLine([
          ...block.series.map((s) => {
            const { data, tooltip, text } = shared(s, s.values, block.percent, block.unit);
            const color = col(s.color, s.name);
            return {
              name: s.name,
              type: 'bar',
              stack: stacked ? 'total' : undefined,
              data,
              tooltip,
              barMaxWidth: 34,
              itemStyle: { color, borderRadius: stacked ? 0 : 3 },
              ...inside(
                valueLabel(
                  t,
                  block.showValues,
                  stacked ? 'inside' : horizontal ? 'right' : 'top',
                  text,
                ),
                color,
              ),
            };
          }),
          ...guideSeries(t, block, labels.length, { horizontal, format }),
        ]),
      };
    }

    case 'line':
    case 'area': {
      const isArea = block.type === 'area';
      const percent = isArea && block.percent;
      const format = percent ? PERCENT : sharedFormat(block.series);
      const zooms = zoom(t, labels, block.xLabels);
      const { legend, grid } = frame(t, block, { top: headroom, bottom: zooms ? ZOOM_ROOM : 0 });
      return {
        ...base,
        tooltip: { ...tooltip, trigger: 'axis' },
        legend,
        grid,
        dataZoom: zooms,
        xAxis: { ...catAxis(t, labels, false, block.axes), boundaryGap: isArea },
        yAxis: { ...valAxis(t, format, block.axes), ...(percent && WHOLE) },
        series: withMarkLine([
          ...block.series.map((s) => {
            const c = col(s.color, s.name);
            const wantsArea = isArea || ('area' in s && s.area === true);
            const { data, tooltip, text } = shared(
              'shares' in s ? s : { ...s, shares: undefined },
              s.points,
              percent,
              block.unit,
            );
            return {
              name: s.name,
              type: 'line',
              data,
              tooltip,
              smooth: 0.25,
              symbolSize: 6,
              showSymbol: block.xLabels.length <= 20,
              stack: isArea ? 'total' : undefined,
              lineStyle: {
                width: 2.4,
                color: c,
                type: !isArea && 'dashed' in s && s.dashed ? 'dashed' : 'solid',
              },
              itemStyle: { color: c },
              areaStyle: wantsArea ? { opacity: isArea ? 0.55 : 0.16, color: c } : undefined,
              ...valueLabel(t, block.showValues, 'top', text),
            };
          }),
          ...guideSeries(t, block, labels.length, { format }),
        ]),
      };
    }

    case 'donut':
    case 'pie': {
      const total = block.data.reduce((a, d) => a + d.value, 0) || 1;
      const place = block.legend ?? 'auto';
      const isPie = block.type === 'pie';
      const names = block.data.map((d) => formatLabel(d.label, block.labelFormat));
      const share = (value: number) => formatNumber(value / total, { kind: 'percent' });
      const { legend } = frame(t, { legend: place === 'auto' ? 'right' : place });
      // 72%/33%: with 82%/31% the ring touched the left edge on a wide
      // dashboard card (~2px left over) and looked "clipped".
      const center =
        place === 'auto' || place === 'right'
          ? ['33%', '50%']
          : ['50%', place === 'bottom' ? '45%' : '50%'];
      const title = [block.centerValue ?? '', block.centerLabel ?? ''].filter(Boolean).join('\n');
      const colors = categoryColors(block.data.map((d) => d.label));
      const slices = {
        type: 'pie',
        radius: isPie ? '72%' : ['52%', '72%'],
        center,
        avoidLabelOverlap: true,
        itemStyle: { borderColor: t.surface, borderWidth: 2 },
        label: block.showValues
          ? {
              show: true,
              color: t.ink2,
              fontSize: 11,
              formatter: ({ name, value }: { name: string; value: number }) =>
                `${name}\n${fmtBR(value, block.format)}`,
            }
          : { show: false },
        labelLine: { show: block.showValues === true, lineStyle: { color: t.muted } },
        emphasis: { scaleSize: 4 },
        data: block.data.map((d, i) => ({
          name: names[i],
          value: d.value,
          itemStyle: { color: col(d.color ?? colors[i], d.label) },
        })),
      };
      return {
        ...base,
        tooltip: tooltipOf(
          base,
          ({ name, value }: { name: string; value: number }) =>
            tip`${name}<br/><b>${money(block.unit, block.format)(value)}</b> (${share(value)})`,
          { trigger: 'item' },
        ),
        legend: {
          ...legend,
          data: names,
          icon: 'circle',
          formatter: (name: string) => {
            const d = block.data[names.indexOf(name)];
            return d ? `${name}  ${Math.round((d.value / total) * 100)}%` : name;
          },
        },
        series: [
          slices,
          ...(title && !isPie
            ? [
                {
                  type: 'pie',
                  radius: [0, 0],
                  center,
                  silent: true,
                  tooltip: { show: false },
                  label: {
                    show: true,
                    position: 'center',
                    formatter: title,
                    color: t.ink,
                    fontSize: 15,
                    fontWeight: 700,
                    lineHeight: 19,
                  },
                  data: [{ value: 1, name: '' }],
                },
              ]
            : []),
        ],
      };
    }

    case 'gauge': {
      const min = block.min ?? 0;
      const max = block.max || 100;
      const zones = (block.zones ?? []).slice(0, 5);
      const axisColor: Array<[number, string]> = zones.length
        ? zones.map(
            (z) =>
              [Math.min(1, (z.upTo - min) / (max - min || 1)), t.tones[z.tone]] as [number, string],
          )
        : [[1, t.palette[0]]];
      if (zones.length && axisColor[axisColor.length - 1][0] < 1) axisColor.push([1, t.grid]);
      return {
        ...base,
        series: [
          {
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
              formatter: money(block.unit, block.format),
            },
            data: [{ value: block.value, name: block.label ?? '' }],
          },
        ],
      };
    }

    case 'funnel': {
      const colors = categoryColors(block.steps.map((s) => s.label));
      return {
        ...base,
        tooltip: {
          ...(base.tooltip as object),
          trigger: 'item',
          valueFormatter: money(block.unit, block.format),
        },
        series: [
          {
            type: 'funnel',
            left: 6,
            right: 6,
            top: 6,
            bottom: 6,
            sort: 'none',
            gap: 3,
            minSize: '12%',
            label: {
              position: 'inside',
              fontSize: 11.5,
              formatter: ({ name, value }: { name: string; value: number }) =>
                `${name}  ${fmtBR(value, block.format)}`,
            },
            itemStyle: { borderWidth: 0 },
            data: block.steps.map((s, i) => {
              const color = col(s.color ?? colors[i], s.label);
              return {
                name: formatLabel(s.label, block.labelFormat),
                value: s.value,
                itemStyle: { color },
                label: { color: inkOn(color) },
              };
            }),
          },
        ],
      };
    }

    case 'scatter': {
      // Bubbles: `size` is a WEIGHT, normalized against the largest point so
      // the cloud reads the same whatever the metric's magnitude. Without a
      // size field every point keeps the base symbol size.
      const bubbles = block.points.some((p) => p.size !== undefined);
      const sMax = Math.max(...block.points.map((p) => p.size ?? 1)) || 1;
      const bpx = block.pointSize && block.pointSize > 0 ? block.pointSize : 8;
      const sizeOf = (p: (typeof block.points)[number]) =>
        bubbles ? bpx + ((p.size ?? 0) / sMax) * bpx * 2 : bpx;
      const xTitle = block.axes?.x ?? block.xLabel;
      const yTitle = block.axes?.y ?? block.yLabel;
      const axes = { ...block.axes, x: xTitle, y: yTitle };
      const { grid } = frame(t, { legend: 'off', axes }, { top: 4 });
      const goals = (block.goals ?? []).filter((goal) => goal.value !== undefined);
      return {
        ...base,
        tooltip: tooltipOf(
          base,
          ({ data }: { data: { name?: string; value: [number, number]; y: number } }) =>
            lines(
              tip`${data.name ?? ''}`,
              tip`${xTitle ?? 'x'}: <b>${fmtBR(data.value[0])}</b>`,
              tip`${yTitle ?? 'y'}: <b>${fmtBR(data.y)}</b>`,
            ),
          { trigger: 'item' },
        ),
        grid,
        // The range, the zero and the scale are of the vertical axis, as in the other charts.
        xAxis: { ...valAxis(t, undefined, { y: xTitle }), scale: axes.zero === false },
        yAxis: valAxis(t, undefined, axes),
        series: [
          {
            type: 'scatter',
            data: block.points.map((p) => ({
              name: formatLabel(p.label ?? '', block.labelFormat) || undefined,
              value: [p.x, p.y],
              y: p.y,
              symbolSize: sizeOf(p),
              // Per-point category color; falls back to the series color below.
              itemStyle: p.color ? { color: resolveColor(p.color, t.palette[0]) } : undefined,
            })),
            itemStyle: { color: t.palette[0], opacity: 0.78 },
            emphasis: { itemStyle: { opacity: 1 } },
          },
          ...(block.trendLine
            ? [
                {
                  type: 'line',
                  data: axes.scale ? bent(block.trendLine, axes.scale) : block.trendLine,
                  symbol: 'none',
                  silent: true,
                  lineStyle: { color: t.ink2, width: 1.8, type: [2, 4], cap: 'round' },
                },
              ]
            : []),
          ...goals.map((goal) => ({
            type: 'line',
            // Not seen: it is what makes the axis reach the goal.
            data: [[Math.min(...block.points.map((p) => p.x)), goal.value]],
            symbol: 'none',
            silent: true,
            markLine: goalMark(t, goal, 'yAxis'),
          })),
        ],
      };
    }

    case 'combo': {
      const dual = block.dualAxis === true;
      const all = sharedFormat([...block.bars, ...block.lines]);
      const left = dual ? sharedFormat(block.bars) : all;
      const zooms = zoom(t, labels, block.categories);
      const { legend, grid } = frame(t, block, { top: headroom, bottom: zooms ? ZOOM_ROOM : 0 });
      return {
        ...base,
        tooltip: { ...tooltip, trigger: 'axis' },
        legend,
        grid,
        dataZoom: zooms,
        xAxis: catAxis(t, labels, false, block.axes),
        // Dual axis: each well keeps its own intent (bars in BRL, lines in %).
        yAxis: dual
          ? [
              valAxis(t, left, block.axes),
              { ...valAxis(t, sharedFormat(block.lines)), splitLine: { show: false } },
            ]
          : valAxis(t, left, block.axes),
        series: withMarkLine([
          ...block.bars.map((s) => {
            const { data, tooltip, text } = shared(s, s.values, false, block.unit);
            return {
              name: s.name,
              type: 'bar' as const,
              data,
              tooltip,
              barMaxWidth: 30,
              itemStyle: { color: col(s.color, s.name), borderRadius: 3 },
              ...valueLabel(t, block.showValues, 'top', text),
            };
          }),
          ...block.lines.map((s) => {
            const { data, tooltip, text } = shared(
              { ...s, shares: undefined },
              s.points,
              false,
              block.unit,
            );
            return {
              name: s.name,
              type: 'line' as const,
              yAxisIndex: dual ? 1 : 0,
              data,
              tooltip,
              smooth: 0.25,
              symbolSize: 7,
              lineStyle: {
                width: 2.6,
                color: col(s.color, s.name),
                type: s.dashed ? ('dashed' as const) : ('solid' as const),
              },
              itemStyle: { color: col(s.color, s.name) },
              ...valueLabel(t, block.showValues, 'top', text),
            };
          }),
          ...guideSeries(t, block, labels.length, { format: left }),
        ] as Array<Record<string, unknown>>),
      };
    }

    default:
      return shapeToOption(block, t, base);
  }
}

const PERCENT = { kind: 'percent' } as const;
/** All of 100%, and nothing after it. */
const WHOLE = { min: 0, max: 1 };

/** A label inside a bar is read over its color. */
function inside(option: Record<string, unknown>, color: string): Record<string, unknown> {
  const label = option.label as Record<string, unknown> | undefined;
  return label?.position === 'inside'
    ? { ...option, label: { ...label, color: inkOn(color) } }
    : option;
}

export function isEChartable(block: Block): block is EChartableBlock {
  return ECHARTABLE.has(block.type);
}
