/**
 * Client-side mirror of backend/engine/model (fast feedback only —
 * the server re-validates everything, including expression parsing, which
 * the client cannot do). Built with a translator so messages are localized;
 * `t` must be bound to the 'models' namespace.
 *
 * Mirrored rules:
 * - identifier regex ^[A-Za-z_][A-Za-z0-9_]*$ on aliases/field/metric names
 * - primary + join endpoints must be declared aliases; every table reachable
 *   from primary through the join graph
 * - unique aliases / field names / metric names
 * - agg enum; the '*' pseudo-field only with `count`
 * - caps: 32 tables / 200 fields / 100 metrics / 50 segments
 * Fan-out metadata is checked for SHAPE only (`key` is a non-empty list of
 * distinct columns, `cardinality` is one|many). A missing key is a warning
 * the Joins tab renders inline, never a save blocker: the server only
 * refuses at QUERY time, and only for a query that actually fans out.
 */
import type { TFunction } from 'i18next';
import { z } from 'zod';
import { extractPlaceholders, paramDiff } from '@/features/widgets/lib/sql-params';
import { PARAM_OPS } from '@/features/widgets/types';
import { IDENTIFIER_RE, unreachableAliases } from './lib/definition';
import {
  CURRENCIES,
  DATASET_PARAM_TYPES,
  FIELD_TYPES,
  FILTER_OPS,
  JOIN_CARDINALITIES,
  JOIN_TYPES,
  METRIC_AGGS,
  SEMANTIC_TYPES,
  TIME_UNITS,
  isCalculatedField,
  isCalculatedMetric,
  isNumericSemanticType,
} from './types';
import type { DatasetDefinition, FieldSemantics, FieldType, MetricCondition } from './types';

export const DATASET_CAPS = {
  tables: 32,
  fields: 200,
  metrics: 100,
  segments: 50,
  keyColumns: 8,
} as const;
/** In characters, for what a field, a metric or a segment means. */
export const DESCRIPTION_CAP = 1000;

/** Optional display-semantics keys, identical on every field shape. */
const semanticShape = {
  description: z.string().max(DESCRIPTION_CAP).optional(),
  semanticType: z.enum(SEMANTIC_TYPES).optional(),
  formatOptions: z
    .object({
      currency: z.enum(CURRENCIES).optional(),
      decimals: z.number().int().min(0).max(6).optional(),
      compact: z.boolean().optional(),
      prefix: z.string().max(12).optional(),
      suffix: z.string().max(12).optional(),
      scale: z.number().optional(),
      unit: z.enum(TIME_UNITS).optional(),
    })
    .optional(),
};

/**
 * Pairing rules the backend enforces on semanticType/formatOptions:
 * - currency|percent|quantity|duration only on `number`, country|url|email|identifier
 *   only on `string`
 * - formatOptions requires a semanticType, and only a NUMERIC one
 * - formatOptions.currency requires semanticType === 'currency'
 */
function refineSemantics(
  field: FieldSemantics & { type: FieldType },
  ctx: z.RefinementCtx,
  t: TFunction<'models'>,
): void {
  const { semanticType, formatOptions } = field;

  if (semanticType !== undefined) {
    const numeric = isNumericSemanticType(semanticType);
    const requiredType = numeric ? 'number' : 'string';
    if (field.type !== requiredType) {
      ctx.addIssue({
        code: 'custom',
        path: ['semanticType'],
        message: t(
          numeric ? 'validation.semanticTypeNumberOnly' : 'validation.semanticTypeStringOnly',
          { semanticType: t(`semanticTypes.${semanticType}`) },
        ),
      });
    }
  }

  if (formatOptions === undefined) return;

  if (semanticType === undefined) {
    ctx.addIssue({
      code: 'custom',
      path: ['formatOptions'],
      message: t('validation.formatOptionsNeedSemanticType'),
    });
  } else if (!isNumericSemanticType(semanticType)) {
    ctx.addIssue({
      code: 'custom',
      path: ['formatOptions'],
      message: t('validation.formatOptionsNumericOnly'),
    });
  }

  if (formatOptions.currency !== undefined && semanticType !== 'currency') {
    ctx.addIssue({
      code: 'custom',
      path: ['formatOptions', 'currency'],
      message: t('validation.currencyNeedsCurrencyType'),
    });
  }
}

export function calculatedFieldSchema(t: TFunction<'models'>) {
  return z
    .object({
      name: z.string().regex(IDENTIFIER_RE, t('validation.identifier')),
      label: z.string().trim().min(1, t('validation.labelRequired')),
      type: z.enum(FIELD_TYPES),
      expression: z.string().trim().min(1, t('validation.expressionRequired')),
      ...semanticShape,
    })
    .superRefine((field, ctx) => refineSemantics(field, ctx, t));
}

/** One condition over a field. */
function conditionSchema(t: TFunction<'models'>) {
  return z
    .object({
      field: z.string().regex(IDENTIFIER_RE, t('validation.identifier')),
      op: z.enum(FILTER_OPS),
      value: z.unknown().optional(),
    })
    .superRefine((row, ctx) => {
      if (row.op === 'is_null' || row.op === 'is_not_null') return;
      const list = ['in', 'not_in', 'between'].includes(row.op);
      const values = list && Array.isArray(row.value) ? row.value : [row.value];
      if (
        (list && !Array.isArray(row.value)) ||
        values.length === 0 ||
        values.length > 200 ||
        (row.op === 'between' && values.length !== 2) ||
        values.some(
          (value) =>
            value === undefined ||
            value === null ||
            (typeof value !== 'string' && typeof value !== 'number' && typeof value !== 'boolean'),
        )
      ) {
        ctx.addIssue({
          code: 'custom',
          path: ['value'],
          message: t('metricsTab.filterInvalid'),
        });
      }
    });
}

export function segmentSchema(t: TFunction<'models'>) {
  return z.object({
    name: z.string().regex(IDENTIFIER_RE, t('validation.identifier')),
    label: z.string().trim().min(1, t('validation.labelRequired')),
    description: z.string().max(DESCRIPTION_CAP).optional(),
    filter: z.array(conditionSchema(t)).min(1, t('validation.segmentEmpty')),
  });
}

export function namedMetricSchema(t: TFunction<'models'>) {
  return z
    .object({
      name: z.string().regex(IDENTIFIER_RE, t('validation.identifier')),
      label: z.string().trim().min(1, t('validation.labelRequired')),
      ...semanticShape,
      agg: z.enum(METRIC_AGGS).optional(),
      field: z.string().optional(),
      percentile: z.number().optional(),
      // The server reads it: which metrics exist, and whether it ends.
      expression: z.string().optional(),
      filter: z
        .array(z.union([z.object({ segment: z.string().min(1) }), conditionSchema(t)]))
        .optional(),
    })
    .superRefine((metric, ctx) => {
      refineSemantics({ ...metric, type: 'number' }, ctx, t);
      const calculated = metric.expression !== undefined;
      const path = calculated ? 'expression' : metric.agg === undefined ? 'agg' : 'field';
      if (!metric[path]?.trim()) {
        const message = calculated ? 'validation.expressionRequired' : 'validation.fieldRequired';
        ctx.addIssue({ code: 'custom', path: [path], message: t(message) });
      }
      const { percentile = 0 } = metric;
      if (metric.agg === 'percentile' && !(percentile > 0 && percentile < 100)) {
        ctx.addIssue({
          code: 'custom',
          path: ['percentile'],
          message: t('validation.percentile'),
        });
      }
    });
}

/** Duplicate-name check over fields; returns the declared-name set. */
function refineFieldNames(
  fields: ReadonlyArray<{ name: string }>,
  ctx: z.RefinementCtx,
  t: TFunction<'models'>,
): Set<string> {
  const fieldNames = new Set<string>();
  fields.forEach((field, index) => {
    if (fieldNames.has(field.name)) {
      ctx.addIssue({
        code: 'custom',
        path: ['fields', index, 'name'],
        message: t('validation.duplicateField', { name: field.name }),
      });
    }
    fieldNames.add(field.name);
  });
  return fieldNames;
}

type Meaning = Pick<DatasetDefinition, 'segments' | 'metrics'>;

/** Rules of segments and metrics in both bases: dup names, '*'-only-count, refs. */
function refineMeaning(
  { segments = [], metrics }: Meaning,
  fieldNames: ReadonlySet<string>,
  ctx: z.RefinementCtx,
  t: TFunction<'models'>,
): void {
  const segmentNames = new Set<string>();
  const refineConditions = (of: string, rows: MetricCondition[], path: Array<string | number>) =>
    rows.forEach((row, index) => {
      if ('segment' in row ? segmentNames.has(row.segment) : fieldNames.has(row.field)) return;
      ctx.addIssue({
        code: 'custom',
        path: [...path, 'filter', index, 'segment' in row ? 'segment' : 'field'],
        message: t(
          'segment' in row ? 'validation.segmentUnknown' : 'validation.filterFieldUnknown',
          { name: of },
        ),
      });
    });
  segments.forEach((segment, index) => {
    if (segmentNames.has(segment.name)) {
      ctx.addIssue({
        code: 'custom',
        path: ['segments', index, 'name'],
        message: t('validation.duplicateSegment', { name: segment.name }),
      });
    }
    segmentNames.add(segment.name);
    refineConditions(segment.name, segment.filter, ['segments', index]);
  });

  const metricNames = new Set<string>();
  metrics.forEach((metric, index) => {
    if (metricNames.has(metric.name)) {
      ctx.addIssue({
        code: 'custom',
        path: ['metrics', index, 'name'],
        message: t('validation.duplicateMetric', { name: metric.name }),
      });
    }
    metricNames.add(metric.name);
    if (isCalculatedMetric(metric)) return;

    if (metric.field === '*') {
      if (metric.agg !== 'count') {
        ctx.addIssue({
          code: 'custom',
          path: ['metrics', index, 'field'],
          message: t('validation.starOnlyCount'),
        });
      }
    } else if (!fieldNames.has(metric.field)) {
      ctx.addIssue({
        code: 'custom',
        path: ['metrics', index, 'field'],
        message: t('validation.metricFieldUnknown', { name: metric.name }),
      });
    }

    refineConditions(metric.name, metric.filter ?? [], ['metrics', index]);
  });
}

export function datasetDefinitionSchema(t: TFunction<'models'>) {
  const identifier = z.string().regex(IDENTIFIER_RE, t('validation.identifier'));
  const label = z.string().trim().min(1, t('validation.labelRequired'));

  const table = z.object({
    alias: identifier,
    name: z.string().min(1),
    schema: z.string().min(1).nullable().optional(),
    // Fan-out key: absent or a non-empty list of distinct columns (mirror of
    // engine/model).
    key: z
      .array(z.string().min(1))
      .min(1, t('validation.keyRequired'))
      .max(DATASET_CAPS.keyColumns, t('validation.keyTooWide'))
      .refine((columns) => new Set(columns).size === columns.length, t('validation.keyDuplicate'))
      .optional(),
  });

  const join = z.object({
    left: identifier,
    right: identifier,
    type: z.enum(JOIN_TYPES),
    cardinality: z.enum(JOIN_CARDINALITIES).optional(),
    on: z
      .array(z.object({ left: z.string().min(1), right: z.string().min(1) }))
      .min(1, t('validation.joinOnRequired')),
  });

  const columnField = z
    .object({
      name: identifier,
      label,
      type: z.enum(FIELD_TYPES),
      table: identifier,
      column: z.string().min(1),
      ...semanticShape,
    })
    .superRefine((field, ctx) => refineSemantics(field, ctx, t));

  const calculatedField = calculatedFieldSchema(t);

  return z
    .object({
      primary: identifier,
      tables: z.array(table).min(1, t('validation.tablesRequired')).max(DATASET_CAPS.tables),
      joins: z.array(join),
      fields: z.array(z.union([columnField, calculatedField])).max(DATASET_CAPS.fields),
      segments: z.array(segmentSchema(t)).max(DATASET_CAPS.segments).optional(),
      metrics: z.array(namedMetricSchema(t)).max(DATASET_CAPS.metrics),
    })
    .superRefine((definition, ctx) => {
      const aliases = new Set<string>();
      definition.tables.forEach((entry, index) => {
        if (aliases.has(entry.alias)) {
          ctx.addIssue({
            code: 'custom',
            path: ['tables', index, 'alias'],
            message: t('validation.duplicateAlias', { alias: entry.alias }),
          });
        }
        aliases.add(entry.alias);
      });

      if (!aliases.has(definition.primary)) {
        ctx.addIssue({
          code: 'custom',
          path: ['primary'],
          message: t('validation.primaryUnknown'),
        });
      }

      definition.joins.forEach((join, index) => {
        for (const side of ['left', 'right'] as const) {
          if (!aliases.has(join[side])) {
            ctx.addIssue({
              code: 'custom',
              path: ['joins', index, side],
              message: t('validation.unknownAlias', { alias: join[side] }),
            });
          }
        }
      });

      const unreached = unreachableAliases(definition as DatasetDefinition);
      if (unreached.length > 0 && aliases.has(definition.primary)) {
        ctx.addIssue({
          code: 'custom',
          path: ['joins'],
          message: t('validation.unjoinedTables', { aliases: unreached.join(', ') }),
        });
      }

      const fieldNames = refineFieldNames(definition.fields, ctx, t);
      definition.fields.forEach((field, index) => {
        if (!isCalculatedField(field) && !aliases.has(field.table)) {
          ctx.addIssue({
            code: 'custom',
            path: ['fields', index, 'table'],
            message: t('validation.fieldTableUnknown', { name: field.name }),
          });
        }
      });

      refineMeaning(definition as Meaning, fieldNames, ctx, t);
    });
}

/**
 * SQL-based definition mirror. `engine` feeds the placeholder walker
 * (dollar-quoting is pgsql-only); the placeholder-set check mirrors the
 * backend exactly — `:name` uses and declared params must be the same set
 * (server 422s with details.missing/undeclared otherwise).
 */
export function sqlDatasetDefinitionSchema(t: TFunction<'models'>, engine?: string | null) {
  const sqlColumnField = z
    .object({
      name: z.string().regex(IDENTIFIER_RE, t('validation.identifier')),
      label: z.string().trim().min(1, t('validation.labelRequired')),
      type: z.enum(FIELD_TYPES),
      column: z.string().min(1),
      ...semanticShape,
    })
    .superRefine((field, ctx) => refineSemantics(field, ctx, t));

  const scalar = z.union([z.string(), z.number(), z.boolean()]);
  const param = z.object({
    name: z.string().regex(IDENTIFIER_RE, t('validation.identifier')),
    type: z.enum(DATASET_PARAM_TYPES),
    default: z.union([scalar, z.null(), z.array(scalar)]).optional(),
    required: z.boolean().optional(),
    multiple: z.boolean().optional(),
    column: z.string().optional(),
    op: z.enum([...PARAM_OPS.string, ...PARAM_OPS.number]).optional(),
    time: z.boolean().optional(),
  });

  return z
    .object({
      base: z.literal('sql'),
      sql: z.string().trim().min(1, t('validation.sqlRequired')),
      params: z.array(param).optional(),
      fields: z
        .array(z.union([sqlColumnField, calculatedFieldSchema(t)]))
        .min(1, t('validation.sqlFieldsRequired'))
        .max(DATASET_CAPS.fields),
      segments: z.array(segmentSchema(t)).max(DATASET_CAPS.segments).optional(),
      metrics: z.array(namedMetricSchema(t)).max(DATASET_CAPS.metrics),
    })
    .superRefine((definition, ctx) => {
      const params = definition.params ?? [];
      const declared = new Set<string>();
      params.forEach((entry, index) => {
        if (declared.has(entry.name)) {
          ctx.addIssue({
            code: 'custom',
            path: ['params', index, 'name'],
            message: t('validation.duplicateParam', { name: entry.name }),
          });
        }
        declared.add(entry.name);
      });

      const placeholders = extractPlaceholders(definition.sql, engine);
      const diff = paramDiff(placeholders, params);
      for (const name of diff.undeclared) {
        ctx.addIssue({
          code: 'custom',
          path: ['params'],
          message: t('validation.paramUndeclared', { name }),
        });
      }
      for (const name of diff.missing) {
        ctx.addIssue({
          code: 'custom',
          path: ['params'],
          message: t('validation.paramUnused', { name }),
        });
      }

      const fieldNames = refineFieldNames(definition.fields, ctx, t);
      refineMeaning(definition as Meaning, fieldNames, ctx, t);
    });
}
