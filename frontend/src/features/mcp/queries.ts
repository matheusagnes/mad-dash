/** `enabled` keeps whoever may not ask from asking. */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { mcpApi } from './api';
import type { McpTokenPayload } from './types';

/** The endpoint and the catalog change only on deploy. */
const STATIC_MS = 5 * 60_000;

export const mcpKeys = {
  all: ['mcp'] as const,
  config: () => [...mcpKeys.all, 'config'] as const,
  catalog: () => [...mcpKeys.all, 'catalog'] as const,
  tokens: () => [...mcpKeys.all, 'tokens'] as const,
  logs: (id: number) => [...mcpKeys.all, 'logs', id] as const,
};

export function useMcpConfig(enabled = true) {
  return useQuery({
    queryKey: mcpKeys.config(),
    queryFn: () => mcpApi.config(),
    staleTime: STATIC_MS,
    enabled,
  });
}

export function useSaveMcpConfig() {
  const client = useQueryClient();

  return useMutation({
    mutationFn: (payload: { everyone: boolean }) => mcpApi.saveConfig(payload),
    onSuccess: (config) => client.setQueryData(mcpKeys.config(), config),
  });
}

export function useMcpToolCatalog(enabled = true) {
  return useQuery({
    queryKey: mcpKeys.catalog(),
    queryFn: () => mcpApi.toolCatalog(),
    staleTime: STATIC_MS,
    enabled,
  });
}

export function useMcpTokens(enabled = true) {
  return useQuery({
    queryKey: mcpKeys.tokens(),
    queryFn: () => mcpApi.tokens(),
    enabled,
  });
}

export function useMcpTokenLogs(id: number | null) {
  return useQuery({
    queryKey: mcpKeys.logs(id ?? 0),
    queryFn: () => mcpApi.logs(id as number),
    enabled: id !== null,
  });
}

/**
 * The mutation deliberately does NOT put the created token in the cache: the
 * plaintext secret must live only in the component that shows it once, and die
 * with that dialog.
 */
export function useCreateMcpToken() {
  const client = useQueryClient();

  return useMutation({
    mutationFn: (payload: McpTokenPayload) => mcpApi.createToken(payload),
    onSuccess: () => void client.invalidateQueries({ queryKey: mcpKeys.tokens() }),
  });
}

export function useRevokeMcpToken() {
  const client = useQueryClient();

  return useMutation({
    mutationFn: (id: number) => mcpApi.revokeToken(id),
    onSuccess: () => void client.invalidateQueries({ queryKey: mcpKeys.tokens() }),
  });
}
