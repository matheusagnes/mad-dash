// What the charts have in common: axes, legends, goals, trend lines and colors.

import type { Axes, BlockFormat, ChartGuides, Look, Shown, Target, TrendLine } from '../types';
import { formatNumber } from '../format';
import { gaps } from '../gaps';
import { blockTexts } from '../texts';
import { fmtBR, resolveColor, type ResolvedTheme } from './theme';

type Option = Record<string, unknown>;

export const axisBase = (t: ResolvedTheme) => ({
  axisLine: { show: false },
  axisTick: { show: false },
  axisLabel: { color: t.muted, fontSize: 11, hideOverlap: true },
  splitLine: { lineStyle: { color: t.grid } },
});

export const gridBase = { left: 8, right: 12, top: 30, bottom: 4, containLabel: true };

const titleOf = (t: ResolvedTheme, name: string | undefined) =>
  name
    ? {
        name,
        nameLocation: 'middle' as const,
        nameGap: 8,
        nameTextStyle: { color: t.muted, fontSize: 11 },
      }
    : {};

export const catAxis = (t: ResolvedTheme, labels: string[], horizontal = false, axes?: Axes) => ({
  type: 'category' as const,
  data: labels,
  ...axisBase(t),
  ...titleOf(t, axes?.x),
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

export const valAxis = (t: ResolvedTheme, format?: BlockFormat, axes?: Axes) => ({
  type: axes?.log ? ('log' as const) : ('value' as const),
  ...axisBase(t),
  ...titleOf(t, axes?.y),
  min: axes?.min,
  max: axes?.max,
  scale: axes?.zero === false,
  splitNumber: axes?.ticks,
  axisLabel: { color: t.muted, fontSize: 10.5, formatter: (v: number) => fmtBR(v, format) },
});

const legendBase = (t: ResolvedTheme) => ({
  itemWidth: 10,
  itemHeight: 10,
  icon: 'roundRect',
  textStyle: { color: t.ink2, fontSize: 11.5 },
});

/** The legend and the room that it takes from the chart. */
export function frame(
  t: ResolvedTheme,
  shown: Shown & { axes?: Axes },
  room: { top?: number; right?: number; bottom?: number } = {},
): { legend: Option; grid: Option } {
  const place = shown.legend ?? 'auto';
  const grid: Option & typeof gridBase = {
    ...gridBase,
    top: (place === 'auto' ? 34 : 12) + (room.top ?? 0),
    right: (place === 'right' ? 148 : 12) + (room.right ?? 0),
    bottom: (place === 'bottom' ? 30 : 4) + (room.bottom ?? 0),
  };
  if (shown.axes?.x || shown.axes?.y) {
    delete (grid as Option).containLabel;
    Object.assign(grid, { outerBoundsMode: 'same', outerBoundsContain: 'all' });
  }
  const legend =
    place === 'off'
      ? { show: false }
      : place === 'bottom'
        ? { ...legendBase(t), type: 'scroll', bottom: 0, left: 'center' }
        : place === 'right'
          ? {
              ...legendBase(t),
              type: 'scroll',
              orient: 'vertical',
              right: 0,
              top: 'middle',
              textStyle: { color: t.ink2, fontSize: 11.5, width: 112, overflow: 'truncate' },
            }
          : { ...legendBase(t), top: 0, left: 0 };
  return { legend, grid };
}

/**
 * Tooltip/label value formatter. A `format` descriptor renders the value
 * itself (currency symbol, percent, decimals); `unit` remains the free-text
 * suffix it always was, and is suppressed for currencies so "R$ 12 USD"
 * cannot happen.
 */
export const money = (unit?: string, format?: BlockFormat) => (v: number | null) => {
  if (typeof v !== 'number') return '—';
  const text = fmtBR(v, format);
  return unit && format?.kind !== 'currency' ? `${text} ${unit}` : text;
};

/** The one descriptor a multi-series chart can put on a shared value axis:
 *  only when every series agrees, otherwise the axis stays neutral. */
export function sharedFormat(series: Array<{ format?: BlockFormat }>): BlockFormat | undefined {
  const first = series[0]?.format;
  if (!first) return undefined;
  const keys = ['kind', 'currency', 'decimals', 'prefix', 'suffix', 'scale', 'unit'] as const;
  return series.every((s) => keys.every((key) => s.format?.[key] === first[key]))
    ? first
    : undefined;
}

const SHARE: BlockFormat = { kind: 'percent', decimals: 1 };

/** What a series of a chart of percentages draws and says: the share, and the number behind it. */
export function shared(
  s: { shares?: number[]; missing?: number[]; format?: BlockFormat },
  numbers: number[],
  percent: boolean | undefined,
  unit?: string,
) {
  const say = money(unit, s.format);
  if (!percent || !s.shares) {
    return { data: gaps(numbers, s.missing), tooltip: { valueFormatter: say }, text: say };
  }
  return {
    data: gaps(s.shares, s.missing),
    tooltip: {
      valueFormatter: (v: number | null, i: number) =>
        typeof v === 'number' ? `${formatNumber(v, SHARE)} (${say(numbers[i] ?? null)})` : '—',
    },
    text: (v: number | null) => (typeof v === 'number' ? formatNumber(v, SHARE) : ''),
  };
}

/** The numbers of a series written over it, when the author asks for them. */
export function valueLabel(
  t: ResolvedTheme,
  show: boolean | undefined,
  position: 'top' | 'right' | 'inside',
  text: (v: number) => string,
): Option {
  if (!show) return {};
  return {
    label: {
      show: true,
      position,
      fontSize: 10.5,
      color: position === 'inside' ? undefined : t.ink2,
      formatter: ({ value }: { value: number }) => (typeof value === 'number' ? text(value) : ''),
    },
    labelLayout: { hideOverlap: true },
  };
}

function goalLabel(target: Target, value: number | undefined, format?: BlockFormat): string {
  const name = target.label || blockTexts().goal;
  return value === undefined ? name : `${name}: ${fmtBR(value, target.format ?? format)}`;
}

/** The line of a goal that is the same all along, from side to side of the chart. */
export function goalMark(
  t: ResolvedTheme,
  target: Target,
  axis: 'xAxis' | 'yAxis',
  format?: BlockFormat,
): Option {
  return {
    silent: true,
    symbol: ['none', 'none'],
    animation: false,
    lineStyle: { color: t.ink, width: 1.6, type: 'dashed' },
    label: {
      show: true,
      // Along a line that goes up, the text would be on its side.
      ...(axis === 'xAxis' ? { position: 'start', rotate: 0 } : { position: 'insideEndTop' }),
      formatter: goalLabel(target, target.value, format),
      color: t.ink,
      fontSize: 11,
      fontWeight: 600,
      textBorderColor: t.surface,
      textBorderWidth: 3,
    },
    data: [{ [axis]: target.value }],
  };
}

/** Goals and trend lines as series, which the axis makes room for and the tooltip reads. */
export function guideSeries(
  t: ResolvedTheme,
  block: ChartGuides,
  count: number,
  { horizontal = false, format }: { horizontal?: boolean; format?: BlockFormat } = {},
): Option[] {
  const base = { type: 'line', symbol: 'none', silent: true, z: 5, animation: false };
  const goals = (block.goals ?? []).map((target): Option => {
    const say = money(undefined, target.format ?? format);
    const common = {
      ...base,
      name: target.label || blockTexts().goal,
      itemStyle: { color: t.ink },
      tooltip: { valueFormatter: say },
    };
    if (target.values) {
      return {
        ...common,
        data: gaps(target.values, target.missing),
        step: horizontal ? undefined : 'middle',
        lineStyle: { color: t.ink, width: 1.6, type: 'dashed' },
      };
    }
    return {
      ...common,
      // Not seen: it is what makes the axis reach the goal.
      lineStyle: { opacity: 0 },
      data: Array.from({ length: count }, () => target.value),
      markLine: goalMark(t, target, horizontal ? 'xAxis' : 'yAxis', format),
    };
  });
  const lines = (block.trendLines ?? []).map((line: TrendLine): Option => {
    const color = resolveColor(line.color, t.ink2);
    return {
      ...base,
      name: line.name ? blockTexts().trendOf(line.name) : blockTexts().trend,
      data: line.points,
      lineStyle: { color, width: 1.8, type: [2, 4], cap: 'round' },
      itemStyle: { color },
      tooltip: { valueFormatter: money(undefined, format) },
    };
  });
  return [...goals, ...lines];
}

/** A long series of dates can be read closer. */
export function zoom(t: ResolvedTheme, labels: string[], raw: string[]): Option[] | undefined {
  if (labels.length <= 45 || !/^\d{4}-\d{2}/.test(raw[0] ?? '')) return undefined;
  return [
    { type: 'inside', zoomOnMouseWheel: 'ctrl', moveOnMouseWheel: false, moveOnMouseMove: true },
    {
      type: 'slider',
      height: 14,
      bottom: 4,
      borderColor: 'transparent',
      backgroundColor: t.grid,
      fillerColor: `${mix(t.palette[0]!, t.surface, 0.35)}99`,
      showDataShadow: false,
      showDetail: false,
      brushSelect: false,
      handleStyle: { color: t.surface, borderColor: t.muted },
      moveHandleSize: 0,
    },
  ];
}
export const ZOOM_ROOM = 24;

function rgb(color: string): [number, number, number] | null {
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(color.trim())?.[1];
  if (hex) {
    const full = hex.length === 3 ? [...hex].map((c) => c + c).join('') : hex;
    return [0, 2, 4].map((i) => parseInt(full.slice(i, i + 2), 16)) as [number, number, number];
  }
  const parts = /^rgba?\(\s*(\d+)[\s,]+(\d+)[\s,]+(\d+)/.exec(color);
  return parts ? [Number(parts[1]), Number(parts[2]), Number(parts[3])] : null;
}

/** `share` of a color over another one. */
export function mix(color: string, over: string, share: number): string {
  const [a, b] = [rgb(color), rgb(over)];
  if (!a || !b) return color;
  return `#${a
    .map((v, i) =>
      Math.round(v * share + b[i]! * (1 - share))
        .toString(16)
        .padStart(2, '0'),
    )
    .join('')}`;
}

function luminance(color: string): number {
  const [r, g, b] = (rgb(color) ?? [0, 0, 0]).map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrast(a: string, b: string): number {
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** Black or white, whichever is read better over a color. */
export function inkOn(color: string): string {
  return contrast(color, '#ffffff') >= contrast(color, '#111827') ? '#ffffff' : '#111827';
}

/** The color of a cell in a scale. The least number still has some, because none is no data. */
export function shadeColor(t: ResolvedTheme, look: Look | null | undefined): string {
  const color = look?.tone ? t.tones[look.tone] : t.palette[0]!;
  return mix(color, t.surface, 0.12 + 0.88 * (look?.strength ?? 1));
}
