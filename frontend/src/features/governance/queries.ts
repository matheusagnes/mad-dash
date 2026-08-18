/**
 * TanStack Query layer for favorites, pins, recents and verification.
 *
 * INVALIDATION SHAPE — starring or pinning changes a flag embedded in every
 * list payload, so a write drops the governance sections AND the four domain
 * lists. That is one refetch of things already on screen, and it is what keeps
 * the star on a card, the star in the palette and the "Favoritos" section from
 * ever disagreeing.
 *
 * The star itself is OPTIMISTIC in the component (FavoriteStar keeps the
 * pending state locally and reverts on error), so none of these round trips is
 * ever in front of the user: they see the star fill instantly and can navigate
 * away mid-request.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { collectionKeys } from '@/features/collections/queries';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasetKeys } from '@/features/datasets/queries';
import { widgetKeys } from '@/features/widgets/queries';
import { governanceApi } from './api';
import type { GovernanceSubject } from './types';

export const governanceKeys = {
  all: ['governance'] as const,
  home: (collection = '') => ['governance', 'home', collection] as const,
  favorites: (type = '') => ['governance', 'favorites', type] as const,
  recents: () => ['governance', 'recents'] as const,
  pins: (collection = '') => ['governance', 'pins', collection] as const,
  verification: (type: GovernanceSubject, ulid: string) =>
    ['governance', 'verification', type, ulid] as const,
};

/** Every list whose payload embeds a governance flag. */
function itemListKeys(): readonly unknown[][] {
  return [
    [...dashboardKeys.all],
    [...widgetKeys.lists()],
    [...datasetKeys.lists()],
    [...collectionKeys.list()],
  ];
}

function useGovernanceInvalidation() {
  const queryClient = useQueryClient();

  return () => {
    void queryClient.invalidateQueries({ queryKey: governanceKeys.all });
    for (const key of itemListKeys()) void queryClient.invalidateQueries({ queryKey: key });
  };
}

/** The three sections above a list page, in one request. */
export function useGovernanceHome(collection = '') {
  return useQuery({
    queryKey: governanceKeys.home(collection),
    queryFn: () => governanceApi.home(collection || undefined),
    staleTime: 30_000,
  });
}

/** Favorites + recents for the command palette — one small read on open. */
export function usePaletteGovernance(enabled: boolean) {
  return useQuery({
    queryKey: governanceKeys.home(''),
    queryFn: () => governanceApi.home(),
    enabled,
    staleTime: 30_000,
  });
}

export function useSetFavorite() {
  const invalidate = useGovernanceInvalidation();

  return useMutation({
    mutationFn: ({
      type,
      ulid,
      favorite,
    }: {
      type: GovernanceSubject;
      ulid: string;
      favorite: boolean;
    }) => (favorite ? governanceApi.star(type, ulid) : governanceApi.unstar(type, ulid)),
    // Both outcomes reconcile against the server: the optimistic star already
    // told the user what happened, this only fixes the caches.
    onSettled: invalidate,
  });
}

export function useSetPinned() {
  const invalidate = useGovernanceInvalidation();

  return useMutation({
    mutationFn: ({
      type,
      ulid,
      pinned,
      collectionUlid,
    }: {
      type: GovernanceSubject;
      ulid: string;
      pinned: boolean;
      collectionUlid?: string | null;
    }) =>
      pinned ? governanceApi.pin(type, ulid, collectionUlid) : governanceApi.unpin(type, ulid),
    onSettled: invalidate,
  });
}

export function useReorderPins() {
  const invalidate = useGovernanceInvalidation();

  return useMutation({
    mutationFn: ({
      items,
      collectionUlid,
    }: {
      items: { type: GovernanceSubject; ulid: string }[];
      collectionUlid?: string | null;
    }) => governanceApi.reorderPins(items, collectionUlid),
    onSettled: invalidate,
  });
}

/** The badge's audit trail. Fetched only when somebody opens the popover. */
export function useVerificationDetail(type: GovernanceSubject, ulid: string, enabled: boolean) {
  return useQuery({
    queryKey: governanceKeys.verification(type, ulid),
    queryFn: () => governanceApi.verification(type, ulid),
    enabled,
  });
}

export function useSetVerified() {
  const invalidate = useGovernanceInvalidation();
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      type,
      ulid,
      verified,
      note,
    }: {
      type: GovernanceSubject;
      ulid: string;
      verified: boolean;
      note?: string | null;
    }) => (verified ? governanceApi.verify(type, ulid, note) : governanceApi.unverify(type, ulid)),
    onSuccess: (_data, variables) => {
      // The detail page of the object carries the badge too.
      void queryClient.invalidateQueries({
        queryKey: governanceKeys.verification(variables.type, variables.ulid),
      });
    },
    onSettled: invalidate,
  });
}
