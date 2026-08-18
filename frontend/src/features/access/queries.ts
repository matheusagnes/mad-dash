/**
 * TanStack Query layer for granular permissions.
 *
 * Invalidation map: saving the access state changes what the caller — and
 * every other member — may SEE, so the subject's own list is refreshed
 * (the lock badge moved) alongside the access cache. The lists of things
 * downstream of the subject are left alone: the person editing is an admin,
 * and admins always see everything, so nothing in their view changed.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { collectionKeys } from '@/features/collections/queries';
import { datasourceKeys } from '@/features/datasources/queries';
import { accessApi } from './api';
import type { AccessPayload, AccessState, AccessSubject } from './types';

export const accessKeys = {
  all: ['access'] as const,
  detail: (subject: AccessSubject, ulid: string) => [...accessKeys.all, subject, ulid] as const,
};

/** Query keys of the list each subject appears in (its lock badge lives there). */
const SUBJECT_LIST_KEYS: Record<AccessSubject, readonly unknown[]> = {
  datasources: datasourceKeys.all,
  collections: collectionKeys.list(),
};

export function useAccess(subject: AccessSubject, ulid: string, enabled = true) {
  return useQuery({
    queryKey: accessKeys.detail(subject, ulid),
    queryFn: () => accessApi.get(subject, ulid),
    enabled: enabled && ulid !== '',
  });
}

export function useUpdateAccess(subject: AccessSubject, ulid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (payload: AccessPayload) => accessApi.update(subject, ulid, payload),
    onSuccess: (state: AccessState) => {
      queryClient.setQueryData(accessKeys.detail(subject, ulid), state);
      void queryClient.invalidateQueries({ queryKey: SUBJECT_LIST_KEYS[subject] });
    },
  });
}
