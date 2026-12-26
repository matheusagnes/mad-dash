/**
 * The field/metric catalog a question is built from, for BOTH source kinds.
 *
 * - dataset: the saved model's own definition (reuses the builder's projection).
 * - table:   the ad-hoc model the server synthesizes for `?table=`. Its naming
 *   rule is a documented contract (backend/engine/sqlgen), so the client
 *   derives the identical catalog from the introspection it already holds —
 *   no extra round trip, and every ref the UI offers is one the server will
 *   resolve.
 *
 * Both paths produce the builder's CatalogItem, so the well/accept rules and
 * the viz registry work over either without a second code path.
 */
import { typeAndReading } from '@/features/datasets/lib/readings';
import type { SchemaTable } from '@/features/datasources/types';
import type { FieldType } from '@/features/datasets/types';
import type { FormulaName } from '@/features/formulas/api';
import {
  catalogFromDefinition,
  fieldColumnType,
  type CatalogItem,
} from '@/features/widgets/lib/model-fields';
import { FIELD_TYPES, isCalculatedMetric, type Dataset } from '@/features/datasets/types';
import type { ResultColumn } from '@/features/widgets/types';

/** What a formula can name. The metrics are only for the ones that put rows together. */
export const formulaNames = (catalog: CatalogItem[], metrics: boolean): FormulaName[] =>
  catalog
    .filter((item) => item.kind === 'field' || (metrics && item.kind === 'metric'))
    .map(({ kind, name, label, type }) => ({
      name,
      label,
      type: FIELD_TYPES.find((one) => one === type) ?? 'string',
      ...(kind === 'metric' ? { metric: true } : {}),
    }));

/** Mirror of engine/model — the ref grammar of a spec. */
const IDENTIFIER = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/;

/** Mirror of engine/sqlgen. */
const COUNT_METRIC_NAMES = ['rows', 'row_count', 'md_row_count'] as const;

/** Mirror of engine/sqlgen. */
const NUMERIC_AGGS = ['sum', 'avg', 'min', 'max'] as const;

/** Mirror of engine/sqlgen. */
export function adhocFieldType(rawType: string): FieldType {
  const type = rawType.toLowerCase();
  if (type.includes('bool')) return 'boolean';
  if (/int|serial|decimal|numeric|float|double|real|money/.test(type)) return 'number';
  if (/timestamp|datetime/.test(type)) return 'datetime';
  if (type.includes('date')) return 'date';
  return 'string';
}

/** Mirror of engine/sqlgen. */
export function humanize(name: string): string {
  const spaced = name.replace(/_+/g, ' ').trim();
  return spaced === '' ? name : spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

/** Only identifier-named tables can be explored ad hoc (the server refuses
 *  the rest, because quoting an arbitrary name is the injection hole). */
export function isExplorableTable(table: Pick<SchemaTable, 'name'>): boolean {
  return IDENTIFIER.test(table.name);
}

/**
 * The catalog of a raw table — the exact fields and metrics
 * engine/sqlgen synthesizes for it.
 */
export function catalogFromTable(table: SchemaTable): CatalogItem[] {
  const fields = table.columns
    .filter((column) => IDENTIFIER.test(column.name))
    .map((column) => {
      const { type } = typeAndReading(adhocFieldType(column.type), column.readAs);
      return {
        kind: 'field' as const,
        name: column.name,
        label: humanize(column.name),
        type: fieldColumnType(type),
        origin: 't',
      };
    });

  const taken = fields.map((field) => field.name);
  const metrics: CatalogItem[] = [];

  const countName = COUNT_METRIC_NAMES.find((name) => !taken.includes(name));
  if (countName !== undefined) {
    taken.push(countName);
    metrics.push({
      kind: 'metric',
      name: countName,
      label: 'Rows',
      type: 'number',
      origin: '__metrics__',
      metric: { name: countName, label: 'Rows', agg: 'count', field: '*' },
    });
  }

  for (const field of fields) {
    if (field.type !== 'number') continue;
    for (const agg of NUMERIC_AGGS) {
      const name = `${agg}_${field.name}`;
      if (taken.includes(name) || !IDENTIFIER.test(name)) continue;
      taken.push(name);
      metrics.push({
        kind: 'metric',
        name,
        label: `${agg.charAt(0).toUpperCase()}${agg.slice(1)} ${field.label.charAt(0).toLowerCase()}${field.label.slice(1)}`,
        type: 'number',
        origin: '__metrics__',
        metric: { name, label: `${agg} ${field.label}`, agg, field: field.name },
      });
    }
  }

  return [...metrics, ...fields];
}

/** The catalog of a saved model. */
export function catalogFromDataset(dataset: Dataset | null | undefined): CatalogItem[] {
  if (!dataset) return [];
  const segments = (dataset.definition.segments ?? []).map((segment): CatalogItem => ({
    kind: 'segment',
    name: segment.name,
    label: segment.label,
    type: 'boolean',
    origin: '__segments__',
  }));
  return [...catalogFromDefinition(dataset.definition), ...segments];
}

type Translate = (key: string, options?: Record<string, unknown>) => string;

/** What a generated metric of a table is called in the language of the reader. */
export function localizedMetricLabel(
  item: CatalogItem,
  items: CatalogItem[],
  t: Translate,
): string {
  const { metric } = item;
  if (item.kind !== 'metric' || !metric || isCalculatedMetric(metric)) return item.label;
  if (metric.field === '*') return t('guided.rows');
  const field = items.find((other) => other.kind === 'field' && other.name === metric.field);
  return t(`guided.aggregations.${metric.agg}`, { field: field?.label ?? metric.field });
}

/** Localize generated labels only. Saved semantic-model names belong to their author. */
export function localizedTableCatalog(items: CatalogItem[], t: Translate): CatalogItem[] {
  return items.map((item) =>
    item.kind === 'metric' && item.metric
      ? { ...item, label: localizedMetricLabel(item, items, t) }
      : item,
  );
}

/** Catalog → result columns, so the viz registry can type-check a dimension. */
export function catalogColumns(catalog: CatalogItem[]): ResultColumn[] {
  return catalog
    .filter((item) => item.kind !== 'segment')
    .map((item) => ({ name: item.name, type: item.type }));
}

/** Label for a ref, falling back to the ref itself (a stale link may hold one
 *  the source no longer declares). */
export function labelOf(catalog: CatalogItem[], ref: string): string {
  return catalog.find((item) => item.name === ref)?.label ?? ref;
}

/** The label of a segment, whose name a field may also have. */
export function segmentLabel(catalog: CatalogItem[], name: string): string {
  return catalog.find((item) => item.kind === 'segment' && item.name === name)?.label ?? name;
}

/** The field type behind a ref — `string` when the catalog has not loaded. */
export function fieldTypeOf(catalog: CatalogItem[], ref: string): FieldType {
  const type = catalog.find((item) => item.name === ref)?.type;
  return type === 'number' || type === 'boolean' || type === 'date' || type === 'datetime'
    ? type
    : 'string';
}
