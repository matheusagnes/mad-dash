import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

export const KEY_ROLES = ['viewer', 'editor', 'admin'] as const;
export type KeyRole = (typeof KEY_ROLES)[number];

/** The parts of the API that a key may be limited to. */
export const KEY_RESOURCES = [
  'dashboards',
  'widgets',
  'models',
  'sources',
  'content',
  'code',
  'sharing',
  'files',
  'deliveries',
  'webhooks',
  'organization',
  'assistant',
  'operation',
  'posts',
  'campaigns',
] as const;
export type KeyResource = (typeof KEY_RESOURCES)[number];

export interface ApiKey {
  id: number;
  /** The id of its account, which is how a group names it. */
  account: string;
  name: string;
  role: KeyRole;
  /** Such as dashboards:read. Null is all that the role does. */
  scopes: string[] | null;
  prefix: string;
  lastUsedAt: string | null;
  /** Of the last 30 days. */
  requests: number;
  expiresAt: string | null;
  /** Until when the secret before this one also works. */
  previousUntil: string | null;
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
    mutationFn: (payload: {
      name: string;
      role: KeyRole;
      ttlDays: number | null;
      scopes?: string[];
    }) => api.post<ApiKey & { key: string }>(path, payload),
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: apiKeysKey }),
  });
}

/** Without ttlDays the key ends when it already did. */
export function useRenewApiKey() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...payload }: { id: number; keepHours: number; ttlDays?: number | null }) =>
      api.post<ApiKey & { key: string }>(`${path}/${id}/secret`, payload),
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: apiKeysKey }),
  });
}

export interface OpenedByKey {
  publicLinks: { dashboard: string; timeline?: string; name: string; createdAt: string }[];
  embedTokens: number;
  embedTokensUntil: string | null;
}

/** Read again each time: it decides what the person is about to end. */
export function useOpenedByKey(id: number) {
  return useQuery({
    queryKey: [...apiKeysKey, id, 'opened'],
    queryFn: () => api.get<OpenedByKey>(`${path}/${id}/opened`),
    staleTime: 0,
    gcTime: 0,
  });
}

export interface KeyCounts {
  requests: number;
  refused: number;
  failed: number;
}

export interface KeyUsage {
  days: (KeyCounts & { day: string })[];
  scopes: (KeyCounts & { scope: string })[];
  /** Of the command line client. */
  commands: (KeyCounts & { command: string })[];
}

export function useKeyUsage(id: number) {
  return useQuery({
    queryKey: [...apiKeysKey, id, 'usage'],
    queryFn: () => api.get<KeyUsage>(`${path}/${id}/usage`),
    staleTime: 0,
  });
}

export function useRevokeApiKey() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, withdraw }: { id: number; withdraw: boolean }) =>
      api.delete<null>(`${path}/${id}${withdraw ? '?withdraw=1' : ''}`),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: apiKeysKey });
      void client.invalidateQueries({ queryKey: ['access-groups'] });
    },
  });
}
