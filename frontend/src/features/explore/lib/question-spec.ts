/**
 * Question → widget spec. The one derivation the whole feature depends on:
 * the live preview, "save as widget" and the hand-off to the full builder all
 * read the SAME spec, so what you looked at is exactly what you save.
 *
 * - viz ≠ pivot → kind=model  {query:{dimensions,metrics,filters,orderBy,limit,steps}, display}
 * - viz = pivot → kind=pivot  {pivot:{rows,cols,values,options,filters,from}, display}
 *
 * Each `next` step of the chain starts another question, about the answer so far. All the
 * helpers here take the steps of ONE of them (see stagesOf).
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
import { groupingOf } from '@/features/widgets/lib/grouping';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { clicksOf, compileFilter } from '@/features/widgets/lib/model-spec';
import { writtenInPivot, writtenOf } from '@/features/widgets/lib/steps';
import { PIVOT_OPTION_DEFAULTS } from '@/features/widgets/types';
import { isModelSpec, isPivotSpec } from '@/features/widgets/types';
import type {
  BlockType,
  ModelFilterSpec,
  ModelQuery,
  ModelWidgetSpec,
  PivotWidgetSpec,
  WidgetDisplay,
  WidgetKind,
  WidgetParam,
  WidgetSpec,
} from '@/features/widgets/types';
import {
  EXPLORE_VIZ,
  isAggregateStep,
  isCalculateStep,
  isColumnStep,
  isFilterStep,
  isGroupStep,
  isJoinStep,
  isLimitStep,
  isMeasureStep,
  isSegmentStep,
  isSortStep,
  isSourceReady,
  namedSource,
  stagesOf,
  type ExploreGroupStep,
  type ExploreQuestion,
  type ExploreSource,
  type ExploreStep,
  type ExploreViz,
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
    .map((step) => {
      if (isSegmentStep(step)) return { segment: step.segment };
      if (!isFilterStep(step)) return null;
      const { param } = step;
      return compileFilter({ ...step, useParam: param !== undefined, param: param?.name ?? '' });
    })
    .filter((f): f is ModelFilterSpec => f !== null);
}

/** The names of what is summarized: metrics of the source, and the ones written here. */
export function summarized(steps: ExploreStep[]): string[] {
  return steps.flatMap((step) => {
    if (isAggregateStep(step)) return [step.metric];
    return isMeasureStep(step) ? [step.measure.name] : [];
  });
}

/** The calculations of metrics that are still in the question. */
export function questionCalculations(steps: ExploreStep[]): Calculation[] {
  const metrics = summarized(steps);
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
    summarized(question.steps),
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
    ...summarized(steps),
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
  const stages = stagesOf(question.steps);
  if (!canGoOn(question)) return false;
  const last = stages[stages.length - 1];
  return question.viz !== 'pivot' || (last.some(isGroupStep) && summarized(last).length > 0);
}

/** Whether a step groups or summarizes. A later one that does not keeps every column. */
export function isTogether(steps: ExploreStep[]): boolean {
  return steps.some(isGroupStep) || summarized(steps).length > 0;
}

/**
 * Whether the first question of the chain has an answer. The rows of a model have to be put
 * together. A saved question already did it, and its answer can be kept as it is.
 */
export const canGoOn = ({ source, steps }: Pick<ExploreQuestion, 'source' | 'steps'>): boolean =>
  source.kind === 'question' || isTogether(stagesOf(steps)[0]);

function calculationsOf(steps: ExploreStep[]): { calculations?: Calculation[] } {
  const calculations = questionCalculations(steps);
  return calculations.length > 0 ? { calculations } : {};
}

function writtenHere(steps: ExploreStep[]): Pick<ModelQuery, 'joins' | 'columns' | 'measures'> {
  const joins = steps.filter(isJoinStep).map((s) => s.join);
  const columns = steps.filter(isColumnStep).map((s) => s.column);
  const measures = steps.filter(isMeasureStep).map((s) => s.measure);
  return {
    ...(joins.length > 0 ? { joins } : {}),
    ...(columns.length > 0 ? { columns } : {}),
    ...(measures.length > 0 ? { measures } : {}),
  };
}

/**
 * One question of the chain. A step before the last one only has a limit when somebody chose
 * it: the ceiling of the screen would leave rows out of what comes next.
 */
function compileStage(steps: ExploreStep[], isLast: boolean): ModelQuery {
  const refs = declaredRefs(steps);
  const limit = isLast ? questionLimit(steps) : steps.filter(isLimitStep).at(-1)?.n;
  return {
    dimensions: steps.filter(isGroupStep).map((s) => ({ field: s.field, ...groupingOf(s) })),
    metrics: summarized(steps),
    filters: questionFilters(steps),
    // A sort whose ref was later dropped is pruned, never an error.
    orderBy: steps
      .filter(isSortStep)
      .filter((s) => refs.length === 0 || refs.includes(s.ref))
      .map((s) => ({ ref: s.ref, dir: s.dir })),
    ...(limit !== undefined ? { limit } : {}),
    ...calculationsOf(steps),
    ...writtenHere(steps),
  };
}

/** Only a saved question is written in the query. The rest goes next to it. */
const sourceOf = (source: ExploreSource): Pick<ModelQuery, 'source'> =>
  source.kind === 'question' ? { source: namedSource(source) } : {};

/** The whole chain: the first question, and in `steps` the ones after it. */
export function questionQuery({
  source,
  steps,
}: Pick<ExploreQuestion, 'source' | 'steps'>): ModelQuery {
  const stages = stagesOf(steps);
  const [first, ...rest] = stages.map((stage, i) => compileStage(stage, i === stages.length - 1));
  return { ...sourceOf(source), ...first, ...(rest.length > 0 ? { steps: rest } : {}) };
}

function paramsOf(steps: ExploreStep[]): { params?: WidgetParam[] } {
  const params = new Map(
    steps
      .filter(isFilterStep)
      .flatMap(({ param }) => (param ? [[param.name, param] as const] : [])),
  );
  return params.size > 0 ? { params: [...params.values()] } : {};
}

function modelSpec(question: ExploreQuestion): ModelWidgetSpec {
  return {
    query: questionQuery(question),
    ...paramsOf(question.steps),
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

/** The questions before the table, none of which is the one on the screen. */
function fromQuery(source: ExploreSource, steps: ExploreStep[]): ModelQuery {
  const [first, ...rest] = stagesOf(steps).map((stage) => compileStage(stage, false));
  return { ...sourceOf(source), ...first, ...(rest.length > 0 ? { steps: rest } : {}) };
}

function pivotSpec(question: ExploreQuestion): PivotWidgetSpec {
  const stages = stagesOf(question.steps);
  const last = stages[stages.length - 1];
  const before = question.steps.slice(
    0,
    question.steps.findLastIndex((s) => s.kind === 'next'),
  );
  const groups = last.filter(isGroupStep);
  const { rows, cols } = pivotSides(groups);
  const axis = (entries: typeof groups) =>
    entries.map((s) => ({
      field: s.field,
      ...groupingOf(s),
    }));

  return {
    pivot: {
      rows: axis(rows),
      cols: axis(cols),
      values: summarized(last)
        .slice(0, PIVOT_CAPS.values)
        .map((metric) => ({ metric })),
      options: { ...PIVOT_OPTION_DEFAULTS },
      filters: questionFilters(last),
      ...calculationsOf(last),
      ...writtenHere(last),
      ...(stages.length > 1
        ? { from: fromQuery(question.source, before) }
        : sourceOf(question.source)),
    },
    ...paramsOf(question.steps),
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

/** The first rows of one step of the chain, to see what it gives to the next. */
export function stageSpec(question: ExploreQuestion, stage: number): ModelWidgetSpec {
  const until = question.steps.reduce(
    (found, step, at) => (step.kind === 'next' ? [...found, at] : found),
    [] as number[],
  )[stage];
  const steps = question.steps.slice(0, until);
  return {
    query: fromQuery(question.source, steps),
    ...paramsOf(steps),
    display: { type: 'table', style: {} },
  };
}

const withClicks = <T extends Partial<WidgetDisplay>>(display: T, isInSteps: boolean): T => ({
  ...display,
  drill: undefined,
  points: undefined,
  ...clicksOf(display, isInSteps),
});

/**
 * The question saved over the widget that it came from, which keeps how it was drawn, and all
 * of its rows: the ceiling of the screen is not a choice of anybody.
 */
export function replacingSpec(question: ExploreQuestion, original: WidgetSpec): WidgetSpec {
  const spec = questionSpec(question);
  if (isPivotSpec(spec)) {
    const display = isPivotSpec(original) ? original.display : undefined;
    const options = isPivotSpec(original) ? original.pivot.options : undefined;
    return {
      ...spec,
      pivot: { ...spec.pivot, ...(options ? { options } : {}) },
      ...(display
        ? { display: withClicks(display, writtenInPivot(spec.pivot) !== undefined) }
        : {}),
    };
  }
  if (!isModelSpec(spec) || !isModelSpec(original)) return spec;
  const same = vizFromBlockType(original.display?.type) === question.viz;
  const { steps, ...first } = spec.query;
  const stages = [first, ...(steps ?? [])];
  const last = stagesOf(question.steps).at(-1) ?? [];
  const chosen = last.filter(isLimitStep).at(-1)?.n;
  const ending = { ...stages[stages.length - 1] };
  delete ending.limit;
  stages[stages.length - 1] = { ...ending, ...(chosen !== undefined ? { limit: chosen } : {}) };
  const [query, ...rest] = stages as ModelQuery[];
  return {
    ...(original.goal && rest.length === 0 ? { goal: original.goal } : {}),
    query: { ...query, ...(rest.length > 0 ? { steps: rest } : {}) },
    ...(spec.params ? { params: spec.params } : {}),
    display: same
      ? withClicks(original.display, writtenOf(spec.query) !== undefined)
      : spec.display,
  };
}

/** The display type of a saved widget, narrowed to what explore can show. */
export function vizFromBlockType(type: string | undefined): ExploreViz {
  return (EXPLORE_VIZ as readonly string[]).includes(type ?? '') ? (type as ExploreViz) : 'table';
}
