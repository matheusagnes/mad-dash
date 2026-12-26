/**
 * Model-kind field catalog: projects a dataset definition into the shapes the
 * builder consumes — draggable catalog items (fields grouped by table origin +
 * pinned named metrics), synthesized ResultColumns for suggestViz(), the
 * WellMapping-compatible view of the model wells for the viz registry, filter
 * op sets per field type and the date-bucket sample labels.
 *
 * Pure module: no store, no react.
 */
import { firstWeekday } from '@/shared/formats';
import {
  isCalculatedField,
  type DatasetDefinition,
  type DatasetField,
  type FieldType,
  type NamedMetric,
} from '@/features/datasets/types';
import type { Bucket } from './grouping';
import { endingOf, type Ending, type WrittenQuery } from './steps';
import type { ColumnType, ModelFilterOp, ResultColumn, WellMapping } from '../types';

/** Grouping key of expression fields in the catalog (not a table alias). */
export const CALCULATED_ORIGIN = '__calculated__';
export const QUERY_ORIGIN = '__query__';

export interface CatalogItem {
  kind: 'field' | 'metric' | 'segment';
  /** The dataset ref (field name or metric name). */
  name: string;
  label: string;
  /** Portable column type ('number' for named metrics). */
  type: ColumnType;
  /** Table alias for column fields, CALCULATED_ORIGIN for expression fields. */
  origin: string;
  field?: DatasetField;
  metric?: NamedMetric;
  /** A number of each group that is not the one of all when added, as an average. */
  loose?: boolean;
}

export function fieldColumnType(type: FieldType): ColumnType {
  return type; // FieldType ⊂ ColumnType, 1:1 today (string/number/date/datetime/boolean)
}

/** All draggable items: named metrics first (pinned group), then fields. */
export function catalogFromDefinition(definition: DatasetDefinition): CatalogItem[] {
  const metrics: CatalogItem[] = definition.metrics.map((metric) => ({
    kind: 'metric',
    name: metric.name,
    label: metric.label || metric.name,
    type: 'number',
    origin: '__metrics__',
    metric,
  }));
  const fields: CatalogItem[] = definition.fields.map((field) => ({
    kind: 'field',
    name: field.name,
    label: field.label || field.name,
    type: fieldColumnType(field.type),
    origin: isCalculatedField(field) ? CALCULATED_ORIGIN : (field.table ?? QUERY_ORIGIN),
    field,
  }));
  return [...metrics, ...fields];
}

/** Synthesized columns so suggestViz() works unchanged for the model kind. */
export function compatColumns(definition: DatasetDefinition | null): ResultColumn[] {
  if (!definition) return [];
  return catalogFromDefinition(definition).map((item) => ({
    name: item.name,
    type: item.type,
  }));
}

interface Wells {
  dimensions: Array<{ field: string }>;
  metrics: Array<{ ref: string }>;
  written?: WrittenQuery;
}

const endOf = (model: Wells): Ending =>
  endingOf({
    dimensions: model.dimensions.map(({ field }) => ({ field })),
    metrics: model.metrics.map((m) => m.ref),
    steps: model.written?.steps,
  });

/** The fields that each row of the answer is of, after all the steps. */
export const finalGroups = (model: Wells): string[] => endOf(model).groups;

/**
 * WellMapping view of the model wells — feeds the viz registry's accepts()
 * and suggestViz() unchanged (first dimension plays the label column role).
 */
export function modelCompatMapping(
  model: Wells & { calculations: Array<{ name: string }> },
): WellMapping {
  const { groups, numbers, calculations } = endOf(model);
  return {
    labelCol: groups[0] ?? null,
    groupCols: groups.slice(1),
    valueCols: numbers,
    calculations: model.written?.steps ? calculations : model.calculations.map((c) => c.name),
  };
}

/** Case-insensitive subsequence match ("odate" hits "order_date"). */
export function fuzzyMatch(query: string, text: string): boolean {
  const q = query.trim().toLowerCase();
  if (q === '') return true;
  const t = text.toLowerCase();
  let i = 0;
  for (const ch of t) {
    if (ch === q[i]) i++;
    if (i === q.length) return true;
  }
  return false;
}

/** Catalog filtered by fuzzy query over label + name (best match first). */
export function searchCatalog(items: CatalogItem[], query: string): CatalogItem[] {
  const q = query.trim().toLowerCase();
  if (q === '') return items;
  const hits = items.filter((i) => fuzzyMatch(q, i.label) || fuzzyMatch(q, i.name));
  // Prefix > substring > subsequence, so Enter picks the intuitive best match.
  const rank = (i: CatalogItem): number => {
    const label = i.label.toLowerCase();
    const name = i.name.toLowerCase();
    if (label.startsWith(q) || name.startsWith(q)) return 0;
    if (label.includes(q) || name.includes(q)) return 1;
    return 2;
  };
  return [...hits].sort((a, b) => rank(a) - rank(b));
}

/** Whether a field type takes date buckets in the dimension popover. */
export function isTemporal(type: ColumnType | FieldType): boolean {
  return type === 'date' || type === 'datetime';
}

/** Ops offered per field type (v1 filter rows). */
export function opsForFieldType(type: FieldType): ModelFilterOp[] {
  switch (type) {
    case 'number':
      return ['=', '!=', '>', '>=', '<', '<=', 'between', 'in', 'is_null'];
    case 'date':
    case 'datetime':
      return ['=', '!=', '>', '>=', '<', '<=', 'between', 'is_null'];
    case 'boolean':
      return ['=', 'is_null'];
    default:
      return ['=', '!=', 'contains', 'in', 'is_null'];
  }
}

/** i18n-safe key per wire op (builder:modelFilters.ops.<key>). */
export const MODEL_FILTER_OP_KEYS: Record<ModelFilterOp, string> = {
  '=': 'eq',
  '!=': 'neq',
  '>': 'gt',
  '>=': 'gte',
  '<': 'lt',
  '<=': 'lte',
  in: 'in',
  between: 'between',
  contains: 'contains',
  is_null: 'isNull',
};

/**
 * Live sample label for a bucket (fixed sample date, viewer's locale) —
 * "05 mar 2026" / "mar/2026" / "T1/2026" / "2026".
 */
export function bucketSampleLabel(bucket: Bucket, locale: string): string {
  const sample = new Date(Date.UTC(2026, 2, 5, 14)); // Thu 2026-03-05
  const weekStart = new Date(Date.UTC(2026, 2, 5 - ((11 - firstWeekday()) % 7)));
  const day = (date: Date) =>
    new Intl.DateTimeFormat(locale, {
      day: '2-digit',
      month: 'short',
      year: 'numeric',
      timeZone: 'UTC',
    }).format(date);
  const monthShort = new Intl.DateTimeFormat(locale, { month: 'short', timeZone: 'UTC' })
    .format(sample)
    .replace(/\.$/, '');
  switch (bucket) {
    case 'day':
      return day(sample);
    case 'week':
      return day(weekStart);
    case 'month':
      return `${monthShort}/2026`;
    case 'quarter':
      return locale.toLowerCase().startsWith('en') ? 'Q1/2026' : 'T1/2026';
    case 'year':
      return '2026';
    case 'hour':
      return `${day(sample)} 14:00`;
    case 'hour-of-day':
      return '14:00';
    case 'day-of-week':
      return new Intl.DateTimeFormat(locale, { weekday: 'long', timeZone: 'UTC' }).format(sample);
    case 'month-of-year':
      return new Intl.DateTimeFormat(locale, { month: 'long', timeZone: 'UTC' }).format(sample);
    case 'range':
      return '';
  }
}
