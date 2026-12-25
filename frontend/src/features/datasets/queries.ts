/**
 * TanStack Query layer for datasets — query-key factory + hooks.
 *
 * Invalidation map:
 * - create/update → seed detail cache, invalidate list
 * - delete        → drop detail cache, invalidate list
 * - preview       → explicit mutation (never auto-runs); results stay in the
 *                   mutation, not the query cache (throwaway sample rows)
 *
 * The schema hook reuses the datasources feature's key + fetcher so the
 * model builder and the connections screen share one cached introspection.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { datasourcesApi } from '@/features/datasources/api';
import { datasourceKeys } from '@/features/datasources/queries';
import { datasetsApi } from './api';
import type {
  Dataset,
  DatasetCreatePayload,
  DatasetPreviewQuery,
  DatasetProbePayload,
  DatasetUpdatePayload,
} from './types';

export const datasetKeys = {
  all: ['datasets'] as const,
  /** Every list variant — the invalidation target. */
  lists: () => [...datasetKeys.all, 'list'] as const,
  /**
   * One variant: '' = every model, 'none' = uncollected, else a ulid.
   * `governance` is the serialized favorite/verified narrowing ('' = neither).
   */
  list: (collection = '', governance = '') =>
    [...datasetKeys.lists(), collection, governance] as const,
  detail: (ulid: string) => [...datasetKeys.all, 'detail', ulid] as const,
  fieldValues: (ulid: string, field: string, limit?: number) =>
    [...datasetKeys.all, 'field-values', ulid, field, limit ?? null] as const,
};

export function useDatasets(
  collection = '',
  governance: { favorite?: boolean; verified?: boolean } = {},
) {
  const key = [governance.favorite ? 'fav' : '', governance.verified ? 'ver' : '']
    .filter(Boolean)
    .join('+');

  return useQuery({
    queryKey: datasetKeys.list(collection, key),
    queryFn: () => datasetsApi.list(collection, governance),
  });
}

/** The models that something can be built on. A broken one is only in the list of models. */
export function useReadableDatasets() {
  return useQuery({
    queryKey: datasetKeys.list(),
    queryFn: () => datasetsApi.list('', {}),
    select: (datasets) => datasets.filter((dataset) => !dataset.unreadable),
  });
}

export function useDataset(ulid: string | undefined) {
  return useQuery({
    queryKey: datasetKeys.detail(ulid ?? ''),
    queryFn: () => datasetsApi.get(ulid as string),
    enabled: Boolean(ulid),
  });
}

export function useCreateDataset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: DatasetCreatePayload) => datasetsApi.create(payload),
    onSuccess: (dataset: Dataset) => {
      queryClient.setQueryData(datasetKeys.detail(dataset.ulid), dataset);
      void queryClient.invalidateQueries({ queryKey: datasetKeys.lists() });
    },
  });
}

export function useUpdateDataset(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: DatasetUpdatePayload) => datasetsApi.update(ulid, payload),
    onSuccess: (dataset: Dataset) => {
      queryClient.setQueryData(datasetKeys.detail(ulid), dataset);
      void queryClient.invalidateQueries({ queryKey: datasetKeys.lists() });
    },
  });
}

export function useDeleteDataset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => datasetsApi.remove(ulid),
    onSuccess: (_data, ulid) => {
      queryClient.removeQueries({ queryKey: datasetKeys.detail(ulid) });
      void queryClient.invalidateQueries({ queryKey: datasetKeys.lists() });
    },
  });
}

/** Explicit SQL probe (button/⌘↵-driven — never fires on keystrokes). */
export function useDatasetProbe() {
  return useMutation({
    mutationFn: (payload: DatasetProbePayload) => datasetsApi.probe(payload),
  });
}

/** Explicit preview run (button-driven — never fires on keystrokes). */
export function useDatasetPreview(ulid: string | null) {
  return useMutation({
    mutationFn: (query: DatasetPreviewQuery) => datasetsApi.preview(ulid as string, query),
  });
}

/**
 * Distinct values of one dataset field (dashboard filter option source).
 * Server-cached; the 5-minute staleTime keeps filter bars from refetching on
 * every mount.
 */
export function useDatasetFieldValues(ulid: string | null, field: string | null, limit?: number) {
  return useQuery({
    queryKey: datasetKeys.fieldValues(ulid ?? '', field ?? '', limit),
    queryFn: () => datasetsApi.fieldValues(ulid as string, field as string, limit),
    enabled: Boolean(ulid && field),
    staleTime: 5 * 60_000,
  });
}

/**
 * Nullable-safe schema query for the builder (same cache key as the
 * datasources feature, so both screens share one fetch).
 */
export function useModelSchema(dataSourceUlid: string | null) {
  return useQuery({
    queryKey: datasourceKeys.schema(dataSourceUlid ?? ''),
    queryFn: () => datasourcesApi.schema(dataSourceUlid as string),
    enabled: dataSourceUlid !== null,
    staleTime: 5 * 60_000,
  });
}
