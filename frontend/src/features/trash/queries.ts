/**
 * TanStack Query layer for the trash.
 *
 * The filters are part of the query KEY, so switching between types is one
 * request per type and instant on the way back — the same shape every other
 * filtered list in the studio uses.
 *
 * Both mutations invalidate EVERY list variant (a restore or a purge changes
 * the total of the "all types" view as well as of its own type) and, because
 * the object rejoins the product, the caches of the domain it belongs to. That
 * last part is what makes a restored dashboard appear in /dashboards without a
 * reload.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { collectionKeys } from '@/features/collections/queries';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasetKeys } from '@/features/datasets/queries';
import { datasourceKeys } from '@/features/datasources/queries';
import { glossaryKeys } from '@/features/glossary/api';
import { goalKeys } from '@/features/goals/api';
import { channelKeys } from '@/features/notifications/queries';
import { snippetKeys } from '@/features/snippets/queries';
import { timelineKeys } from '@/features/timelines/queries';
import { letterheadKeys } from '@/features/widgets/letterheads';
import { regionKeys } from '@/features/widgets/regions';
import { widgetKeys } from '@/features/widgets/queries';
import { trashApi } from './api';
import type { TrashFilters, TrashType } from './types';

export const trashKeys = {
  all: ['trash'] as const,
  lists: () => [...trashKeys.all, 'list'] as const,
  list: (filters: TrashFilters = {}) =>
    [...trashKeys.lists(), filters.type ?? null, filters.search ?? '', filters.page ?? 1] as const,
};

/** Which domain cache a restored object rejoins. */
const DOMAIN_KEYS: Record<TrashType, () => readonly unknown[]> = {
  dashboard: () => dashboardKeys.all,
  widget: () => widgetKeys.all,
  dataset: () => datasetKeys.all,
  datasource: () => datasourceKeys.all,
  collection: () => collectionKeys.all,
  snippet: () => snippetKeys.all,
  term: () => glossaryKeys,
  goal: () => goalKeys.all,
  letterhead: () => letterheadKeys,
  region: () => regionKeys,
  // An alert and a subscription are edited inside their dashboard/widget, so
  // the screens that show them are refreshed through those domains.
  alert: () => widgetKeys.all,
  subscription: () => dashboardKeys.all,
  // A restored channel rejoins the settings list — and every picker that
  // offers it to a subscription or an alert.
  channel: () => channelKeys.all,
  // A restored timeline (or a single event) changes what every time chart
  // draws, so the timelines domain — which invalidates the widget renders
  // too — is the cache to rejoin.
  timeline: () => timelineKeys.all,
  event: () => timelineKeys.all,
};

export function useTrash(filters: TrashFilters = {}) {
  return useQuery({
    queryKey: trashKeys.list(filters),
    queryFn: () => trashApi.list(filters),
  });
}

export function useRestoreFromTrash() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ type, ulid }: { type: TrashType; ulid: string }) => trashApi.restore(type, ulid),
    onSuccess: (_result, variables) => {
      void queryClient.invalidateQueries({ queryKey: trashKeys.lists() });
      void queryClient.invalidateQueries({ queryKey: DOMAIN_KEYS[variables.type]() });
    },
  });
}

export function usePurgeFromTrash() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ type, ulid }: { type: TrashType; ulid: string }) => trashApi.destroy(type, ulid),
    onSuccess: (_result, variables) => {
      void queryClient.invalidateQueries({ queryKey: trashKeys.lists() });
      // Destroying a connection cascades to its models and widgets, so the
      // whole neighbourhood is refetched rather than just its own domain.
      void queryClient.invalidateQueries({ queryKey: DOMAIN_KEYS[variables.type]() });
      if (variables.type === 'datasource') {
        void queryClient.invalidateQueries({ queryKey: widgetKeys.all });
        void queryClient.invalidateQueries({ queryKey: datasetKeys.all });
      }
    },
  });
}
