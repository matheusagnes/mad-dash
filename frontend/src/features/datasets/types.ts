import type { ResourcePermissions } from '@/features/access/permissions';
/**
 * Frontend mirror of the backend datasets contract.
 *
 * The definition is a union of two bases (the mode is chosen at creation and
 * never changes afterwards):
 * - tables (default, `base` omitted on the wire):
 *   {primary, tables[{alias,name,schema}], joins[{left,right,type,on[{left,right}]}],
 *    fields[{name,label,type,table,column | expression}],
 *    metrics[{name,label,agg,field,filter?}]}
 * - sql (`base: 'sql'`): {sql, params?[{name,type,default?,required?}],
 *    fields[{name,label,type,column | expression}], metrics[...same]}
 *   `:name` placeholders in the SQL must exactly match the declared params
 *   (the server 422s with details.missing/undeclared, widget-style).
 * This module mirrors it 1:1 so the builder edits exactly what the API
 * persists.
 *
 * NAMING CAVEAT: `DatasetDefinition` (and `Dataset.definition`) keeps the
 * TABLES member's shape — the widgets feature consumes `Dataset` and narrows
 * `field.table` on it (model-fields.ts), so retyping it as the union would
 * break files this feature must not touch. The honest union is
 * `AnyDatasetDefinition`; inside this feature always go through
 * `definitionOf(dataset)` + `isSqlDefinition()`.
 */
import type { BlockFormat } from '@/shared/blocks/types';
import type { CollectionRef } from '@/features/collections/types';
import type { Verification } from '@/features/governance/types';
import type { ParamDefault, ParamOp } from '@/features/widgets/types';
import type { Owner } from '@/features/history/types';

// Mirror of backend/engine/model — `right` is not
// supported by the canon (rewrite the join direction instead).
export const JOIN_TYPES = ['inner', 'left'] as const;
export type JoinType = (typeof JOIN_TYPES)[number];

/** Semantic field types (client-side guess from raw column types on include). */
export const FIELD_TYPES = ['string', 'number', 'date', 'datetime', 'boolean'] as const;
export type FieldType = (typeof FIELD_TYPES)[number];

/**
 * Optional display semantics (mirror of backend/engine/model).
 * The two families are bound to the field's storage `type`: the numeric ones
 * are only valid on `number` fields, the textual ones only on `string`.
 */
export const NUMERIC_SEMANTIC_TYPES = ['currency', 'percent', 'quantity', 'duration'] as const;
export const TEXTUAL_SEMANTIC_TYPES = ['country', 'url', 'email', 'identifier'] as const;
export const SEMANTIC_TYPES = [...NUMERIC_SEMANTIC_TYPES, ...TEXTUAL_SEMANTIC_TYPES] as const;
export type NumericSemanticType = (typeof NUMERIC_SEMANTIC_TYPES)[number];
export type TextualSemanticType = (typeof TEXTUAL_SEMANTIC_TYPES)[number];
export type SemanticType = (typeof SEMANTIC_TYPES)[number];

export const TIME_UNITS = ['milliseconds', 'seconds', 'minutes', 'hours', 'days'] as const;
export type TimeUnit = (typeof TIME_UNITS)[number];

export const CURRENCIES = ['BRL', 'USD', 'EUR'] as const;
export type Currency = (typeof CURRENCIES)[number];

/** Number-formatting hints — only valid alongside a NUMERIC semantic type. */
export interface FormatOptions {
  /** Only valid when semanticType === 'currency'. */
  currency?: Currency;
  /** 0..6 server-side. */
  decimals?: number;
  compact?: boolean;
  /** Around the number, at most 12 characters each. */
  prefix?: string;
  suffix?: string;
  /** Multiplies the number: 0.01 shows cents as an amount. */
  scale?: number;
  /** What a duration is in. */
  unit?: TimeUnit;
}

export function isNumericSemanticType(value: SemanticType): value is NumericSemanticType {
  return (NUMERIC_SEMANTIC_TYPES as readonly string[]).includes(value);
}

/** Semantic types the backend accepts for a given storage type (may be empty). */
export function semanticTypesFor(type: FieldType): readonly SemanticType[] {
  if (type === 'number') return NUMERIC_SEMANTIC_TYPES;
  if (type === 'string') return TEXTUAL_SEMANTIC_TYPES;
  return [];
}

/** Display semantics shared by every field shape; both keys are OMITTED when
 * unset (the backend round-trip asserts absence — never send null/{}). */
export interface FieldSemantics {
  /** What it means, for who reads the model and for the assistant. */
  description?: string;
  semanticType?: SemanticType;
  formatOptions?: FormatOptions;
}

export const METRIC_AGGS = [
  'sum',
  'avg',
  'count',
  'min',
  'max',
  'countDistinct',
  'median',
  'percentile',
  'stddev',
  'variance',
] as const;
export type MetricAgg = (typeof METRIC_AGGS)[number];

/** engine/sqlgen op allowlist (client mirror). */
export const FILTER_OPS = [
  '=',
  '!=',
  '>',
  '>=',
  '<',
  '<=',
  'in',
  'not_in',
  'between',
  'is_null',
  'is_not_null',
  'contains',
  'starts_with',
  'ends_with',
] as const;
export type FilterOp = (typeof FILTER_OPS)[number];

/** Wire operators follow engine/sqlgen; labels keep their existing locale keys. */
export const FILTER_OP_LABELS: Record<FilterOp, string> = {
  '=': 'eq',
  '!=': 'neq',
  '>': 'gt',
  '>=': 'gte',
  '<': 'lt',
  '<=': 'lte',
  in: 'in',
  not_in: 'notIn',
  between: 'between',
  is_null: 'isNull',
  is_not_null: 'notNull',
  contains: 'contains',
  starts_with: 'startsWith',
  ends_with: 'endsWith',
};

/**
 * How many rows of a join's RIGHT table exist per row of its LEFT one — the
 * fan-out declaration (mirror of engine/model). Absent
 * means "never declared": the server keeps the historical behaviour and
 * warns instead of deduplicating.
 */
export const JOIN_CARDINALITIES = ['one', 'many'] as const;
export type JoinCardinality = (typeof JOIN_CARDINALITIES)[number];

export interface DatasetTable {
  alias: string;
  name: string;
  schema?: string | null;
  /**
   * Columns that uniquely identify one row of this table. Required to
   * aggregate safely across a to-many join (the server 422s
   * `semantic.fanout_key_missing` otherwise). OMITTED when unset.
   */
  key?: string[];
}

/** One equality pair: column on the join's left table = column on the right. */
export interface JoinCondition {
  left: string;
  right: string;
}

export interface DatasetJoin {
  /** Alias of the already-connected table. */
  left: string;
  /** Alias of the table being joined in. */
  right: string;
  type: JoinType;
  /** Fan-out declaration; OMITTED when the user has not decided. */
  cardinality?: JoinCardinality;
  on: JoinCondition[];
}

export interface ColumnField extends FieldSemantics {
  name: string;
  label: string;
  type: FieldType;
  table: string;
  column: string;
  /** How the values are written, when they are not of `type` in the database. */
  read?: Reading;
  /** Where the value is inside of the JSON document of the column, as `address.city`. */
  path?: string;
}

export const READINGS = [
  'epoch',
  'epoch_ms',
  'iso',
  'dmy',
  'mdy',
  'ymd',
  'decimal_point',
  'decimal_comma',
] as const;
export type Reading = (typeof READINGS)[number];

export interface CalculatedField extends FieldSemantics {
  name: string;
  label: string;
  type: FieldType;
  /** Safe expression grammar over other field names (parsed server-side). */
  expression: string;
}

export type DatasetField = ColumnField | CalculatedField;

/** SQL-mode field: `column` names a column of the base query's result set. */
export interface SqlColumnField extends FieldSemantics {
  name: string;
  label: string;
  type: FieldType;
  column: string;
  read?: Reading;
  path?: string;
}

export type SqlDatasetField = SqlColumnField | CalculatedField;

export function isCalculatedField(field: DatasetField | SqlDatasetField): field is CalculatedField {
  return 'expression' in field;
}

export interface MetricFilter {
  field: string;
  op: FilterOp;
  value?: unknown;
}

/** Conditions of the model with a name: which customers are "active". */
export interface Segment {
  name: string;
  label: string;
  description?: string;
  filter: MetricFilter[];
}

/** A condition written here, or a segment with all of its own. */
export type MetricCondition = MetricFilter | { segment: string };

export interface AggregatedMetric extends FieldSemantics {
  name: string;
  label: string;
  agg: MetricAgg;
  /** A declared field name, or '*' (rows) — valid only with agg 'count'. */
  field: string;
  /** Between 0 and 100, only with agg 'percentile': 90 is above 90% of the values. */
  percentile?: number;
  filter?: MetricCondition[];
}

/** Calculated with other metrics after each was aggregated: "revenue / orders". */
export interface CalculatedMetric extends FieldSemantics {
  name: string;
  label: string;
  expression: string;
}

export type NamedMetric = AggregatedMetric | CalculatedMetric;

export function isCalculatedMetric(metric: NamedMetric): metric is CalculatedMetric {
  return 'expression' in metric;
}

/** Tables-based definition (see NAMING CAVEAT in the module doc). */
export interface DatasetDefinition {
  /** Discriminator; omitted on the wire for tables (the default base). */
  base?: 'tables';
  primary: string;
  tables: DatasetTable[];
  joins: DatasetJoin[];
  fields: DatasetField[];
  segments?: Segment[];
  metrics: NamedMetric[];
}

/** Dataset modes — chosen at creation, locked after the first save. */
export const DATASET_MODES = ['tables', 'sql'] as const;
export type DatasetMode = (typeof DATASET_MODES)[number];

export const DATASET_PARAM_TYPES = ['string', 'number', 'date', 'date_range'] as const;
export type DatasetParamType = (typeof DATASET_PARAM_TYPES)[number];

/** One declared `:placeholder` of a SQL-based definition. */
export interface DatasetSqlParam {
  name: string;
  type: DatasetParamType;
  default?: ParamDefault;
  required?: boolean;
  multiple?: boolean;
  column?: string;
  op?: ParamOp;
  time?: boolean;
}

/** SQL-based definition — the SQL is the model's base "table". */
export interface SqlDatasetDefinition {
  base: 'sql';
  sql: string;
  params?: DatasetSqlParam[];
  fields: SqlDatasetField[];
  segments?: Segment[];
  metrics: NamedMetric[];
}

/** The honest wire union (see NAMING CAVEAT in the module doc). */
export type AnyDatasetDefinition = DatasetDefinition | SqlDatasetDefinition;

export function isSqlDefinition(
  definition: AnyDatasetDefinition,
): definition is SqlDatasetDefinition {
  return definition.base === 'sql';
}

/**
 * Honest view of a dataset's definition: the API returns either union member
 * even though `Dataset.definition` is typed as the tables member (widgets
 * compatibility). Every datasets-feature read goes through this accessor.
 */
export function definitionOf(dataset: Dataset): AnyDatasetDefinition {
  return dataset.definition as AnyDatasetDefinition;
}

export interface DatasetDataSourceRef {
  ulid: string;
  name: string;
  engine: string;
}

export interface Dataset {
  /** What is stored cannot be read. Only the lists show it, and `definition` is null there. */
  unreadable?: boolean;
  /** Part of it is hidden from this person, who cannot save over it. */
  withheld?: boolean;
  permissions?: ResourcePermissions;
  ulid: string;
  name: string;
  slug: string;
  description: string | null;
  dataSource: DatasetDataSourceRef;
  /** The folder this model is filed under (null/absent = uncollected). */
  collection?: CollectionRef | null;
  definition: DatasetDefinition;
  version: number;
  status: string;
  updatedAt: string | null;
  /**
   * Governance (see features/governance): this user's star, the org-wide pin
   * and the verified badge — which EXPIRES when the definition changes.
   */
  favorite?: boolean;
  pinned?: boolean;
  verification?: Verification | null;
  /** Who answers for it. */
  owner?: Owner | null;
  searchField?: string | null;
}

export interface DatasetCreatePayload {
  name: string;
  description?: string | null;
  dataSourceUlid: string;
  definition: AnyDatasetDefinition;
}

/** PATCH body — the data source (and the base mode) never change after creation. */
export interface DatasetUpdatePayload {
  name?: string;
  description?: string | null;
  definition?: AnyDatasetDefinition;
  /** `false` asks first, with `version.breaks`, when widgets would change. */
  anyway?: boolean;
  /** `null` is nobody. */
  ownerUlid?: string | null;
  /** The text that the general search looks for in its rows. `null` turns it off. */
  searchField?: string | null;
}

export interface DatasetQueryFilter {
  field: string;
  op: FilterOp;
  value?: unknown;
}

/** POST …/preview body member (plan: {query:{dimensions,metrics,filters,orderBy,limit}}). */
export interface DatasetPreviewQuery {
  dimensions: string[];
  metrics: string[];
  filters?: DatasetQueryFilter[];
  orderBy?: Array<{ ref: string; dir: 'asc' | 'desc' }>;
  limit?: number;
}

export interface DatasetPreviewData {
  columns: string[];
  rows: unknown[][];
}

export interface DatasetPreviewMeta {
  rowCount?: number;
  truncated?: boolean;
  execMs?: number;
  /** False when a to-many join can still inflate the numbers (no key). */
  fanoutSafe?: boolean;
  /** Table aliases whose rows were deduplicated to make that true. */
  dedupedAliases?: string[];
  columns?: Array<{ ref: string; label: string; format?: BlockFormat | null }>;
  [key: string]: unknown;
}

/** Preview envelope kept together so the UI can render the meta line. */
export interface DatasetPreviewResult {
  data: DatasetPreviewData;
  meta: DatasetPreviewMeta;
}

/** POST /datasets/probe body — runs the draft SQL, powers "Detectar campos". */
export interface DatasetProbePayload {
  dataSourceUlid: string;
  sql: string;
  params?: DatasetSqlParam[];
}

/** Probe column: `type` is the normalized portable type (best effort). */
export interface DatasetProbeColumn {
  name: string;
  type: string;
}

export interface DatasetProbeData {
  columns: DatasetProbeColumn[];
  /** Sample rows, ≤20 server-side. */
  rows: unknown[][];
}

export interface DatasetProbeResult {
  data: DatasetProbeData;
  meta: DatasetPreviewMeta;
}
