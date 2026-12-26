// TanStack Query bindings for the dashboards feature. All server data lives
// in the query cache (the editor store never holds it). Widget render keys
// embed the RESOLVED params for that widget, so applying a dashboard filter
// only refetches the widgets whose resolved params actually changed.
import { type Reading, readingKey } from '@/shared/table/reading';
import {
  keepPreviousData,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useMemo } from 'react';
import { citedIn } from './lib/figures';
import { isWidgetItem, normalizeDoc } from './lib/layout';
import { type CopyPayload, dashboardsApi, type DashboardUpdatePayload } from './api';
import type {
  Dashboard,
  DashboardShare,
  EmbedTokenPayload,
  LayoutSource,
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
  publicLinks: (ulid: string) => ['dashboards', ulid, 'public-links'] as const,
  embedTokens: (ulid: string) => ['dashboards', ulid, 'embed-tokens'] as const,
};

export const widgetKeys = {
  library: (search: string) => ['widgets', 'library', search] as const,
  named: (ulids: string) => ['widgets', 'named', ulids] as const,
  own: (dashboard: string, search: string) => ['widgets', 'library', search, dashboard] as const,
  /**
   * `mode` is part of the key: the draft and the published render of the same
   * widget are DIFFERENT documents and must never share a cache entry.
   * It is appended LAST so `['widgets', ulid, 'render']` stays a valid prefix
   * for the assistant's invalidation (features/assistant/invalidation.ts).
   */
  renders: (ulid: string) => ['widgets', ulid, 'render'] as const,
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
  form?: 'dashboard' | 'document',
  enabled = true,
) {
  const key = [governance.favorite ? 'fav' : '', governance.verified ? 'ver' : '', form ?? '']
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
        form,
        perPage: 100,
      }),
    placeholderData: keepPreviousData,
    enabled,
  });
}

export function useDashboard(ulid: string, mode?: 'draft') {
  return useQuery({
    queryKey: mode === 'draft' ? dashboardKeys.draft(ulid) : dashboardKeys.one(ulid),
    queryFn: () => dashboardsApi.get(ulid, mode),
    enabled: ulid !== '',
  });
}

/**
 * The numbers in the texts, for the filters as they are. The key is like the one of a card, so
 * whatever draws the cards again brings these again too.
 */
export function useFigures(
  ulid: string,
  layout: LayoutSource | undefined,
  mode: 'draft' | undefined,
  asked: Record<string, string>,
) {
  const { items, figures = [] } = normalizeDoc(layout);
  const cited = items.map((item) => (isWidgetItem(item) ? '' : citedIn(item))).join('');
  const query = useQuery({
    queryKey: ['widgets', 'figures', 'render', { asked, figures, cited }, ulid, mode ?? null],
    queryFn: () => dashboardsApi.figures(ulid, mode, asked),
    enabled: figures.length > 0,
    placeholderData: keepPreviousData,
  });
  // Without them the texts say that there is no number, and the cards are still right.
  return figures.length === 0 || query.isError ? {} : query.data?.figures;
}

/** The numbers of a question that a text of the draft could tell. */
export function useNumbersOf(widget: string, dash: string, asked: Record<string, string>) {
  return useQuery({
    queryKey: ['widgets', widget, 'numbers', asked, dash],
    queryFn: () => dashboardsApi.numbersOf(widget, dash, asked),
    enabled: widget !== '',
  });
}

export function useCreateDashboard() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: Parameters<typeof dashboardsApi.create>[0]) =>
      dashboardsApi.create(payload),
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

/** The link to the whole dashboard and the ones to its cards. */
export function usePublicLinks(ulid: string) {
  return useQuery({
    queryKey: dashboardKeys.publicLinks(ulid),
    queryFn: () => dashboardsApi.publicLinks(ulid),
  });
}

/** There is one link for each card, and for each customer where they have their own databases. */
export interface LinkOf {
  widget: string | null;
  /** Its ulid, or empty for nobody in particular. */
  customer: string;
}

export const isLinkOf = (link: PublicLink, of: LinkOf): boolean =>
  link.widget === of.widget && (link.customer?.ulid ?? '') === of.customer;

/** What the server answers is all that changed, so it goes to the list without asking again. */
function usePutLink(ulid: string) {
  const queryClient = useQueryClient();
  return (of: LinkOf, link: PublicLink | null) =>
    queryClient.setQueryData<PublicLink[]>(dashboardKeys.publicLinks(ulid), (links = []) => [
      ...links.filter((one) => !isLinkOf(one, of)),
      ...(link === null ? [] : [link]),
    ]);
}

/** Makes the link, or changes the one there is without another address. */
export function useSavePublicLink(ulid: string) {
  const put = usePutLink(ulid);
  return useMutation({
    mutationFn: (payload: PublicLinkPayload) => dashboardsApi.createPublicLink(ulid, payload),
    onSuccess: (link) =>
      void put({ widget: link.widget, customer: link.customer?.ulid ?? '' }, link),
  });
}

export function useRevokePublicLink(ulid: string) {
  const put = usePutLink(ulid);
  return useMutation({
    mutationFn: ({ widget, customer }: LinkOf) =>
      dashboardsApi.revokePublicLink(ulid, widget, customer || undefined),
    onSuccess: (_, of) => void put(of, null),
  });
}

/** The cards of the published version, which are the ones that can be shown outside. */
export function usePublishedCards(ulid: string, version: number | null) {
  const { data } = useDashboardVersion(ulid, version);
  return useMemo(() => {
    if (!data) return [];
    const names = new Map(data.widgets.map((widget) => [widget.ulid, widget.name]));
    const placed = normalizeDoc(data.layout).items.filter(isWidgetItem);
    return [...new Set(placed.map((item) => item.widget))].map((widget) => ({
      ulid: widget,
      name: names.get(widget) || widget,
    }));
  }, [data]);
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

export function useDuplicateDashboard(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (how: CopyPayload) => dashboardsApi.duplicate(ulid, how),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.lists() });
      void queryClient.invalidateQueries({ queryKey: ['collections'] });
    },
  });
}

/** How many cards come at once. */
const PAGE = 100;

/** The cards of a dashboard, which may be far from the first page of the library. */
export function useWidgetsOf(widgets: string[], enabled: boolean) {
  const ulids = [...new Set(widgets)].sort();
  return useQuery({
    queryKey: widgetKeys.named(ulids.join()),
    queryFn: async () => {
      const pages = [];
      for (let at = 0; at < ulids.length; at += PAGE)
        pages.push(dashboardsApi.widgets({ ulids: ulids.slice(at, at + PAGE).join() }));
      return (await Promise.all(pages)).flat();
    },
    placeholderData: keepPreviousData,
    enabled: enabled && ulids.length > 0,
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

/** The widgets that are only for one dashboard, which may have left its layout. */
export function useOwnWidgets(dashboard: string, search: string, enabled: boolean) {
  return useQuery({
    queryKey: widgetKeys.own(dashboard, search),
    queryFn: () => dashboardsApi.widgets({ search: search || undefined, dashboard }),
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
export const widgetRender = (
  widgetUlid: string,
  params: Record<string, string>,
  paramsKey: string,
  dashUlid?: string,
  mode?: 'draft',
  filters: Record<string, string> = {},
  reading?: Reading,
) =>
  queryOptions({
    queryKey: widgetKeys.render(widgetUlid, paramsKey, dashUlid, mode, reading),
    queryFn: () => dashboardsApi.render(widgetUlid, params, dashUlid, mode, filters, reading),
    placeholderData: keepPreviousData,
  });

export const useWidgetRender = (...asked: Parameters<typeof widgetRender>) =>
  useQuery(widgetRender(...asked));
