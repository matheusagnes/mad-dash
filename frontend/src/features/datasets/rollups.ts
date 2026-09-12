/**
 * Pre-aggregations ("rollups") — contract + data layer.
 *
 * Mirrors App\Services\Materialization: a rollup stores ONE aggregate of a
 * model ("receita e pedidos, por país e por mês") and the server answers a
 * query from it only when it can prove the answer is derivable. The client
 * never decides any of that — it configures the rollup, shows what the server
 * says about it, and renders the badge when a render came back stamped with
 * one.
 *
 *   GET    /datasets/{ulid}/rollups                  {data, meta.suggestions}
 *   POST   /datasets/{ulid}/rollups                  {name, definition, schedule}
 *   PUT    /datasets/{ulid}/rollups/{rollup}
 *   DELETE /datasets/{ulid}/rollups/{rollup}
 *   POST   /datasets/{ulid}/rollups/{rollup}/refresh
 *
 * `fresh` is computed SERVER-SIDE for the same reason materialization computes
 * it there: staleness is a server policy, and it decides whether queries route
 * to the stored numbers at all.
 */
import { http, api } from '@/lib/http';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { MaterializationSchedule } from './materialization';

/** Buckets a time dimension can be stored at. */
export const ROLLUP_GRAINS = ['day', 'week', 'month', 'quarter', 'year'] as const;
export type RollupGrain = (typeof ROLLUP_GRAINS)[number];

/**
 * grain stored → buckets a query may ask for. Mirrors
 * RollupDefinition::COARSENING; the UI uses it only to explain what a rollup
 * will be able to answer, never to decide anything.
 */
export const ROLLUP_COARSENING: Record<RollupGrain, RollupGrain[]> = {
  day: ['day', 'week', 'month', 'quarter', 'year'],
  week: ['week'],
  month: ['month', 'quarter', 'year'],
  quarter: ['quarter', 'year'],
  year: ['year'],
};

/** Aggregations a rollup can store and re-aggregate as they are. */
export const ROLLUP_ADDITIVE_AGGS = ['sum', 'count', 'min', 'max'] as const;
/** Recovered from the stored sum/count pair. */
export const ROLLUP_DERIVED_AGGS = ['avg'] as const;

export type RollupStatus = 'idle' | 'ok' | 'error';

export interface RollupFilter {
  field: string;
  op: string;
  value?: unknown;
}

export interface RollupDefinition {
  dimensions: string[];
  timeDimension: { field: string; grain: RollupGrain } | null;
  metrics: string[];
  filters: RollupFilter[];
}

/**
 * Whether this rollup is actually ANSWERING anything, from the server's own
 * matcher.
 *
 * A refusal is silent at render time by design — the query just takes the
 * normal path — which leaves an author staring at a rollup that says it was
 * refreshed at 04:00 and a chart that still scans the fact table. This is the
 * missing half of that sentence.
 *
 * `matches > 0`  answers that many of the model's distinct query shapes.
 * `reason`       the matcher's own vocabulary (`rollups.reasons.*`), set only
 *                when nothing matched. Null with zero matches means there is
 *                nothing to answer yet, which is not a refusal.
 *
 * Optional: an older server does not send it, and the panel simply says less.
 */
export interface RollupUsage {
  matches: number;
  reason: string | null;
}

export interface Rollup {
  ulid: string;
  name: string;
  definition: RollupDefinition;
  schedule: MaterializationSchedule | null;
  status: RollupStatus;
  lastRunAt: string | null;
  rowCount: number | null;
  error: string | null;
  /** Young enough to actually answer queries — see the module docblock. */
  fresh: boolean;
  usage?: RollupUsage | null;
}

/**
 * A rollup the server thinks is worth creating, derived from what widgets of
 * this model actually ask and how often those widgets are looked at. Labels
 * travel as data so the sentence is assembled in the reader's language.
 */
export interface RollupSuggestion {
  definition: RollupDefinition;
  widgets: { ulid: string; name: string }[];
  widgetCount: number;
  renderCount: number;
  dimensionLabels: string[];
  metricLabels: string[];
  timeLabel: string | null;
  grain: RollupGrain | null;
}

export interface RollupPayload {
  name: string;
  definition: RollupDefinition;
  schedule: MaterializationSchedule;
}

export interface RollupList {
  detailsRestricted?: boolean;
  rollups: Rollup[];
  suggestions: RollupSuggestion[];
}

const BASE = '/api/v1/datasets';

export const rollupsApi = {
  list: async (ulid: string): Promise<RollupList> => {
    const envelope = await http<Rollup[]>(`${BASE}/${ulid}/rollups`, { method: 'GET' });
    const suggestions = envelope.meta?.suggestions;

    // Both members are normalized to arrays here rather than trusted: the
    // panel renders inside the model builder, where an unrelated failure (or
    // an older server that has no rollups endpoint) must degrade to "no
    // pre-aggregations", never take the screen down.
    return {
      detailsRestricted: envelope.meta?.detailsRestricted === true,
      rollups: Array.isArray(envelope.data) ? envelope.data : [],
      suggestions: Array.isArray(suggestions) ? (suggestions as RollupSuggestion[]) : [],
    };
  },
  create: (ulid: string, payload: RollupPayload) =>
    api.post<Rollup>(`${BASE}/${ulid}/rollups`, payload),
  update: (ulid: string, rollup: string, payload: RollupPayload) =>
    api.put<Rollup>(`${BASE}/${ulid}/rollups/${rollup}`, payload),
  remove: (ulid: string, rollup: string) =>
    api.delete<{ deleted: boolean }>(`${BASE}/${ulid}/rollups/${rollup}`),
  /** Builds it inline and answers with the new state. */
  refresh: (ulid: string, rollup: string) =>
    api.post<Rollup>(`${BASE}/${ulid}/rollups/${rollup}/refresh`),
};

export const rollupKeys = {
  all: ['rollups'] as const,
  list: (ulid: string) => [...rollupKeys.all, ulid] as const,
};

export function useRollups(ulid: string, enabled = true) {
  return useQuery({
    queryKey: rollupKeys.list(ulid),
    queryFn: () => rollupsApi.list(ulid),
    // Same reasoning as the materialization state: the panel shows an instant
    // ("dados de HH:MM") that a minute of staleness would make wrong.
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    enabled: enabled && ulid !== '',
  });
}

export function useCreateRollup(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: RollupPayload) => rollupsApi.create(ulid, payload),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: rollupKeys.list(ulid) }),
  });
}

export function useUpdateRollup(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ rollup, payload }: { rollup: string; payload: RollupPayload }) =>
      rollupsApi.update(ulid, rollup, payload),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: rollupKeys.list(ulid) }),
  });
}

export function useDeleteRollup(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (rollup: string) => rollupsApi.remove(ulid, rollup),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: rollupKeys.list(ulid) }),
  });
}

export function useRefreshRollup(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (rollup: string) => rollupsApi.refresh(ulid, rollup),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: rollupKeys.list(ulid) }),
  });
}

/**
 * The default cadence a new rollup is offered with: daily, early, in the
 * organization's usual zone. A pre-aggregation with no cadence would be a
 * table written once and then quietly rotting, so the server refuses one —
 * the form always has to send something.
 */
export const DEFAULT_ROLLUP_SCHEDULE: MaterializationSchedule = {
  kind: 'daily',
  hour: 4,
  weekday: null,
  monthday: null,
  timezone: 'America/Sao_Paulo',
};

/** An empty definition, for the "new pre-aggregation" form. */
export function emptyRollupDefinition(): RollupDefinition {
  return { dimensions: [], timeDimension: null, metrics: [], filters: [] };
}
