// TanStack Query bindings for the dashboards feature. All server data lives
// in the query cache (the editor store never holds it). Widget render keys
// embed the RESOLVED params for that widget, so applying a dashboard filter
// only refetches the widgets whose resolved params actually changed.
import { type Reading, readingKey } from '@/shared/table/reading';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { dashboardsApi, type DashboardUpdatePayload } from './api';
import type {
  Dashboard,
  DashboardShare,
  EmbedTokenPayload,
  PublicLink,
  PublicLinkPayload,
} from './types';

export const dashboardKeys = {
  all: ['dashboards'] as const,
  /** Every list variant — the invalidation target. */
  lists: () => ['dashboards', 'list'] as const,
  /**
   * One variant: search term + collection filter ('' = all, 'none' =
   * uncollected) + the governance narrowing ('' = neither favorites nor
   * verified only).
   */
  list: (search: string, collection = '', governance = '') =>
    ['dashboards', 'list', search, collection, governance] as const,
  /** Server-resolved document (published when it exists — the view page). */
  one: (ulid: string) => ['dashboards', ulid] as const,
  /** Draft document (?mode=draft — the edit page). */
  draft: (ulid: string) => ['dashboards', ulid, 'draft'] as const,
  versions: (ulid: string) => ['dashboards', ulid, 'versions'] as const,
  version: (ulid: string, version: number) => ['dashboards', ulid, 'versions', version] as const,
  share: (ulid: string) => ['dashboards', ulid, 'share'] as const,
  publicLink: (ulid: string) => ['dashboards', ulid, 'public-link'] as const,
  embedTokens: (ulid: string) => ['dashboards', ulid, 'embed-tokens'] as const,
};

export const widgetKeys = {
  library: (search: string) => ['widgets', 'library', search] as const,
  /**
   * `mode` is part of the key: the draft and the published render of the same
   * widget are DIFFERENT documents and must never share a cache entry.
   * It is appended LAST so `['widgets', ulid, 'render']` stays a valid prefix
   * for the assistant's invalidation (features/assistant/invalidation.ts).
   */
  render: (ulid: string, paramsKey: string, dashUlid?: string, mode?: 'draft', reading?: Reading) =>
    [
      'widgets',
      ulid,
      'render',
      paramsKey,
      dashUlid ?? null,
      mode ?? null,
      readingKey(reading),
    ] as const,
};

export function useDashboardList(
  search: string,
  collection = '',
  governance: { favorite?: boolean; verified?: boolean } = {},
) {
  const key = [governance.favorite ? 'fav' : '', governance.verified ? 'ver' : '']
    .filter(Boolean)
    .join('+');

  return useQuery({
    queryKey: dashboardKeys.list(search, collection, key),
    queryFn: () =>
      dashboardsApi.list({
        search: search || undefined,
        collection: collection || undefined,
        favorite: governance.favorite ? '1' : undefined,
        verified: governance.verified ? '1' : undefined,
        perPage: 100,
      }),
    placeholderData: keepPreviousData,
  });
}

export function useDashboard(ulid: string, mode?: 'draft') {
  return useQuery({
    queryKey: mode === 'draft' ? dashboardKeys.draft(ulid) : dashboardKeys.one(ulid),
    queryFn: () => dashboardsApi.get(ulid, mode),
  });
}

export function useCreateDashboard() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: { name: string; description?: string }) => dashboardsApi.create(payload),
    onSuccess: (dashboard) => {
      queryClient.setQueryData<Dashboard>(dashboardKeys.one(dashboard.ulid), dashboard);
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.all });
    },
  });
}

export function useUpdateDashboard(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: DashboardUpdatePayload) => dashboardsApi.update(ulid, payload),
    onSuccess: (dashboard, payload) => {
      if (payload.layout !== undefined || payload.filters !== undefined) {
        void queryClient.invalidateQueries({
          predicate: (query) =>
            query.queryKey[0] === 'widgets' &&
            query.queryKey[2] === 'render' &&
            query.queryKey[4] === ulid,
        });
      }
      // PATCH always edits (and returns) the DRAFT document. The view key is
      // only invalidated — while unpublished it serves the draft too.
      queryClient.setQueryData<Dashboard>(dashboardKeys.draft(ulid), dashboard);
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.one(ulid), exact: true });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.lists() });
    },
  });
}

export function usePublishDashboard(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (notes?: string) => dashboardsApi.publish(ulid, notes),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        predicate: (query) =>
          query.queryKey[0] === 'widgets' &&
          query.queryKey[2] === 'render' &&
          query.queryKey[4] === ulid,
      });
      // New published version: the resolved view doc, the draft's published
      // metadata and the version list all changed.
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.one(ulid), exact: true });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.draft(ulid), exact: true });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.versions(ulid) });
    },
  });
}

export function useDashboardVersions(ulid: string) {
  return useQuery({
    queryKey: dashboardKeys.versions(ulid),
    queryFn: () => dashboardsApi.versions(ulid),
  });
}

/** One immutable version snapshot — cached forever (versions never change). */
export function useDashboardVersion(ulid: string, version: number | null) {
  return useQuery({
    queryKey: dashboardKeys.version(ulid, version ?? 0),
    queryFn: () => dashboardsApi.version(ulid, version as number),
    enabled: version !== null,
    staleTime: Infinity,
  });
}

export function useRollbackVersion(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (version: number) => dashboardsApi.rollback(ulid, version),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        predicate: (query) =>
          query.queryKey[0] === 'widgets' &&
          query.queryKey[2] === 'render' &&
          query.queryKey[4] === ulid,
      });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.one(ulid), exact: true });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.draft(ulid), exact: true });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.versions(ulid) });
    },
  });
}

export function useDashboardShare(ulid: string, enabled: boolean) {
  return useQuery({
    queryKey: dashboardKeys.share(ulid),
    queryFn: () => dashboardsApi.getShare(ulid),
    enabled,
  });
}

export function useUpdateShare(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: { orgShare: boolean; embedOrigins: string[] }) =>
      dashboardsApi.putShare(ulid, payload),
    onSuccess: (share) => {
      queryClient.setQueryData<DashboardShare>(dashboardKeys.share(ulid), share);
    },
  });
}

/**
 * The dashboard's active public link (null = none). Both mutations SEED the
 * cache from their own response instead of invalidating: the endpoint is
 * singular, so the answer they just received is the whole new state — a
 * refetch would only be a slower way to learn the same thing.
 */
export function usePublicLink(ulid: string, enabled: boolean) {
  return useQuery({
    queryKey: dashboardKeys.publicLink(ulid),
    queryFn: () => dashboardsApi.getPublicLink(ulid),
    enabled,
  });
}

/**
 * Creates the link — or, when one already exists, updates its assistant flag:
 * the endpoint is idempotent for the TOKEN, so posting `{ai}` again flips the
 * switch without handing out a different URL.
 */
export function useCreatePublicLink(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: PublicLinkPayload) => dashboardsApi.createPublicLink(ulid, payload),
    onSuccess: (link) => {
      queryClient.setQueryData<PublicLink | null>(dashboardKeys.publicLink(ulid), link);
    },
  });
}

export function useRevokePublicLink(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => dashboardsApi.revokePublicLink(ulid),
    onSuccess: () => {
      queryClient.setQueryData<PublicLink | null>(dashboardKeys.publicLink(ulid), null);
    },
  });
}

export function useEmbedTokens(ulid: string, enabled: boolean) {
  return useQuery({
    queryKey: dashboardKeys.embedTokens(ulid),
    queryFn: () => dashboardsApi.embedTokens(ulid),
    enabled,
  });
}

export function useCreateEmbedToken(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: EmbedTokenPayload) => dashboardsApi.createEmbedToken(ulid, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.embedTokens(ulid) });
    },
  });
}

export function useRevokeEmbedToken(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (jti: string) => dashboardsApi.revokeEmbedToken(jti),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.embedTokens(ulid) });
    },
  });
}

export function useDeleteDashboard() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => dashboardsApi.remove(ulid),
    onSuccess: (_data, ulid) => {
      queryClient.removeQueries({ queryKey: dashboardKeys.one(ulid) });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.all });
    },
  });
}

export function useWidgetLibrary(search: string, enabled: boolean) {
  return useQuery({
    queryKey: widgetKeys.library(search),
    queryFn: () => dashboardsApi.widgets({ search: search || undefined }),
    placeholderData: keepPreviousData,
    enabled,
  });
}

/**
 * Server-side render of one widget. `paramsKey` (stableParamsKey of the
 * resolved params) is part of the key — see lib/params.ts for how this
 * implements per-filter refetch targeting. `mode` must match the document the
 * caller is drawing ('draft' in the editor) — see dashboardsApi.render.
 */
export function useWidgetRender(
  widgetUlid: string,
  params: Record<string, string>,
  paramsKey: string,
  dashUlid?: string,
  mode?: 'draft',
  filters: Record<string, string> = {},
  reading?: Reading,
) {
  return useQuery({
    queryKey: widgetKeys.render(widgetUlid, paramsKey, dashUlid, mode, reading),
    queryFn: () => dashboardsApi.render(widgetUlid, params, dashUlid, mode, filters, reading),
    placeholderData: keepPreviousData,
  });
}
