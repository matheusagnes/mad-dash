/**
 * The points of a card: what somebody clicks on, and what the server says that it opens. The
 * studio, an embed and a public link do the same with them.
 */
import { placeName } from '../blocks/brazil-map';
import { formatLabel } from '../blocks/format';
import { labeled } from '../blocks/names';
import type { Block, DrillKeyRecord, PivotBlock, TableBlock } from '../blocks/types';
import type { FilterLike } from '../filters/filters';
import type { Step } from '../table/reading';

export interface Group {
  field: string;
  bucket?: string;
  label: string;
}

/** `meta.points` of a card. Nothing that is missing here is opened by the server either. */
export interface PointsMeta {
  /** What a point has a value of, by its place: "@0" is of the first one. */
  groups: Array<{ field?: string; bucket?: string; zoom?: string; filter?: string }>;
  /** Only all of the card can be opened. */
  whole?: boolean;
  /** A point may leave groups out. */
  parts?: boolean;
  metrics?: string[];
  records?: Array<{ metric: string; label: string }>;
  by?: Group[];
  /** Where a click goes straight to. */
  level?: Group;
  /** A point can be compared with everything else. */
  rest?: boolean;
  explore?: boolean;
}

export type At = Step['at'];

export interface Point {
  at: At;
  /** What the reader calls it, empty for all of the card. */
  label: string;
}

/** What was clicked, in the block as it came. */
export type Target =
  | { kind: 'item'; index: number; series?: number; data?: unknown }
  | { kind: 'row'; index: number; column: string }
  | { kind: 'cell'; rowPath: string[]; colPath: string[]; measure: string };

/** The header of a pivot for rows without a value. */
const NOTHING = '∅';

export function pointsOf(meta: { [key: string]: unknown } | undefined | null): PointsMeta | null {
  const points = meta?.points as PointsMeta | undefined;
  return points && Array.isArray(points.groups) ? points : null;
}

/** What the server calls the two sides of a comparison, which it does not know how to translate. */
const SIDES: Record<string, string> = {
  'This point': 'thisPoint',
  'The rest': 'theRest',
  'This point (% of its total)': 'thisPart',
  'The rest (% of its total)': 'theRestPart',
};

/** A comparison, with its two sides in the language of the reader. */
export function compared(block: Block, t: (key: string) => string): Block {
  return JSON.parse(JSON.stringify(block), (key, value) => {
    const side = key === 'name' || key === 'label' ? SIDES[value as string] : undefined;
    return side ? t(side) : value;
  }) as Block;
}

/** Whether the menu of the card would have something in it. */
export function opensSomething(points: PointsMeta | null): points is PointsMeta {
  if (!points) return false;
  return (
    [points.records, points.by].some((list) => list?.length) ||
    points.level !== undefined ||
    points.explore === true ||
    points.groups.some((group) => group.zoom || group.filter)
  );
}

export const WHOLE: Point = { at: {}, label: '' };

/** The point that was clicked, or null when it is not one that the server would find. */
export function pointOf(block: Block, target: Target, points: PointsMeta): Point | null {
  const found = keysOf(block, target);
  if (!found) return null;
  const at: At = {};
  for (const [name, value] of Object.entries(found)) {
    if (name.startsWith('@')) at[name] = value;
  }
  const metric = target.kind === 'row' ? target.column : found['#'];
  const isMetric = typeof metric === 'string' && points.metrics?.includes(metric);
  const placed = Object.keys(at).length;
  if (
    points.groups.length > 0 &&
    (placed === 0 || (!points.parts && placed < points.groups.length))
  )
    return null;
  return {
    at: isMetric ? { ...at, '#': metric } : at,
    label: placed ? labelOf(block, target) || '—' : '',
  };
}

function keysOf(block: Block, target: Target): DrillKeyRecord | undefined {
  if (target.kind === 'row') return block.type === 'table' ? block.k?.[target.index] : undefined;
  if (target.kind === 'cell') return block.type === 'pivot' ? cellKeys(block, target) : undefined;
  const { index, series, data } = target;
  switch (block.type) {
    case 'kpis':
      return block.items[index]?.k;
    case 'bar':
    case 'donut':
    case 'pie':
    case 'map_br':
      return block.data[index]?.k;
    case 'map_points':
      return block.pins[index]?.k;
    case 'funnel':
    case 'waterfall':
      return block.steps[index]?.k;
    case 'gantt':
      return block.tasks[index]?.k;
    case 'bars':
    case 'line':
    case 'area':
    case 'combo':
      // Without its series, it is the whole of the label.
      return (
        block.k && {
          ...block.k[index],
          ...(series === undefined ? {} : seriesOf(block)[series]?.k),
        }
      );
    case 'heatmap':
    case 'calendar':
    case 'boxplot':
    case 'treemap':
    case 'sunburst':
    case 'sankey':
      return (data as { k?: DrillKeyRecord } | undefined)?.k;
    default:
      return undefined;
  }
}

/** In the order that the chart draws them. */
function seriesOf(block: Block): Array<{ name: string; k?: DrillKeyRecord }> {
  if (block.type === 'combo') return [...block.bars, ...block.lines];
  return block.type === 'bars' || block.type === 'line' || block.type === 'area'
    ? block.series
    : [];
}

function cellKeys(
  block: PivotBlock,
  { rowPath, colPath, measure }: Extract<Target, { kind: 'cell' }>,
): DrillKeyRecord {
  const keys: DrillKeyRecord = { '#': measure };
  const put = (path: string[], first: number) =>
    path.forEach((value, depth) => {
      keys[`@${first + depth}`] = value === NOTHING ? null : value;
    });
  put(rowPath, 0);
  put(colPath, block.rowFields.length);
  return keys;
}

function labelOf(sent: Block, target: Target): string {
  const join = (parts: Array<string | undefined>) => parts.filter(Boolean).join(' · ');
  if (target.kind === 'row') return rowLabel(sent as TableBlock, target.index);
  if (target.kind === 'cell') {
    const { rowFormats, colFormats } = sent as PivotBlock;
    return join([
      ...target.rowPath.map((value, depth) => formatLabel(value, rowFormats?.[depth])),
      ...target.colPath.map((value, depth) => formatLabel(value, colFormats?.[depth])),
    ]);
  }
  const block = labeled(sent);
  const { index, series, data } = target;
  const many = seriesOf(block);
  const name = series !== undefined && many.length > 1 ? many[series]?.name : undefined;
  switch (block.type) {
    case 'bar':
    case 'donut':
    case 'pie':
      return block.data[index]?.label ?? '';
    case 'map_br': {
      const place = block.data[index];
      return place ? placeName(place) : '';
    }
    case 'map_points':
      return block.pins[index]?.label ?? '';
    case 'funnel':
    case 'waterfall':
      return block.steps[index]?.label ?? '';
    case 'gantt':
      return block.tasks[index]?.label ?? '';
    case 'bars':
    case 'combo':
      return join([block.categories[index], name]);
    case 'line':
    case 'area':
      return join([block.xLabels[index], name]);
    default:
      return join(
        placesOf((data as { k?: DrillKeyRecord } | undefined)?.k ?? {}).map((value) =>
          formatLabel(value, null),
        ),
      );
  }
}

function placesOf(keys: DrillKeyRecord): string[] {
  return Object.entries(keys)
    .filter(([name, value]) => name.startsWith('@') && value !== null)
    .map(([, value]) => String(value));
}

/** The groups of the row as the table writes them. */
function rowLabel(block: TableBlock, index: number): string {
  const row = block.rows[index] ?? {};
  return placesOf(block.k?.[index] ?? {})
    .map((value) => {
      const column = block.columns.find(({ key }) => String(row[key]) === value);
      return formatLabel(value, column?.format);
    })
    .join(' · ');
}

const MOST_LISTED = 200;

/** The points of a chart one by one, for who does not click on a drawing. */
export function listed(block: Block, points: PointsMeta): Point[] {
  const items = (length: number, many = 1): Target[] =>
    Array.from({ length: Math.min(length * many, MOST_LISTED) }, (_, i) => ({
      kind: 'item',
      index: Math.floor(i / many),
      series: many > 1 || seriesOf(block).length > 0 ? i % many : undefined,
    }));
  const targets = (): Target[] => {
    switch (block.type) {
      case 'bar':
      case 'donut':
      case 'pie':
      case 'map_br':
        return items(block.data.length);
      case 'map_points':
        return items(block.pins.length);
      case 'funnel':
      case 'waterfall':
        return items(block.steps.length);
      case 'bars':
        return items(block.categories.length, block.series.length);
      case 'combo':
        return items(block.categories.length, block.bars.length + block.lines.length);
      case 'line':
      case 'area':
        return items(block.xLabels.length, block.series.length);
      default:
        return [];
    }
  };
  if (points.groups.length === 0) return [];
  return targets().flatMap((target) => pointOf(block, target, points) ?? []);
}

/** Whether there is a menu without a click on the drawing. */
export function hasMenu(block: Block | undefined, meta: Parameters<typeof pointsOf>[0]): boolean {
  const points = pointsOf(meta);
  return !!block && opensSomething(points) && (!!points.parts || listed(block, points).length > 0);
}

/** The filters of the dashboard that the values of a point go into. */
export function filtersOf(
  point: Point,
  points: PointsMeta,
  filters: FilterLike[],
): Record<string, string> {
  const values: Record<string, string> = {};
  points.groups.forEach(({ filter: key, bucket }, place) => {
    const def = filters.find((one) => one.key === key);
    const value = point.at[`@${place}`];
    if (!def || value === undefined || value === null) return;
    const text = String(value);
    if (def.type === 'date_range') values[def.key] = daysOf(text.slice(0, 10), bucket);
    // The list is written with commas, so a value with one would be two.
    else if (!def.multiple || !text.includes(',')) values[def.key] = text;
  });
  return values;
}

/** The first and the last day of a period that begins on a day. */
function daysOf(day: string, bucket: string | undefined): string {
  const [year = 0, month = 1, date = 1] = day.split('-').map(Number);
  const months = { month: 1, quarter: 3, year: 12 }[bucket ?? ''];
  const last = months
    ? new Date(Date.UTC(year, month - 1 + months, 0))
    : new Date(Date.UTC(year, month - 1, date + (bucket === 'week' ? 6 : 0)));
  return `${day}..${last.toISOString().slice(0, 10)}`;
}

/** The point with only one of its groups, when it may leave the others out. */
export function onlyAt(point: Point, place: number, points: PointsMeta): At {
  const name = `@${place}`;
  const value = point.at[name];
  return points.parts && value !== undefined ? { [name]: value } : point.at;
}

type Say = (key: string, values?: Record<string, string>) => string;

/** The name of a group with its period, when that is not already in the name. */
export function groupName(t: Say, label: string, bucket: string | undefined): string {
  const isPeriod = ['hour', 'day', 'week', 'month', 'quarter', 'year'].includes(bucket ?? '');
  return isPeriod ? t('groupBy', { group: label, period: t(`period.${bucket}`) }) : label;
}
