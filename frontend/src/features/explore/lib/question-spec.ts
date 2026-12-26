/**
 * Question → widget spec. The one derivation the whole feature depends on:
 * the live preview, "save as widget" and the hand-off to the full builder all
 * read the SAME spec, so what you looked at is exactly what you save.
 *
 * - viz ≠ pivot → kind=model  {query:{dimensions,metrics,filters,orderBy,limit}, display}
 * - viz = pivot → kind=pivot  {pivot:{rows,cols,values,options,filters}, display}
 *
 * Two variants exist on purpose:
 * - previewSpec() adds `display.drill` so the server emits the per-point drill
 *   keys a click needs ("filtrar por isto"). Drill config is display-only and
 *   never enters the query hash, so it costs nothing.
 * - saveSpec() omits it: a saved widget's drill behaviour is a decision its
 *   author makes in the builder, not a side effect of having explored.
 */
import {
  calculationContext,
  type Calculation,
  type CalculationContext,
} from '@/features/widgets/lib/calculations';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { compileFilter } from '@/features/widgets/lib/model-spec';
import { PIVOT_OPTION_DEFAULTS } from '@/features/widgets/types';
import type {
  BlockType,
  ModelFilterSpec,
  ModelWidgetSpec,
  PivotWidgetSpec,
  WidgetKind,
  WidgetSpec,
} from '@/features/widgets/types';
import {
  isAggregateStep,
  isCalculateStep,
  isFilterStep,
  isGroupStep,
  isLimitStep,
  isSortStep,
  isSourceReady,
  type ExploreGroupStep,
  type ExploreQuestion,
  type ExploreStep,
} from '../types';

/** Hard ceiling on preview rows — the server clamps to the same cap. */
export const EXPLORE_ROW_CAP = 100;

/** Server-side pivot caps (engine/widget). */
export const PIVOT_CAPS = { rows: 3, cols: 2, values: 5 } as const;

/** The block type a viz maps to (pivot has no display.type of its own). */
export function vizBlockType(viz: ExploreQuestion['viz']): BlockType {
  return viz === 'pivot' ? 'table' : viz;
}

/** Which widget kind a question compiles to. */
export function questionKind(question: ExploreQuestion): WidgetKind {
  return question.viz === 'pivot' ? 'pivot' : 'model';
}

/** Complete filter clauses only — a half-typed row never blocks the preview. */
export function questionFilters(steps: ExploreStep[]): ModelFilterSpec[] {
  return steps
    .filter(isFilterStep)
    .map((step) =>
      compileFilter({
        id: step.id,
        field: step.field,
        fieldType: step.fieldType,
        op: step.op,
        value: step.value,
        value2: step.value2,
        useParam: false,
        param: '',
      }),
    )
    .filter((f): f is ModelFilterSpec => f !== null);
}

/** The calculations of metrics that are still in the question. */
export function questionCalculations(steps: ExploreStep[]): Calculation[] {
  const metrics = steps.filter(isAggregateStep).map((s) => s.metric);
  return steps
    .filter(isCalculateStep)
    .map((s) => s.calculation)
    .filter((c) => metrics.includes(c.metric));
}

/** What the calculations of a question may be about. */
export function questionContext(
  question: ExploreQuestion,
  catalog: CatalogItem[],
): CalculationContext {
  const groups = question.steps.filter(isGroupStep);
  const { rows, cols } = pivotSides(groups);
  const context = calculationContext(
    catalog,
    question.steps.filter(isAggregateStep).map((s) => s.metric),
    groups,
    question.viz === 'pivot'
      ? { rows: rows.map((s) => s.field), cols: cols.map((s) => s.field) }
      : undefined,
  );
  const names = question.steps.filter(isCalculateStep).map((s) => s.calculation.name);
  return { ...context, taken: [...context.taken, ...names] };
}

/** The refs a sort step may address: grouped fields, metrics and calculations. */
export function declaredRefs(steps: ExploreStep[]): string[] {
  return [
    ...steps.filter(isGroupStep).map((s) => s.field),
    ...steps.filter(isAggregateStep).map((s) => s.metric),
    ...questionCalculations(steps).map((c) => c.name),
  ];
}

/** The effective row limit: the last limit step, clamped to the preview cap. */
export function questionLimit(steps: ExploreStep[]): number {
  const last = steps.filter(isLimitStep).at(-1);
  const n = last === undefined ? EXPLORE_ROW_CAP : last.n;
  return Math.min(Math.max(1, Math.trunc(n)), EXPLORE_ROW_CAP);
}

/**
 * A question worth sending to the server: a resolved source and at least one
 * projection. Anything less would be an incomplete step and must never fire a
 * query.
 */
export function isQuestionRunnable(question: ExploreQuestion): boolean {
  if (!isSourceReady(question.source)) return false;
  const groups = question.steps.filter(isGroupStep).length;
  const metrics = question.steps.filter(isAggregateStep).length;
  if (question.viz === 'pivot') return groups > 0 && metrics > 0;
  return groups > 0 || metrics > 0;
}

function calculationsOf(steps: ExploreStep[]): { calculations?: Calculation[] } {
  const calculations = questionCalculations(steps);
  return calculations.length > 0 ? { calculations } : {};
}

function modelSpec(question: ExploreQuestion): ModelWidgetSpec {
  const refs = declaredRefs(question.steps);
  return {
    query: {
      dimensions: question.steps.filter(isGroupStep).map((s) => ({
        field: s.field,
        ...(s.bucket !== undefined ? { bucket: s.bucket } : {}),
      })),
      metrics: question.steps.filter(isAggregateStep).map((s) => s.metric),
      filters: questionFilters(question.steps),
      // A sort whose ref was later dropped is pruned, never an error.
      orderBy: question.steps
        .filter(isSortStep)
        .filter((s) => refs.includes(s.ref))
        .map((s) => ({ ref: s.ref, dir: s.dir })),
      limit: questionLimit(question.steps),
      ...calculationsOf(question.steps),
    },
    display: { type: vizBlockType(question.viz), style: {} },
  };
}

function pivotSides(groups: ExploreGroupStep[]) {
  // The LAST grouping becomes the column axis as soon as there are two: that
  // is the shape a user means by "break this down by … and by …".
  const cols = groups.length >= 2 ? groups.slice(-1) : [];
  const rows = (groups.length >= 2 ? groups.slice(0, -1) : groups).slice(0, PIVOT_CAPS.rows);
  return { rows, cols: cols.slice(0, PIVOT_CAPS.cols) };
}

function pivotSpec(question: ExploreQuestion): PivotWidgetSpec {
  const groups = question.steps.filter(isGroupStep);
  const { rows, cols } = pivotSides(groups);
  const axis = (entries: typeof groups) =>
    entries.map((s) => ({
      field: s.field,
      ...(s.bucket !== undefined ? { bucket: s.bucket } : {}),
    }));

  return {
    pivot: {
      rows: axis(rows),
      cols: axis(cols),
      values: question.steps
        .filter(isAggregateStep)
        .slice(0, PIVOT_CAPS.values)
        .map((s) => ({ metric: s.metric })),
      options: { ...PIVOT_OPTION_DEFAULTS },
      filters: questionFilters(question.steps),
      ...calculationsOf(question.steps),
    },
    display: { style: {} },
  };
}

/** The canonical spec of a question (no drill config — see module docblock). */
export function questionSpec(question: ExploreQuestion): WidgetSpec {
  return question.viz === 'pivot' ? pivotSpec(question) : modelSpec(question);
}

/**
 * The spec the PREVIEW runs: the canonical one plus the drill emit plan, so
 * every data point carries the raw dimension values a click turns into a
 * filter step.
 */
export function previewSpec(question: ExploreQuestion): WidgetSpec {
  const spec = questionSpec(question);
  const drill = { enabled: true, mode: 'filter' as const };
  if (question.viz === 'pivot') {
    const pivot = spec as PivotWidgetSpec;
    return { ...pivot, display: { ...(pivot.display ?? {}), drill } };
  }
  const model = spec as ModelWidgetSpec;
  return { ...model, display: { ...model.display, drill } };
}

/** The spec "salvar como widget" persists. */
export function saveSpec(question: ExploreQuestion): WidgetSpec {
  return questionSpec(question);
}
