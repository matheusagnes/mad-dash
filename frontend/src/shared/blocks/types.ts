// Shared rendering contract — the rich-block types + theme value types.
//
// This is the declarative block shape emitted by the backend (engine/block)
// and rendered by BOTH frontend entries (studio and embed).
// Keep it stable; server emitter and runtime validator depend on it
// byte-for-byte.

import type { OutlineFile } from './brazil-map';

export type Tone = 'pos' | 'warn' | 'neg' | 'neutral';

/**
 * Presentation descriptor for ONE rendered value.
 *
 * Two sources produce it, both server-side (engine/block): the widget's own
 * `display.style.format`, and — failing that — the dataset field's semantic
 * type (currency/percent/quantity over numbers, url/email over strings).
 * `url` and `email` are LINK intents rather than number formats; they share
 * the channel because a column carries exactly one presentation hint, and
 * renderers switch on `kind`.
 *
 * It sits at the level where a value is actually drawn: block-level on
 * single-value blocks (next to `unit`), per SERIES on multi-series charts,
 * per COLUMN on tables, per ITEM on kpis, per MEASURE on pivots.
 */
export interface BlockFormat {
  kind:
    | 'number'
    | 'currency'
    | 'percent'
    | 'duration'
    | 'date'
    | 'url'
    | 'email'
    /** The https address of a picture. */
    | 'image'
    // Numbers that stand for a name: 1 is Monday or January, 9 is 09:00, and 20 is
    // the range from there until the next one, `step` further.
    | 'weekday'
    | 'month'
    | 'hour'
    | 'range';
  /** ISO 4217 code; only meaningful with kind 'currency'. */
  currency?: string;
  /** Fixed fraction digits (0–6). Absent → the locale/kind default. */
  decimals?: number;
  /** Compact magnitudes: 3142 → "3,1 mil". */
  compact?: boolean;
  /** The numbers do not add up (averages, ratios): a total comes from the server or is blank. */
  noSum?: boolean;
  /** How wide the ranges are; only with kind 'range'. */
  step?: number;
  /** A difference: its sign is always written. */
  signed?: boolean;
  prefix?: string;
  suffix?: string;
  /** Multiplies the number before it is written: 0.01 shows cents as an amount. */
  scale?: number;
  /** What a duration is counted in; seconds when absent. */
  unit?: TimeUnit;
  /** How a date is written, with kind 'date'. */
  date?: DateStyle;
}

export type TimeUnit = 'milliseconds' | 'seconds' | 'minutes' | 'hours' | 'days';
export type DateStyle =
  | 'short'
  | 'medium'
  | 'long'
  | 'weekday'
  | 'day_month'
  | 'month'
  | 'month_long'
  | 'quarter'
  | 'year';

/** What a rule or a scale says about a number. The server decides it, for every channel. */
export interface Look {
  tone?: Tone;
  /** What the color means, in the words of the author. */
  label?: string;
  /** How far in the scale, from 0 to 1. Absent for a rule. */
  strength?: number;
  /** Where the bar of the cell begins and ends, from 0 to 1. */
  bar?: [number, number];
}

/** A number to reach: the same all along, or one for each label. */
export interface Target {
  label?: string;
  value?: number;
  values?: number[];
  /** As in LineSeries. */
  missing?: number[];
  format?: BlockFormat;
}

/** The straight line closest to the numbers of a series; '' is the sum of a stack. */
export interface TrendLine {
  name: string;
  color?: string;
  points: number[];
}

export interface Axes {
  x?: string;
  y?: string;
  min?: number;
  max?: number;
  /** false → the axis may begin near the least number. */
  zero?: boolean;
  /** A logarithm, or the square root, which also takes zero and negatives. */
  scale?: 'log' | 'power';
  ticks?: number;
}

export type LegendPlace = 'auto' | 'bottom' | 'right' | 'off';

/** Something left out of a chart, or changed in it. */
export interface Notice {
  reason: string;
  count?: number;
  examples?: string[];
}

/** How much a number was before, or how much it changed. */
export interface Comparison {
  label: string;
  /** Canonical, as Kpi.value; '' when there is nothing to compare with. */
  value: string;
  format?: BlockFormat;
  dir?: 'up' | 'down';
  tone?: Tone;
  /** The value is a goal. */
  goal?: boolean;
  /** How much of the goal was reached, as a ratio. */
  reached?: number;
}
export type Mode = 'light' | 'dark';

export interface ThemeConfig {
  mode?: Mode;
  /** Single brand color; --accent-strong/--accent-soft re-derive from it. */
  accent?: string;
}

// ---- Rich blocks ----

/** Provenance: the tool/query (+ args) that produced the block. Attached by
 *  the emitting runtime; enables deterministic replay of the block. */
export interface BlockSource {
  tool: string;
  args: Record<string, unknown>;
}

/**
 * One dated note drawn as a vertical marker on a temporal chart.
 *
 * `x` is resolved SERVER-SIDE (App\Services\Timelines\TimelineAnnotator): only
 * the backend knows the organization timezone and the date truncation the SQL
 * dialect applied, so matching a date to a bucket on the client would mean
 * re-implementing bucketing in three channels. The client only draws.
 */
export interface BlockEvent {
  /** Timeline event ulid — identity for the hover card and the edit link. */
  id: string;
  /** 0-based index into the block's temporal axis (xLabels / categories). */
  x: number;
  title: string;
  description?: string;
  /**
   * The event's LOCAL reading, always a full 'YYYY-MM-DDTHH:mm:ss' — never a
   * bare date, which `new Date()` would parse as UTC midnight and render as
   * the previous day in every negative-offset timezone.
   */
  date: string;
  /** true → the author gave a date, not a time: render date-only. */
  allDay?: boolean;
  /** Marker color — `var(--c-N)` preferred so dark mode follows. */
  color?: string;
  /** Glyph name from the marker set (engine/timeline). */
  icon?: string;
  /** Name of the timeline the event belongs to (the card's caption). */
  timeline?: string;
  /** Left out for who does not see the card or the goal that it came from. */
  number?: EventNumber;
}

/** The number that something had when an event was marked. */
export interface EventNumber {
  label: string;
  value: number;
  format?: BlockFormat | null;
  /** What was wanted of it, when it is of a goal that ended. */
  target?: number | null;
}

/** Optional metadata present on any data-bearing block. */
export interface BlockMeta {
  /** Stable id emitted by the runtime (`blk-…`); routes in-place replacement. */
  id?: string;
  source?: BlockSource;
  /**
   * Timeline event markers falling inside this block's rendered x-range.
   *
   * COMMENTARY, never data: a widget's series are byte-identical with and
   * without them, they are resolved OUTSIDE the render result cache, and a
   * published dashboard therefore renders the events that exist NOW while its
   * numbers stay frozen. Flat (rather than nested under an object) like every
   * other block field.
   */
  events?: BlockEvent[];
  /** Events inside the range the server did NOT send (payload cap). */
  eventsDropped?: number;
  /**
   * How the labels are written: the dates of a series by month arrive as YYYY-MM-DD, and
   * the days of the week as numbers.
   */
  labelFormat?: BlockFormat;
  /** The same for the names of the series, up to their " · ". */
  seriesFormat?: BlockFormat;
  notices?: Notice[];
  /** Columns that are only in the tooltip, with a number for each label. */
  extras?: Extra[];
}

export interface Extra {
  name: string;
  values: Array<number | null>;
  format?: BlockFormat;
}

/** How a chart is written. */
export interface Shown {
  legend?: LegendPlace;
  showValues?: boolean;
  /** Each series in its own chart. */
  panels?: boolean;
}

/** And what it is read against. */
export interface ChartGuides extends Shown {
  goals?: Target[];
  trendLines?: TrendLine[];
  axes?: Axes;
}

/**
 * Drill keys for one data point: emit `as` name → RAW (pre-format) dimension
 * value. Present only when the widget's display.drill is enabled — per item
 * on bar/donut/funnel, as a block-level list aligned with the data axis on
 * bars/line/area/table (see each block).
 */
export type DrillKeyRecord = Record<string, string | number | boolean | null>;

export interface Kpi {
  label: string;
  value: string;
  sub?: string;
  delta?: string;
  dir?: 'up' | 'down';
  tone?: Tone;
  /** How to re-render `value` in the viewer's locale (it arrives canonical). */
  format?: BlockFormat;
  /** ⓘ tooltip text for this item (title attribute — no popover dependency). */
  info?: string;
  /** Per-item accent: the value's color, and the box border in the boxed
   *  variant. A CSS color or, preferably, `var(--c-N)` so dark mode follows. */
  color?: string;
  comparisons?: Comparison[];
  look?: Look;
  k?: DrillKeyRecord;
}
export interface KpisBlock extends BlockMeta {
  type: 'kpis';
  items: Kpi[];
  /** 'plain' (default) = bare stats. 'boxed' = a 1px outline per item in its
   *  own color, for a card that stacks several unrelated metrics. */
  variant?: 'plain' | 'boxed';
  /** Fixed grid column count 1–6. Absent = auto-fit(minmax(150px, 1fr)). */
  columns?: number;
  /** Drawn in place of an empty value. Default '—'. */
  emptyText?: string;
}

export interface BarDatum {
  label: string;
  value: number;
  color?: string;
  k?: DrillKeyRecord;
}
export interface BarBlock extends BlockMeta, ChartGuides {
  type: 'bar';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  horizontal?: boolean;
  /** The bars are ranges that follow one another: no space between them, one color. */
  histogram?: boolean;
  data: BarDatum[];
}

export interface LineSeries {
  name: string;
  color: string;
  points: number[];
  /** Places of `points` that had no number: they are 0 there, and a gap in the chart. */
  missing?: number[];
  dashed?: boolean;
  area?: boolean;
  /** Per series, not per block: a combo of BRL against % has two intents. */
  format?: BlockFormat;
  /** What its points have in common: their metric, and the group of the series. */
  k?: DrillKeyRecord;
}
export interface LineBlock extends BlockMeta, ChartGuides {
  type: 'line';
  title?: string;
  unit?: string;
  xLabels: string[];
  series: LineSeries[];
  /** Drill keys aligned with xLabels (points carry no per-point object). */
  k?: DrillKeyRecord[];
}

export interface DonutDatum {
  label: string;
  value: number;
  color?: string;
  k?: DrillKeyRecord;
}
export interface DonutBlock extends BlockMeta, Shown {
  type: 'donut' | 'pie';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  centerValue?: string;
  centerLabel?: string;
  data: DonutDatum[];
}

export interface BadgeItem {
  label: string;
  tone?: Tone;
}

export interface TableColumn {
  key: string;
  label: string;
  align?: 'left' | 'right';
  mono?: boolean;
  strong?: boolean;
  /** 'badge' → the cell value is a BadgeItem. */
  type?: 'badge';
  /** Number formatting, or the url/email link intent, for this column's cells. */
  format?: BlockFormat;
}
export interface TableGrid {
  /** How many columns stay in their place when the others move under them. */
  freeze?: number;
  /** Every other row in another shade. */
  stripes?: boolean;
  /** The number of each row, from the first one of the table. */
  numbers?: boolean;
  /** A long text goes on in the next line. */
  wrap?: boolean;
  /** Each row as a card, with the names of the columns in it. */
  list?: boolean;
  /** In pixels, by column. */
  widths?: Record<string, number>;
}
export interface TableBlock extends BlockMeta {
  type: 'table';
  title?: string;
  /** PII / data-handling note shown under the table. */
  note?: string;
  columns: TableColumn[];
  rows: Array<Record<string, string | number | BadgeItem>>;
  /** Grouping with band breaks: key of the column whose value groups the rows
   *  (bands in order of first appearance; the column disappears from the body). */
  groupBy?: string;
  /** How the author laid it out. */
  grid?: TableGrid;
  /** Columns with a total (summed, unless `noSum`) in each group subtotal and in the grand total — cells of
   *  these columns MUST be numeric (the renderer formats them). */
  totals?: string[];
  /** "Total" row at the end (default: true when `totals` is present). */
  grandTotal?: boolean;
  /** The totals of every row, when `rows` is only one page of them. */
  sums?: Record<string, number>;
  /** Totals of the `noSum` columns by key, calculated by the server over the rows behind them. */
  totalRow?: Record<string, number>;
  /** The same for each group, by the value of `groupBy`. */
  subtotalRows?: Array<{ group: string; values: Record<string, number> }>;
  /** The colors of the cells, by column, aligned with rows. */
  looks?: Array<{ col: string; cells: Array<Look | null> }>;
  /** Code that draws the rows in place of the table. The server only sends what may run. */
  html?: string;
  /** Drill keys aligned with rows (block-level: a per-row `k` would collide
   *  with a result column named "k"). */
  k?: DrillKeyRecord[];
}

export interface ListItem {
  title: string;
  sub?: string;
  right?: string;
  badge?: BadgeItem;
  /** Of the fields of the template, in their order. */
  values?: Array<string | number | boolean | null>;
}
export interface ListBlock extends BlockMeta {
  type: 'list';
  title?: string;
  items: ListItem[];
  /** Of the numbers on the right. */
  format?: BlockFormat;
  /** How each item is written, in Markdown, with {{column}} for a field and {{#}} for its place. */
  template?: string;
  fields?: Array<{ key: string; format?: BlockFormat }>;
}

export interface BadgesBlock {
  type: 'badges';
  items: BadgeItem[];
}

export interface ConfirmField {
  k: string;
  v: string;
}
export interface ConfirmBlock {
  type: 'confirm';
  /** Stable id used to route the follow-up turn on confirmation. */
  id: string;
  tool: string;
  title: string;
  desc?: string;
  danger?: boolean;
  fields: ConfirmField[];
  confirmLabel?: string;
}

// ---- area (stacked area over time) ----
export interface AreaSeries {
  name: string;
  color: string;
  points: number[];
  /** As in LineSeries. */ missing?: number[];
  /** Of the whole of each label, from 0 to 1. */ shares?: number[];
  format?: BlockFormat;
  /** As in LineSeries. */ k?: DrillKeyRecord;
}
export interface AreaBlock extends BlockMeta, ChartGuides {
  type: 'area';
  /** The chart draws the `shares` of the series. */
  percent?: boolean;
  title?: string;
  unit?: string;
  /** Drill keys aligned with xLabels. */
  k?: DrillKeyRecord[];
  xLabels: string[];
  series: AreaSeries[];
}

// ---- gauge (radial/semicircle: value vs max, optional threshold zones) ----
export interface GaugeZone {
  upTo: number;
  tone: Tone;
}
/** As much as the goal, no more than it, or never less than it. */
export const GOAL_KINDS = ['reach', 'limit', 'minimum'] as const;
export type GoalKind = (typeof GOAL_KINDS)[number];

export const GOAL_STATES = [
  'not_started',
  'reached',
  'on_pace',
  'behind',
  'missed',
  'within',
  'at_risk',
  'exceeded',
  'above',
  'below',
] as const;
export type GoalState = (typeof GOAL_STATES)[number];

export interface GaugeBlock extends BlockMeta {
  goal?: { field: string; from: string; to: string; target: number; kind?: GoalKind };
  /** How far along the goal is today. Only numbers that add up have the last two. */
  pace?: { state: GoalState; expected?: number; projection?: number };
  type: 'gauge';
  title?: string;
  value: number;
  max: number;
  min?: number;
  unit?: string;
  format?: BlockFormat;
  label?: string;
  /** Color thresholds; the arc takes the tone of the first zone value ≤ upTo. */
  zones?: GaugeZone[];
}

// ---- funnel (stages with conversion) ----
export interface FunnelStep {
  label: string;
  value: number;
  color?: string;
  k?: DrillKeyRecord;
}
export interface FunnelBlock extends BlockMeta, Shown {
  type: 'funnel';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  steps: FunnelStep[];
}

// ---- stages (indented descending bars + between-step annotations) ----
//
// A DESIGNED SEQUENCE, not a magnitude comparison. The layout this type exists
// for shows bars whose WIDTH decreases while their VALUE increases (a baseline
// → projection → target → actual ladder), so widths follow a positional ladder
// by default; set widthMode:'value' for a proportional read instead.
//
// Annotations are computed SERVER-SIDE from consecutive step values, the same
// rule TrendBlock.deltaPct follows: the number on screen is the number the
// backend measured, and the client never re-derives a ratio. The server does
// NOT format it (engine/block never locale-formats) — hence {kind, value,
// note, dir, format} rather than a baked string.

export interface StageStep {
  /** Small uppercase caption drawn inside the bar. */
  label: string;
  /** The measured value drawn large inside the bar. */
  value: number;
  /** Explicit bar color; absent → the CSS shade ladder for this index. */
  color?: string;
  /** Signal color for the value text (e.g. a negative closing balance). */
  tone?: Tone;
  /** Per-step override (a % stage among BRL stages). */
  format?: BlockFormat;
  /** Drill keys — same per-item convention as funnel.steps. */
  k?: DrillKeyRecord;
}

/** How the gap between two consecutive steps is measured. */
export type StageAnnotateKind = 'ratio' | 'pct' | 'delta' | 'off';

/** One centered row drawn BETWEEN steps[after] and steps[after + 1]. */
export interface StageAnnotation {
  /** 0-based index of the step this row follows (0 … steps.length - 2). */
  after: number;
  /** ratio: next/prev × 100 · pct: (next−prev)/|prev| × 100 · delta: next−prev. */
  kind: 'ratio' | 'pct' | 'delta';
  value: number;
  /** Author-supplied trailing caption ("of the 3-month baseline"). */
  note?: string;
  /** Glyph direction: 'up' → ▲, 'down' → ▼. Absent → no glyph. */
  dir?: 'up' | 'down';
  tone?: Tone;
  /** How to render `value` (percent for ratio/pct, the block format for delta). */
  format?: BlockFormat;
}

export interface StagesBlock extends BlockMeta {
  type: 'stages';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  /** Ordered top → bottom. */
  steps: StageStep[];
  /** Server-computed; one entry per MEASURED gap (absent = none measured). */
  annotations?: StageAnnotation[];
  /** 'ladder' (default): bar i is (100 − i·indentPct)% wide and indented
   *  i·indentPct% from the left, so the right edges align — the executive
   *  look. 'value': width proportional to value / max(values). */
  widthMode?: 'ladder' | 'value';
  /** Ladder step in percent (default 8, clamped 0–20). */
  indentPct?: number;
}

// ---- progress (labeled linear bars: value/max) ----
export interface ProgressItem {
  label: string;
  value: number;
  max?: number;
  sub?: string;
  tone?: Tone;
}
export interface ProgressBlock extends BlockMeta {
  type: 'progress';
  title?: string;
  format?: BlockFormat;
  items: ProgressItem[];
}

// ---- timeline (vertical event feed) ----
export interface TimelineItem {
  title: string;
  time?: string;
  sub?: string;
  tone?: Tone;
}
export interface TimelineBlock extends BlockMeta {
  type: 'timeline';
  title?: string;
  items: TimelineItem[];
}

// ---- callout (highlighted insight / alert box) ----
export type CalloutIntent = 'info' | 'pos' | 'warn' | 'neg';
export interface CalloutBlock {
  type: 'callout';
  intent?: CalloutIntent;
  title?: string;
  text: string;
}

// ---- detail (key-value record card for a single entity) ----
export interface DetailItem {
  label: string;
  value: string;
  tone?: Tone;
}
export interface DetailBlock extends BlockMeta {
  type: 'detail';
  title?: string;
  items: DetailItem[];
}

// ---- bars (multi-series per category: grouped or stacked) ----
export interface BarsSeries {
  name: string;
  color: string;
  values: number[];
  /** As in LineSeries. */ missing?: number[];
  /** Of the whole of each category, from 0 to 1. */ shares?: number[];
  format?: BlockFormat;
  /** As in LineSeries. */ k?: DrillKeyRecord;
}
export interface BarsBlock extends BlockMeta, ChartGuides {
  type: 'bars';
  /** The chart draws the `shares` of the series. */
  percent?: boolean;
  title?: string;
  unit?: string;
  /** true → stacked series; false/absent → side by side (grouped). */
  stacked?: boolean;
  horizontal?: boolean;
  categories: string[];
  series: BarsSeries[];
  /** Drill keys aligned with categories. */
  k?: DrillKeyRecord[];
}

// ---- scatter (x×y dispersion; correlation between 2 metrics) ----
export interface ScatterPoint {
  x: number;
  y: number;
  label?: string;
  /** Bubble weight — normalized against the largest point by the renderer. */
  size?: number;
  /** Category color (engine/block assigns one palette slot per distinct value). */
  color?: string;
}
export interface ScatterBlock extends BlockMeta {
  type: 'scatter';
  title?: string;
  xLabel?: string;
  yLabel?: string;
  /** Base symbol size in px (default 8); bubbles scale up from it. */
  pointSize?: number;
  points: ScatterPoint[];
  axes?: Axes;
  goals?: Target[];
  /** The two ends of the straight line closest to the points. */
  trendLine?: [[number, number], [number, number]];
}

// ---- heatmap (x×y matrix with color scale; density/intensity) ----
export interface HeatmapBlock extends BlockMeta, Shown {
  type: 'heatmap';
  title?: string;
  unit?: string;
  xLabels: string[];
  yLabels: string[];
  /** values[y][x] — rows in yLabels order. null = no data, which is not zero. */
  values: Array<Array<number | null>>;
  /** In the places of `values`. */
  shades: Array<Array<Look | null>>;
  format?: BlockFormat;
  /** How yLabels are written; labelFormat is for xLabels. */
  yFormat?: BlockFormat;
  /** Drill key names of each axis, whose labels are the values. */
  xKey?: string;
  yKey?: string;
  /** The same for the place in a point. */
  xPoint?: string;
  yPoint?: string;
}

// ---- calendar (one square for each day) ----
export interface CalendarDay {
  date: string;
  value: number;
  shade?: Look;
  k?: DrillKeyRecord;
}
export interface CalendarBlock extends BlockMeta {
  type: 'calendar';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  days: CalendarDay[];
}

// ---- waterfall (each step begins where the one before ended) ----
export interface WaterfallStep {
  label: string;
  value: number;
  from: number;
  to: number;
  tone: Tone;
  k?: DrillKeyRecord;
}
export interface WaterfallBlock extends BlockMeta, Shown {
  type: 'waterfall';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  axes?: Axes;
  steps: WaterfallStep[];
  total: number;
  /** Absent → "Total", in the language of the reader. */
  totalLabel?: string;
}

// ---- radar (the same numbers of a few things, one line each) ----
export interface RadarBlock extends BlockMeta, Shown {
  type: 'radar';
  title?: string;
  unit?: string;
  categories: string[];
  series: BarsSeries[];
  max: number;
}

// ---- treemap, sunburst (groups inside groups) ----
export interface TreeNode {
  label: string;
  value: number;
  color?: string;
  children?: TreeNode[];
  k?: DrillKeyRecord;
}
export interface TreeBlock extends BlockMeta, Shown {
  type: 'treemap' | 'sunburst';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  /** As labelFormat, for each level under the first one. */
  levelFormats?: Array<BlockFormat | null>;
  nodes: TreeNode[];
}

// ---- sankey (how much goes from one thing to another) ----
export interface SankeyLink {
  from: string;
  to: string;
  value: number;
  k?: DrillKeyRecord;
}
export interface SankeyBlock extends BlockMeta {
  type: 'sankey';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  /** How to write where the flows go to; labelFormat is for where they come from. */
  toFormat?: BlockFormat;
  links: SankeyLink[];
}

// ---- boxplot (how the numbers of a group spread) ----
export interface Box {
  label: string;
  count: number;
  low: number;
  q1: number;
  median: number;
  q3: number;
  high: number;
  outliers?: number[];
  k?: DrillKeyRecord;
}
export interface BoxplotBlock extends BlockMeta {
  type: 'boxplot';
  title?: string;
  unit?: string;
  format?: BlockFormat;
  axes?: Axes;
  boxes: Box[];
}

// ---- gantt (what happens from one day to another) ----
export interface GanttTask {
  label: string;
  start: string;
  /** Absent → it has not ended. */ end?: string;
  group?: string;
  color?: string;
  k?: DrillKeyRecord;
}
export interface GanttBlock extends BlockMeta {
  type: 'gantt';
  title?: string;
  /** The first and the last day of all. */
  from: string;
  to: string;
  tasks: GanttTask[];
}

// ---- combo (bars + overlaid line(s); e.g. volume × rate) ----
export interface ComboBlock extends BlockMeta, ChartGuides {
  type: 'combo';
  title?: string;
  unit?: string;
  categories: string[];
  bars: BarsSeries[];
  lines: LineSeries[];
  /** true → lines on their own axis (scale independent from the bars). */
  dualAxis?: boolean;
  /** Drill keys aligned with categories. */
  k?: DrillKeyRecord[];
}

// ---- trend (big number + delta vs the previous period + sparkline) ----
// The delta is computed SERVER-SIDE from the two most recent buckets of a
// temporal series (engine/block) — the client never re-derives it, so the
// number on screen always matches the number the backend measured.
export interface TrendBlock extends BlockMeta {
  type: 'trend';
  title?: string;
  /** Caption under the big number (e.g. "This month"). */
  label?: string;
  unit?: string;
  format?: BlockFormat;
  /** Most recent bucket's value. */
  value: number;
  /** Previous bucket's value; absent when the series has a single bucket. */
  previousValue?: number;
  /** Percent change vs previousValue. ABSENT (never 0) when undefined —
   *  no previous bucket, or a zero baseline (growth from nothing). */
  deltaPct?: number;
  /** Full series feeding the sparkline, oldest → newest. */
  points: number[];
  /** As in LineSeries. */
  missing?: number[];
  /** Bucket labels aligned 1:1 with points (dropped when misaligned). */
  xLabels?: string[];
  /** true → a RISE is bad (churn, cost): the delta tone flips. */
  invert?: boolean;
  /** ⓘ tooltip explaining what the metric measures (title attribute). */
  info?: string;
  /** Grey caption under the big number naming the COMPARISON, e.g. "vs the
   *  same period last month". Distinct from `label`, which captions the value. */
  caption?: string;
  /** The color of the sparkline: of CSS or, preferably, `var(--c-N)`. */
  accent?: string;
  /** 'plain' (default) = today's stacked layout. 'kpi' = an executive card:
   *  small uppercase title + ⓘ, the delta as a pill in the TOP-RIGHT corner,
   *  and the sparkline pinned to the card's bottom edge. */
  variant?: 'plain' | 'kpi';
  /** Sparkline shape. 'line' (default) = stroke only; 'area' adds a gradient
   *  fill down to the baseline; 'none' hides it. */
  spark?: 'line' | 'area' | 'none';
  comparisons?: Comparison[];
  look?: Look;
}

// ---- map_br (the states of Brazil, or the places of another region, colored by value) ----
export interface MapBrDatum {
  uf?: string;
  /** Of what is not a state, as in the drawing. */
  code?: string;
  name?: string;
  value: number;
  shade?: Look;
  k?: DrillKeyRecord;
}
export interface MapBrBlock extends BlockMeta {
  type: 'map_br';
  /** Without one it has the states of Brazil. */
  region?: string;
  /** Of a map that the organization made. The others are loaded apart. */
  drawing?: OutlineFile;
  title?: string;
  unit?: string;
  format?: BlockFormat;
  data: MapBrDatum[];
}

// ---- map_points (pins, or squares with the ones that are close) ----
export interface MapPinDatum {
  /** In the units of the drawing: the middle of a pin, or the corner of a square. */
  x: number;
  y: number;
  label: string;
  value?: number;
  /** How many rows are in the square. */
  count?: number;
  shade?: Look;
  k?: DrillKeyRecord;
}
export interface MapPointsBlock extends BlockMeta {
  type: 'map_points';
  region?: string;
  drawing?: OutlineFile;
  pins: MapPinDatum[];
  /** Of the squares. Without it they are pins. */
  side?: number;
  title?: string;
  unit?: string;
  format?: BlockFormat;
}

// ---- dashboard (composite block: widget grid + search/filters) ----
export interface DashboardFilterField {
  /** Key reported by the filter action (e.g. name of the filtered field). */
  key: string;
  label: string;
  kind: 'search' | 'select';
  /** Select options (kind:'select'). */
  options?: string[];
  /** Currently applied value (the emitter re-emits with the filter in force). */
  value?: string;
}
export interface DashboardWidget {
  /** Columns occupied in the grid (1 default; 2 = full row). */
  span?: 1 | 2;
  /** Nested block — any type except confirm/dashboard. */
  block: Block;
}
export interface DashboardBlock {
  type: 'dashboard';
  /** Stable id — a refresh re-emits with the SAME id and the frontend replaces in-place. */
  id: string;
  title?: string;
  desc?: string;
  filters?: DashboardFilterField[];
  widgets: DashboardWidget[];
}

// ---- pivot (dense matrix emitted by backend/engine/block) ----
// The backend is the emitter and owns this shape: aggregation, subtotals and
// totals are all computed server-side (weighted avg etc. — the client NEVER
// re-aggregates). pivot-model.ts adapts this matrix into header/body/footer
// rows with row/col spans for PivotTable.tsx.

export interface PivotMeasure {
  /** Stable measure key (matches the widget spec value ref); drill payloads carry it. */
  key: string;
  label: string;
  /** Formatting for every cell of this measure's columns (incl. totals). */
  format?: BlockFormat;
}

/** A server-computed subtotal for a row-axis group. `path` is the group prefix
 *  (outermost first, 1 ≤ length < rowFields.length). */
export interface PivotRowSubtotal {
  path: string[];
  /** Aligned with a body row: colHeaders.length × measures.length entries. */
  cells: Array<number | null>;
  /** Row total per measure for this group (aligned with `measures`). */
  total?: Array<number | null>;
}

export interface PivotBlock extends BlockMeta {
  type: 'pivot';
  title?: string;
  /** Labels of the fields nested on the row axis, outermost first. */
  rowFields: string[];
  /** Labels of the fields nested on the column axis, outermost first. */
  colFields: string[];
  /** One tuple per body row (length === rowFields.length), outermost first. */
  rowHeaders: string[][];
  /** One tuple per leaf column group (length === colFields.length).
   *  Exactly [[]] when colFields is empty (degenerate 0-col pivot). */
  colHeaders: string[][];
  /** Every leaf column group repeats all measures, in order. */
  measures: PivotMeasure[];
  /** Dense body matrix: cells[row][group * measures.length + measure].
   *  null = empty intersection (no source rows). */
  cells: Array<Array<number | null>>;
  /** Per-row totals (one entry per measure), aligned with rowHeaders. */
  rowTotals?: Array<Array<number | null>>;
  /** Per-column totals, aligned with a body row's columns. */
  colTotals?: Array<number | null>;
  /** Grand total per measure. */
  grandTotal?: Array<number | null>;
  /** Server-computed subtotals for row-axis groups, any depth. */
  rowSubtotals?: PivotRowSubtotal[];
  /** Drill key name per row-axis depth (`as` name, or null for a dimension
   *  outside the emit plan) — rowHeaders already carry the stringified raw
   *  values, so paths + these names are all a cell click needs. */
  kRowKeys?: Array<string | null>;
  /** Same, per column-axis depth. */
  kColKeys?: Array<string | null>;
  /** How the headers are written, per depth of each axis. */
  rowFormats?: Array<BlockFormat | null>;
  colFormats?: Array<BlockFormat | null>;
  /** In the places of `cells`. */
  looks?: Array<Array<Look | null>>;
}

export type Block =
  | KpisBlock
  | BarBlock
  | BarsBlock
  | LineBlock
  | DonutBlock
  | AreaBlock
  | GaugeBlock
  | FunnelBlock
  | StagesBlock
  | ScatterBlock
  | HeatmapBlock
  | CalendarBlock
  | WaterfallBlock
  | RadarBlock
  | TreeBlock
  | SankeyBlock
  | BoxplotBlock
  | GanttBlock
  | ComboBlock
  | TrendBlock
  | MapBrBlock
  | MapPointsBlock
  | TableBlock
  | ListBlock
  | BadgesBlock
  | ProgressBlock
  | TimelineBlock
  | CalloutBlock
  | DetailBlock
  | ConfirmBlock
  | DashboardBlock
  | PivotBlock;
