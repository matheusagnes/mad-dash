/**
 * TanStack Query layer for widgets.
 *
 * - list/detail: standard CRUD with invalidation (create/update seed the
 *   detail cache; delete drops it).
 * - preview (Tier A): keyed by the QUERY-AFFECTING spec hash — display-only
 *   edits reuse the cached block (Tier B applies them client-side) and
 *   undo/redo becomes instant cache hits. keepPreviousData keeps the last
 *   block on screen while a new one loads (the chart never blanks).
 * - sql run: an EXPLICIT mutation (never auto-run); the result lands in the
 *   query cache under the run text's hash, and useSqlRunResult subscribes to
 *   it with a disabled query (manual-only refetch).
 */
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasourcesApi } from '@/features/datasources/api';
import { datasourceKeys } from '@/features/datasources/queries';
import { widgetsApi, type SqlRun } from './api';
import { scopeUlid, type WidgetScope } from './lib/scope';
import { hashString } from './lib/spec-hash';
import type {
  SqlRunResult,
  Widget,
  WidgetKind,
  WidgetListFilters,
  WidgetPayload,
  WidgetSpec,
} from './types';

export const widgetKeys = {
  all: ['widgets'] as const,
  list: (filters: WidgetListFilters = {}) =>
    [
      ...widgetKeys.all,
      'list',
      filters.kind ?? null,
      filters.search ?? '',
      filters.collection ?? '',
      filters.page ?? 1,
      filters.perPage ?? null,
    ] as const,
  lists: () => [...widgetKeys.all, 'list'] as const,
  detail: (ulid: string) => [...widgetKeys.all, 'detail', ulid] as const,
  preview: (dataSourceUlid: string, queryHash: string) =>
    [...widgetKeys.all, 'preview', dataSourceUlid, queryHash] as const,
  sqlRun: (dataSourceUlid: string, sqlHash: string) =>
    [...widgetKeys.all, 'sql-run', dataSourceUlid, sqlHash] as const,
};

export function useWidgets(filters: WidgetListFilters = {}) {
  return useQuery({
    queryKey: widgetKeys.list(filters),
    queryFn: () => widgetsApi.list(filters),
    placeholderData: keepPreviousData,
  });
}

export function useWidget(ulid: string | undefined) {
  return useQuery({
    queryKey: widgetKeys.detail(ulid ?? ''),
    queryFn: () => widgetsApi.get(ulid as string),
    enabled: Boolean(ulid),
  });
}

export function useCreateWidget() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: WidgetPayload) => widgetsApi.create(payload),
    onSuccess: (widget: Widget) => {
      queryClient.setQueryData(widgetKeys.detail(widget.ulid), widget);
      void queryClient.invalidateQueries({ queryKey: widgetKeys.lists() });
    },
  });
}

export function useUpdateWidget(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: Partial<WidgetPayload>) => widgetsApi.update(ulid, payload),
    onSuccess: (widget: Widget) => {
      queryClient.setQueryData(widgetKeys.detail(ulid), widget);
      void queryClient.invalidateQueries({ queryKey: widgetKeys.lists() });
    },
  });
}

export function useDeleteWidget() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => widgetsApi.remove(ulid),
    onSuccess: (_data, ulid) => {
      queryClient.removeQueries({ queryKey: widgetKeys.detail(ulid) });
      void queryClient.invalidateQueries({ queryKey: widgetKeys.lists() });
      // The server prunes the widget from every dashboard DRAFT layout
      // (backend/boards), so cached dashboard documents/summaries are
      // stale — and we cannot tell which ones from here.
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.all });
    },
  });
}

/**
 * Tier A preview. `queryHash` MUST be the (debounced) querySpecHash of `spec`
 * — the caller owns the debounce so undo/redo can hit the cache instantly.
 * The scope is what the spec is about: null while nobody chose it.
 */
export function useWidgetPreview(input: {
  kind: WidgetKind;
  scope: WidgetScope | null;
  spec: WidgetSpec;
  queryHash: string;
  /** Values for the parameters, which are not part of the analysis. */
  params: Record<string, string>;
  enabled: boolean;
}) {
  const { kind, scope, spec, queryHash, params, enabled } = input;
  return useQuery({
    queryKey: [...widgetKeys.preview(scopeUlid(scope), queryHash), params],
    queryFn: () =>
      widgetsApi.preview({
        ...scope,
        kind,
        spec,
        ...(Object.keys(params).length > 0 && { params }),
      }),
    enabled: enabled && scope !== null,
    placeholderData: keepPreviousData,
    staleTime: 5 * 60_000,
    gcTime: 30 * 60_000,
  });
}

/**
 * Nullable-safe schema query for the builder (same cache key as the
 * datasources feature, so the rail and the editor share one fetch).
 */
export function useBuilderSchema(dataSourceUlid: string | null) {
  return useQuery({
    queryKey: datasourceKeys.schema(dataSourceUlid ?? ''),
    queryFn: () => datasourcesApi.schema(dataSourceUlid as string),
    enabled: dataSourceUlid !== null,
    staleTime: 5 * 60_000,
  });
}

/** Explicit SQL run (⌘↵ / Run button). Writes the result into the cache. */
export function useRunSql(dataSourceUlid: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: SqlRun) => widgetsApi.runQuery(dataSourceUlid as string, input),
    onSuccess: (result: SqlRunResult, input) => {
      queryClient.setQueryData(
        widgetKeys.sqlRun(dataSourceUlid ?? '', hashString(input.sql)),
        result,
      );
    },
  });
}

/** One part of the SQL, whose answer is only looked at. */
export const useRunPart = (dataSourceUlid: string | null) =>
  useMutation({
    mutationFn: (input: SqlRun) => widgetsApi.runQuery(dataSourceUlid as string, input),
  });

export const useSqlDraft = (dataSourceUlid: string) =>
  useMutation({
    mutationFn: (asked: { ask?: string; sql: string; error?: string }) =>
      widgetsApi.draftSql(dataSourceUlid, asked),
  });

/** Subscribes to the cached result of the last successful run (no fetching). */
export function useSqlRunResult(dataSourceUlid: string | null, lastRunText: string | null) {
  return useQuery({
    queryKey: widgetKeys.sqlRun(
      dataSourceUlid ?? '',
      lastRunText === null ? '' : hashString(lastRunText),
    ),
    // Manual-only: reached exclusively via refetch() (re-run of the SAME text).
    queryFn: () => widgetsApi.runQuery(dataSourceUlid as string, { sql: lastRunText as string }),
    enabled: false,
    staleTime: Infinity,
    gcTime: 60 * 60_000,
  });
}
