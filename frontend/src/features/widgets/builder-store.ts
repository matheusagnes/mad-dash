/**
 * Builder store (zustand) — CLIENT state of the widget builder only: the
 * spec draft, undo/redo, typeLocked, the SQL draft and the two-well mapping.
 * NO server data lives here (schemas, run results and preview blocks stay in
 * the TanStack Query cache).
 *
 * Every draft mutation funnels through commit(): it snapshots the previous
 * draft into `past` (cap 40), clears `future`, and supports keystroke
 * coalescing (consecutive commits with the same `coalesce` key collapse into
 * one undo step). markRun/markSaved record no history (server-interaction
 * bookkeeping, not user edits).
 */
import { groupingOf, type Grouping } from './lib/grouping';
import { create } from 'zustand';
import { onSessionReset } from '@/lib/session-lifecycle';
import { FIELD_TYPES, type FieldType } from '@/features/datasets/types';
import {
  emptyModel,
  hydrateModelDraft,
  modelDraftSpec,
  nextId,
  reportOf,
  type ModelDimensionDraft,
  type ModelDraft,
  type ModelFilterDraft,
} from './lib/model-spec';
import {
  emptyPivot,
  hydratePivotDraft,
  pivotDraftSpec,
  type PivotAxisDraft,
  type PivotAxisId,
  type PivotDraft,
  type PivotZoneId,
} from './lib/pivot-spec';
import type { Calculation } from './lib/calculations';
import { specHash } from './lib/spec-hash';
import { deriveMap, drawnMapping, groupsOf, labelsOf, mappingFromSpec } from './lib/spec-map';
import { vizMeta } from './viz-registry';
import {
  isModelSpec,
  isPivotSpec,
  isSqlSpec,
  type BlockType,
  type DisplayStyle,
  type DrillConfig,
  type PointsConfig,
  type WidgetDisplay,
  type ModelOrderBy,
  type ModelWidgetSpec,
  type PivotOptions,
  type PivotWidgetSpec,
  type ReportSettings,
  type ResultColumn,
  type SqlColumn,
  type SqlRead,
  type SqlWidgetSpec,
  type WellMapping,
  type WidgetKind,
  type WidgetParam,
  type WidgetSpec,
} from './types';

// The model/pivot draft ⇄ spec derivations are pure and live in lib/model-spec
// and lib/pivot-spec; re-exported here so store consumers keep one import
// surface.
export { compileFilter, isModelRunnable } from './lib/model-spec';
export type {
  ModelDimensionDraft,
  ModelDraft,
  ModelFilterDraft,
  ModelMetricDraft,
} from './lib/model-spec';
export { isPivotRunnable, PIVOT_ZONE_CAPS } from './lib/pivot-spec';
export type {
  PivotAxisDraft,
  PivotAxisId,
  PivotDraft,
  PivotValueDraft,
  PivotZoneId,
} from './lib/pivot-spec';

const HISTORY_CAP = 40;

export interface BuilderDraft {
  name: string;
  description: string;
  dataSourceUlid: string | null;
  sql: {
    /** Editor text (source of truth for the SQL tab). */
    text: string;
    /** Last text that ran successfully — the spec/preview always use THIS. */
    lastRunText: string | null;
    /** Models and saved questions that it reads by a :name. */
    reads: SqlRead[];
    /** What the last run answered with, for another question to read. */
    columns: SqlColumn[];
    /** What people call a column whose name is not for reading. */
    labels: Record<string, string>;
  };
  mapping: WellMapping;
  /** Model-kind state (dataset + wells + filters + orderBy). */
  model: ModelDraft;
  /** Pivot-kind state (dataset + rows/cols/values zones + options + filters). */
  pivot: PivotDraft;
  /** Drill config rides here for EVERY kind (pivot has no display.type/style
   *  of its own — the spec emitters place it correctly per kind). */
  display: WidgetDisplay;
  params: WidgetParam[];
  /** Row limit — SQL spec.limit / model query.limit (top-N shares it). */
  limit: number | null;
  /** True after a manual viz pick — suggestViz() must never override it. */
  typeLocked: boolean;
}

interface CommitOptions {
  /** Consecutive commits with the same key collapse into one undo entry. */
  coalesce?: string;
  /** false → apply without recording history (bookkeeping mutations). */
  record?: boolean;
}

interface InitArgs {
  kind: WidgetKind;
  widgetUlid?: string | null;
  dataSourceUlid?: string | null;
  datasetUlid?: string | null;
  name?: string;
  description?: string | null;
  spec?: WidgetSpec | null;
}

export interface BuilderState {
  kind: WidgetKind;
  widgetUlid: string | null;
  draft: BuilderDraft;
  past: BuilderDraft[];
  future: BuilderDraft[];
  savedHash: string | null;
  lastCoalesceKey: string | null;
  hydrated: boolean;

  init: (args: InitArgs) => void;
  commit: (
    patch: Partial<BuilderDraft> | ((draft: BuilderDraft) => Partial<BuilderDraft>),
    options?: CommitOptions,
  ) => void;
  undo: () => void;
  redo: () => void;
  /** Ends the current coalescing run (e.g. on input blur). */
  endCoalesce: () => void;

  setName: (name: string) => void;
  setDescription: (description: string) => void;
  setDataSource: (ulid: string | null) => void;
  setSqlText: (text: string) => void;
  markRun: (text: string, columns?: ResultColumn[]) => void;
  setReads: (reads: SqlRead[]) => void;
  addColumn: (well: 'dimension' | 'metric', col: string) => void;
  removeColumn: (well: 'dimension' | 'metric', col: string) => void;
  reorderMetrics: (from: number, to: number) => void;
  setPeriodGoal: (goal: ModelDraft['goal']) => void;
  setDisplayType: (type: BlockType) => void;
  applySuggestion: (type: BlockType) => void;
  patchStyle: (patch: Partial<DisplayStyle>, coalesce?: string) => void;
  /** display.drill (Tier B — never refetches). undefined removes the config. */
  setDrill: (drill: DrillConfig | undefined, coalesce?: string) => void;
  /** display.report: undefined takes the table off the pages. */
  setReport: (report: ReportSettings | undefined, coalesce?: string) => void;
  /** display.points, as setDrill. */
  setPoints: (points: PointsConfig | undefined) => void;
  setLimit: (limit: number | null) => void;
  setParams: (params: WidgetParam[], coalesce?: string) => void;
  markSaved: (hash: string) => void;

  // ---- model kind ----
  setDataset: (ulid: string | null) => void;
  addDimension: (field: string, grouping?: Grouping) => void;
  removeDimension: (id: string) => void;
  updateDimension: (
    id: string,
    patch: Partial<Pick<ModelDimensionDraft, 'bucket' | 'step' | 'label'>>,
    coalesce?: string,
  ) => void;
  reorderDimensions: (from: number, to: number) => void;
  addModelMetric: (ref: string) => void;
  removeModelMetric: (id: string) => void;
  reorderModelMetrics: (from: number, to: number) => void;
  addModelFilter: (field: string, fieldType: FieldType) => void;
  removeModelFilter: (id: string) => void;
  updateModelFilter: (
    id: string,
    patch: Partial<Omit<ModelFilterDraft, 'id'>>,
    coalesce?: string,
  ) => void;
  setModelOrderBy: (orderBy: ModelOrderBy[]) => void;
  setModelCalculations: (calculations: Calculation[]) => void;

  // ---- pivot kind ----
  setPivotDataset: (ulid: string | null) => void;
  addPivotAxisField: (axis: PivotAxisId, field: string, grouping?: Grouping) => void;
  removePivotAxisField: (axis: PivotAxisId, id: string) => void;
  updatePivotAxisField: (
    axis: PivotAxisId,
    id: string,
    patch: Partial<Pick<PivotAxisDraft, 'bucket' | 'step'>>,
  ) => void;
  addPivotValue: (metric: string) => void;
  removePivotValue: (id: string) => void;
  /** Reorders within one zone (rows, cols or values). */
  reorderPivotZone: (zone: PivotZoneId, from: number, to: number) => void;
  /** Moves an entry across zones in ONE undo step (axis↔axis keeps the
   *  bucket; axis↔values converts field ref ↔ metric ref). */
  movePivotEntry: (from: PivotZoneId, to: PivotZoneId, id: string) => void;
  setPivotCalculations: (calculations: Calculation[]) => void;
  setPivotOption: (option: keyof PivotOptions, value: boolean) => void;
  addPivotFilter: (field: string, fieldType: FieldType) => void;
  removePivotFilter: (id: string) => void;
  updatePivotFilter: (
    id: string,
    patch: Partial<Omit<ModelFilterDraft, 'id'>>,
    coalesce?: string,
  ) => void;
}

const emptyDraft = (): BuilderDraft => ({
  name: '',
  description: '',
  dataSourceUlid: null,
  sql: { text: '', lastRunText: null, reads: [], columns: [], labels: {} },
  mapping: { labelCol: null, valueCols: [] },
  model: emptyModel(),
  pivot: emptyPivot(),
  display: { type: 'table', style: {} },
  params: [],
  limit: null,
  typeLocked: false,
});

/** Without the orders by something that is no longer in the question. */
const pruned = (model: ModelDraft): ModelDraft => {
  const declared = new Set([
    ...model.dimensions.map((d) => d.field),
    ...model.metrics.map((m) => m.ref),
    ...model.calculations.map((c) => c.name),
  ]);
  return { ...model, orderBy: model.orderBy.filter((o) => declared.has(o.ref)) };
};

function withGroups(mapping: WellMapping, groups: string[]): WellMapping {
  return { ...mapping, labelCol: groups[0] ?? null, groupCols: groups.slice(1) };
}

const isFieldType = (type: string): type is FieldType =>
  (FIELD_TYPES as readonly string[]).includes(type);

/** The labels are of what a question gave, and stop when the SQL answers with something else. */
function afterRun(
  answered: ResultColumn[],
  labels: Record<string, string>,
): Pick<BuilderDraft['sql'], 'columns' | 'labels'> {
  const names = answered.map(({ name }) => name);
  const same = names.length === Object.keys(labels).length && names.every((name) => name in labels);
  return {
    // No question groups or compares what is JSON or binary.
    columns: answered.flatMap(({ name, type }) => (isFieldType(type) ? [{ name, type }] : [])),
    labels: same ? labels : {},
  };
}

/** The canonical spec derived from a draft (backend WidgetSpec shape). */
export function draftSpec(draft: BuilderDraft, kind?: 'sql'): SqlWidgetSpec;
export function draftSpec(draft: BuilderDraft, kind: 'model'): ModelWidgetSpec;
export function draftSpec(draft: BuilderDraft, kind: 'pivot'): PivotWidgetSpec;
export function draftSpec(draft: BuilderDraft, kind: WidgetKind): WidgetSpec;
export function draftSpec(draft: BuilderDraft, kind: WidgetKind = 'sql'): WidgetSpec {
  if (kind === 'pivot') return pivotDraftSpec(draft.pivot, draft.display);
  if (kind === 'model') return modelDraftSpec(draft.model, draft.display, draft.limit);
  const { text, lastRunText, reads, columns, labels } = draft.sql;
  const map = deriveMap(
    draft.display.type,
    drawnMapping(draft.mapping, draft.display.style),
    labels,
  );
  return {
    sql: lastRunText ?? text,
    params: draft.params,
    ...(reads.length > 0 ? { reads } : {}),
    ...(columns.length > 0 ? { columns } : {}),
    display: {
      type: draft.display.type,
      style: draft.display.style,
      ...(draft.display.drill !== undefined ? { drill: draft.display.drill } : {}),
      ...reportOf(draft.display, new Set()),
    },
    ...(map !== undefined ? { map } : {}),
    ...(draft.limit !== null && draft.limit > 0 ? { limit: draft.limit } : {}),
  };
}

/** Identity used for dirty tracking (everything a save would persist). */
export function draftIdentityHash(state: Pick<BuilderState, 'draft' | 'kind'>): string {
  const { draft } = state;
  return specHash({
    kind: state.kind,
    name: draft.name,
    description: draft.description,
    dataSourceUlid: draft.dataSourceUlid,
    datasetUlid: state.kind === 'pivot' ? draft.pivot.datasetUlid : draft.model.datasetUlid,
    spec: draftSpec(draft, state.kind),
  });
}

export function isDirty(state: Pick<BuilderState, 'draft' | 'kind' | 'savedHash'>): boolean {
  // Without it nothing is open: the store was emptied, which is not a change to lose.
  return state.savedHash !== null && state.savedHash !== draftIdentityHash(state);
}

/** A histogram is over ranges, so its field gets them when it has none. */
function withRanges(model: ModelDraft): ModelDraft {
  return {
    ...model,
    dimensions: model.dimensions.map((dimension, at) =>
      at === 0 && dimension.bucket !== 'range' ? { ...dimension, bucket: 'range' } : dimension,
    ),
  };
}

/** Another chart of the same numbers opens the same with a click. */
function displayAs(
  type: BlockType,
  { style, drill, points, report }: WidgetDisplay,
): WidgetDisplay {
  const click = drill && { ...drill };
  if (type !== 'table') delete click?.columns; // only a table has them
  const next = { ...vizMeta(type).defaults, ...style };
  if (type !== 'kpis') delete next.mix; // only a number is made with others
  return {
    type,
    style: next,
    ...(click ? { drill: click } : {}),
    ...(points ? { points } : {}),
    // It is there again if the person comes back to the table.
    ...(report ? { report } : {}),
  };
}

export const useBuilderStore = create<BuilderState>()((set, get) => ({
  kind: 'sql',
  widgetUlid: null,
  draft: emptyDraft(),
  past: [],
  future: [],
  savedHash: null,
  lastCoalesceKey: null,
  hydrated: false,

  init: (args) => {
    const draft = emptyDraft();
    draft.dataSourceUlid = args.dataSourceUlid ?? null;
    draft.model.datasetUlid = args.datasetUlid ?? null;
    draft.pivot.datasetUlid = args.datasetUlid ?? null;
    draft.name = args.name ?? '';
    draft.description = args.description ?? '';
    if (args.spec && isPivotSpec(args.spec)) {
      draft.pivot = hydratePivotDraft(args.spec, draft.pivot.datasetUlid);
      if (args.spec.display?.drill) draft.display.drill = args.spec.display.drill;
      if (args.spec.display?.points) draft.display.points = args.spec.display.points;
      draft.display.style = args.spec.display?.style ?? {};
    } else if (args.spec && isModelSpec(args.spec)) {
      const hydrated = hydrateModelDraft(args.spec, draft.model.datasetUlid);
      draft.model = hydrated.model;
      draft.display = hydrated.display;
      draft.limit = hydrated.limit;
      draft.params = hydrated.params;
      draft.typeLocked = true; // an existing widget's type is a made choice
    } else if (args.spec && isSqlSpec(args.spec)) {
      draft.sql = {
        text: args.spec.sql,
        lastRunText: args.spec.sql,
        reads: args.spec.reads ?? [],
        columns: args.spec.columns ?? [],
        labels: labelsOf(args.spec.map),
      };
      draft.mapping = mappingFromSpec(args.spec);
      draft.display = {
        type: args.spec.display.type,
        style: args.spec.display.style ?? {},
        ...(args.spec.display.drill !== undefined ? { drill: args.spec.display.drill } : {}),
        ...(args.spec.display.report !== undefined ? { report: args.spec.display.report } : {}),
      };
      draft.params = args.spec.params ?? [];
      draft.limit = args.spec.limit ?? null;
      draft.typeLocked = true; // an existing widget's type is a made choice
    }
    const next: Partial<BuilderState> = {
      kind: args.kind,
      widgetUlid: args.widgetUlid ?? null,
      draft,
      past: [],
      future: [],
      lastCoalesceKey: null,
      hydrated: true,
    };
    set(next);
    // Saved baseline: an existing widget starts clean, a new one dirty-on-edit.
    set({ savedHash: draftIdentityHash({ kind: args.kind, draft }) });
  },

  commit: (patch, options = {}) =>
    set((state) => {
      const partial = typeof patch === 'function' ? patch(state.draft) : patch;
      const draft = { ...state.draft, ...partial };
      if (options.record === false) return { draft };
      const coalesced =
        options.coalesce !== undefined && options.coalesce === state.lastCoalesceKey;
      const past = coalesced ? state.past : [...state.past, state.draft].slice(-HISTORY_CAP);
      return { draft, past, future: [], lastCoalesceKey: options.coalesce ?? null };
    }),

  undo: () =>
    set((state) => {
      const previous = state.past[state.past.length - 1];
      if (!previous) return state;
      return {
        draft: previous,
        past: state.past.slice(0, -1),
        future: [state.draft, ...state.future].slice(0, HISTORY_CAP),
        lastCoalesceKey: null,
      };
    }),

  redo: () =>
    set((state) => {
      const next = state.future[0];
      if (!next) return state;
      return {
        draft: next,
        past: [...state.past, state.draft].slice(-HISTORY_CAP),
        future: state.future.slice(1),
        lastCoalesceKey: null,
      };
    }),

  endCoalesce: () => set({ lastCoalesceKey: null }),

  setName: (name) => get().commit({ name }, { coalesce: 'name' }),
  setDescription: (description) => get().commit({ description }, { coalesce: 'description' }),

  setDataSource: (ulid) =>
    get().commit((draft) => ({
      dataSourceUlid: ulid,
      // A different database invalidates the run + mapping (columns differ).
      sql: { text: draft.sql.text, lastRunText: null, reads: [], columns: [], labels: {} },
      mapping: { labelCol: null, valueCols: [] },
    })),

  setSqlText: (text) =>
    get().commit((draft) => ({ sql: { ...draft.sql, text } }), { coalesce: 'sql' }),

  /** A successful run pins lastRunText (bookkeeping — not an undo step). */
  markRun: (text, columns) =>
    get().commit(
      (draft) => ({
        sql: {
          ...draft.sql,
          text,
          lastRunText: text,
          ...(columns ? afterRun(columns, draft.sql.labels) : {}),
        },
      }),
      { record: false },
    ),

  setReads: (reads) => get().commit((draft) => ({ sql: { ...draft.sql, reads } })),

  addColumn: (well, col) =>
    get().commit((draft) => {
      if (well === 'dimension') {
        const groups = groupsOf(draft.mapping);
        if (groups.includes(col)) return {};
        return { mapping: withGroups(draft.mapping, [...groups, col]) };
      }
      if (draft.mapping.valueCols.includes(col)) return {};
      return { mapping: { ...draft.mapping, valueCols: [...draft.mapping.valueCols, col] } };
    }),

  removeColumn: (well, col) =>
    get().commit((draft) => {
      if (well === 'dimension') {
        const groups = groupsOf(draft.mapping);
        return groups.includes(col)
          ? {
              mapping: withGroups(
                draft.mapping,
                groups.filter((c) => c !== col),
              ),
            }
          : {};
      }
      return {
        mapping: {
          ...draft.mapping,
          valueCols: draft.mapping.valueCols.filter((c) => c !== col),
        },
      };
    }),

  reorderMetrics: (from, to) =>
    get().commit((draft) => {
      const valueCols = [...draft.mapping.valueCols];
      const [moved] = valueCols.splice(from, 1);
      if (moved === undefined) return {};
      valueCols.splice(to, 0, moved);
      return { mapping: { ...draft.mapping, valueCols } };
    }),

  setPeriodGoal: (goal) =>
    get().commit((draft) => ({
      model: { ...draft.model, goal },
      ...(goal
        ? {
            display: {
              ...draft.display,
              type: 'gauge' as const,
              style: {
                ...draft.display.style,
                min: 0,
                ...('target' in goal ? { max: goal.target } : {}),
              },
            },
            typeLocked: true,
          }
        : {}),
    })),

  /** Manual pick — locks the type against future suggestions. */
  setDisplayType: (type) =>
    get().commit((draft) =>
      draft.model.goal && type !== 'gauge'
        ? {}
        : {
            display: displayAs(type, draft.display),
            typeLocked: true,
            ...(type === 'histogram' ? { model: withRanges(draft.model) } : {}),
          },
    ),

  /** Suggestion path — only applies while unlocked, never locks. */
  applySuggestion: (type) => {
    const { draft } = get();
    if (draft.typeLocked || draft.display.type === type) return;
    get().commit((current) => ({
      display: displayAs(type, current.display),
    }));
  },

  patchStyle: (patch, coalesce) =>
    get().commit(
      (draft) => ({
        display: { ...draft.display, style: { ...draft.display.style, ...patch } },
      }),
      coalesce ? { coalesce: `style.${coalesce}` } : {},
    ),

  setDrill: (drill, coalesce) =>
    get().commit(
      (draft) => {
        const display = { ...draft.display };
        if (drill === undefined) delete display.drill;
        else display.drill = drill;
        return { display };
      },
      coalesce ? { coalesce: `drill.${coalesce}` } : {},
    ),

  setReport: (report, coalesce) =>
    get().commit(
      (draft) => ({ display: { ...draft.display, report } }),
      coalesce ? { coalesce: `report.${coalesce}` } : {},
    ),

  setPoints: (points) => get().commit((draft) => ({ display: { ...draft.display, points } })),

  setLimit: (limit) => get().commit({ limit }, { coalesce: 'limit' }),

  setParams: (params, coalesce) =>
    get().commit({ params }, coalesce ? { coalesce: `params.${coalesce}` } : {}),

  markSaved: (hash) => set({ savedHash: hash }),

  // ---- model kind ----

  /** A different dataset invalidates every ref (fields/metrics/filters/sort). */
  setDataset: (ulid) =>
    get().commit({ model: { ...emptyModel(), datasetUlid: ulid }, limit: null }),

  addDimension: (field, grouping) =>
    get().commit((draft) => {
      if (draft.model.dimensions.some((d) => d.field === field)) return {};
      const dimension: ModelDimensionDraft = {
        id: nextId('dim'),
        field,
        ...groupingOf(grouping ?? {}),
      };
      return { model: { ...draft.model, dimensions: [...draft.model.dimensions, dimension] } };
    }),

  removeDimension: (id) =>
    get().commit((draft) => {
      const removed = draft.model.dimensions.find((d) => d.id === id);
      if (!removed) return {};
      const dimensions = draft.model.dimensions.filter((d) => d.id !== id);
      return { model: pruned({ ...draft.model, dimensions }) };
    }),

  updateDimension: (id, patch, coalesce) =>
    get().commit(
      (draft) => ({
        model: {
          ...draft.model,
          dimensions: draft.model.dimensions.map((d) => (d.id === id ? { ...d, ...patch } : d)),
        },
      }),
      coalesce ? { coalesce: `dim.${id}.${coalesce}` } : {},
    ),

  reorderDimensions: (from, to) =>
    get().commit((draft) => {
      const dimensions = [...draft.model.dimensions];
      const [moved] = dimensions.splice(from, 1);
      if (moved === undefined) return {};
      dimensions.splice(to, 0, moved);
      return { model: { ...draft.model, dimensions } };
    }),

  addModelMetric: (ref) =>
    get().commit((draft) => {
      if (draft.model.metrics.some((m) => m.ref === ref)) return {};
      return {
        model: {
          ...draft.model,
          metrics: [...draft.model.metrics, { id: nextId('met'), ref }],
        },
      };
    }),

  removeModelMetric: (id) =>
    get().commit((draft) => {
      const removed = draft.model.metrics.find((m) => m.id === id);
      if (!removed) return {};
      const metrics = draft.model.metrics.filter((m) => m.id !== id);
      const calculations = draft.model.calculations.filter((c) => c.metric !== removed.ref);
      return { model: pruned({ ...draft.model, metrics, calculations }) };
    }),

  reorderModelMetrics: (from, to) =>
    get().commit((draft) => {
      const metrics = [...draft.model.metrics];
      const [moved] = metrics.splice(from, 1);
      if (moved === undefined) return {};
      metrics.splice(to, 0, moved);
      return { model: { ...draft.model, metrics } };
    }),

  addModelFilter: (field, fieldType) =>
    get().commit((draft) => ({
      model: {
        ...draft.model,
        filters: [
          ...draft.model.filters,
          {
            id: nextId('flt'),
            field,
            fieldType,
            op: '=',
            value: '',
            value2: '',
            useParam: false,
            param: '',
          },
        ],
      },
    })),

  removeModelFilter: (id) =>
    get().commit((draft) => ({
      model: { ...draft.model, filters: draft.model.filters.filter((f) => f.id !== id) },
    })),

  updateModelFilter: (id, patch, coalesce) =>
    get().commit(
      (draft) => ({
        model: {
          ...draft.model,
          filters: draft.model.filters.map((f) => (f.id === id ? { ...f, ...patch } : f)),
        },
      }),
      coalesce ? { coalesce: `flt.${id}.${coalesce}` } : {},
    ),

  setModelOrderBy: (orderBy) => get().commit((draft) => ({ model: { ...draft.model, orderBy } })),

  setModelCalculations: (calculations) =>
    get().commit((draft) => ({
      model: pruned({ ...draft.model, calculations }),
    })),

  // ---- pivot kind ----

  /** A different dataset invalidates every ref (zones + filters). */
  setPivotDataset: (ulid) => get().commit({ pivot: { ...emptyPivot(), datasetUlid: ulid } }),

  addPivotAxisField: (axis, field, grouping) =>
    get().commit((draft) => {
      // A field lives on ONE axis at a time (rows or cols, never both).
      if ([...draft.pivot.rows, ...draft.pivot.cols].some((e) => e.field === field)) return {};
      const entry: PivotAxisDraft = {
        id: nextId('pvt'),
        field,
        ...groupingOf(grouping ?? {}),
      };
      return { pivot: { ...draft.pivot, [axis]: [...draft.pivot[axis], entry] } };
    }),

  removePivotAxisField: (axis, id) =>
    get().commit((draft) => {
      if (!draft.pivot[axis].some((e) => e.id === id)) return {};
      return {
        pivot: { ...draft.pivot, [axis]: draft.pivot[axis].filter((e) => e.id !== id) },
      };
    }),

  updatePivotAxisField: (axis, id, patch) =>
    get().commit((draft) => ({
      pivot: {
        ...draft.pivot,
        [axis]: draft.pivot[axis].map((e) => (e.id === id ? { ...e, ...patch } : e)),
      },
    })),

  addPivotValue: (metric) =>
    get().commit((draft) => {
      if (draft.pivot.values.some((v) => v.metric === metric)) return {};
      return {
        pivot: {
          ...draft.pivot,
          values: [...draft.pivot.values, { id: nextId('pvv'), metric }],
        },
      };
    }),

  removePivotValue: (id) =>
    get().commit((draft) => {
      const removed = draft.pivot.values.find((v) => v.id === id);
      if (!removed) return {};
      return {
        pivot: {
          ...draft.pivot,
          values: draft.pivot.values.filter((v) => v.id !== id),
          calculations: draft.pivot.calculations.filter((c) => c.metric !== removed.metric),
        },
      };
    }),

  reorderPivotZone: (zone, from, to) =>
    get().commit((draft) => {
      const reorder = <T>(list: T[]): T[] | null => {
        const next = [...list];
        const [moved] = next.splice(from, 1);
        if (moved === undefined) return null;
        next.splice(to, 0, moved);
        return next;
      };
      if (zone === 'values') {
        const values = reorder(draft.pivot.values);
        return values === null ? {} : { pivot: { ...draft.pivot, values } };
      }
      const entries = reorder(draft.pivot[zone]);
      return entries === null ? {} : { pivot: { ...draft.pivot, [zone]: entries } };
    }),

  movePivotEntry: (from, to, id) =>
    get().commit((draft) => {
      if (from === to) return {};
      const { pivot } = draft;
      const source: PivotAxisDraft | { id: string; metric: string } | undefined =
        from === 'values'
          ? pivot.values.find((v) => v.id === id)
          : pivot[from].find((e) => e.id === id);
      if (!source) return {};
      const ref = 'field' in source ? source.field : source.metric;

      const without = (p: PivotDraft): PivotDraft => ({
        ...p,
        rows: from === 'rows' ? p.rows.filter((e) => e.id !== id) : p.rows,
        cols: from === 'cols' ? p.cols.filter((e) => e.id !== id) : p.cols,
        values: from === 'values' ? p.values.filter((v) => v.id !== id) : p.values,
      });

      if (to === 'values') {
        if (pivot.values.some((v) => v.metric === ref)) return {};
        const next = without(pivot);
        return { pivot: { ...next, values: [...next.values, { id, metric: ref }] } };
      }
      // Target is an axis: the field must not already live on rows OR cols
      // (minus the entry being moved, which is leaving its zone anyway).
      const axes = [...pivot.rows, ...pivot.cols].filter((e) => e.id !== id);
      if (axes.some((e) => e.field === ref)) return {};
      const entry: PivotAxisDraft = {
        id,
        field: ref,
        ...('field' in source ? groupingOf(source) : {}),
      };
      const next = without(pivot);
      return { pivot: { ...next, [to]: [...next[to], entry] } };
    }),

  setPivotCalculations: (calculations) =>
    get().commit((draft) => ({ pivot: { ...draft.pivot, calculations } })),

  setPivotOption: (option, value) =>
    get().commit((draft) => ({
      pivot: { ...draft.pivot, options: { ...draft.pivot.options, [option]: value } },
    })),

  addPivotFilter: (field, fieldType) =>
    get().commit((draft) => ({
      pivot: {
        ...draft.pivot,
        filters: [
          ...draft.pivot.filters,
          {
            id: nextId('flt'),
            field,
            fieldType,
            op: '=',
            value: '',
            value2: '',
            useParam: false,
            param: '',
          },
        ],
      },
    })),

  removePivotFilter: (id) =>
    get().commit((draft) => ({
      pivot: { ...draft.pivot, filters: draft.pivot.filters.filter((f) => f.id !== id) },
    })),

  updatePivotFilter: (id, patch, coalesce) =>
    get().commit(
      (draft) => ({
        pivot: {
          ...draft.pivot,
          filters: draft.pivot.filters.map((f) => (f.id === id ? { ...f, ...patch } : f)),
        },
      }),
      coalesce ? { coalesce: `pflt.${id}.${coalesce}` } : {},
    ),
}));

// A different signed-in session must start without the previous draft or history.
onSessionReset(() => {
  useBuilderStore.setState(useBuilderStore.getInitialState(), true);
});
