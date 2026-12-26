/**
 * Ad-hoc exploration ("perguntar sem salvar") — the question model.
 *
 * A question is an EPHEMERAL chain of steps over one source. Nothing here is
 * ever persisted by itself: the chain compiles into the very same widget spec
 * the builder writes (kind `model`, or `pivot` when the pivot viz is picked),
 * which is what the preview endpoint renders and what "save as widget"
 * eventually stores.
 *
 * The source is either a saved semantic model (dataset) or a raw table of a
 * connection. The table case is served by the additive `table` input of
 * POST /widgets/preview (backend/engine/sqlgen), which synthesizes a
 * transient model over that table — so BOTH cases are kind=model downstream
 * and the client still never sees SQL.
 */
import type { CalculatedField, FieldType, NamedMetric } from '@/features/datasets/types';
import type { Calculation } from '@/features/widgets/lib/calculations';
import type { Grouping } from '@/features/widgets/lib/grouping';
import type {
  ModelFilterOp,
  QuestionJoin,
  QuestionSource,
  WidgetParam,
} from '@/features/widgets/types';

/** Where the question reads from. */
export type ExploreSourceKind = 'dataset' | 'table' | 'question';

export interface ExploreSource {
  kind: ExploreSourceKind;
  /** kind=dataset: the model's ulid. */
  datasetUlid: string | null;
  /** kind=table and kind=question: the connection's ulid (a model has its own). */
  dataSourceUlid: string | null;
  /** kind=table: the introspected table name. */
  table: string | null;
  /** kind=question: the ulid of the saved question whose answer this one is about. */
  questionUlid?: string;
}

export const emptySource = (): ExploreSource => ({
  kind: 'dataset',
  datasetUlid: null,
  dataSourceUlid: null,
  table: null,
});

/** A source complete enough to query. */
export function isSourceReady(source: ExploreSource): boolean {
  if (source.kind === 'dataset') return source.datasetUlid !== null;
  if (source.dataSourceUlid === null) return false;
  return source.kind === 'question' ? Boolean(source.questionUlid) : Boolean(source.table);
}

/** The source as the server names it in a question. */
export function namedSource(source: ExploreSource): QuestionSource {
  if (source.kind === 'dataset') return { model: source.datasetUlid ?? '' };
  if (source.kind === 'table') return { table: source.table ?? '' };
  return { widget: source.questionUlid ?? '' };
}

// ---- steps ----

export const EXPLORE_STEP_KINDS = [
  'join',
  'filter',
  'segment',
  'group',
  'aggregate',
  'calculate',
  'sort',
  'limit',
  'column',
  'measure',
  'next',
] as const;
export type ExploreStepKind = (typeof EXPLORE_STEP_KINDS)[number];

/** One filter clause. Mirrors the builder's draft row (raw text values). */
export interface ExploreFilterStep {
  id: string;
  kind: 'filter';
  field: string;
  /** Snapshot of the field's type — drives the op set and value coercion. */
  fieldType: FieldType;
  op: ModelFilterOp;
  /** Raw input text, parsed per op/type when the spec is compiled. */
  value: string;
  /** Second bound for `between`. */
  value2: string;
  /** Of a saved widget: a filter of the dashboard gives the value. */
  param?: WidgetParam;
}

/** The conditions that the model has under a name. */
export interface ExploreSegmentStep {
  id: string;
  kind: 'segment';
  segment: string;
}

export interface ExploreGroupStep extends Grouping {
  id: string;
  kind: 'group';
  field: string;
}

/** One named metric of the source model (the semantic layer only aggregates
 *  DECLARED metrics — a bare numeric field ref is refused server-side). */
export interface ExploreAggregateStep {
  id: string;
  kind: 'aggregate';
  metric: string;
}

export interface ExploreCalculateStep {
  id: string;
  kind: 'calculate';
  calculation: Calculation;
}

export interface ExploreSortStep {
  id: string;
  kind: 'sort';
  /** A declared ref: a grouped field or an aggregated metric. */
  ref: string;
  dir: 'asc' | 'desc';
}

export interface ExploreLimitStep {
  id: string;
  kind: 'limit';
  n: number;
}

/** A field that only this question has. */
export interface ExploreColumnStep {
  id: string;
  kind: 'column';
  column: CalculatedField;
}

/** A metric that only this question has. */
export interface ExploreMeasureStep {
  id: string;
  kind: 'measure';
  measure: NamedMetric;
}

/** Puts the rows of another source next to the ones of the question. It comes before the rest. */
export interface ExploreJoinStep {
  id: string;
  kind: 'join';
  join: QuestionJoin;
}

/** From here on, the question is about the answer so far. */
export interface ExploreNextStep {
  id: string;
  kind: 'next';
}

export type ExploreStep =
  | ExploreFilterStep
  | ExploreSegmentStep
  | ExploreGroupStep
  | ExploreAggregateStep
  | ExploreCalculateStep
  | ExploreSortStep
  | ExploreLimitStep
  | ExploreColumnStep
  | ExploreMeasureStep
  | ExploreJoinStep
  | ExploreNextStep;

/** A step before the store mints its id. Spelled out per member because
 *  `Omit` over a union collapses to the keys they share. */
export type ExploreStepInput =
  | Omit<ExploreFilterStep, 'id'>
  | Omit<ExploreSegmentStep, 'id'>
  | Omit<ExploreGroupStep, 'id'>
  | Omit<ExploreAggregateStep, 'id'>
  | Omit<ExploreCalculateStep, 'id'>
  | Omit<ExploreSortStep, 'id'>
  | Omit<ExploreLimitStep, 'id'>
  | Omit<ExploreColumnStep, 'id'>
  | Omit<ExploreMeasureStep, 'id'>
  | Omit<ExploreJoinStep, 'id'>
  | Omit<ExploreNextStep, 'id'>;

/** Editable fields of any step — the store keeps `id` and `kind` fixed. */
export type ExploreStepPatch = Partial<
  Omit<ExploreFilterStep, 'id' | 'kind'> &
    Omit<ExploreSegmentStep, 'id' | 'kind'> &
    Omit<ExploreGroupStep, 'id' | 'kind'> &
    Omit<ExploreAggregateStep, 'id' | 'kind'> &
    Omit<ExploreCalculateStep, 'id' | 'kind'> &
    Omit<ExploreSortStep, 'id' | 'kind'> &
    Omit<ExploreLimitStep, 'id' | 'kind'> &
    Omit<ExploreColumnStep, 'id' | 'kind'> &
    Omit<ExploreMeasureStep, 'id' | 'kind'> &
    Omit<ExploreJoinStep, 'id' | 'kind'>
>;

// ---- visualization ----

/**
 * The vizzes ad-hoc exploration offers. Every one of them is a real widget
 * display (`pivot` compiles to kind=pivot, the rest to kind=model), so
 * whatever is on screen can be saved unchanged.
 */
export const EXPLORE_VIZ = ['table', 'bar', 'line', 'kpis', 'pivot'] as const;
export type ExploreViz = (typeof EXPLORE_VIZ)[number];

export interface ExploreQuestion {
  source: ExploreSource;
  steps: ExploreStep[];
  viz: ExploreViz;
  /** The saved widget that it came from, which it can be saved over. */
  widget?: string;
}

export const emptyQuestion = (): ExploreQuestion => ({
  source: emptySource(),
  steps: [],
  viz: 'table',
});

// ---- narrowing helpers (the step list is heterogeneous by design) ----

export const isFilterStep = (step: ExploreStep): step is ExploreFilterStep =>
  step.kind === 'filter';
export const isSegmentStep = (step: ExploreStep): step is ExploreSegmentStep =>
  step.kind === 'segment';
/** What chooses rows, which a new shape of the question keeps. */
export const isConditionStep = (step: ExploreStep) => isFilterStep(step) || isSegmentStep(step);
export const isGroupStep = (step: ExploreStep): step is ExploreGroupStep => step.kind === 'group';
export const isAggregateStep = (step: ExploreStep): step is ExploreAggregateStep =>
  step.kind === 'aggregate';
export const isCalculateStep = (step: ExploreStep): step is ExploreCalculateStep =>
  step.kind === 'calculate';
export const isSortStep = (step: ExploreStep): step is ExploreSortStep => step.kind === 'sort';
export const isLimitStep = (step: ExploreStep): step is ExploreLimitStep => step.kind === 'limit';
export const isColumnStep = (step: ExploreStep): step is ExploreColumnStep =>
  step.kind === 'column';
export const isMeasureStep = (step: ExploreStep): step is ExploreMeasureStep =>
  step.kind === 'measure';

export const isJoinStep = (step: ExploreStep): step is ExploreJoinStep => step.kind === 'join';

/** The steps of each question of the chain. There is always a first one. */
export function stagesOf(steps: ExploreStep[]): ExploreStep[][] {
  const stages: ExploreStep[][] = [[]];
  for (const step of steps) {
    if (step.kind === 'next') stages.push([]);
    else stages[stages.length - 1].push(step);
  }
  return stages;
}
