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
  type ModelWidgetSpec,
  type PivotWidgetSpec,
  type Widget,
} from '@/features/widgets/types';
import type { Calculation } from '@/features/widgets/lib/calculations';
import { hydrateFilterDraft } from '@/features/widgets/lib/model-spec';
import { EXPLORE_VIZ, type ExploreQuestion, type ExploreStep, type ExploreViz } from '../types';

/** The display type of a saved widget, narrowed to what explore can show. */
export function vizFromBlockType(type: string | undefined): ExploreViz {
  return (EXPLORE_VIZ as readonly string[]).includes(type ?? '') ? (type as ExploreViz) : 'table';
}

function filterSteps(
  filters: ModelWidgetSpec['query']['filters'] | undefined,
  id: () => string,
): ExploreStep[] {
  return (
    (filters ?? [])
      // Param-backed filters have no value to show and no editor here; they are
      // a saved-widget concern, so exploring simply drops them.
      .filter((filter) => 'segment' in filter || filter.param === undefined)
      .map((filter): ExploreStep => {
        if ('segment' in filter) return { id: id(), kind: 'segment', segment: filter.segment };
        const draft = hydrateFilterDraft(filter);
        return {
          id: id(),
          kind: 'filter',
          field: draft.field,
          fieldType: draft.fieldType,
          op: draft.op,
          value: draft.value,
          value2: draft.value2,
        };
      })
  );
}

function calculateSteps(calculations: Calculation[] | undefined, id: () => string): ExploreStep[] {
  return (calculations ?? []).map((calculation) => ({ id: id(), kind: 'calculate', calculation }));
}

function fromModel(spec: ModelWidgetSpec, datasetUlid: string, id: () => string): ExploreQuestion {
  const query = spec.query ?? { dimensions: [], metrics: [], filters: [], orderBy: [] };
  const steps: ExploreStep[] = [
    ...filterSteps(query.filters, id),
    ...(query.dimensions ?? []).map((dimension): ExploreStep => ({
      id: id(),
      kind: 'group',
      field: dimension.field,
      ...groupingOf(dimension),
    })),
    ...(query.metrics ?? []).map((metric): ExploreStep => ({
      id: id(),
      kind: 'aggregate',
      metric,
    })),
    ...calculateSteps(query.calculations, id),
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

  return {
    source: { kind: 'dataset', datasetUlid, dataSourceUlid: null, table: null },
    steps,
    viz: vizFromBlockType(spec.display?.type),
  };
}

function fromPivot(spec: PivotWidgetSpec, datasetUlid: string, id: () => string): ExploreQuestion {
  const { pivot } = spec;
  const steps: ExploreStep[] = [
    ...filterSteps(pivot.filters, id),
    // Rows first, then cols: the same order questionSpec() reads back when it
    // decides which grouping becomes the column axis.
    ...[...(pivot.rows ?? []), ...(pivot.cols ?? [])].map((entry): ExploreStep => ({
      id: id(),
      kind: 'group',
      field: entry.field,
      ...groupingOf(entry),
    })),
    ...(pivot.values ?? []).map((value): ExploreStep => ({
      id: id(),
      kind: 'aggregate',
      metric: value.metric,
    })),
    ...calculateSteps(pivot.calculations, id),
  ];

  return {
    source: { kind: 'dataset', datasetUlid, dataSourceUlid: null, table: null },
    steps,
    viz: 'pivot',
  };
}

/** The question behind a saved widget, or null when it has no semantic query. */
export function questionFromWidget(
  widget: { dataset?: { ulid: string } | null; spec?: Widget['spec'] },
  makeId: () => string,
): ExploreQuestion | null {
  const datasetUlid = widget.dataset?.ulid ?? null;
  if (datasetUlid === null) return null;
  // GET /widgets/{ulid} only carries the spec for an editor (it IS the SQL),
  // so a viewer who lands here has nothing to rebuild the question from.
  if (!widget.spec) return null;
  if (isPivotSpec(widget.spec)) return fromPivot(widget.spec, datasetUlid, makeId);
  if (isModelSpec(widget.spec)) return fromModel(widget.spec, datasetUlid, makeId);
  return null;
}
