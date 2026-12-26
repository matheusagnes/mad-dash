/**
 * Model store (zustand) — CLIENT state of the dataset builder only: draft
 * definition, undo/redo, dirty tracking, UI selection (server data stays in
 * TanStack Query). Definition mutations funnel through commit() (widgets
 * builder-store pattern): snapshot into `past` (cap 40), clear `future`,
 * optional keystroke coalescing; name/description are dirty-tracked but not
 * undo history. removeTable cascades joins + column fields + segments and metrics that
 * reference dropped fields, and the metrics calculated with those (calculated fields stay — server 422s dangling refs).
 *
 * BASE MODE ('tables' | 'sql'): chosen at creation and LOCKED afterwards —
 * there is deliberately no setMode action. The two bases share nothing
 * structural (tables/joins/primary vs sql/params), so a mode switch would
 * silently discard the user's whole structure with no meaningful conversion;
 * the backend equally validates one shape per definition. Both modes share
 * ONE draft (ModelDraft) so commit()/undo/redo/dirty need no forks.
 *
 * SQL-MODE FIELD SENTINEL: sql column fields are drafted as ColumnField with
 * `table: ''` so every field/metric action (add/update/remove + rename
 * cascades) and every consumer (FieldList modals, MetricsSection, preview)
 * works unchanged in both modes; toWireDefinition() strips the sentinel and
 * emits the {name,label,type,column} wire shape.
 */
import { create } from 'zustand';
import { onSessionReset } from '@/lib/session-lifecycle';
import {
  IDENTIFIER_RE,
  fieldsForTable,
  identifierFrom,
  mergeSqlFields,
  uniqueIdentifier,
} from './lib/definition';
import { dropFields, dropMetrics, dropSegments, putMetric, putSegment, renameField } from './lib/metrics';
import { definitionOf, isCalculatedField, isSqlDefinition } from './types';
import type {
  AnyDatasetDefinition,
  Dataset,
  DatasetField,
  DatasetJoin,
  DatasetMode,
  DatasetProbeColumn,
  DatasetSqlParam,
  DatasetTable,
  NamedMetric,
  Segment,
  SqlColumnField,
} from './types';

const HISTORY_CAP = 40;

/** Schema-table shape the store needs to auto-populate fields. */
export interface TableInput {
  name: string;
  schema?: string | null;
  /**
   * `label` is optional and purely presentational: when the connection's table
   * metadata renames a column, the seeded field starts with that name instead
   * of the humanized physical one. Absent, nothing changes.
   */
  columns: ReadonlyArray<{ name: string; type: string; label?: string }>;
}

interface CommitOptions {
  coalesce?: string; // same-key consecutive commits collapse into one undo entry
  record?: boolean; // false → apply without recording history
}

/**
 * The single undoable draft, superset of both wire bases: tables mode uses
 * primary/tables/joins, sql mode uses sql/params; fields/metrics are shared
 * (see the sentinel note above). Projected to the wire via toWireDefinition().
 */
export interface ModelDraft {
  primary: string;
  tables: DatasetTable[];
  joins: DatasetJoin[];
  fields: DatasetField[];
  segments: Segment[];
  metrics: NamedMetric[];
  sql: string;
  params: DatasetSqlParam[];
}

export const emptyDraft = (): ModelDraft => ({
  primary: '',
  tables: [],
  joins: [],
  fields: [],
  segments: [],
  metrics: [],
  sql: '',
  params: [],
});

/** Draft → the exact definition JSON the API persists for the given mode. */
export function toWireDefinition(draft: ModelDraft, mode: DatasetMode): AnyDatasetDefinition {
  const segments = draft.segments.length > 0 ? { segments: draft.segments } : {};
  if (mode === 'sql') {
    return {
      base: 'sql',
      sql: draft.sql,
      ...(draft.params.length > 0 ? { params: draft.params } : {}),
      // Strip ONLY the `table: ''` sentinel — every other key (label, type,
      // semanticType, formatOptions…) rides through untouched.
      fields: draft.fields.map((field) => {
        if (isCalculatedField(field)) return field;
        return Object.fromEntries(
          Object.entries(field).filter(([key]) => key !== 'table'),
        ) as SqlColumnField;
      }),
      ...segments,
      metrics: draft.metrics,
    };
  }
  return {
    primary: draft.primary,
    tables: draft.tables,
    joins: draft.joins,
    fields: draft.fields,
    ...segments,
    metrics: draft.metrics,
  };
}

/** Wire definition (either base) → draft, applying the sql field sentinel. */
function draftFrom(definition: AnyDatasetDefinition | undefined): ModelDraft {
  if (!definition) return emptyDraft();
  if (isSqlDefinition(definition)) {
    return {
      ...emptyDraft(),
      sql: definition.sql,
      params: definition.params ?? [],
      fields: definition.fields.map((field) =>
        isCalculatedField(field) ? field : { ...field, table: '' },
      ),
      segments: definition.segments ?? [],
      metrics: definition.metrics,
    };
  }
  return {
    ...emptyDraft(),
    primary: definition.primary,
    tables: definition.tables,
    joins: definition.joins,
    fields: definition.fields,
    segments: definition.segments ?? [],
    metrics: definition.metrics,
  };
}

export interface ModelState {
  datasetUlid: string | null;
  dataSourceUlid: string | null;
  /** Base mode — creation-time choice, locked after (see module doc). */
  mode: DatasetMode;
  name: string;
  description: string;
  definition: ModelDraft;
  past: ModelDraft[];
  future: ModelDraft[];
  lastCoalesceKey: string | null;
  savedSnapshot: string;
  selectedTableAlias: string | null;
  /** Column names of the LAST probe run (sql mode) — null before any run.
   * Not part of the draft/history: it mirrors the database, not user edits. */
  probeColumns: string[] | null;
  hydrated: boolean;
  init: (args?: {
    dataset?: Dataset | null;
    dataSourceUlid?: string | null;
    mode?: DatasetMode;
  }) => void;
  commit: (
    patch: Partial<ModelDraft> | ((d: ModelDraft) => Partial<ModelDraft>),
    options?: CommitOptions,
  ) => void;
  undo: () => void;
  redo: () => void;
  endCoalesce: () => void;
  setName: (name: string) => void;
  setDescription: (description: string) => void;
  /** Create mode only — a different database resets the whole draft. */
  setDataSource: (ulid: string | null) => void;
  setSelectedTableAlias: (alias: string | null) => void;
  addTable: (input: TableInput) => void;
  removeTable: (alias: string) => void;
  renameAlias: (alias: string, next: string) => void;
  addJoin: (join: DatasetJoin) => void;
  updateJoin: (index: number, patch: Partial<DatasetJoin>) => void;
  removeJoin: (index: number) => void;
  /** Fan-out key of a table; an empty list REMOVES the key (never sends []). */
  setTableKey: (alias: string, key: readonly string[]) => void;
  markSaved: () => void;
  addField: (field: DatasetField) => void;
  /** Full replacement; renames cascade into the segments and metrics that read it. */
  updateField: (name: string, next: DatasetField, options?: CommitOptions) => void;
  removeField: (name: string) => void;
  addMetric: (metric: NamedMetric) => void;
  updateMetric: (name: string, next: NamedMetric) => void;
  removeMetric: (name: string) => void;
  addSegment: (segment: Segment) => void;
  updateSegment: (name: string, next: Segment) => void;
  /** Also removes the metrics made of it. */
  removeSegment: (name: string) => void;
  /** SQL mode. */
  setSql: (sql: string) => void;
  declareParam: (name: string, type?: DatasetSqlParam['type']) => void;
  updateParam: (name: string, patch: Partial<DatasetSqlParam>, options?: CommitOptions) => void;
  removeParam: (name: string) => void;
  /** Probe result → merge fields (see mergeSqlFields) + remember the columns. */
  applyProbeColumns: (columns: DatasetProbeColumn[]) => void;
}

type Snapshot = Pick<ModelState, 'name' | 'description' | 'definition'>;

const snapshotOf = (state: Snapshot): string =>
  JSON.stringify({
    name: state.name,
    description: state.description,
    definition: state.definition,
  });

export const isModelDirty = (state: Snapshot & Pick<ModelState, 'savedSnapshot'>): boolean =>
  snapshotOf(state) !== state.savedSnapshot;

export const useModelStore = create<ModelState>()((set, get) => ({
  datasetUlid: null,
  dataSourceUlid: null,
  mode: 'tables',
  name: '',
  description: '',
  definition: emptyDraft(),
  past: [],
  future: [],
  lastCoalesceKey: null,
  savedSnapshot: '',
  selectedTableAlias: null,
  probeColumns: null,
  hydrated: false,

  init: (args = {}) => {
    const wire = args.dataset ? definitionOf(args.dataset) : undefined;
    const definition = draftFrom(wire);
    const base = {
      datasetUlid: args.dataset?.ulid ?? null,
      dataSourceUlid: args.dataset?.dataSource.ulid ?? args.dataSourceUlid ?? null,
      // Editing derives the mode from the persisted definition; creating
      // takes the chooser's pick (default 'tables'). Locked either way.
      mode: (wire
        ? isSqlDefinition(wire)
          ? 'sql'
          : 'tables'
        : (args.mode ?? 'tables')) as DatasetMode,
      name: args.dataset?.name ?? '',
      description: args.dataset?.description ?? '',
      definition,
      past: [] as ModelDraft[],
      future: [] as ModelDraft[],
      lastCoalesceKey: null,
      selectedTableAlias: definition.tables[0]?.alias ?? null,
      probeColumns: null,
      hydrated: true,
    };
    set({ ...base, savedSnapshot: snapshotOf(base) });
  },

  commit: (patch, options = {}) =>
    set((state) => {
      const partial = typeof patch === 'function' ? patch(state.definition) : patch;
      const definition = { ...state.definition, ...partial };
      if (options.record === false) return { definition };
      const coalesced =
        options.coalesce !== undefined && options.coalesce === state.lastCoalesceKey;
      const past = coalesced ? state.past : [...state.past, state.definition].slice(-HISTORY_CAP);
      return { definition, past, future: [], lastCoalesceKey: options.coalesce ?? null };
    }),

  undo: () =>
    set((state) => {
      const previous = state.past[state.past.length - 1];
      if (!previous) return state;
      const future = [state.definition, ...state.future].slice(0, HISTORY_CAP);
      return { definition: previous, past: state.past.slice(0, -1), future, lastCoalesceKey: null };
    }),

  redo: () =>
    set((state) => {
      const next = state.future[0];
      if (!next) return state;
      const past = [...state.past, state.definition].slice(-HISTORY_CAP);
      return { definition: next, past, future: state.future.slice(1), lastCoalesceKey: null };
    }),

  endCoalesce: () => set({ lastCoalesceKey: null }),
  setName: (name) => set({ name }),
  setDescription: (description) => set({ description }),

  setDataSource: (ulid) =>
    set((state) =>
      state.mode === 'sql'
        ? // Hand-written SQL is expensive to lose and often portable across
          // connections — keep the draft; only the probe snapshot (schema-
          // derived) is invalidated.
          { dataSourceUlid: ulid, probeColumns: null }
        : {
            dataSourceUlid: ulid,
            definition: emptyDraft(),
            past: [],
            future: [],
            lastCoalesceKey: null,
            selectedTableAlias: null,
            probeColumns: null,
          },
    ),

  setSelectedTableAlias: (alias) => set({ selectedTableAlias: alias }),

  addTable: (input) => {
    get().commit((def) => {
      const alias = uniqueIdentifier(
        identifierFrom(input.name),
        def.tables.map((t) => t.alias),
      );
      const table = { alias, name: input.name, ...(input.schema ? { schema: input.schema } : {}) };
      return {
        tables: [...def.tables, table],
        primary: def.primary === '' ? alias : def.primary,
        fields: [
          ...def.fields,
          ...fieldsForTable(
            alias,
            input.columns,
            def.fields.map((f) => f.name),
          ),
        ],
      };
    });
    set({ selectedTableAlias: get().definition.tables.at(-1)?.alias ?? null });
  },

  removeTable: (alias) =>
    get().commit((def) => {
      const tables = def.tables.filter((table) => table.alias !== alias);
      const fields = def.fields.filter(
        (field) => isCalculatedField(field) || field.table !== alias,
      );
      const gone = def.fields.filter((field) => !fields.includes(field)).map(({ name }) => name);
      return {
        tables,
        primary: def.primary === alias ? (tables[0]?.alias ?? '') : def.primary,
        joins: def.joins.filter((join) => join.left !== alias && join.right !== alias),
        fields,
        ...dropFields(def, gone),
      };
    }),

  renameAlias: (alias, next) => {
    const def = get().definition;
    const index = def.tables.findIndex((table) => table.alias === alias);
    if (index < 0 || !IDENTIFIER_RE.test(next) || def.tables.some((t) => t.alias === next)) return;
    get().commit(
      (current) => ({
        primary: current.primary === alias ? next : current.primary,
        tables: current.tables.map((t) => (t.alias === alias ? { ...t, alias: next } : t)),
        joins: current.joins.map((join) => ({
          ...join,
          left: join.left === alias ? next : join.left,
          right: join.right === alias ? next : join.right,
        })),
        fields: current.fields.map((field) =>
          !isCalculatedField(field) && field.table === alias ? { ...field, table: next } : field,
        ),
      }),
      { coalesce: `alias.${index}` },
    );
    if (get().selectedTableAlias === alias) set({ selectedTableAlias: next });
  },

  addJoin: (join) => get().commit((def) => ({ joins: [...def.joins, join] })),

  updateJoin: (index, patch) =>
    get().commit(
      (def) => ({
        joins: def.joins.map((join, i) => (i === index ? { ...join, ...patch } : join)),
      }),
      { coalesce: `join.${index}` },
    ),

  removeJoin: (index) =>
    get().commit((def) => ({ joins: def.joins.filter((_, i) => i !== index) })),

  setTableKey: (alias, key) =>
    get().commit((def) => ({
      tables: def.tables.map((table) => {
        if (table.alias !== alias) return table;
        // Rebuilt without `key` so clearing it OMITS the wire key entirely
        // (the backend round-trip asserts absence — never send []).
        const rest = Object.fromEntries(
          Object.entries(table).filter(([entry]) => entry !== 'key'),
        ) as DatasetTable;
        return key.length > 0 ? { ...rest, key: [...key] } : rest;
      }),
    })),

  addField: (field) => get().commit((def) => ({ fields: [...def.fields, field] })),

  updateField: (name, next, options) =>
    get().commit(
      (def) => ({
        fields: def.fields.map((field) => (field.name === name ? next : field)),
        ...renameField(def, name, next.name),
      }),
      options,
    ),

  removeField: (name) =>
    get().commit((def) => ({
      fields: def.fields.filter((field) => field.name !== name),
      ...dropFields(def, [name]),
    })),

  addMetric: (metric) => get().commit((def) => ({ metrics: putMetric(def.metrics, null, metric) })),

  updateMetric: (name, next) =>
    get().commit((def) => ({ metrics: putMetric(def.metrics, name, next) })),

  removeMetric: (name) =>
    get().commit((def) => ({
      metrics: dropMetrics(def.metrics, (metric) => metric.name === name),
    })),

  addSegment: (segment) => get().commit((def) => putSegment(def, null, segment)),

  updateSegment: (name, next) => get().commit((def) => putSegment(def, name, next)),

  removeSegment: (name) =>
    get().commit((def) => dropSegments(def, (segment) => segment.name === name)),

  setSql: (sql) => get().commit({ sql }, { coalesce: 'sql' }),

  declareParam: (name, type = 'string') => {
    const draft = get().definition;
    if (!IDENTIFIER_RE.test(name) || draft.params.some((param) => param.name === name)) return;
    get().commit((def) => ({ params: [...def.params, { name, type }] }));
  },

  updateParam: (name, patch, options) =>
    get().commit(
      (def) => ({
        params: def.params.map((param) => (param.name === name ? { ...param, ...patch } : param)),
      }),
      options,
    ),

  removeParam: (name) =>
    get().commit((def) => ({ params: def.params.filter((param) => param.name !== name) })),

  applyProbeColumns: (columns) => {
    get().commit((def) => ({ fields: mergeSqlFields(def.fields, columns) }));
    set({ probeColumns: columns.map((column) => column.name) });
  },

  markSaved: () => set((state) => ({ savedSnapshot: snapshotOf(state) })),
}));

// A different signed-in session must start without the previous draft or history.
onSessionReset(() => {
  useModelStore.setState(useModelStore.getInitialState(), true);
});
