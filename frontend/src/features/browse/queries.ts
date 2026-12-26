/**
 * TanStack Query layer for "Explorar dados".
 *
 * Two deliberate choices:
 *  - the PROFILE is its own query, fired after the preview, so a slow or
 *    unprofilable table never delays the rows the user came to see;
 *  - a cold connection's sync invalidates the whole browse namespace, because
 *    one introspection changes the connection list AND the table list at once.
 */
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { browseApi, type TableAddress } from './api';
import { BROWSE_MIN_SEARCH, type ModelLabels, type XrayLabels } from './types';

interface TableFilters {
  datasource?: string;
  q?: string;
  library?: boolean;
  page?: number;
  perPage?: number;
}

export const browseKeys = {
  all: ['browse'] as const,
  dataSources: () => [...browseKeys.all, 'datasources'] as const,
  tables: (filters: TableFilters) =>
    [
      ...browseKeys.all,
      'tables',
      filters.datasource ?? '',
      filters.q ?? '',
      filters.page ?? 1,
      filters.library ?? false,
      filters.perPage ?? null,
    ] as const,
  preview: (address: TableAddress) =>
    [...browseKeys.all, 'preview', address.datasource, address.table] as const,
  dictionary: (address: TableAddress) =>
    [...browseKeys.all, 'dictionary', address.datasource, address.table] as const,
  profile: (address: TableAddress) =>
    [...browseKeys.all, 'profile', address.datasource, address.table] as const,
  xrayRun: (dashboard: string) => [...browseKeys.all, 'xray', dashboard] as const,
};

export function useBrowseDataSources() {
  return useQuery({
    queryKey: browseKeys.dataSources(),
    queryFn: () => browseApi.dataSources(),
    staleTime: 30_000,
  });
}

export function useBrowseTables(filters: TableFilters) {
  const q = (filters.q ?? '').trim();
  const term = q.length >= BROWSE_MIN_SEARCH ? q : undefined;

  return useQuery({
    queryKey: browseKeys.tables({ ...filters, q: term }),
    queryFn: () => browseApi.tables({ ...filters, q: term }),
    // The list stays on screen while the next page/term loads.
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}

export const useTableDictionary = (address: TableAddress) =>
  useQuery({
    queryKey: browseKeys.dictionary(address),
    queryFn: () => browseApi.dictionary(address),
    enabled: address.datasource !== '' && address.table !== '',
  });

export function useTablePreview(address: TableAddress | null) {
  return useQuery({
    queryKey: browseKeys.preview(address ?? { datasource: '', table: '' }),
    queryFn: () => browseApi.preview(address as TableAddress),
    enabled: address !== null,
  });
}

export function useTableProfile(address: TableAddress | null, enabled = true) {
  return useQuery({
    queryKey: browseKeys.profile(address ?? { datasource: '', table: '' }),
    queryFn: () => browseApi.profile(address as TableAddress),
    enabled: address !== null && enabled,
    // The server already caches the probe; this only avoids a refetch on a
    // tab switch inside the same visit.
    staleTime: 60_000,
    retry: false,
  });
}

export function useSyncDataSource() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (ulid: string) => browseApi.sync(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: browseKeys.all });
    },
  });
}

export function useCreateModelFromTable() {
  return useMutation({
    mutationFn: (payload: TableAddress & { name?: string; labels?: ModelLabels }) =>
      browseApi.createModel(payload),
  });
}

export function useGenerateXray() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (
      payload: (TableAddress | { dataset: string }) & {
        name?: string;
        modelName?: string;
        labels?: XrayLabels;
      },
    ) => browseApi.xray(payload),
    onSuccess: () => {
      // A run mints a model, widgets and a dashboard: every list moves.
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] });
      void queryClient.invalidateQueries({ queryKey: ['widgets'] });
      void queryClient.invalidateQueries({ queryKey: ['datasets'] });
      void queryClient.invalidateQueries({ queryKey: ['onboarding'] });
    },
  });
}

/** Provenance for the editor banner. `null` data = a hand-built dashboard. */
export function useXrayRun(dashboardUlid: string | undefined) {
  return useQuery({
    queryKey: browseKeys.xrayRun(dashboardUlid ?? ''),
    queryFn: () => browseApi.xrayRun(dashboardUlid as string),
    enabled: Boolean(dashboardUlid),
    staleTime: 60_000,
    retry: false,
  });
}

export function useDiscardXray() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (dashboardUlid: string) => browseApi.discard(dashboardUlid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['dashboards'] });
      void queryClient.invalidateQueries({ queryKey: ['widgets'] });
      void queryClient.invalidateQueries({ queryKey: ['datasets'] });
      void queryClient.invalidateQueries({ queryKey: browseKeys.all });
    },
  });
}
