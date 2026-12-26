/**
 * "Explorar a partir deste widget" — a saved widget re-opened as an ephemeral
 * question.
 *
 * The reverse of lib/question-spec for the two dataset-backed kinds. A
 * kind=sql widget has no semantic refs to chain steps over, so it returns
 * null and the caller says so instead of opening something half-broken.
 */
import { groupingOf } from '@/features/widgets/lib/grouping';
import {
  isModelSpec,
  isPivotSpec,
  type ModelStep,
  type ModelWidgetSpec,
  type PivotWidgetSpec,
  type Widget,
  type WidgetParam,
} from '@/features/widgets/types';
import { hydrateFilterDraft } from '@/features/widgets/lib/model-spec';
import { vizFromBlockType } from './question-spec';
import { emptySource, type ExploreQuestion, type ExploreSource, type ExploreStep } from '../types';

/** The steps of one question. A metric that it wrote is where it is used. */
function stageSteps(query: ModelStep, params: WidgetParam[], id: () => string): ExploreStep[] {
  const measures = new Map((query.measures ?? []).map((measure) => [measure.name, measure]));
  const used = (query.metrics ?? []).map((metric): ExploreStep => {
    const measure = measures.get(metric);
    return measure
      ? { id: id(), kind: 'measure', measure }
      : { id: id(), kind: 'aggregate', metric };
  });
  return [
    ...(query.joins ?? []).map((join): ExploreStep => ({ id: id(), kind: 'join', join })),
    ...(query.columns ?? []).map((column): ExploreStep => ({ id: id(), kind: 'column', column })),
    ...(query.filters ?? []).map((filter): ExploreStep => {
      if ('segment' in filter) return { id: id(), kind: 'segment', segment: filter.segment };
      const { field, fieldType, op, value, value2 } = hydrateFilterDraft(filter);
      const name = filter.param;
      const param = name && (params.find((one) => one.name === name) ?? { name });
      return {
        id: id(),
        kind: 'filter',
        field,
        fieldType,
        op,
        value,
        value2,
        ...(param ? { param } : {}),
      };
    }),
    ...(query.dimensions ?? []).map((dimension): ExploreStep => ({
      id: id(),
      kind: 'group',
      field: dimension.field,
      ...groupingOf(dimension),
    })),
    ...used,
    ...(query.calculations ?? []).map((calculation): ExploreStep => ({
      id: id(),
      kind: 'calculate',
      calculation,
    })),
    ...(query.orderBy ?? []).map((order): ExploreStep => ({
      id: id(),
      kind: 'sort',
      ref: order.ref,
      dir: order.dir,
    })),
    ...(typeof query.limit === 'number' && query.limit >= 1
      ? [{ id: id(), kind: 'limit' as const, n: query.limit }]
      : []),
  ];
}

/** The questions of a chain, one after the other. */
function chain(queries: ModelStep[], params: WidgetParam[], id: () => string): ExploreStep[] {
  return queries.flatMap((query, at) => [
    ...(at > 0 ? [{ id: id(), kind: 'next' as const }] : []),
    ...stageSteps(query, params, id),
  ]);
}

function stepsOfModel({ query, params }: ModelWidgetSpec, id: () => string): ExploreStep[] {
  const { steps = [], ...first } = query;
  return chain([first, ...steps], params ?? [], id);
}

function stepsOfPivot({ pivot, params }: PivotWidgetSpec, id: () => string): ExploreStep[] {
  const { steps = [], ...first } = pivot.from ?? {};
  const table: ModelStep = {
    ...pivot,
    // Rows first, then cols: the same order questionSpec() reads back when it
    // decides which grouping becomes the column axis.
    dimensions: [...(pivot.rows ?? []), ...(pivot.cols ?? [])],
    metrics: (pivot.values ?? []).map((value) => value.metric),
  };
  return chain(pivot.from ? [first, ...steps, table] : [table], params ?? [], id);
}

/** The answer to a saved question, or the model, that a saved widget is about. */
function sourceOf(
  widget: Parameters<typeof questionFromWidget>[0],
  spec: ModelWidgetSpec | PivotWidgetSpec,
): ExploreSource | null {
  const first = isPivotSpec(spec) ? (spec.pivot.from ?? spec.pivot) : spec.query;
  const source = { ...emptySource(), dataSourceUlid: widget.dataSource?.ulid ?? null };
  if (first?.source?.widget)
    return { ...source, kind: 'question', questionUlid: first.source.widget };
  const datasetUlid = widget.dataset?.ulid ?? null;
  return datasetUlid === null ? null : { ...emptySource(), datasetUlid };
}

/** The question behind a saved widget, or null when it has no semantic query. */
export function questionFromWidget(
  widget: Partial<Pick<Widget, 'ulid' | 'spec' | 'permissions'>> & {
    dataset?: { ulid: string } | null;
    dataSource?: { ulid: string } | null;
  },
  makeId: () => string,
): ExploreQuestion | null {
  // GET /widgets/{ulid} only carries the spec for an editor (it IS the SQL),
  // so a viewer who lands here has nothing to rebuild the question from.
  if (!widget.spec) return null;
  const { spec } = widget;
  if (!isPivotSpec(spec) && !isModelSpec(spec)) return null;
  const source = sourceOf(widget, spec);
  if (source === null) return null;
  const canEdit = widget.permissions?.canEdit !== false;
  return {
    source,
    steps: isPivotSpec(spec) ? stepsOfPivot(spec, makeId) : stepsOfModel(spec, makeId),
    viz: isPivotSpec(spec) ? 'pivot' : vizFromBlockType(spec.display?.type),
    ...(canEdit && widget.ulid ? { widget: widget.ulid } : {}),
  };
}
