import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';
import { accessKeys } from './queries';
import type { AccessGroup, GroupPayload } from './types';

const path = '/api/v1/organizations/current/groups';
export const groupKeys = ['access-groups'] as const;

export function useAccessGroups(enabled = true) {
  return useQuery({ queryKey: groupKeys, queryFn: () => api.get<AccessGroup[]>(path), enabled });
}

export function useSaveGroup() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, payload }: { ulid?: string; payload: GroupPayload }) =>
      ulid
        ? api.put<AccessGroup>(`${path}/${ulid}`, payload)
        : api.post<AccessGroup>(path, payload),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: groupKeys });
      void client.invalidateQueries({ queryKey: accessKeys.all });
    },
  });
}

/** For whoever takes care of a group: they only choose who is in it. */
export function useSaveGroupMembers() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, userIds }: { ulid: string; userIds: string[] }) =>
      api.put<AccessGroup>(`${path}/${ulid}/members`, { userIds }),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: groupKeys });
      void client.invalidateQueries({ queryKey: accessKeys.all });
    },
  });
}

export function useDeleteGroup() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => api.delete(`${path}/${ulid}`),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: groupKeys });
      void client.invalidateQueries({ queryKey: accessKeys.all });
    },
  });
}
