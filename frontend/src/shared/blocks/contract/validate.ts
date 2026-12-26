import type { OutlineFile } from '../brazil-map';
import { categoryColor } from '../category-color';
import { parsePace, parsePeriodGoal } from '../period-goal';
// Runtime block validation (no deps).
//
// Guards the rich-block contract so a malformed block from the server is
// dropped cleanly instead of crashing a renderer. Used on every incoming
// block payload before it reaches BlockRenderer.

import type {
  AreaSeries,
  Axes,
  BadgeItem,
  BarDatum,
  BarsSeries,
  Block,
  BlockEvent,
  EventNumber,
  Comparison,
  BlockFormat,
  BlockSource,
  Box,
  CalendarDay,
  CalloutIntent,
  ConfirmBlock,
  DetailItem,
  DonutDatum,
  Extra,
  DrillKeyRecord,
  FunnelStep,
  GanttTask,
  GaugeZone,
  Kpi,
  LineSeries,
  ListItem,
  Look,
  MapBrDatum,
  MapPinDatum,
  Notice,
  PivotBlock,
  PivotMeasure,
  PivotRowSubtotal,
  ProgressItem,
  SankeyLink,
  ScatterPoint,
  Shown,
  StageAnnotation,
  StageStep,
  TableColumn,
  TableGrid,
  Target,
  TimelineItem,
  Tone,
  TreeNode,
  TrendLine,
  WaterfallStep,
} from '../types';

const TONES: Tone[] = ['pos', 'warn', 'neg', 'neutral'];

function isObj(x: unknown): x is Record<string, unknown> {
  return typeof x === 'object' && x !== null && !Array.isArray(x);
}
function str(x: unknown): string | undefined {
  return typeof x === 'string' ? x : undefined;
}
function num(x: unknown): number | undefined {
  if (typeof x === 'number' && Number.isFinite(x)) return x;
  if (typeof x === 'string' && x.trim() !== '' && Number.isFinite(Number(x))) return Number(x);
  return undefined;
}
function tone(x: unknown): Tone | undefined {
  return typeof x === 'string' && (TONES as string[]).includes(x) ? (x as Tone) : undefined;
}
function arr(x: unknown): unknown[] {
  return Array.isArray(x) ? x : [];
}
/** One of a closed set, or undefined. Mirror of engine/block. */
function oneOf<T extends string>(x: unknown, allowed: readonly T[]): T | undefined {
  return typeof x === 'string' && (allowed as readonly string[]).includes(x) ? (x as T) : undefined;
}
/**
 * A CSS color a block may carry — mirror of engine/block. The
 * allowlist exists because these values land in a `style` attribute and in
 * ECharts options: `url(...)`, `expression(...)` and anything else exotic must
 * never survive. `var(--token)` is the PREFERRED form (it re-themes with dark
 * mode); a literal hex / rgb() / hsl() / bare CSS name is the escape hatch.
 */
const CSS_COLOR =
  /^(#[0-9a-f]{3,8}|var\(--[a-z0-9-]+\)|(rgb|rgba|hsl|hsla)\(\s*[0-9.,%/\sdegar]+\s*\)|[a-z]{3,20})$/i;
export function cssColor(x: unknown): string | undefined {
  if (typeof x !== 'string') return undefined;
  const c = x.trim();
  return CSS_COLOR.test(c) ? c : undefined;
}
const FORMAT_KINDS = [
  'number',
  'currency',
  'percent',
  'duration',
  'date',
  'url',
  'email',
  'image',
  'weekday',
  'month',
  'hour',
  'range',
];
const TIME_UNITS = ['milliseconds', 'seconds', 'minutes', 'hours', 'days'] as const;
const DATE_STYLES = [
  'short',
  'medium',
  'long',
  'weekday',
  'day_month',
  'month',
  'month_long',
  'quarter',
  'year',
] as const;
/**
 * Presentation descriptor — mirror of engine/block.
 * An unknown/absent kind drops the WHOLE descriptor (a hint no renderer
 * understands is worse than none); each option degrades on its own, so a bad
 * `decimals` still leaves a usable kind.
 */
function blockFormat(x: unknown): BlockFormat | undefined {
  if (!isObj(x)) return undefined;
  const kind = str(x.kind);
  if (kind === undefined || !FORMAT_KINDS.includes(kind)) return undefined;
  const currency = str(x.currency);
  const decimals = x.decimals;
  const step = num(x.step);
  if (kind === 'range' && !(step !== undefined && step > 0)) return undefined;
  return {
    kind: kind as BlockFormat['kind'],
    currency:
      currency !== undefined && /^[A-Za-z]{3}$/.test(currency) ? currency.toUpperCase() : undefined,
    decimals:
      typeof decimals === 'number' && Number.isInteger(decimals) && decimals >= 0 && decimals <= 6
        ? decimals
        : undefined,
    compact: x.compact === true ? true : undefined,
    noSum: x.noSum === true ? true : undefined,
    signed: x.signed === true ? true : undefined,
    ...(kind === 'range' ? { step } : {}),
    prefix: str(x.prefix),
    suffix: str(x.suffix),
    scale: num(x.scale),
    unit: oneOf(x.unit, TIME_UNITS),
    date: oneOf(x.date, DATE_STYLES),
  };
}
function tableGrid(x: unknown, keys: Set<string>): TableGrid | undefined {
  if (!isObj(x)) return undefined;
  const freeze = num(x.freeze);
  const widths = Object.entries(numbersByKey(x.widths) ?? {}).filter(([key]) => keys.has(key));
  return {
    freeze: freeze !== undefined && freeze >= 0 && freeze <= 5 ? freeze : undefined,
    stripes: x.stripes === true,
    numbers: x.numbers === true,
    wrap: x.wrap === true,
    list: x.list === true,
    widths: Object.fromEntries(widths),
  };
}
function formats(x: unknown, length: number): Array<BlockFormat | null> | undefined {
  const list = arr(x).map((f) => blockFormat(f) ?? null);
  return list.length === length && list.some(Boolean) ? list : undefined;
}
const LEGENDS = ['auto', 'bottom', 'right', 'off'] as const;
function shown(raw: Record<string, unknown>): Shown {
  return {
    legend: oneOf(raw.legend, LEGENDS),
    showValues: raw.showValues === true ? true : undefined,
    panels: raw.panels === true ? true : undefined,
  };
}
function axes(x: unknown): Axes | undefined {
  if (!isObj(x)) return undefined;
  return {
    x: str(x.x),
    y: str(x.y),
    min: num(x.min),
    max: num(x.max),
    zero: x.zero === false ? false : undefined,
    scale: x.scale === 'log' || x.scale === 'power' ? x.scale : undefined,
    ticks: num(x.ticks),
  };
}
/** All of them numbers, or undefined: one left out would move the others. */
function numbers(x: unknown, length?: number): number[] | undefined {
  if (!Array.isArray(x) || (length !== undefined && x.length !== length)) return undefined;
  return x.every((n): n is number => typeof n === 'number' && Number.isFinite(n)) ? x : undefined;
}
function targets(x: unknown): Target[] | undefined {
  const list = arr(x).flatMap((g): Target[] => {
    if (!isObj(g)) return [];
    const value = num(g.value);
    const values = numbers(g.values);
    if (value === undefined && values === undefined) return [];
    return [
      {
        label: str(g.label),
        value,
        values,
        missing: places(g.missing, values?.length ?? 0),
        format: blockFormat(g.format),
      },
    ];
  });
  return list.length > 0 ? list : undefined;
}
function guides(raw: Record<string, unknown>) {
  const trendLines = arr(raw.trendLines).flatMap((l): TrendLine[] => {
    const points = isObj(l) ? numbers(l.points) : undefined;
    return isObj(l) && points
      ? [{ name: str(l.name) ?? '', color: cssColor(l.color), points }]
      : [];
  });
  return {
    ...shown(raw),
    axes: axes(raw.axes),
    goals: targets(raw.goals),
    trendLines: trendLines.length > 0 ? trendLines : undefined,
  };
}
/** The outlines are checked by who draws them (see brazil-map). */
function drawing(x: unknown): OutlineFile | undefined {
  if (!isObj(x) || typeof x.view !== 'string') return undefined;
  const places = arr(x.places).filter(
    (place): place is string[] =>
      Array.isArray(place) && place.length >= 3 && place.every((part) => typeof part === 'string'),
  );
  return places.length > 0 ? { view: x.view, places } : undefined;
}

function look(x: unknown): Look | null {
  if (!isObj(x)) return null;
  const strength = num(x.strength);
  const bar = numbers(x.bar, 2);
  const out: Look = {
    tone: tone(x.tone),
    label: str(x.label),
    strength: strength === undefined ? undefined : Math.min(1, Math.max(0, strength)),
    bar: bar && [bar[0]!, bar[1]!],
  };
  return out.tone || out.strength !== undefined || out.bar ? out : null;
}
/** One entry for each place, or undefined when they do not match. */
function matrix<T>(
  x: unknown,
  rows: number,
  columns: number,
  each: (v: unknown) => T,
): T[][] | undefined {
  const all = arr(x).map((row) => arr(row).map(each));
  return all.length === rows && all.every((row) => row.length === columns) ? all : undefined;
}
function notices(x: unknown): Notice[] | undefined {
  const list = arr(x).flatMap((n): Notice[] => {
    const reason = isObj(n) ? str(n.reason) : undefined;
    return isObj(n) && reason
      ? [{ reason, count: num(n.count), examples: strings(n.examples) }]
      : [];
  });
  return list.length > 0 ? list : undefined;
}
function strings(x: unknown): string[] {
  return arr(x).filter((s): s is string => typeof s === 'string');
}
function key(x: unknown): DrillKeyRecord | undefined {
  const k = drillKeyRecord(x);
  return Object.keys(k).length ? k : undefined;
}
const DAY = /^\d{4}-\d{2}-\d{2}/;
function day(x: unknown): string | undefined {
  return typeof x === 'string' && DAY.test(x) ? x.slice(0, 10) : undefined;
}
function treeNodes(x: unknown, depth = 0): TreeNode[] {
  return arr(x).flatMap((n): TreeNode[] => {
    if (!isObj(n)) return [];
    const label = str(n.label);
    const value = num(n.value);
    if (label === undefined || value === undefined) return [];
    const children = depth < 5 ? treeNodes(n.children, depth + 1) : [];
    return [
      {
        label,
        value,
        color: cssColor(n.color),
        children: children.length > 0 ? children : undefined,
        k: key(n.k),
      },
    ];
  });
}
/** The series of a chart of bars, whose names and colors are always there. */
function barsSeries(x: unknown): BarsSeries[] {
  return arr(x).flatMap((s): BarsSeries[] => {
    if (!isObj(s)) return [];
    const name = str(s.name);
    const values = arr(s.values)
      .map(num)
      .filter((n): n is number => n !== undefined);
    if (name === undefined || values.length === 0) return [];
    return [
      {
        name,
        color: str(s.color) ?? categoryColor(name),
        values,
        missing: places(s.missing, values.length),
        shares: numbers(s.shares, values.length),
        format: blockFormat(s.format),
        k: key(s.k),
      },
    ];
  });
}
/** Indexes of a list, or undefined when there are none. */
function places(x: unknown, length: number): number[] | undefined {
  const list = arr(x).filter(
    (i): i is number => typeof i === 'number' && Number.isInteger(i) && i >= 0 && i < length,
  );
  return list.length > 0 ? list : undefined;
}
function comparisons(x: unknown): Comparison[] | undefined {
  const list = arr(x).flatMap((item): Comparison[] => {
    if (!isObj(item)) return [];
    const label = str(item.label);
    const value = str(item.value);
    if (label === undefined || value === undefined) return [];
    return [
      {
        label,
        value,
        format: blockFormat(item.format),
        dir: oneOf(item.dir, ['up', 'down'] as const),
        tone: item.tone === undefined ? undefined : tone(item.tone),
        goal: item.goal === true ? true : undefined,
        reached: num(item.reached),
      },
    ];
  });
  return list.length > 0 ? list : undefined;
}
/** Numbers by column key; whatever is not one is dropped. */
function numbersByKey(x: unknown): Record<string, number> | undefined {
  if (!isObj(x)) return undefined;
  return Object.fromEntries(
    Object.entries(x).filter((entry): entry is [string, number] => Number.isFinite(entry[1])),
  );
}
function badge(x: unknown): BadgeItem | undefined {
  if (!isObj(x)) return undefined;
  const label = str(x.label);
  if (label === undefined) return undefined;
  return { label, tone: tone(x.tone) };
}

/** One drill-key record: string keys → scalar values, everything else dropped.
 *  Mirror of engine/block. Only the place of a point ("@0") may be without a value. */
function drillKeyRecord(x: unknown): DrillKeyRecord {
  if (!isObj(x)) return {};
  const out: DrillKeyRecord = {};
  for (const [key, value] of Object.entries(x)) {
    if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
      out[key] = value;
    } else if (value === null && key.startsWith('@')) {
      out[key] = null;
    }
  }
  return out;
}

/** Block-level drill-key list: must align 1:1 with the block's data axis or it
 *  is dropped entirely (a shifted key would filter the wrong value — worse
 *  than no drill). Invalid entries normalize to `{}` so alignment survives
 *  (one may come as `[]`). */
function drillKeyList(x: unknown, len: number): DrillKeyRecord[] | undefined {
  if (!Array.isArray(x) || x.length !== len || len === 0) return undefined;
  return x.map(drillKeyRecord);
}

/** Pivot axis drill-key names: exactly `len` entries, each a string (`as`
 *  name) or null (dimension outside the emit plan). Mirror of
 *  engine/block. */
function keyTuple(x: unknown, len: number): Array<string | null> | undefined {
  if (!Array.isArray(x) || x.length !== len || len === 0) return undefined;
  const out: Array<string | null> = [];
  for (const v of x) {
    if (v !== null && typeof v !== 'string') return undefined;
    out.push(v);
  }
  return out;
}

let confirmSeq = 1;
let dashSeq = 1;

/**
 * Passthrough of the provenance metadata (`id`, `source`) attached by the
 * emitting runtime. The switch rebuilds each block field by field, so without
 * this the id/source would be discarded — and in-place replacement/replay
 * would never work. Confirm is excluded: it manages its own id and never
 * carries a source.
 */
function withMeta(raw: Record<string, unknown>, block: Block): Block {
  // confirm and dashboard manage their own id and never carry a source
  // (a dashboard aggregates N sources — provenance is per widget, not the set).
  if (block.type === 'confirm' || block.type === 'dashboard') return block;
  const out = block as Block & {
    id?: string;
    source?: BlockSource;
    events?: BlockEvent[];
    eventsDropped?: number;
  };
  const id = str(raw.id);
  if (id !== undefined) out.id = id;
  const s = raw.source;
  if (isObj(s)) {
    const tool = str(s.tool);
    if (tool !== undefined) {
      out.source = { tool, args: isObj(s.args) ? (s.args as Record<string, unknown>) : {} };
    }
  }
  if (block.type !== 'badges' && block.type !== 'callout') {
    block.labelFormat = blockFormat(raw.labelFormat);
    block.seriesFormat = blockFormat(raw.seriesFormat);
    block.notices = notices(raw.notices);
    const extras = arr(raw.extras).flatMap((x): Extra[] =>
      isObj(x) && typeof x.name === 'string'
        ? [
            {
              name: x.name,
              values: arr(x.values).map((v) => num(v) ?? null),
              format: blockFormat(x.format),
            },
          ]
        : [],
    );
    if (extras.length > 0) block.extras = extras;
  }
  const events = blockEvents(raw.events);
  if (events !== undefined) {
    out.events = events;
    const dropped = num(raw.eventsDropped);
    if (dropped !== undefined && dropped > 0) out.eventsDropped = Math.trunc(dropped);
  }
  return out;
}

function eventNumber(x: unknown): EventNumber | undefined {
  if (!isObj(x)) return undefined;
  const label = str(x.label);
  const value = num(x.value);
  if (label === undefined || value === undefined) return undefined;
  return { label, value, format: blockFormat(x.format), target: num(x.target) };
}

/**
 * Timeline event markers — mirror of the `events` key
 * App\Services\Timelines\TimelineAnnotator attaches.
 *
 * Handled here rather than per block type for the same reason `id`/`source`
 * are: it rides on every block the annotator can reach (line/area/bar/bars/
 * combo/trend) and the per-type switch above rebuilds blocks field by field,
 * so anything not copied here is discarded.
 *
 * An event missing an id, a title or a usable `x` is DROPPED rather than
 * defaulted: a marker at position 0 that should have been position 9 is a
 * confident lie, and no marker is always better than a wrong one.
 */
function blockEvents(x: unknown): BlockEvent[] | undefined {
  const events = arr(x)
    .map((e): BlockEvent | null => {
      if (!isObj(e)) return null;
      const id = str(e.id);
      const title = str(e.title);
      const date = str(e.date);
      const at = num(e.x);
      if (id === undefined || title === undefined || date === undefined) return null;
      if (at === undefined || !Number.isInteger(at) || at < 0) return null;
      return {
        id,
        x: at,
        title,
        description: str(e.description),
        date,
        allDay: e.allDay === false ? false : undefined,
        color: cssColor(e.color),
        icon: str(e.icon),
        timeline: str(e.timeline),
        number: eventNumber(e.number),
      };
    })
    .filter((e): e is BlockEvent => e !== null);

  return events.length === 0 ? undefined : events;
}

/**
 * Validate/normalize an unknown value into a Block, or null if unusable.
 * Invalid items inside arrays are dropped; a block with no usable items is null.
 */
export function validateBlock(raw: unknown): Block | null {
  if (!isObj(raw)) return null;
  const block = buildBlock(raw);
  return block === null ? null : withMeta(raw, block);
}

/** A dense string tuple of exactly `len` entries, or null. */
function strTuple(x: unknown, len: number): string[] | null {
  if (!Array.isArray(x) || x.length !== len) return null;
  const out: string[] = [];
  for (const v of x) {
    const s = str(v);
    if (s === undefined) return null;
    out.push(s);
  }
  return out;
}

/** A dense numeric-or-null row of exactly `len` entries, or null if misaligned.
 *  Non-numeric garbage inside becomes an empty cell (null), not a drop. */
function cellRow(x: unknown, len: number): Array<number | null> | null {
  if (!Array.isArray(x) || x.length !== len) return null;
  return x.map((v) => (v == null ? null : (num(v) ?? null)));
}

/** One format or null for each field of an axis; a list of another size is dropped. */
function headerFormats(
  raw: Record<string, unknown>,
  key: 'rowFormats' | 'colFormats',
  size: number,
): Partial<Pick<PivotBlock, 'rowFormats' | 'colFormats'>> {
  const list = raw[key];
  if (!Array.isArray(list) || list.length !== size) return {};
  return { [key]: list.map((format) => blockFormat(format) ?? null) };
}

/**
 * Validate/normalize a pivot block (dense matrix from backend/engine/block).
 * The matrix is all-or-nothing: a misaligned axis/cells shape drops the whole
 * block (partial pivots would render lies). Optional totals/subtotals degrade
 * individually — an invalid one is dropped while the body still renders.
 */
export function validatePivot(raw: Record<string, unknown>): PivotBlock | null {
  const strArr = (x: unknown) =>
    arr(x)
      .map(str)
      .filter((s): s is string => s !== undefined);
  const rowFields = strArr(raw.rowFields);
  const colFields = strArr(raw.colFields);

  const measures = arr(raw.measures)
    .map((m): PivotMeasure | null => {
      if (!isObj(m)) return null;
      const key = str(m.key);
      if (key === undefined) return null;
      return { key, label: str(m.label) ?? key, format: blockFormat(m.format) };
    })
    .filter((m): m is PivotMeasure => m !== null);
  if (!measures.length) return null;

  const rowHeaders: string[][] = [];
  for (const t of arr(raw.rowHeaders)) {
    const tuple = strTuple(t, rowFields.length);
    if (tuple === null) return null;
    rowHeaders.push(tuple);
  }
  if (!rowHeaders.length) return null;

  let colHeaders: string[][] = [];
  for (const t of arr(raw.colHeaders)) {
    const tuple = strTuple(t, colFields.length);
    if (tuple === null) return null;
    colHeaders.push(tuple);
  }
  if (colFields.length === 0) {
    // Degenerate 0-col pivot: normalize to exactly one empty column group.
    colHeaders = [[]];
  } else if (!colHeaders.length) {
    return null;
  }

  const width = colHeaders.length * measures.length;
  const cells: Array<Array<number | null>> = [];
  for (const r of arr(raw.cells)) {
    const row = cellRow(r, width);
    if (row === null) return null;
    cells.push(row);
  }
  if (cells.length !== rowHeaders.length) return null;

  let rowTotals: Array<Array<number | null>> | undefined;
  if (Array.isArray(raw.rowTotals)) {
    const rt = raw.rowTotals.map((r) => cellRow(r, measures.length));
    rowTotals =
      rt.length === rowHeaders.length && rt.every((r): r is Array<number | null> => r !== null)
        ? (rt as Array<Array<number | null>>)
        : undefined;
  }

  const colTotals = cellRow(raw.colTotals, width) ?? undefined;
  const grandTotal = cellRow(raw.grandTotal, measures.length) ?? undefined;

  const rowSubtotals = arr(raw.rowSubtotals)
    .map((s): PivotRowSubtotal | null => {
      if (!isObj(s)) return null;
      const path = strArr(s.path);
      if (path.length < 1 || path.length >= rowFields.length) return null;
      const sc = cellRow(s.cells, width);
      if (sc === null) return null;
      return { path, cells: sc, total: cellRow(s.total, measures.length) ?? undefined };
    })
    .filter((s): s is PivotRowSubtotal => s !== null);

  return {
    type: 'pivot',
    title: str(raw.title),
    rowFields,
    colFields,
    ...headerFormats(raw, 'rowFormats', rowFields.length),
    ...headerFormats(raw, 'colFormats', colFields.length),
    rowHeaders,
    colHeaders,
    measures,
    cells,
    rowTotals,
    colTotals,
    grandTotal,
    rowSubtotals: rowSubtotals.length ? rowSubtotals : undefined,
    // Drill key names per axis depth — the header tuples already carry the
    // stringified raw values, so paths + these names are all a click needs.
    kRowKeys: keyTuple(raw.kRowKeys, rowFields.length),
    kColKeys: keyTuple(raw.kColKeys, colFields.length),
    rowFormats: formats(raw.rowFormats, rowFields.length),
    colFormats: formats(raw.colFormats, colFields.length),
    looks: matrix(raw.looks, rowHeaders.length, width, look),
  };
}

function buildBlock(raw: Record<string, unknown>): Block | null {
  switch (raw.type) {
    case 'kpis': {
      const items = arr(raw.items)
        .map((it): Kpi | null => {
          if (!isObj(it)) return null;
          const label = str(it.label);
          const value = str(it.value);
          if (label === undefined || value === undefined) return null;
          return {
            label,
            value,
            sub: str(it.sub),
            delta: str(it.delta),
            dir: it.dir === 'down' ? 'down' : it.dir === 'up' ? 'up' : undefined,
            tone: tone(it.tone),
            format: blockFormat(it.format),
            info: str(it.info),
            color: cssColor(it.color),
            comparisons: comparisons(it.comparisons),
            look: look(it.look) ?? undefined,
            k: key(it.k),
          };
        })
        .filter((x): x is Kpi => x !== null);
      if (!items.length) return null;
      const cols = num(raw.columns);
      return {
        type: 'kpis',
        items,
        variant: oneOf(raw.variant, ['plain', 'boxed'] as const),
        columns: cols === undefined ? undefined : Math.max(1, Math.min(6, Math.trunc(cols))),
        emptyText: str(raw.emptyText),
      };
    }

    case 'bar': {
      const data = arr(raw.data)
        .map((d): BarDatum | null => {
          if (!isObj(d)) return null;
          const label = str(d.label);
          const value = num(d.value);
          if (label === undefined || value === undefined) return null;
          const k = drillKeyRecord(d.k);
          return { label, value, color: str(d.color), k: Object.keys(k).length ? k : undefined };
        })
        .filter((x): x is BarDatum => x !== null);
      return data.length
        ? {
            type: 'bar',
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            horizontal: raw.horizontal === true,
            ...(raw.histogram === true ? { histogram: true } : {}),
            data,
            ...guides(raw),
          }
        : null;
    }

    case 'line': {
      const xLabels = arr(raw.xLabels)
        .map(str)
        .filter((s): s is string => s !== undefined);
      const series = arr(raw.series)
        .map((s): LineSeries | null => {
          if (!isObj(s)) return null;
          const name = str(s.name);
          const points = arr(s.points)
            .map(num)
            .filter((n): n is number => n !== undefined);
          if (name === undefined || points.length === 0) return null;
          return {
            name,
            color: str(s.color) ?? categoryColor(name),
            points,
            missing: places(s.missing, points.length),
            dashed: s.dashed === true,
            area: s.area === true,
            format: blockFormat(s.format),
            k: key(s.k),
          };
        })
        .filter((x): x is LineSeries => x !== null);
      return xLabels.length && series.length
        ? {
            type: 'line',
            ...guides(raw),
            title: str(raw.title),
            unit: str(raw.unit),
            xLabels,
            series,
            k: drillKeyList(raw.k, xLabels.length),
          }
        : null;
    }

    case 'donut':
    case 'pie': {
      const data = arr(raw.data)
        .map((d): DonutDatum | null => {
          if (!isObj(d)) return null;
          const label = str(d.label);
          const value = num(d.value);
          if (label === undefined || value === undefined) return null;
          const k = drillKeyRecord(d.k);
          return { label, value, color: str(d.color), k: Object.keys(k).length ? k : undefined };
        })
        .filter((x): x is DonutDatum => x !== null);
      return data.length
        ? {
            type: raw.type,
            ...shown(raw),
            title: str(raw.title),
            centerValue: str(raw.centerValue),
            centerLabel: str(raw.centerLabel),
            format: blockFormat(raw.format),
            data,
          }
        : null;
    }

    case 'table': {
      const columns = arr(raw.columns)
        .map((c): TableColumn | null => {
          if (!isObj(c)) return null;
          const key = str(c.key);
          const label = str(c.label);
          if (key === undefined || label === undefined) return null;
          return {
            key,
            label,
            align: c.align === 'right' ? 'right' : c.align === 'left' ? 'left' : undefined,
            mono: c.mono === true,
            strong: c.strong === true,
            type: c.type === 'badge' ? 'badge' : undefined,
            format: blockFormat(c.format),
          };
        })
        .filter((x): x is TableColumn => x !== null);
      const rows = arr(raw.rows).filter(isObj) as Array<
        Record<string, string | number | BadgeItem>
      >;
      if (!columns.length) return null;
      const keys = new Set(columns.map((c) => c.key));
      const groupBy = str(raw.groupBy);
      const totals = arr(raw.totals)
        .map(str)
        .filter((k): k is string => k !== undefined && keys.has(k));
      // Coercion: a summable-column cell that arrived as a numeric string
      // becomes a number (without this the subtotal ignores the row).
      if (totals.length) {
        for (const row of rows) {
          for (const k of totals) {
            const v = row[k];
            const n = typeof v === 'string' ? num(v) : undefined;
            if (n !== undefined) row[k] = n;
          }
        }
      }
      return {
        type: 'table',
        title: str(raw.title),
        note: str(raw.note),
        columns,
        rows,
        groupBy: groupBy !== undefined && keys.has(groupBy) ? groupBy : undefined,
        totals: totals.length ? totals : undefined,
        grandTotal: raw.grandTotal === false ? false : undefined,
        grid: tableGrid(raw.grid, keys),
        totalRow: numbersByKey(raw.totalRow),
        subtotalRows: arr(raw.subtotalRows)
          .filter(isObj)
          .map((row) => ({ group: str(row.group) ?? '', values: numbersByKey(row.values) ?? {} })),
        sums: numbersByKey(raw.sums),
        looks: arr(raw.looks).flatMap((l) => {
          const col = isObj(l) ? str(l.col) : undefined;
          const cells = isObj(l) ? arr(l.cells).map(look) : [];
          return col !== undefined && cells.length === rows.length ? [{ col, cells }] : [];
        }),
        // Block-level drill keys aligned with rows (a per-row `k` would
        // collide with a result column named "k").
        k: drillKeyList(raw.k, rows.length),
      };
    }

    case 'list': {
      const items = arr(raw.items)
        .map((it): ListItem | null => {
          if (!isObj(it)) return null;
          const title = str(it.title);
          if (title === undefined) return null;
          return {
            title,
            sub: str(it.sub),
            right: str(it.right),
            badge: badge(it.badge),
            values: Array.isArray(it.values)
              ? it.values.map((v) =>
                  typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean'
                    ? v
                    : null,
                )
              : undefined,
          };
        })
        .filter((x): x is ListItem => x !== null);
      return items.length
        ? {
            type: 'list',
            title: str(raw.title),
            items,
            format: blockFormat(raw.format),
            template: str(raw.template),
            fields: arr(raw.fields).flatMap((f) =>
              isObj(f) && typeof f.key === 'string'
                ? [{ key: f.key, format: blockFormat(f.format) }]
                : [],
            ),
          }
        : null;
    }

    case 'badges': {
      const items = arr(raw.items)
        .map(badge)
        .filter((x): x is BadgeItem => x !== undefined);
      return items.length ? { type: 'badges', items } : null;
    }

    case 'confirm': {
      const toolName = str(raw.tool);
      const title = str(raw.title);
      if (toolName === undefined || title === undefined) return null;
      const fields = arr(raw.fields)
        .map((f) => {
          if (!isObj(f)) return null;
          const k = str(f.k);
          const v = str(f.v);
          if (k === undefined || v === undefined) return null;
          return { k, v };
        })
        .filter((x): x is { k: string; v: string } => x !== null);
      const block: ConfirmBlock = {
        type: 'confirm',
        id: str(raw.id) ?? `confirm-${confirmSeq++}`,
        tool: toolName,
        title,
        desc: str(raw.desc),
        danger: raw.danger === true,
        fields,
        confirmLabel: str(raw.confirmLabel),
      };
      return block;
    }

    case 'area': {
      const xLabels = arr(raw.xLabels)
        .map(str)
        .filter((s): s is string => s !== undefined);
      const series = arr(raw.series)
        .map((s): AreaSeries | null => {
          if (!isObj(s)) return null;
          const name = str(s.name);
          const points = arr(s.points)
            .map(num)
            .filter((n): n is number => n !== undefined);
          if (name === undefined || points.length === 0) return null;
          return {
            name,
            color: str(s.color) ?? categoryColor(name),
            points,
            missing: places(s.missing, points.length),
            shares: numbers(s.shares, points.length),
            format: blockFormat(s.format),
            k: key(s.k),
          };
        })
        .filter((x): x is AreaSeries => x !== null);
      return xLabels.length && series.length
        ? {
            type: 'area',
            percent: raw.percent === true ? true : undefined,
            ...guides(raw),
            title: str(raw.title),
            unit: str(raw.unit),
            xLabels,
            series,
            k: drillKeyList(raw.k, xLabels.length),
          }
        : null;
    }

    case 'gauge': {
      const goal = raw.goal === undefined ? undefined : parsePeriodGoal(raw.goal);
      const pace = goal ? parsePace(raw.pace) : undefined;
      if (goal === null) return null;
      const value = num(raw.value);
      const max = num(raw.max);
      if (value === undefined || max === undefined) return null;
      const zones = arr(raw.zones)
        .map((z): GaugeZone | null => {
          if (!isObj(z)) return null;
          const upTo = num(z.upTo);
          const t = tone(z.tone);
          if (upTo === undefined || t === undefined) return null;
          return { upTo, tone: t };
        })
        .filter((x): x is GaugeZone => x !== null);
      return {
        type: 'gauge',
        ...(goal ? { goal } : {}),
        ...(pace ? { pace } : {}),
        title: str(raw.title),
        value,
        max: goal?.target ?? max,
        min: goal ? 0 : num(raw.min),
        unit: str(raw.unit),
        format: blockFormat(raw.format),
        label: str(raw.label),
        zones: zones.length ? zones : undefined,
      };
    }

    case 'stages': {
      // Mirror of engine/block. Steps are a separate reader
      // from labelValueList: they carry tone/format, and bar/donut/funnel
      // depend on that helper's exact drop semantics.
      const steps = arr(raw.steps)
        .map((s): StageStep | null => {
          if (!isObj(s)) return null;
          const label = str(s.label);
          const value = num(s.value);
          if (label === undefined || value === undefined) return null;
          const k = drillKeyRecord(s.k);
          return {
            label,
            value,
            color: cssColor(s.color),
            tone: tone(s.tone),
            format: blockFormat(s.format),
            k: Object.keys(k).length ? k : undefined,
          };
        })
        .filter((x): x is StageStep => x !== null);
      if (!steps.length) return null;

      // A dangling annotation would render between the WRONG bars, so an
      // out-of-range `after` drops that entry (not the block).
      const annotations = arr(raw.annotations)
        .map((a): StageAnnotation | null => {
          if (!isObj(a)) return null;
          const after = num(a.after);
          const kind = oneOf(a.kind, ['ratio', 'pct', 'delta'] as const);
          const value = num(a.value);
          if (after === undefined || kind === undefined || value === undefined) return null;
          const at = Math.trunc(after);
          if (at < 0 || at > steps.length - 2) return null;
          return {
            after: at,
            kind,
            value,
            note: str(a.note),
            dir: a.dir === 'down' ? 'down' : a.dir === 'up' ? 'up' : undefined,
            tone: tone(a.tone),
            format: blockFormat(a.format),
          };
        })
        .filter((x): x is StageAnnotation => x !== null);

      const indent = num(raw.indentPct);
      return {
        type: 'stages',
        title: str(raw.title),
        unit: str(raw.unit),
        format: blockFormat(raw.format),
        steps,
        annotations: annotations.length ? annotations : undefined,
        widthMode: oneOf(raw.widthMode, ['ladder', 'value'] as const),
        indentPct: indent === undefined ? undefined : Math.max(0, Math.min(20, Math.trunc(indent))),
      };
    }

    case 'funnel': {
      const steps = arr(raw.steps)
        .map((s): FunnelStep | null => {
          if (!isObj(s)) return null;
          const label = str(s.label);
          const value = num(s.value);
          if (label === undefined || value === undefined) return null;
          const k = drillKeyRecord(s.k);
          return { label, value, color: str(s.color), k: Object.keys(k).length ? k : undefined };
        })
        .filter((x): x is FunnelStep => x !== null);
      return steps.length
        ? {
            type: 'funnel',
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            steps,
            ...shown(raw),
          }
        : null;
    }

    case 'progress': {
      const items = arr(raw.items)
        .map((it): ProgressItem | null => {
          if (!isObj(it)) return null;
          const label = str(it.label);
          const value = num(it.value);
          if (label === undefined || value === undefined) return null;
          return { label, value, max: num(it.max), sub: str(it.sub), tone: tone(it.tone) };
        })
        .filter((x): x is ProgressItem => x !== null);
      return items.length ? { type: 'progress', title: str(raw.title), items } : null;
    }

    case 'timeline': {
      const items = arr(raw.items)
        .map((it): TimelineItem | null => {
          if (!isObj(it)) return null;
          const title = str(it.title);
          if (title === undefined) return null;
          return { title, time: str(it.time), sub: str(it.sub), tone: tone(it.tone) };
        })
        .filter((x): x is TimelineItem => x !== null);
      return items.length ? { type: 'timeline', title: str(raw.title), items } : null;
    }

    case 'callout': {
      const text = str(raw.text);
      if (text === undefined) return null;
      const intent: CalloutIntent | undefined =
        raw.intent === 'info' ||
        raw.intent === 'pos' ||
        raw.intent === 'warn' ||
        raw.intent === 'neg'
          ? raw.intent
          : undefined;
      return { type: 'callout', intent, title: str(raw.title), text };
    }

    case 'detail': {
      const items = arr(raw.items)
        .map((it): DetailItem | null => {
          if (!isObj(it)) return null;
          const label = str(it.label);
          const value = str(it.value);
          if (label === undefined || value === undefined) return null;
          return { label, value, tone: tone(it.tone) };
        })
        .filter((x): x is DetailItem => x !== null);
      return items.length ? { type: 'detail', title: str(raw.title), items } : null;
    }

    case 'bars': {
      const categories = arr(raw.categories)
        .map(str)
        .filter((s): s is string => s !== undefined);
      const series = barsSeries(raw.series);
      return categories.length && series.length
        ? {
            type: 'bars',
            percent: raw.percent === true ? true : undefined,
            ...guides(raw),
            title: str(raw.title),
            unit: str(raw.unit),
            stacked: raw.stacked === true,
            horizontal: raw.horizontal === true,
            categories,
            series,
            k: drillKeyList(raw.k, categories.length),
          }
        : null;
    }

    case 'scatter': {
      const ends = matrix(raw.trendLine, 2, 2, (v) => num(v) ?? 0);
      const points = arr(raw.points)
        .map((p): ScatterPoint | null => {
          if (!isObj(p)) return null;
          const x = num(p.x);
          const y = num(p.y);
          if (x === undefined || y === undefined) return null;
          return { x, y, label: str(p.label), size: num(p.size), color: str(p.color) };
        })
        .filter((v): v is ScatterPoint => v !== null);
      return points.length
        ? {
            type: 'scatter',
            title: str(raw.title),
            xLabel: str(raw.xLabel),
            yLabel: str(raw.yLabel),
            pointSize: num(raw.pointSize),
            points,
            axes: axes(raw.axes),
            goals: targets(raw.goals),
            trendLine: ends && [ends[0] as [number, number], ends[1] as [number, number]],
          }
        : null;
    }

    case 'heatmap': {
      const xLabels = arr(raw.xLabels)
        .map(str)
        .filter((s): s is string => s !== undefined);
      const yLabels = arr(raw.yLabels)
        .map(str)
        .filter((s): s is string => s !== undefined);
      const values = matrix(raw.values, yLabels.length, xLabels.length, (v) => num(v) ?? null);
      return xLabels.length > 0 && yLabels.length > 0 && values
        ? {
            type: 'heatmap',
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            yFormat: blockFormat(raw.yFormat),
            xKey: str(raw.xKey),
            yKey: str(raw.yKey),
            xPoint: str(raw.xPoint),
            yPoint: str(raw.yPoint),
            xLabels,
            yLabels,
            values,
            shades:
              matrix(raw.shades, yLabels.length, xLabels.length, look) ??
              values.map((row) => row.map(() => null)),
            ...shown(raw),
          }
        : null;
    }

    case 'calendar': {
      const days = arr(raw.days).flatMap((d): CalendarDay[] => {
        const date = isObj(d) ? day(d.date) : undefined;
        const value = isObj(d) ? num(d.value) : undefined;
        return isObj(d) && date !== undefined && value !== undefined
          ? [{ date, value, shade: look(d.shade) ?? undefined, k: key(d.k) }]
          : [];
      });
      return days.length
        ? {
            type: 'calendar',
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            days,
          }
        : null;
    }

    case 'waterfall': {
      const steps = arr(raw.steps).flatMap((x): WaterfallStep[] => {
        if (!isObj(x)) return [];
        const label = str(x.label);
        const [value, from, to] = [num(x.value), num(x.from), num(x.to)];
        if (label === undefined || value === undefined || from === undefined || to === undefined) {
          return [];
        }
        return [
          {
            label,
            value,
            from,
            to,
            tone: tone(x.tone) ?? 'neutral',
            k: key(x.k),
          },
        ];
      });
      const total = num(raw.total);
      return steps.length && total !== undefined
        ? {
            type: 'waterfall',
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            axes: axes(raw.axes),
            steps,
            total,
            totalLabel: str(raw.totalLabel),
            ...shown(raw),
          }
        : null;
    }

    case 'radar': {
      const categories = strings(raw.categories);
      const series = barsSeries(raw.series).filter((x) => x.values.length === categories.length);
      const max = num(raw.max);
      return categories.length && series.length && max !== undefined && max > 0
        ? {
            type: 'radar',
            title: str(raw.title),
            unit: str(raw.unit),
            categories,
            series,
            max,
            ...shown(raw),
          }
        : null;
    }

    case 'treemap':
    case 'sunburst': {
      const nodes = treeNodes(raw.nodes);
      return nodes.length
        ? {
            type: raw.type,
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            levelFormats: formats(raw.levelFormats, arr(raw.levelFormats).length),
            nodes,
            ...shown(raw),
          }
        : null;
    }

    case 'sankey': {
      const links = arr(raw.links).flatMap((l): SankeyLink[] => {
        if (!isObj(l)) return [];
        const [from, to, value] = [str(l.from), str(l.to), num(l.value)];
        return from !== undefined && to !== undefined && value !== undefined
          ? [{ from, to, value, k: key(l.k) }]
          : [];
      });
      return links.length
        ? {
            type: 'sankey',
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            toFormat: blockFormat(raw.toFormat),
            links,
          }
        : null;
    }

    case 'boxplot': {
      const boxes = arr(raw.boxes).flatMap((b): Box[] => {
        if (!isObj(b)) return [];
        const label = str(b.label);
        const five = numbers([b.low, b.q1, b.median, b.q3, b.high], 5);
        if (label === undefined || !five) return [];
        const [low, q1, median, q3, high] = five as [number, number, number, number, number];
        return [
          {
            label,
            count: num(b.count) ?? 0,
            low,
            q1,
            median,
            q3,
            high,
            outliers: numbers(b.outliers),
            k: key(b.k),
          },
        ];
      });
      return boxes.length
        ? {
            type: 'boxplot',
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            axes: axes(raw.axes),
            boxes,
          }
        : null;
    }

    case 'gantt': {
      const tasks = arr(raw.tasks).flatMap((x): GanttTask[] => {
        if (!isObj(x)) return [];
        const label = str(x.label);
        const start = day(x.start);
        return label !== undefined && start !== undefined
          ? [
              {
                label,
                start,
                end: day(x.end),
                group: str(x.group),
                color: cssColor(x.color),
                k: key(x.k),
              },
            ]
          : [];
      });
      const [from, to] = [day(raw.from), day(raw.to)];
      return tasks.length && from !== undefined && to !== undefined
        ? { type: 'gantt', title: str(raw.title), from, to, tasks }
        : null;
    }

    case 'combo': {
      const categories = arr(raw.categories)
        .map(str)
        .filter((s): s is string => s !== undefined);
      const bars = barsSeries(raw.bars);
      const lines = arr(raw.lines)
        .map((s): LineSeries | null => {
          if (!isObj(s)) return null;
          const name = str(s.name);
          const points = arr(s.points ?? s.values)
            .map(num)
            .filter((n): n is number => n !== undefined);
          if (name === undefined || points.length === 0) return null;
          return {
            name,
            color: str(s.color) ?? categoryColor(name),
            points,
            missing: places(s.missing, points.length),
            dashed: s.dashed === true,
            format: blockFormat(s.format),
            k: key(s.k),
          };
        })
        .filter((x): x is LineSeries => x !== null);
      return categories.length && bars.length && lines.length
        ? {
            type: 'combo',
            ...guides(raw),
            title: str(raw.title),
            unit: str(raw.unit),
            categories,
            bars,
            lines,
            dualAxis: raw.dualAxis === true,
            k: drillKeyList(raw.k, categories.length),
          }
        : null;
    }

    case 'trend': {
      // Mirror of engine/block. `value` is the only hard
      // requirement — a single-bucket trend still renders the big number.
      const value = num(raw.value);
      if (value === undefined) return null;
      const points = arr(raw.points)
        .map(num)
        .filter((n): n is number => n !== undefined);
      const xLabels = arr(raw.xLabels)
        .map(str)
        .filter((s): s is string => s !== undefined);
      return {
        type: 'trend',
        title: str(raw.title),
        label: str(raw.label),
        unit: str(raw.unit),
        format: blockFormat(raw.format),
        value,
        previousValue: num(raw.previousValue),
        deltaPct: num(raw.deltaPct),
        points,
        missing: places(raw.missing, points.length),
        // Labels only ride along aligned 1:1 — a shifted label mislabels a peak.
        xLabels: xLabels.length > 0 && xLabels.length === points.length ? xLabels : undefined,
        invert: raw.invert === true,
        // KPI-card presentation — each degrades on its own, so a bogus accent
        // never costs you the caption.
        info: str(raw.info),
        caption: str(raw.caption),
        accent: cssColor(raw.accent),
        variant: oneOf(raw.variant, ['plain', 'kpi'] as const),
        spark: oneOf(raw.spark, ['line', 'area', 'none'] as const),
        comparisons: comparisons(raw.comparisons),
        look: look(raw.look) ?? undefined,
      };
    }

    case 'map_br': {
      const data = arr(raw.data)
        .map((d): MapBrDatum | null => {
          if (!isObj(d)) return null;
          const uf = str(d.uf)?.toUpperCase().trim();
          const value = num(d.value);
          const code = str(d.code);
          if ((uf?.length !== 2 && !code) || value === undefined) return null;
          return {
            uf,
            code,
            name: str(d.name),
            value,
            shade: look(d.shade) ?? undefined,
            k: key(d.k),
          };
        })
        .filter((v): v is MapBrDatum => v !== null);
      return data.length
        ? {
            type: 'map_br',
            region: str(raw.region),
            drawing: drawing(raw.drawing),
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
            data,
          }
        : null;
    }

    case 'map_points': {
      const pins = arr(raw.pins)
        .map((d): MapPinDatum | null => {
          if (!isObj(d)) return null;
          const [x, y] = [num(d.x), num(d.y)];
          if (x === undefined || y === undefined) return null;
          return {
            x,
            y,
            label: str(d.label) ?? '',
            value: num(d.value),
            count: num(d.count),
            shade: look(d.shade) ?? undefined,
            k: key(d.k),
          };
        })
        .filter((v): v is MapPinDatum => v !== null);
      return pins.length || raw.notices
        ? {
            type: 'map_points',
            region: str(raw.region),
            drawing: drawing(raw.drawing),
            pins,
            side: num(raw.side),
            title: str(raw.title),
            unit: str(raw.unit),
            format: blockFormat(raw.format),
          }
        : null;
    }

    case 'pivot':
      return validatePivot(raw);

    case 'dashboard': {
      const widgets = arr(raw.widgets)
        .map((w): { span?: 1 | 2; block: Block } | null => {
          if (!isObj(w)) return null;
          // block: object OR JSON string (some emitters can only carry a
          // string — nested free-form objects are not always supported).
          let rawBlock: unknown = w.block;
          if (typeof rawBlock === 'string') {
            try {
              rawBlock = JSON.parse(rawBlock);
            } catch {
              return null;
            }
          }
          // A nested block revalidates through the SAME validateBlock; confirm
          // (interactive) and dashboard (infinite recursion) are forbidden as
          // widgets.
          const block = validateBlock(rawBlock);
          if (!block || block.type === 'confirm' || block.type === 'dashboard') return null;
          const span = num(w.span);
          return { span: span === 2 ? 2 : undefined, block };
        })
        .filter((x): x is { span?: 1 | 2; block: Block } => x !== null);
      if (!widgets.length) return null;

      const filters = arr(raw.filters)
        .map((f) => {
          if (!isObj(f)) return null;
          const key = str(f.key);
          const label = str(f.label);
          if (key === undefined || label === undefined) return null;
          const kind = f.kind === 'select' ? 'select' : 'search';
          const options = arr(f.options)
            .map(str)
            .filter((s): s is string => s !== undefined);
          return {
            key,
            label,
            kind: kind as 'search' | 'select',
            options: kind === 'select' && options.length ? options : undefined,
            value: str(f.value),
          };
        })
        .filter((x): x is NonNullable<typeof x> => x !== null);

      return {
        type: 'dashboard',
        id: str(raw.id) ?? `dash-${dashSeq++}`,
        title: str(raw.title),
        desc: str(raw.desc),
        filters: filters.length ? filters : undefined,
        widgets,
      };
    }

    default:
      return null;
  }
}
