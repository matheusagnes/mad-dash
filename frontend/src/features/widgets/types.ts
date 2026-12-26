import type { GoalUnit } from '@/features/goals/api';
import type { Owner } from '@/features/history/types';
import type { Calculation } from './lib/calculations';
import type { Grouping } from './lib/grouping';
import type { ResourcePermissions } from '@/features/access/permissions';
/**
 * Frontend mirror of the backend widgets contract.
 *
 * - WidgetSummary / Widget    = a widget of the API (index omits spec,
 *                               show/store/update include it)
 * - SqlWidgetSpec             = the canonical `widgets.spec` shape validated by
 *                               engine/widget (SQL kind, M1)
 * - ModelWidgetSpec           = kind=model spec: {query, params?, display}
 *                               compiled by the semantic layer (M2)
 * - SqlRunResult              = what /datasources/{ulid}/query answers
 * - PreviewResult             = what /widgets/preview answers
 *                               ({block, columns} + meta)
 *
 * The backend is canonical; nothing here invents shape.
 */
import type { CollectionRef } from '@/features/collections/types';
import type { CalculatedField, FieldType, NamedMetric } from '@/features/datasets/types';
import type { Axes, Block, BlockFormat, GoalKind, TableGrid, Tone } from '@/shared/blocks/types';

export const WIDGET_KINDS = ['model', 'sql', 'pivot'] as const;
export type WidgetKind = (typeof WIDGET_KINDS)[number];

/** engine/widget — the block types a widget display may target. */
export const BLOCK_TYPES = [
  'kpis',
  'bar',
  'bars',
  'line',
  'area',
  'donut',
  'gauge',
  'funnel',
  'table',
  'list',
  'progress',
  'scatter',
  'combo',
  'trend',
  'stages',
  'histogram',
  'pie',
  'waterfall',
  'heatmap',
  'calendar',
  'map_br',
  'map_points',
  'radar',
  'treemap',
  'sunburst',
  'sankey',
  'boxplot',
  'gantt',
] as const;
export type BlockType = (typeof BLOCK_TYPES)[number];

/** engine/block — which well a combo metric lands in. */
export const COMBO_ROLES = ['bar', 'line'] as const;
export type ComboRole = (typeof COMBO_ROLES)[number];

export const PARAM_KINDS = ['search', 'select'] as const;
export type ParamKind = (typeof PARAM_KINDS)[number];

/** `table` chooses one of the tables of a list, and is only for SQL. */
export const PARAM_TYPES = ['string', 'number', 'date', 'date_range', 'table'] as const;
export type ParamType = (typeof PARAM_TYPES)[number];
/** The types of a parameter that has a value. */
export type ValueParamType = Exclude<ParamType, 'table'>;

export type ParamDefault = string | number | boolean | null | Array<string | number | boolean>;

/** How a parameter with a column compares it, by its type. */
export const PARAM_OPS = {
  string: ['=', '!=', 'contains', 'starts_with', 'ends_with'],
  number: ['=', '!=', '>', '>=', '<', '<='],
  date: ['=', '!=', '>', '>=', '<', '<='],
  date_range: ['='],
  table: [],
} as const satisfies Record<ParamType, readonly string[]>;
export type ParamOp = (typeof PARAM_OPS)[ParamType][number];

/** One declared `:placeholder` (engine/widget). */
export interface WidgetParam {
  name: string;
  label?: string;
  kind?: ParamKind;
  type?: ParamType;
  options?: Array<string | number>;
  default?: ParamDefault;
  required?: boolean;
  /** Takes a list, as in `IN (:name)`. */
  multiple?: boolean;
  /** Makes of `:name` a whole condition on this column. */
  column?: string;
  op?: ParamOp;
  /** The column has hours, in UTC. */
  time?: boolean;
}

/**
 * Formatting descriptor carried in display.style.
 *
 * The SAME shape the blocks contract uses (BlockFormat), narrowed to the
 * kinds a user can pick in the preferences panel. Deriving it from BlockFormat keeps the two from drifting: what the
 * panel writes is exactly what engine/block puts on the block and the
 * renderers format with.
 */
export type FormatDescriptor = Omit<BlockFormat, 'kind'> & {
  kind: 'number' | 'currency' | 'percent' | 'duration' | 'date' | 'url' | 'email' | 'image';
};

/** engine/widget: what gives a color to the numbers of a column. */
export interface Condition {
  col: string;
  kind: 'rule' | 'scale' | 'bar';
  op?: RuleOp;
  value?: string | number;
  to?: number;
  valueCol?: string;
  /** Another widget, whose number is the limit. */
  card?: string;
  tone?: Tone;
  label?: string;
  scale?: ScaleKind;
  min?: number;
  max?: number;
  middle?: number;
  invert?: boolean;
}
export const RULE_OPS = [
  '=',
  '!=',
  '>',
  '>=',
  '<',
  '<=',
  'between',
  'contains',
  'is_null',
  'is_not_null',
] as const;
export type RuleOp = (typeof RULE_OPS)[number];
export type ScaleKind = 'intensity' | 'good_bad';

/** Where a band ends: a number, a part of the end of the gauge, a column or another widget. */
export interface Limit {
  upTo?: number;
  share?: number;
  col?: string;
  card?: string;
}

export interface Zone extends Limit {
  tone: Tone;
}

/** engine/widget: a fixed number, or the metric of a column. `of` is a number of kpis. */
export interface GoalLine {
  value?: number;
  col?: string;
  /** A goal of the organization, with the value of each period. */
  set?: string;
  /** Another widget, whose number is the goal. */
  card?: string;
  label?: string;
  of?: string;
}

/**
 * display.style — opaque to the backend validator, interpreted by
 * engine/block per type (title/unit/stacked/horizontal/max/…) and by the
 * client (format/legend/showValues).
 */
export interface Mix {
  formula: string;
  /** The ULID of each other card, by its name in the formula. */
  cards: Record<string, string>;
  label?: string;
  format?: FormatDescriptor;
}

export interface DisplayStyle {
  readerNotes?: { definition?: string; source?: string };
  title?: string;
  unit?: string;
  stacked?: boolean;
  horizontal?: boolean;
  showValues?: boolean;
  legend?: 'auto' | 'bottom' | 'right' | 'off';
  centerValue?: string;
  centerLabel?: string;
  max?: number;
  min?: number;
  label?: string;
  format?: FormatDescriptor;
  /** One format for each column, over the one of all. */
  formats?: Record<string, FormatDescriptor>;
  conditions?: Condition[];
  goals?: GoalLine[];
  /** kpis: one number made with the ones of other cards. */
  mix?: Mix;
  trendLine?: boolean;
  /** line/bars: each year is a series. */
  byYear?: boolean;
  axes?: Axes;
  /** bars/area: 100% for each category. */
  percent?: boolean;
  /** Labels in the order of the author; the others go after them. */
  order?: string[];
  /** Columns that are only in the tooltip of a chart. */
  tooltip?: string[];
  /** bars/line/area/combo: each series in its own chart. */
  panels?: boolean;
  /** list: how each item is written, in Markdown with {{column}}, and {{#}} for its place. */
  template?: string;
  /** waterfall: the name of the last bar. */
  totalLabel?: string;
  /** map_br/map_points: which map, or the ULID of one of the organization. The states without it. */
  region?: string;
  /** map_points: how many squares go across, in place of a pin for each point. */
  cells?: number;
  /** heatmap/calendar/map_br/map_points: what the colors say. */
  scale?: ScaleKind;
  middle?: number;
  /** gauge: the bands, in ascending order. */
  zones?: Zone[];
  /** scatter: base symbol size in px (bubbles scale up from it). */
  pointSize?: number;
  /** scatter: axis captions (default to the mapped column names). */
  xLabel?: string;
  yLabel?: string;
  /** combo: draw the line series against their own right-hand axis. */
  dualAxis?: boolean;
  /** progress: goal-oriented alias of `max`. */
  target?: number;
  /** progress: render "% of target" as each row's right-hand label. */
  showPercent?: boolean;
  /** trend: a RISE is bad (cost, churn) — flips the delta tone.
   *  stages: also flips the tone of every between-step annotation. */
  invert?: boolean;
  /** stages: how each GAP is measured — one kind for all, or a list aligned
   *  with the gaps ('off' skips one). */
  annotate?: 'ratio' | 'pct' | 'delta' | 'off' | Array<'ratio' | 'pct' | 'delta' | 'off'>;
  /** stages: trailing captions, index-aligned with the gaps. */
  stageNotes?: string[];
  /** stages: 'ladder' (default) or width proportional to value. */
  widthMode?: 'ladder' | 'value';
  /** stages: ladder step in percent (default 8, 0-20). */
  indentPct?: number;
  /** trend/kpis: ⓘ tooltip text explaining what the metric measures. */
  info?: string;
  /** trend: grey caption naming the COMPARISON ("vs last month"). */
  caption?: string;
  /** trend/kpis: accent color — a CSS color, or `var(--c-N)` to follow theme. */
  accent?: string;
  /** trend: 'plain' | 'kpi'. kpis: 'plain' | 'boxed'. */
  variant?: string;
  /** trend: sparkline shape. */
  spark?: 'line' | 'area' | 'none';
  /** kpis: fixed grid column count 1–6 (absent = auto-fit). */
  columns?: number;
  /** kpis: placeholder drawn for an empty value (default '—'). */
  emptyText?: string;
  /** Palette applied per item (bar/donut/funnel/kpis) or per series. */
  colors?: string[];
  /** table: PII / data-handling note under the table. */
  note?: string;
  /** table: column whose value groups the rows into bands. */
  groupBy?: string;
  /** table: columns summed per band and in the grand total (numeric only). */
  totals?: string[];
  /** table: "Total" row at the end. Absent = true whenever `totals` is set. */
  grandTotal?: boolean;
  /** table: per-column alignment override. In STYLE, not map — map is part of
   *  the query hash, and kind=model specs carry no map at all. */
  align?: Record<string, 'left' | 'right'>;
  /** table: how its rows and columns are laid out. */
  grid?: TableGrid;
  /** table: code that draws its rows in its place. */
  html?: string;
  [key: string]: unknown;
}

// ---- display.drill (drill-down interaction; validated server-side) ----

export const DRILL_MODES = ['filter', 'dashboard', 'url', 'levels', 'none'] as const;
export type DrillConfigMode = (typeof DRILL_MODES)[number];

/** One emitted drill key: `from` a dimension ref (model/pivot) or result
 *  column name (sql); `as` the filter key it applies as (defaults to `from`). */
export interface DrillEmitEntry {
  from: string;
  as?: string;
}

/** mode=dashboard target: {dashboard, params}; mode=url: {urlTemplate, newTab}. */
export interface DrillTarget {
  dashboard?: string;
  /** Target filter key → '{{as}}' token or literal value. */
  params?: Record<string, string>;
  /** http(s) template with {{as}} placeholders. */
  urlTemplate?: string;
  newTab?: boolean;
}

/**
 * spec.display.drill — mirror of engine/widget.
 * emit defaults to every dimension for model/pivot; REQUIRED for sql.
 * Tier B: not part of the query-spec projections, so edits never refetch.
 */
export interface DrillConfig {
  enabled: boolean;
  mode?: DrillConfigMode;
  emit?: DrillEmitEntry[];
  target?: DrillTarget;
  /** mode=levels: each click goes to the next one. */
  levels?: PointGroup[];
  /** What a click on one column of a table does in place of it. */
  columns?: Record<string, DrillConfig>;
}

export interface PointGroup extends Grouping {
  field: string;
}

export const OPENINGS = ['filter', 'records', 'by', 'zoom'] as const;
export type Opening = (typeof OPENINGS)[number];

/** spec.display.points: what the menu of a number has. Without it, only members have one. */
export interface PointsConfig {
  /** The fields of the records behind a number. */
  records?: string[];
  /** What a number can be broken down by. */
  by?: PointGroup[];
  /** What somebody without an account may do too. */
  outside?: Opening[];
}

/** One level of a report: the rows with the same value of a field are together. */
export interface ReportGroup {
  col: string;
  /** The level is only a heading. */
  noTotal?: boolean;
  /** Each one begins a page. */
  break?: boolean;
}

/** The texts at the top or at the bottom of each page. */
export interface ReportBand {
  left?: string;
  center?: string;
  right?: string;
}

/** spec.display.report: how a table goes on pages (engine/widget/report.go). */
export interface ReportSettings {
  groups?: ReportGroup[];
  paper?: 'a4' | 'a3' | 'letter' | 'legal';
  /** Without it, whatever fits the columns. */
  landscape?: boolean;
  size?: number;
  /** #rrggbb: paper has no dark mode. */
  accent?: string;
  stripes?: boolean;
  /** ULID of a header and footer that reports share. The ones below come before it. */
  letterhead?: string;
  header?: ReportBand;
  footer?: ReportBand;
  cover?: { title?: string; subtitle?: string; text?: string };
}

export interface WidgetDisplay {
  type: BlockType;
  style: DisplayStyle;
  drill?: DrillConfig;
  report?: ReportSettings;
  points?: PointsConfig;
}

/**
 * spec.map — per-type column mapping consumed by engine/block ([] → auto-map).
 * The builder derives it from the two-well model (lib/spec-map.ts).
 */
export interface WidgetMap {
  labelCol?: string;
  valueCol?: string;
  colorCol?: string;
  xCol?: string;
  /** `role` splits a combo's metrics into its bar and line wells. */
  series?: Array<{ name: string; col: string; color?: string; role?: ComboRole }>;
  items?: Array<{ label: string; col: string }>;
  titleCol?: string;
  subCol?: string;
  rightCol?: string;
  columns?: Array<{ key: string; label: string; align?: 'left' | 'right' }>;
  valueColMax?: string;
  maxCol?: string;
  /** scatter: the y axis (xCol carries the x axis). */
  yCol?: string;
  /** scatter: bubble weight column. */
  sizeCol?: string;
  /** progress: goal-oriented alias of maxCol. */
  targetCol?: string;
  /** sankey: where the flow goes to. */
  toCol?: string;
  /** bars, line, area, radar: each value of it is a series. */
  splitCol?: string;
  startCol?: string;
  endCol?: string;
  /** treemap/sunburst: from the largest group to the smallest. */
  levels?: string[];
}

/** A model, or a saved question, that SQL reads as `:name`. */
export interface SqlRead {
  name: string;
  model?: string;
  widget?: string;
}

export interface SqlColumn {
  name: string;
  type: FieldType;
}

/** Canonical widgets.spec for kind=sql (backend shape is the contract). */
export interface SqlWidgetSpec {
  sql: string;
  params: WidgetParam[];
  /** What the SQL reads by a `:name` besides the tables. */
  reads?: SqlRead[];
  /** What the SQL answered with, for a question to read. */
  columns?: SqlColumn[];
  display: WidgetDisplay;
  map?: WidgetMap;
  limit?: number;
}

// ---- kind=model (semantic layer) ----

/**
 * Model-kind filter op allowlist (wire strings, engine/sqlgen side).
 * `in` takes an array value, `between` a [min,max] pair, `is_null` no value.
 */
export const MODEL_FILTER_OPS = [
  '=',
  '!=',
  '>',
  '>=',
  '<',
  '<=',
  'in',
  'between',
  'contains',
  'is_null',
] as const;
export type ModelFilterOp = (typeof MODEL_FILTER_OPS)[number];

/** One query dimension: a dataset field ref, and how it is grouped. */
export interface ModelDimensionSpec extends Grouping {
  field: string;
}

/** Value-backed OR param-backed filter (exactly one of value/param). */
export interface FieldFilterSpec {
  field: string;
  op: ModelFilterOp;
  value?: unknown;
  param?: string;
}

/** A condition over a field, or the ones of a segment of the model. */
export type ModelFilterSpec = FieldFilterSpec | { segment: string };

export interface ModelOrderBy {
  /** A declared ref: dimension field name or metric name. */
  ref: string;
  dir: 'asc' | 'desc';
}

/** The compiled-query request the semantic layer resolves by ref lookup. */
/** What a question reads besides a model: only one of them. */
export interface QuestionSource {
  model?: string;
  /** A saved question. */
  widget?: string;
  /** Of the same connection. */
  table?: string;
}

export const JOIN_TYPES = ['left', 'inner', 'right', 'full'] as const;
export type JoinType = (typeof JOIN_TYPES)[number];

export const MATCH_OPS = ['=', '!=', '<', '<=', '>', '>='] as const;
export type MatchOp = (typeof MATCH_OPS)[number];

/** Each side is an expression: over the fields of the question, and over the ones of the source. */
export interface JoinMatch {
  left: string;
  op: MatchOp;
  right: string;
}

/** Its fields are in the question as `<name>__<field>`. */
export interface QuestionJoin {
  name: string;
  label?: string;
  type: JoinType;
  source: QuestionSource;
  on: JoinMatch[];
}

export interface ModelQuery {
  /** The saved question that it is about, in place of a model. */
  source?: QuestionSource;
  joins?: QuestionJoin[];
  dimensions: ModelDimensionSpec[];
  /** Named-metric names from the dataset, or numeric field refs (default agg). */
  metrics: string[];
  filters: ModelFilterSpec[];
  orderBy: ModelOrderBy[];
  limit?: number;
  calculations?: Calculation[];
  /** Fields and metrics that only this question has. */
  columns?: CalculatedField[];
  measures?: NamedMetric[];
  /** More questions, each about the answer to the one before. */
  steps?: ModelStep[];
}

export type ModelStep = Partial<Omit<ModelQuery, 'steps' | 'source'>>;

export interface FixedGoal {
  field: string;
  from: string;
  to: string;
  target: number;
  /** Without one, the goal is to be reached. */
  kind?: GoalKind;
}

/** A goal of the organization, in the period that today is in. */
export interface MovingGoal {
  set: string;
  unit: GoalUnit;
}

export type PeriodGoal = FixedGoal | MovingGoal;

/** Canonical widgets.spec for kind=model. No map: the server auto-maps d0/m0. */
export interface ModelWidgetSpec {
  goal?: PeriodGoal;
  query: ModelQuery;
  params?: WidgetParam[];
  display: WidgetDisplay;
}

// ---- kind=pivot (tabela dinâmica) ----

/** One row/col axis entry: a dataset field ref, and how it is grouped. */
export interface PivotAxisFieldSpec extends Grouping {
  field: string;
}

/** One value: a named-metric name OR a numeric field ref (server default agg). */
export interface PivotValueSpec {
  metric: string;
}

/** Subtotal/total toggles — all server-computed (engine/block). */
export interface PivotOptions {
  rowTotals: boolean;
  colTotals: boolean;
  grandTotal: boolean;
  rowSubtotals: boolean;
}

/** Absent options on the wire mean these (the builder always emits them). */
export const PIVOT_OPTION_DEFAULTS: PivotOptions = {
  rowTotals: true,
  colTotals: true,
  grandTotal: true,
  rowSubtotals: false,
};

/** spec.pivot — the engine/block request. Filters ride INSIDE it, the same
 *  ModelFilterSpec wire shape the model kind puts in query.filters (and
 *  param-backed filters declare spec.params the same way). Caps are enforced
 *  server-side (≤3 rows / ≤2 cols / ≤5 values). */
export interface PivotQuery {
  rows: PivotAxisFieldSpec[];
  cols: PivotAxisFieldSpec[];
  values: PivotValueSpec[];
  options?: PivotOptions;
  filters?: ModelFilterSpec[];
  /** Shown after the values. */
  calculations?: Calculation[];
  /** The question whose answer the table is made from. Absent: the rows of the model. */
  from?: Partial<ModelQuery>;
  source?: QuestionSource;
  joins?: QuestionJoin[];
  columns?: CalculatedField[];
  measures?: NamedMetric[];
}

/** Canonical widgets.spec for kind=pivot. display carries no type (the block
 *  is always a PivotBlock emitted by backend/engine/block) — it exists
 *  only for style passthrough and the drill config. */
export interface PivotWidgetSpec {
  pivot: PivotQuery;
  params?: WidgetParam[];
  display?: { style?: DisplayStyle; drill?: DrillConfig; points?: PointsConfig };
}

export type WidgetSpec = SqlWidgetSpec | ModelWidgetSpec | PivotWidgetSpec;

export function isModelSpec(spec: WidgetSpec): spec is ModelWidgetSpec {
  return 'query' in spec;
}

export function isSqlSpec(spec: WidgetSpec): spec is SqlWidgetSpec {
  return 'sql' in spec;
}

export function isPivotSpec(spec: WidgetSpec): spec is PivotWidgetSpec {
  return 'pivot' in spec;
}

export interface WidgetDataSourceRef {
  ulid: string;
  name: string;
  engine: string;
}

export interface WidgetDatasetRef {
  ulid: string;
  name: string;
}

export interface WidgetSummary {
  /** The widget, or its model, cannot be read. Only the lists show it. */
  unreadable?: boolean;
  /** It asks for something hidden from this person, who gets no spec to edit. */
  withheld?: boolean;
  permissions?: ResourcePermissions;
  /** Safe parameter metadata exposed to readers, without query definitions. */
  params?: Array<{
    name: string;
    label?: string;
    kind?: string;
    type?: string;
    multiple?: boolean;
  }>;
  ulid: string;
  name: string;
  description: string | null;
  kind: WidgetKind;
  /** What it is drawn as, or 'pivot'. Absent when it cannot be read. */
  chart?: string;
  dataSource: WidgetDataSourceRef | null;
  /** Present for kind=model (the dataset the query compiles against). */
  dataset?: WidgetDatasetRef | null;
  /** The folder this widget is filed under (null/absent = uncollected). */
  collection?: CollectionRef | null;
  /** The only dashboard that it is for. Null: it is in the library. */
  dashboard?: { ulid: string; name: string } | null;
  specHash: string | null;
  createdAt: string | null;
  updatedAt: string | null;
  /** Governance: this user's star and the org-wide pin (see features/governance). */
  favorite?: boolean;
  pinned?: boolean;
  /** Who answers for it. */
  owner?: Owner | null;
}

export interface Widget extends WidgetSummary {
  spec: WidgetSpec;
}

export interface WidgetPayload {
  name: string;
  description?: string | null;
  /** Required for kind=sql. */
  dataSourceUlid?: string;
  /** Required for kind=model. */
  datasetUlid?: string;
  kind: WidgetKind;
  spec: WidgetSpec;
  /** `null` is nobody. */
  ownerUlid?: string | null;
  /** Only for this dashboard, and `null` puts it in the library. */
  dashboardUlid?: string | null;
}

export interface PageMeta {
  page: number;
  perPage: number;
  total: number;
}

export interface WidgetListFilters {
  kind?: WidgetKind;
  search?: string;
  /** '' / absent = every widget, 'none' = uncollected, else a collection ulid. */
  collection?: string;
  /** Governance: only the widgets this user starred. */
  favorite?: boolean;
  page?: number;
  perPage?: number;
}

/** ResultNormalizer's portable column types. */
export const COLUMN_TYPES = [
  'number',
  'string',
  'boolean',
  'date',
  'datetime',
  'json',
  'binary',
] as const;
export type ColumnType = (typeof COLUMN_TYPES)[number];

export interface ResultColumn {
  name: string;
  type: ColumnType;
  /** Model kind: d0, m0… */
  key?: string;
  /** Model kind: the dataset ref behind the d0/m0 column key. */
  ref?: string;
  /** Model kind: the display label the server resolved for the column. */
  label?: string;
}

/** POST /datasources/{ulid}/query result (rows are positional tuples). */
export interface SqlRunResult {
  columns: ResultColumn[];
  rows: unknown[][];
  rowCount: number;
  execMs: number | null;
  truncated: boolean;
}

export interface PreviewMeta {
  rowCount: number;
  truncated: boolean;
  execMs: number | null;
  cache: string;
  generatedAt: string;
  warnings: string[];
  /**
   * Present only when the query was answered from a stored copy rather than
   * from the source: `'materialized'` for a materialized model,
   * `'rollup'` for a pre-aggregation. `rollup` then names WHICH one, and
   * `materializedAt` says when those numbers were produced — the builder
   * shows both, because a preview that silently comes back a hundred times
   * faster is a preview nobody can verify.
   */
  dataSource?: string;
  rollup?: { ulid: string; name: string };
  materializedAt?: string;
  /** False when a join can have made a number count the same row twice. */
  fanoutSafe?: boolean;
  /** Tables whose rows a join repeated, and that were counted once all the same. */
  dedupedAliases?: string[];
}

export interface PreviewResult {
  block: Block;
  columns: ResultColumn[];
  meta: PreviewMeta;
}

/** The two-well model driving spec.map for the SQL kind. */
export interface WellMapping {
  /** Dimension well: the label / x axis. */
  labelCol: string | null;
  /** The other dimensions, for the charts with more than one group. */
  groupCols?: string[];
  /** Metric well (values / series) — ordered numeric columns. */
  valueCols: string[];
  /** Calculations over the values. Numbers show them under the value. */
  calculations?: string[];
}
