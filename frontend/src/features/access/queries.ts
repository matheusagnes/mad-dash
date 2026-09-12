/** Access edits refresh resource capabilities, including the acting manager’s own grants. */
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
      void queryClient.invalidateQueries({
        predicate: (query) =>
          ['widgets', 'datasets', 'dashboards', 'governance'].includes(String(query.queryKey[0])),
      });
    },
  });
}
