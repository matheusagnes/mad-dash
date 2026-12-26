/**
 * TanStack Query layer for collections.
 *
 * Invalidation map:
 * - create/update/delete → the collection list (its counts and, for delete,
 *   the membership of every item that pointed at it)
 * - delete               → also every item list, since what was in the folder
 *   is in the one around it now
 * - move/trash of many   → all of them: they may be of any kind
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasetKeys } from '@/features/datasets/queries';
import { widgetKeys } from '@/features/widgets/queries';
import { governanceKeys } from '@/features/governance/queries';
import { collectionsApi } from './api';
import type { Collection, CollectionItemKind, CollectionPayload, FiledItem } from './types';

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

/** Everything that shows what is filed where, after several things moved or were deleted. */
function useRefiled() {
  const queryClient = useQueryClient();
  return () => {
    for (const queryKey of [
      collectionKeys.all,
      governanceKeys.all,
      ...Object.values(ITEM_LIST_KEYS),
    ])
      void queryClient.invalidateQueries({ queryKey });
  };
}

export function useMoveItems() {
  return useMutation({
    mutationFn: ({
      items,
      to,
      confirmed,
    }: {
      items: FiledItem[];
      to: string | null;
      confirmed: boolean;
    }) => collectionsApi.move(items, to, confirmed),
    onSuccess: useRefiled(),
  });
}

export function useTrashItems() {
  return useMutation({
    mutationFn: (items: FiledItem[]) => collectionsApi.trash(items),
    onSuccess: useRefiled(),
  });
}

export function useMyCollection() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => collectionsApi.mine(),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: collectionKeys.list() }),
  });
}

export function useUnused(days: number) {
  return useQuery({
    queryKey: [...collectionKeys.all, 'unused', days],
    queryFn: () => collectionsApi.unused(days),
  });
}

export type { Collection };
