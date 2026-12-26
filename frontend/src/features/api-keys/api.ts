import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

export const KEY_ROLES = ['viewer', 'editor', 'admin'] as const;
export type KeyRole = (typeof KEY_ROLES)[number];

export interface ApiKey {
  id: number;
  /** The id of its account, which is how a group names it. */
  account: string;
  name: string;
  role: KeyRole;
  prefix: string;
  lastUsedAt: string | null;
  expiresAt: string | null;
  createdAt: string;
  createdBy: string | null;
}

const path = '/api/v1/organizations/current/api-keys';
const apiKeysKey = ['api-keys'] as const;

export function useApiKeys(enabled = true) {
  return useQuery({ queryKey: apiKeysKey, queryFn: () => api.get<ApiKey[]>(path), enabled });
}

/** The answer is the only one with the secret, so it stays out of the cache. */
export function useCreateApiKey() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: { name: string; role: KeyRole; ttlDays: number | null }) =>
      api.post<ApiKey & { key: string }>(path, payload),
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: apiKeysKey }),
  });
}

export function useRevokeApiKey() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<null>(`${path}/${id}`),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: apiKeysKey });
      void client.invalidateQueries({ queryKey: ['access-groups'] });
    },
  });
}
