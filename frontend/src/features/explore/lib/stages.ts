/** What each step of a chain can name: its source, or the columns that the one before gives. */
import {
  isCalculatedMetric,
  type FieldType,
  type MetricAgg,
  type NamedMetric,
} from '@/features/datasets/types';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { isTemporal } from '@/features/widgets/lib/model-fields';
import type { Bucket } from '@/features/widgets/lib/grouping';
import type { ColumnType, QuestionSource } from '@/features/widgets/types';
import { specHash } from '@/features/widgets/lib/spec-hash';
import { isTogether } from './question-spec';
import { fieldTypeOf } from './catalog';
import {
  isAggregateStep,
  isColumnStep,
  isGroupStep,
  isJoinStep,
  isMeasureStep,
  stagesOf,
  type ExploreQuestion,
  type ExploreStep,
} from '../types';

/** The origin of the columns that a step reads from another. */
const STEP_ORIGIN = '__step__';

/** A field of something that a question can read. */
export interface SourceField {
  name: string;
  label: string;
  type: FieldType;
  loose?: boolean;
}

/** The fields of the sources that the joins read, by sourceKey. */
export type SourceFields = Record<string, SourceField[] | undefined>;

export const sourceKey = (source: QuestionSource): string => specHash(source);

export const sourceItems = (fields: SourceField[]): CatalogItem[] =>
  fields.map((field) => ({ ...field, kind: 'field', origin: STEP_ORIGIN }));

/** The columns and the metrics of a step are in its catalog too, and the fields that it joins. */
export function stageCatalogs(
  { source, steps }: Pick<ExploreQuestion, 'source' | 'steps'>,
  items: CatalogItem[],
  joined: SourceFields = {},
): CatalogItem[][] {
  const catalogs: CatalogItem[][] = [];
  let given = items;
  stagesOf(steps).forEach((stage, at) => {
    given = [...given, ...joinedItems(stage, joined)];
    const catalog = [...given, ...writtenItems(stage, given)];
    catalogs.push(catalog);
    given =
      (at > 0 || source.kind === 'question') && !isTogether(stage)
        ? catalog.filter((item) => item.kind === 'field')
        : answered(stage, catalog);
  });
  return catalogs;
}

/** With the names that the server gives them. */
function joinedItems(stage: ExploreStep[], joined: SourceFields): CatalogItem[] {
  return stage.filter(isJoinStep).flatMap(({ join }) =>
    (joined[sourceKey(join.source)] ?? []).map((field): CatalogItem => ({
      ...field,
      kind: 'field',
      name: `${join.name}__${field.name}`,
      label: `${field.label} (${join.label || join.name})`,
      origin: join.name,
    })),
  );
}

function writtenItems(stage: ExploreStep[], given: CatalogItem[]): CatalogItem[] {
  const columns = stage.filter(isColumnStep).map(({ column }): CatalogItem => ({
    kind: 'field',
    name: column.name,
    label: column.label,
    type: column.type,
    origin: STEP_ORIGIN,
    field: column,
  }));
  const fields = [...given, ...columns];
  const measures = stage.filter(isMeasureStep).map(({ measure }): CatalogItem => ({
    kind: 'metric',
    name: measure.name,
    label: measure.label,
    type: 'number',
    origin: STEP_ORIGIN,
    metric: measure,
    // The largest average is still an average.
    loose: !isCalculatedMetric(measure) && fields.some((f) => f.name === measure.field && f.loose),
  }));
  return [...columns, ...measures];
}

/** The columns of the answer, with the names that the server gives them. */
function answered(stage: ExploreStep[], catalog: CatalogItem[]): CatalogItem[] {
  const taken = new Set<string>();
  const field = (item: Omit<CatalogItem, 'kind' | 'origin'>): CatalogItem => {
    let name = item.name;
    for (let n = 2; taken.has(name); n++) name = `${item.name}_${n}`;
    taken.add(name);
    return { ...item, name, kind: 'field', origin: STEP_ORIGIN };
  };
  const labelOf = (kind: CatalogItem['kind'], name: string) =>
    catalog.find((item) => item.kind === kind && item.name === name);

  const groups = stage.filter(isGroupStep).map((step) =>
    field({
      name: step.field,
      label: labelOf('field', step.field)?.label ?? step.field,
      type: groupedType(fieldTypeOf(catalog, step.field), step.bucket),
    }),
  );
  const numbers = stage.flatMap((step) => {
    const name = isAggregateStep(step)
      ? step.metric
      : isMeasureStep(step)
        ? step.measure.name
        : null;
    if (name === null) return [];
    const item = labelOf('metric', name);
    return [
      field({
        name,
        label: item?.label ?? name,
        type: metricType(item?.metric, catalog),
        loose: item?.loose === true || !adds(item?.metric),
      }),
    ];
  });
  return [...groups, ...numbers];
}

function groupedType(type: FieldType, bucket: Bucket | undefined): ColumnType {
  if (bucket === undefined) return type;
  if (bucket === 'hour') return 'datetime';
  return isTemporal(type) && !bucket.includes('-of-') ? 'date' : 'number';
}

/** The first day of a group is a day. */
function metricType(metric: NamedMetric | undefined, catalog: CatalogItem[]): ColumnType {
  if (!metric || isCalculatedMetric(metric)) return 'number';
  return metric.agg === 'min' || metric.agg === 'max'
    ? fieldTypeOf(catalog, metric.field)
    : 'number';
}

/** The server knows whether a metric made of others adds up, and says it. */
const adds = (metric: NamedMetric | undefined) =>
  !metric || isCalculatedMetric(metric) || metric.agg === 'sum' || metric.agg === 'count';

/** What a field can be summarized with. The averages of the groups do not add up to anything. */
export function aggregationsFor(item: CatalogItem | undefined): MetricAgg[] {
  if (item === undefined) return ['count'];
  if (item.type === 'number') {
    const numeric: MetricAgg[] = ['sum', 'avg', 'median', 'min', 'max', 'countDistinct'];
    return item.loose ? numeric.filter((agg) => agg !== 'sum' && agg !== 'avg') : numeric;
  }
  return isTemporal(item.type) ? ['countDistinct', 'min', 'max'] : ['countDistinct'];
}

/** A name that nothing in the catalog has, from what somebody wrote. */
export const freeName = (label: string, catalog: CatalogItem[]): string =>
  freeIn(
    label,
    catalog.map((item) => item.name),
    56,
  );

/** The name of a join goes before the ones of its fields, so no other one of the chain has it. */
export const joinName = (label: string, steps: ExploreStep[]): string =>
  freeIn(
    label,
    steps.filter(isJoinStep).map(({ join }) => join.name),
    24,
  );

function freeIn(label: string, taken: string[], length: number): string {
  const plain = label
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, length)
    .replace(/_+$/, '');
  const base = /^[a-z]/.test(plain) ? plain : `c_${plain}`.replace(/_$/, '');
  let name = base;
  for (let n = 2; taken.includes(name); n++) name = `${base}_${n}`;
  return name;
}
