/**
 * TanStack Query layer for datasources — query-key factory + hooks.
 *
 * Invalidation map:
 * - create/update  → seed detail cache, invalidate list
 * - delete         → drop detail + schema caches, invalidate list
 * - test           → invalidate detail + list (the backend persists
 *                    status/serverVersion/lastCheckedAt as a side effect)
 * - schema refresh → mutation with ?refresh=1 writing straight into the
 *                    schema query cache
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { datasourcesApi } from './api';
import type {
  CustomerDatabasesPayload,
  DataSource,
  DataSourcePayload,
  SchemaResult,
} from './types';

export const datasourceKeys = {
  all: ['datasources'] as const,
  list: () => [...datasourceKeys.all, 'list'] as const,
  detail: (ulid: string) => [...datasourceKeys.all, 'detail', ulid] as const,
  databases: (ulid: string) => [...datasourceKeys.all, 'databases', ulid] as const,
  schema: (ulid: string) => [...datasourceKeys.all, 'schema', ulid] as const,
};

export function useDatasources(enabled = true) {
  return useQuery({
    enabled,
    queryKey: datasourceKeys.list(),
    queryFn: () => datasourcesApi.list(),
  });
}

/** The connections that the person may write such a question for. */
export const askable = (sources: DataSource[] | undefined, how: 'builder' | 'sql'): DataSource[] =>
  (sources ?? []).filter(({ permissions }) =>
    how === 'sql' ? !permissions?.queries : permissions?.queries !== 'none',
  );

export function useDatasource(ulid: string | undefined) {
  return useQuery({
    queryKey: datasourceKeys.detail(ulid ?? ''),
    queryFn: () => datasourcesApi.get(ulid as string),
    enabled: Boolean(ulid),
  });
}

/** For administrators, who are the ones that may choose it. */
export function useIdentityHosts(enabled: boolean) {
  return useQuery({
    queryKey: [...datasourceKeys.all, 'identity'],
    queryFn: () => datasourcesApi.identity(),
    staleTime: Infinity,
    enabled,
  });
}

export function useCreateDatasource() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: DataSourcePayload) => datasourcesApi.create(payload),
    onSuccess: (dataSource: DataSource) => {
      queryClient.setQueryData(datasourceKeys.detail(dataSource.ulid), dataSource);
      void queryClient.invalidateQueries({ queryKey: datasourceKeys.list() });
    },
  });
}

export function useUpdateDatasource(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: Partial<DataSourcePayload>) => datasourcesApi.update(ulid, payload),
    onSuccess: (dataSource: DataSource) => {
      queryClient.setQueryData(datasourceKeys.detail(ulid), dataSource);
      void queryClient.invalidateQueries({ queryKey: datasourceKeys.list() });
    },
  });
}

export function useDeleteDatasource() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => datasourcesApi.remove(ulid),
    onSuccess: (_data, ulid) => {
      queryClient.removeQueries({ queryKey: datasourceKeys.detail(ulid) });
      queryClient.removeQueries({ queryKey: datasourceKeys.schema(ulid) });
      void queryClient.invalidateQueries({ queryKey: datasourceKeys.list() });
    },
  });
}

export function useTestConnection(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => datasourcesApi.test(ulid),
    onSettled: () => {
      // Test persists status/version/lastCheckedAt server-side, win or lose.
      void queryClient.invalidateQueries({ queryKey: datasourceKeys.detail(ulid) });
      void queryClient.invalidateQueries({ queryKey: datasourceKeys.list() });
    },
  });
}

/** The test of what was typed and is not stored, so nothing changes with it. */
export function useTryConnection() {
  return useMutation({ mutationFn: datasourcesApi.try });
}

export function useCustomerDatabases(ulid: string) {
  return useQuery({
    queryKey: datasourceKeys.databases(ulid),
    queryFn: () => datasourcesApi.databases(ulid),
  });
}

export function useSaveCustomerDatabases(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: CustomerDatabasesPayload) => datasourcesApi.saveDatabases(ulid, payload),
    onSuccess: (saved) => {
      queryClient.setQueryData(datasourceKeys.databases(ulid), saved);
      // Every number that came from it may be another one.
      void queryClient.invalidateQueries({
        predicate: ({ queryKey }) => queryKey !== datasourceKeys.databases(ulid),
      });
    },
  });
}

export function useDatasourceSchema(ulid: string) {
  return useQuery({
    queryKey: datasourceKeys.schema(ulid),
    queryFn: () => datasourcesApi.schema(ulid),
    // Server already caches introspection; keep the client copy calm too.
    staleTime: 5 * 60_000,
  });
}

/** Force re-introspection (?refresh=1) and swap it into the schema cache. */
export function useRefreshSchema(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => datasourcesApi.schema(ulid, true),
    onSuccess: (result: SchemaResult) => {
      queryClient.setQueryData(datasourceKeys.schema(ulid), result);
    },
  });
}

export function usePlanReplacement(ulid: string) {
  return useMutation({ mutationFn: (to: string) => datasourcesApi.planReplacement(ulid, to) });
}

export function useReplaceConnection(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: { to: string; review: string; allowBroken: boolean }) =>
      datasourcesApi.replace(ulid, payload),
    // Models, cards and published dashboards read another database now.
    onSuccess: () => queryClient.invalidateQueries(),
  });
}
