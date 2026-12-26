/**
 * The same numbers in another chart, and the ones of several widgets in one. It is done where the
 * card is drawn, on the answers that the reader already may see, so it asks the server nothing.
 */
import { categoryColors } from './category-color';
import type {
  BarsSeries,
  Block,
  BlockFormat,
  DrillKeyRecord,
  Extra,
  Kpi,
  KpisBlock,
  LineSeries,
} from './types';

/** The charts that may become one another: each one with a label and its number. */
const SINGLE = ['bar', 'donut', 'pie', 'funnel'] as const;
/** And the ones with series over the same labels. */
const SERIES = ['bars', 'line', 'area'] as const;
export const RECASTS = [...SINGLE, ...SERIES] as const;
export type Recast = (typeof RECASTS)[number];

const isOne = <T extends string>(all: readonly T[], type: string): type is T =>
  (all as readonly string[]).includes(type);

/** What a chart may be instead, itself included. None for the ones with a shape of their own. */
export function recastsOf(type: Block['type'] | undefined): readonly Recast[] {
  if (!type) return [];
  if (isOne(SINGLE, type)) return RECASTS;
  return isOne(SERIES, type) ? SERIES : [];
}

interface Table {
  labels: string[];
  labelFormat?: BlockFormat;
  series: Array<{
    name: string;
    color?: string;
    numbers: number[];
    missing?: number[];
    format?: BlockFormat;
    k?: DrillKeyRecord;
  }>;
  k?: DrillKeyRecord[];
}

/** A chart as labels and series, or null when it is not made of them. */
function tableOf(block: Block): Table | null {
  const labelFormat = 'labelFormat' in block ? block.labelFormat : undefined;
  switch (block.type) {
    case 'bar':
    case 'donut':
    case 'pie':
    case 'funnel': {
      const items = block.type === 'funnel' ? block.steps : block.data;
      const keys = items.map(({ k }) => k);
      return {
        labels: items.map(({ label }) => label),
        labelFormat,
        series: [{ name: '', numbers: items.map(({ value }) => value), format: block.format }],
        k: keys.every((k) => k !== undefined) ? (keys as DrillKeyRecord[]) : undefined,
      };
    }
    case 'bars':
      return {
        labels: block.categories,
        labelFormat,
        k: block.k,
        series: block.series.map(({ values, ...rest }) => ({ ...rest, numbers: values })),
      };
    case 'line':
    case 'area':
      return {
        labels: block.xLabels,
        labelFormat,
        k: block.k,
        series: block.series.map(({ points, ...rest }) => ({ ...rest, numbers: points })),
      };
    case 'combo':
      return {
        labels: block.categories,
        labelFormat,
        k: block.k,
        series: [
          ...block.bars.map(({ values, ...rest }) => ({ ...rest, numbers: values })),
          ...block.lines.map(({ points, ...rest }) => ({ ...rest, numbers: points })),
        ],
      };
    default:
      return null;
  }
}

const barsOf = (series: Table['series']): BarsSeries[] =>
  series.map(({ numbers, color, ...rest }) => ({ ...rest, color: color ?? '', values: numbers }));
const linesOf = (series: Table['series']): LineSeries[] =>
  series.map(({ numbers, color, ...rest }) => ({ ...rest, color: color ?? '', points: numbers }));

/** The colors of the names, for series that did not come with one. */
function colored(series: Table['series']): Table['series'] {
  const colors = categoryColors(series.map(({ name }) => name));
  return series.map((one, i) => ({ ...one, color: one.color || colors[i] }));
}

const without = (from: object, ...keys: string[]): Record<string, unknown> =>
  Object.fromEntries(Object.entries(from).filter(([key]) => !keys.includes(key)));

/** A chart as another one. It stays as it is when it cannot be that. */
export function recast(block: Block, type: Recast): Block {
  if (block.type === type || !recastsOf(block.type).includes(type)) return block;
  if (isOne(SINGLE, type)) {
    const items = block.type === 'funnel' ? block.steps : 'data' in block ? block.data : [];
    return {
      ...without(block, 'data', 'steps'),
      type,
      ...(type === 'funnel' ? { steps: items } : { data: items }),
    } as unknown as Block;
  }
  const table = tableOf(block);
  if (!table) return block;
  const rest = without(block, 'data', 'steps', 'categories', 'xLabels', 'series');
  const series = colored(
    table.series.map((one) => ({ ...one, name: one.name || String(rest.title ?? '') })),
  );
  return {
    ...rest,
    type,
    k: table.k,
    ...(type === 'bars'
      ? { categories: table.labels, series: barsOf(series) }
      : { xLabels: table.labels, series: linesOf(series) }),
  } as unknown as Block;
}

export interface Named {
  name: string;
  block: Block;
}

/** The big number of a card, for a row of them or for a place of a picture. */
export function figureOf({ name, block }: Named): Kpi | null {
  if (block.type === 'kpis') return block.items[0] ?? null;
  if (block.type !== 'trend') return null;
  return { label: name, value: String(block.value), format: block.format };
}

export const isFigure = (type: string | undefined): boolean => type === 'kpis' || type === 'trend';

/** Whether the answers of a widget may be in the same chart as others. */
export const isCombinable = (type: string | undefined): boolean =>
  isFigure(type) ||
  type === 'combo' ||
  (type !== undefined && isOne(RECASTS, type) && type !== 'funnel');

const DAY = /^\d{4}-\d{2}-\d{2}/;

/** The labels of all of them. Dates go in their order, and the others as they come. */
function labelsOf(tables: Table[]): string[] {
  const all = [...new Set(tables.flatMap(({ labels }) => labels))];
  return all.every((label) => DAY.test(label)) ? all.sort() : all;
}

/**
 * The columns that a widget only has in the tooltip, over the labels of all of them. Such a number may
 * be an average or a part of something, so two of the same label are not summed: there is none.
 */
function extrasOf({ name, block, table }: Named & { table: Table }, labels: string[]): Extra[] {
  const extras = 'extras' in block ? (block.extras ?? []) : [];
  const places = labels.map((label) => {
    const at = table.labels.indexOf(label);
    return at === table.labels.lastIndexOf(label) ? at : -1;
  });
  return extras.map(({ values, ...rest }) => ({
    ...rest,
    name: `${name} · ${rest.name}`,
    values: places.map((at) => values[at] ?? null),
  }));
}

/**
 * Several widgets in one chart, which is like the first of them. `left` are the names of the ones
 * that do not go with it. Nobody clicks on the result: a point is not of one question any more.
 */
export function combine(first: Named, others: Named[]): { block: Block; left: string[] } {
  if (others.length === 0) return { block: first.block, left: [] };
  const left: string[] = [];
  if (isFigure(first.block.type)) {
    const items: Kpi[] = [];
    for (const one of [first, ...others]) {
      const figures = one.block.type === 'kpis' ? one.block.items : [figureOf(one)];
      if (figures[0])
        items.push(...(figures as Kpi[]).map((item) => without(item, 'k') as unknown as Kpi));
      else left.push(one.name);
    }
    const base = first.block.type === 'kpis' ? first.block : undefined;
    return { block: { ...base, type: 'kpis', items } as KpisBlock, left };
  }

  const base = tableOf(first.block);
  if (!base) return { block: first.block, left: others.map(({ name }) => name) };
  const placed: Array<Named & { table: Table }> = [{ ...first, table: base }];
  for (const { name, block } of others) {
    const table = tableOf(block);
    if (table) placed.push({ name, block, table });
    else left.push(name);
  }
  const labels = labelsOf(placed.map(({ table }) => table));
  const at = new Map(labels.map((label, i) => [label, i]));
  const colors = categoryColors(
    placed.flatMap(({ name, table }) =>
      table.series.map((one) => (table.series.length > 1 ? `${name} · ${one.name}` : name)),
    ),
  );
  let next = 0;
  const bars: Table['series'] = [];
  const lines: Table['series'] = [];
  for (const { name, block, table } of placed) {
    for (const { numbers, missing, format, ...rest } of table.series) {
      const values = labels.map(() => 0);
      const isThere = new Set<number>();
      table.labels.forEach((label, i) => {
        const place = at.get(label)!;
        if (missing?.includes(i)) return;
        values[place]! += numbers[i] ?? 0;
        isThere.add(place);
      });
      const gone = labels.flatMap((_, i) => (isThere.has(i) ? [] : [i]));
      (block.type === 'line' || block.type === 'area' ? lines : bars).push({
        name: table.series.length > 1 ? `${name} · ${rest.name}` : name,
        color: colors[next++],
        numbers: values,
        missing: gone.length > 0 ? gone : undefined,
        format,
      });
    }
  }
  const extras = placed.flatMap((one) => extrasOf(one, labels));
  const shared = {
    ...(({ legend, showValues, panels, axes, goals, notices }: Record<string, unknown>) => ({
      legend,
      showValues,
      panels,
      axes,
      goals,
      notices,
    }))(first.block as unknown as Record<string, unknown>),
    extras: extras.length > 0 ? extras : undefined,
    labelFormat: base.labelFormat,
    title: 'title' in first.block ? first.block.title : undefined,
  };
  if (bars.length > 0 && lines.length > 0) {
    const [bar, line] = [bars[0]!.format, lines[0]!.format];
    return {
      left,
      block: {
        ...shared,
        type: 'combo',
        categories: labels,
        bars: barsOf(bars),
        lines: linesOf(lines),
        // Money and a percentage do not go on the same axis.
        dualAxis: bar?.kind !== line?.kind || bar?.currency !== line?.currency || undefined,
      } as Block,
    };
  }
  const isArea = first.block.type === 'area';
  return {
    left,
    block: (lines.length > 0
      ? { ...shared, type: isArea ? 'area' : 'line', xLabels: labels, series: linesOf(lines) }
      : {
          ...shared,
          type: 'bars',
          categories: labels,
          series: barsOf(bars),
          horizontal: 'horizontal' in first.block ? first.block.horizontal : undefined,
          stacked: 'stacked' in first.block ? first.block.stacked : undefined,
        }) as Block,
  };
}
