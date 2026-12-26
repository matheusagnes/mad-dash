// What a finished chart gets on top: columns that are only in its tooltip, and each series in a
// chart of its own.

import type { Extra } from '../types';
import type { ResolvedTheme } from './theme';
import { money } from './parts';
import { extended, tip } from './tip';

type Option = Record<string, unknown>;

/** A chart with more panels than this says nothing. */
export const MAX_PANELS = 12;

export const panelColumns = (count: number): number => (count <= 3 ? 1 : count <= 8 ? 2 : 3);

const listOf = (axis: unknown): Option[] =>
  axis === undefined ? [] : ((Array.isArray(axis) ? axis : [axis]) as Option[]);

/** The extras of a slice or of a step, under what its tooltip says. */
function onItems(option: Option, extras: Extra[]): Option {
  const say = (dataIndex: number) =>
    extras.map(
      ({ name, values, format }) =>
        tip`${name}: <b>${money(undefined, format)(values[dataIndex] ?? null)}</b>`,
    );
  return {
    ...option,
    tooltip: extended(
      option.tooltip as Option,
      ({ dataIndex }: { dataIndex: number; name: string; value: number }) => say(dataIndex),
    ),
  };
}

/** The extras of the labels of an axis: series that nobody sees, on a scale of their own. */
function onAxis(option: Option, extras: Extra[]): Option {
  const isAcross = (option.xAxis as Option | undefined)?.type !== 'category';
  const [key, index] = isAcross ? ['xAxis', 'xAxisIndex'] : ['yAxis', 'yAxisIndex'];
  const axes = listOf(option[key]);
  const series = option.series as Option[];
  const legend = option.legend as Option | undefined;
  return {
    ...option,
    ...(legend && { legend: { ...legend, data: series.map(({ name }) => name) } }),
    [key]: [...axes, { type: 'value', show: false }],
    series: [
      ...series,
      ...extras.map(({ name, values, format }) => ({
        name,
        type: 'line',
        [index]: axes.length,
        data: values,
        symbol: 'none',
        silent: true,
        animation: false,
        lineStyle: { opacity: 0 },
        itemStyle: { color: 'transparent' },
        tooltip: { valueFormatter: money(undefined, format) },
      })),
    ],
  };
}

export function withExtras(option: Option, extras: Extra[]): Option {
  return option.xAxis === undefined ? onItems(option, extras) : onAxis(option, extras);
}

/** Each series in its own chart, with its own scale and all the same labels. */
export function inPanels(option: Option, t: ResolvedTheme): Option {
  const series = (option.series as Option[]).slice(0, MAX_PANELS);
  const columns = panelColumns(series.length);
  const rows = Math.ceil(series.length / columns);
  const isAcross = (option.xAxis as Option | undefined)?.type !== 'category';
  const own = (key: 'xAxis' | 'yAxis', { xAxisIndex, yAxisIndex }: Option, gridIndex: number) => {
    const axes = listOf(option[key]);
    const chosen = ((key === 'xAxis' ? xAxisIndex : yAxisIndex) as number | undefined) ?? 0;
    return { ...(axes[chosen] ?? axes[0]!), name: undefined, gridIndex };
  };
  return {
    ...option,
    legend: { show: false },
    dataZoom: undefined,
    title: series.map(({ name }, i) => ({
      text: String(name ?? ''),
      left: `${((i % columns) * 100) / columns}%`,
      top: `${(Math.floor(i / columns) * 100) / rows}%`,
      padding: [2, 0, 0, 8],
      textStyle: { color: t.ink2, fontSize: 11.5, fontWeight: 600 },
    })),
    grid: series.map((_, i) => ({
      left: `${((i % columns) * 100) / columns + 1}%`,
      width: `${100 / columns - 2}%`,
      top: `${((Math.floor(i / columns) + 0.16) * 100) / rows}%`,
      height: `${80 / rows}%`,
      containLabel: true,
    })),
    xAxis: series.map((one, i) => own('xAxis', one, i)),
    yAxis: series.map((one, i) => ({
      ...own('yAxis', one, i),
      ...(!isAcross && { splitNumber: 3 }),
    })),
    series: series.map((one, i) => ({ ...one, stack: undefined, xAxisIndex: i, yAxisIndex: i })),
  };
}
