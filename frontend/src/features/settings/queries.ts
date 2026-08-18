/**
 * TanStack Query layer for organization settings.
 *
 * The zone catalog is ~400 entries that never change inside a session, so it
 * is fetched once and kept fresh forever (Infinity). The organization itself
 * is written straight into the cache on a successful PATCH — the endpoint
 * returns the updated record, so there is nothing to refetch.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { downloadBlob } from '@/lib/download';
import { cacheApi, semanticCodeApi, settingsApi } from './api';
import type {
  CachePolicyPayload,
  CachePolicyState,
  CurrentOrganization,
  OrganizationPayload,
} from './types';

export const settingsKeys = {
  all: ['settings'] as const,
  organization: () => [...settingsKeys.all, 'organization'] as const,
  timezones: () => [...settingsKeys.all, 'timezones'] as const,
};

export const cacheKeys = {
  all: ['cache'] as const,
  organization: () => [...cacheKeys.all, 'organization'] as const,
  dataSource: (ulid: string) => [...cacheKeys.all, 'datasource', ulid] as const,
  dashboard: (ulid: string) => [...cacheKeys.all, 'dashboard', ulid] as const,
};

export function useCurrentOrganization() {
  return useQuery({
    queryKey: settingsKeys.organization(),
    queryFn: () => settingsApi.organization(),
    staleTime: 5 * 60_000,
  });
}

/** Fetched only when the picker is actually usable (admins). */
export function useTimezones(enabled = true) {
  return useQuery({
    queryKey: settingsKeys.timezones(),
    queryFn: () => settingsApi.timezones(),
    staleTime: Infinity,
    enabled,
  });
}

export function useUpdateOrganization() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: OrganizationPayload) => settingsApi.updateOrganization(payload),
    onSuccess: (organization: CurrentOrganization) => {
      queryClient.setQueryData(settingsKeys.organization(), organization);
    },
  });
}

/*
 * Cache policies.
 *
 * Every PUT returns the level's new {policy, effective} pair, so the response
 * is written straight into the cache instead of triggering a refetch. The
 * ORGANIZATION entry is additionally invalidated after a data source or
 * dashboard write — not because it changed, but because a screen showing both
 * would otherwise keep rendering a stale inherited-from badge.
 */
export function useOrganizationCachePolicy(enabled = true) {
  return useQuery({
    queryKey: cacheKeys.organization(),
    queryFn: () => cacheApi.organization(),
    staleTime: 5 * 60_000,
    enabled,
  });
}

export function useUpdateOrganizationCachePolicy() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: CachePolicyPayload) => cacheApi.updateOrganization(payload),
    onSuccess: (state: CachePolicyState) => {
      queryClient.setQueryData(cacheKeys.organization(), state);
      // Every other level inherits from this one.
      void queryClient.invalidateQueries({ queryKey: cacheKeys.all });
    },
  });
}

export function useDataSourceCachePolicy(ulid: string, enabled = true) {
  return useQuery({
    queryKey: cacheKeys.dataSource(ulid),
    queryFn: () => cacheApi.dataSource(ulid),
    staleTime: 5 * 60_000,
    enabled: enabled && ulid !== '',
  });
}

export function useUpdateDataSourceCachePolicy(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: CachePolicyPayload) => cacheApi.updateDataSource(ulid, payload),
    onSuccess: (state: CachePolicyState) => {
      queryClient.setQueryData(cacheKeys.dataSource(ulid), state);
    },
  });
}

export function useDashboardCachePolicy(ulid: string, enabled = true) {
  return useQuery({
    queryKey: cacheKeys.dashboard(ulid),
    queryFn: () => cacheApi.dashboard(ulid),
    staleTime: 5 * 60_000,
    enabled: enabled && ulid !== '',
  });
}

export function useUpdateDashboardCachePolicy(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: CachePolicyPayload) => cacheApi.updateDashboard(ulid, payload),
    onSuccess: (state: CachePolicyState) => {
      queryClient.setQueryData(cacheKeys.dashboard(ulid), state);
    },
  });
}

export function useWarmDashboard(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => cacheApi.warmDashboard(ulid),
    // The warm run stamps `warmedAt`, which this screen displays.
    onSuccess: () => queryClient.invalidateQueries({ queryKey: cacheKeys.dashboard(ulid) }),
  });
}

/*
 * Models as code.
 *
 * The plan is a MUTATION, not a query: it is triggered by picking a file and
 * it is never re-fetched on its own — refetching a dry run against a file the
 * browser still holds, at a moment nobody asked, would only ever surprise
 * someone mid-review. Applying invalidates the model list, which is the one
 * thing on screen that the import actually changed.
 */
export function useDownloadModelArchive() {
  return useMutation({
    mutationFn: async (slug: string) => {
      const blob = await semanticCodeApi.archive();
      downloadBlob(blob, `mad-dash-models-${slug}.zip`);
    },
  });
}

export function usePlanModelImport() {
  return useMutation({
    mutationFn: ({ file, prune }: { file: File; prune: boolean }) =>
      semanticCodeApi.plan(file, prune),
  });
}

export function useApplyModelImport() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ file, prune }: { file: File; prune: boolean }) =>
      semanticCodeApi.apply(file, prune),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['datasets'] });
      void queryClient.invalidateQueries({ queryKey: ['collections'] });
    },
  });
}
