/**
 * TanStack Query layer for collections.
 *
 * Invalidation map:
 * - create/update/delete → the collection list (its counts and, for delete,
 *   the membership of every item that pointed at it)
 * - delete               → also every item list, since the deleted folder's
 *   items reappear as uncollected
 * - move                 → the moved item's domain lists + the collection
 *   list (the per-kind counts on the chips changed)
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasetKeys } from '@/features/datasets/queries';
import { widgetKeys } from '@/features/widgets/queries';
import { collectionsApi } from './api';
import type { Collection, CollectionItemKind, CollectionPayload } from './types';

export const collectionKeys = {
  all: ['collections'] as const,
  list: () => [...collectionKeys.all, 'list'] as const,
};

/** Query keys of every list that can be narrowed by a collection. */
const ITEM_LIST_KEYS: Record<CollectionItemKind, readonly unknown[]> = {
  dashboards: dashboardKeys.all,
  widgets: widgetKeys.lists(),
  datasets: datasetKeys.lists(),
};

export function useCollections() {
  return useQuery({
    queryKey: collectionKeys.list(),
    queryFn: () => collectionsApi.list(),
  });
}

export function useCreateCollection() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: CollectionPayload) => collectionsApi.create(payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: collectionKeys.list() });
    },
  });
}

export function useUpdateCollection() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, ...payload }: Partial<CollectionPayload> & { ulid: string }) =>
      collectionsApi.update(ulid, payload),
    onSuccess: () => {
      // A renamed/re-coloured collection is embedded in every item payload.
      void queryClient.invalidateQueries({ queryKey: collectionKeys.list() });
      for (const key of Object.values(ITEM_LIST_KEYS)) {
        void queryClient.invalidateQueries({ queryKey: key });
      }
    },
  });
}

export function useDeleteCollection() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => collectionsApi.remove(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: collectionKeys.list() });
      for (const key of Object.values(ITEM_LIST_KEYS)) {
        void queryClient.invalidateQueries({ queryKey: key });
      }
    },
  });
}

/**
 * Files an item into a collection (or out of one with `null`). One hook per
 * domain: the PATCH goes to the ITEM's endpoint, so the domain decides which
 * caches to drop.
 */
export function useMoveToCollection(kind: CollectionItemKind) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, collectionUlid }: { ulid: string; collectionUlid: string | null }) =>
      collectionsApi.assign(kind, ulid, collectionUlid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ITEM_LIST_KEYS[kind] });
      // The chips show per-kind counts, which just moved.
      void queryClient.invalidateQueries({ queryKey: collectionKeys.list() });
    },
  });
}

export type { Collection };
