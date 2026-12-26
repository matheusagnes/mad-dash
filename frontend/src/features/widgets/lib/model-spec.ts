/**
 * Model-kind draft ⇄ canonical spec (the lib/spec-map counterpart for
 * kind=model). The builder store keeps a ModelDraft (rows with stable ids,
 * raw filter inputs); this module owns the pure derivation both ways:
 *
 * - modelDraftSpec():   draft → wire spec {query, params?, display}. Label
 *   overrides ride in display.style.labels (display-only — never re-query),
 *   param-backed filters declare spec.params, incomplete filter rows and
 *   dangling orderBy refs are pruned.
 * - hydrateModelDraft(): saved spec → draft pieces (editing a widget).
 */
import type { FieldType } from '@/features/datasets/types';
import type { Calculation } from './calculations';
import { finalGroups } from './model-fields';
import { asksQuestion, writtenOf, type WrittenQuery } from './steps';
import { groupingOf, type Grouping } from './grouping';
import type {
  BlockType,
  FieldFilterSpec,
  ModelFilterOp,
  ModelFilterSpec,
  ModelOrderBy,
  ModelWidgetSpec,
  PeriodGoal,
  WidgetDisplay,
  WidgetParam,
} from '../types';

// ---- draft shapes ----

export interface ModelDimensionDraft extends Grouping {
  /** Stable row id (drag/sort/popover identity — never on the wire). */
  id: string;
  field: string;
  /** Label override — emitted as display.style.labels[field], never in query. */
  label?: string;
}

export interface ModelMetricDraft {
  id: string;
  /** Named-metric name OR numeric field ref (server default agg). */
  ref: string;
}

export interface ModelFilterDraft {
  id: string;
  /** A segment of the model. The rest of the row waits for a field. */
  segment?: string;
  field: string;
  /** Snapshot of the field's type (drives op set + value coercion). */
  fieldType: FieldType;
  op: ModelFilterOp;
  /** Raw input text; parsed per op/type at spec build. */
  value: string;
  /** Second bound for `between`. */
  value2: string;
  useParam: boolean;
  param: string;
}

export interface ModelDraft {
  goal?: PeriodGoal;
  datasetUlid: string | null;
  dimensions: ModelDimensionDraft[];
  metrics: ModelMetricDraft[];
  filters: ModelFilterDraft[];
  orderBy: ModelOrderBy[];
  calculations: Calculation[];
  /** What Explore made, which goes back as it came. */
  written?: WrittenQuery;
}

let idSeq = 0;
/** Stable per-session row ids for draft rows. */
export const nextId = (prefix: string): string => `${prefix}${++idSeq}`;

export const emptyModel = (): ModelDraft => ({
  datasetUlid: null,
  dimensions: [],
  metrics: [],
  filters: [],
  orderBy: [],
  calculations: [],
});

/** ≥1 dimension OR ≥1 metric — the model preview/save gate. */
export function isModelRunnable(model: ModelDraft): boolean {
  if (model.goal && (model.dimensions.length !== 0 || model.metrics.length !== 1)) return false;
  // Without any, the answer to a saved question is kept whole.
  return model.dimensions.length > 0 || model.metrics.length > 0 || asksQuestion(model.written);
}

// ---- draft → spec ----

const coerceScalar = (raw: string, type: FieldType): unknown => {
  const value = raw.trim();
  if (type === 'number') {
    const n = Number(value);
    return Number.isFinite(n) ? n : value;
  }
  if (type === 'boolean') return value === 'true';
  return value;
};

/** Draft filter → wire filter; null when the row is still incomplete. */
export function compileFilter(filter: ModelFilterDraft): ModelFilterSpec | null {
  if (filter.segment !== undefined) return { segment: filter.segment };
  if (filter.field === '') return null;
  if (filter.useParam) {
    const param = filter.param.trim();
    return param === '' ? null : { field: filter.field, op: filter.op, param };
  }
  if (filter.op === 'is_null') return { field: filter.field, op: filter.op };
  if (filter.op === 'between') {
    if (filter.value.trim() === '' || filter.value2.trim() === '') return null;
    return {
      field: filter.field,
      op: filter.op,
      value: [
        coerceScalar(filter.value, filter.fieldType),
        coerceScalar(filter.value2, filter.fieldType),
      ],
    };
  }
  if (filter.value.trim() === '') return null;
  if (filter.op === 'in') {
    const values = filter.value
      .split(',')
      .map((v) => v.trim())
      .filter((v) => v !== '')
      .map((v) => coerceScalar(v, filter.fieldType));
    return values.length === 0 ? null : { field: filter.field, op: filter.op, value: values };
  }
  return {
    field: filter.field,
    op: filter.op,
    value: coerceScalar(filter.value, filter.fieldType),
  };
}

/** Wire filters from draft rows — incomplete rows pruned (never block preview). */
export function compileFilterDrafts(filters: ModelFilterDraft[]): ModelFilterSpec[] {
  return filters.map(compileFilter).filter((f): f is ModelFilterSpec => f !== null);
}

/** The spec.params declared by param-backed filter rows (deduped by name). */
export function paramsFromFilterDrafts(filters: ModelFilterDraft[]): WidgetParam[] {
  return [
    ...new Set(
      filters
        .filter((f) => !f.segment && f.useParam && f.param.trim() !== '' && f.field !== '')
        .map((f) => f.param.trim()),
    ),
  ].map((name): WidgetParam => ({ name }));
}

/** What a click does. The numbers of a question in steps are not the ones of the model, so there
 *  is nothing of it to open behind them. */
export function clicksOf(
  { drill, points }: Partial<WidgetDisplay>,
  isInSteps: boolean,
): Pick<WidgetDisplay, 'drill' | 'points'> {
  if (!isInSteps) return { ...(drill && { drill }), ...(points && { points }) };
  if (!drill) return {};
  const mode = drill.mode === 'levels' ? 'none' : drill.mode;
  return { drill: { ...drill, mode, levels: undefined } };
}

/** The canonical kind=model spec derived from the draft pieces. */
export function modelDraftSpec(
  model: ModelDraft,
  display: WidgetDisplay,
  limit: number | null,
): ModelWidgetSpec {
  const declaredRefs = new Set([
    ...model.dimensions.map((d) => d.field),
    ...model.metrics.map((m) => m.ref),
    ...model.calculations.map((c) => c.name),
  ]);
  const labels: Record<string, string> = {};
  for (const dim of model.dimensions) {
    const label = dim.label?.trim();
    if (label) labels[dim.field] = label;
  }
  const params = paramsFromFilterDrafts(model.filters);

  return {
    ...(model.goal ? { goal: model.goal } : {}),
    query: {
      dimensions: model.dimensions.map((d) => ({
        field: d.field,
        ...groupingOf(d),
      })),
      metrics: model.metrics.map((m) => m.ref),
      filters: compileFilterDrafts(model.filters),
      // Dangling refs (removed rows) are pruned; order survives edits.
      orderBy: model.orderBy.filter((o) => declaredRefs.has(o.ref)),
      ...(limit !== null && limit > 0 ? { limit } : {}),
      ...(model.calculations.length > 0 ? { calculations: model.calculations } : {}),
      ...model.written,
    },
    ...(params.length > 0 ? { params } : {}),
    display: {
      type: display.type,
      style: {
        ...display.style,
        ...(Object.keys(labels).length > 0
          ? { labels: { ...(display.style.labels as object | undefined), ...labels } }
          : {}),
      },
      ...reportOf(display, new Set(finalGroups(model))),
      ...clicksOf(display, model.written !== undefined),
    },
  };
}

/** The report of a table, without the groups whose field is not in the question any more. */
export function reportOf(
  { type, report }: Pick<WidgetDisplay, 'type' | 'report'>,
  fields: Set<string>,
): Pick<WidgetDisplay, 'report'> {
  if (type !== 'table' || report === undefined) return {};
  const groups = (report.groups ?? []).filter(({ col }) => fields.has(col));
  // The last field is for the rows.
  return { report: { ...report, groups: groups.slice(0, Math.max(fields.size - 1, 0)) } };
}

// ---- spec → draft ----

/** Best-effort field type from a hydrated wire value (round-trips coercion). */
const inferFieldType = (value: unknown): FieldType => {
  const probe = Array.isArray(value) ? value[0] : value;
  if (typeof probe === 'number') return 'number';
  if (typeof probe === 'boolean') return 'boolean';
  return 'string';
};

const wireValueToText = (value: unknown): string =>
  value === null || value === undefined ? '' : String(value);

/** One wire filter → editable draft row (shared by model + pivot hydration). */
export function hydrateFilterDraft(filter: ModelFilterSpec): ModelFilterDraft {
  const segment = 'segment' in filter ? filter.segment : undefined;
  const f: FieldFilterSpec = 'segment' in filter ? { field: '', op: '=' } : filter;
  return {
    id: nextId('flt'),
    ...(segment !== undefined ? { segment } : {}),
    field: f.field,
    fieldType: inferFieldType(f.value),
    op: f.op,
    value:
      f.op === 'between' && Array.isArray(f.value)
        ? wireValueToText(f.value[0])
        : f.op === 'in' && Array.isArray(f.value)
          ? f.value.map(wireValueToText).join(', ')
          : wireValueToText(f.value),
    value2: f.op === 'between' && Array.isArray(f.value) ? wireValueToText(f.value[1]) : '',
    useParam: typeof f.param === 'string' && f.param !== '',
    param: f.param ?? '',
  };
}

export interface HydratedModelDraft {
  model: ModelDraft;
  display: WidgetDisplay;
  limit: number | null;
  params: WidgetParam[];
}

/** Reverse of modelDraftSpec(): draft pieces from a saved spec. */
export function hydrateModelDraft(
  spec: ModelWidgetSpec,
  datasetUlid: string | null,
): HydratedModelDraft {
  const display = spec.display ?? { type: 'table' as BlockType };
  const style = { ...(display.style ?? {}) };
  const labels =
    typeof style.labels === 'object' && style.labels !== null
      ? (style.labels as Record<string, string>)
      : {};
  if (spec.goal) {
    style.min = 0;
    if ('target' in spec.goal) style.max = spec.goal.target;
  }
  delete style.labels; // rebuilt from dimension rows at spec time

  // Every query list is optional on the wire (the API accepts specs written
  // by hand or by the seeder) — hydration must not assume any of them exist.
  const query = spec.query ?? {};
  const written = writtenOf(query);
  if (written) style.labels = labels; // also of the columns of later steps

  return {
    model: {
      ...(spec.goal ? { goal: spec.goal } : {}),
      datasetUlid,
      dimensions: (query.dimensions ?? []).map((d) => ({
        id: nextId('dim'),
        field: d.field,
        ...groupingOf(d),
        ...(typeof labels[d.field] === 'string' ? { label: labels[d.field] } : {}),
      })),
      metrics: (query.metrics ?? []).map((ref) => ({ id: nextId('met'), ref })),
      filters: (query.filters ?? []).map(hydrateFilterDraft),
      orderBy: (query.orderBy ?? []).map((o) => ({ ref: o.ref, dir: o.dir })),
      calculations: query.calculations ?? [],
      ...(written ? { written } : {}),
    },
    display: {
      type: display.type,
      style,
      ...(display.drill !== undefined ? { drill: display.drill } : {}),
      ...(display.report !== undefined ? { report: display.report } : {}),
      ...(display.points !== undefined ? { points: display.points } : {}),
    },
    limit: query.limit ?? null,
    params: spec.params ?? [],
  };
}
