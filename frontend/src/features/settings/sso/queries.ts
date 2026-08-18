/**
 * TanStack Query layer for Settings › SSO.
 *
 * `enabled` carries the admin gate throughout, exactly like the MCP panel: a
 * non-admin must never fire a request that is guaranteed to 403, so the whole
 * section stays silent for them instead of filling the server log with
 * refusals.
 *
 * Two mutations deliberately keep their result OUT of the cache: minting a
 * SCIM token (the plaintext lives only in the dialog that shows it once) and
 * testing a connection (a diagnostic is a moment in time, not state).
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ssoApi } from './api';
import type { SamlConnectionPayload } from './types';

export const ssoKeys = {
  all: ['sso'] as const,
  overview: () => [...ssoKeys.all, 'overview'] as const,
  tokens: () => [...ssoKeys.all, 'tokens'] as const,
  members: (page: number) => [...ssoKeys.all, 'members', page] as const,
};

export function useSsoOverview(enabled = true) {
  return useQuery({
    queryKey: ssoKeys.overview(),
    queryFn: () => ssoApi.overview(),
    enabled,
  });
}

export function useSaveSsoConnection() {
  const client = useQueryClient();

  return useMutation({
    mutationFn: (payload: SamlConnectionPayload) => ssoApi.save(payload),
    // The save answers with the whole connection, so there is nothing to
    // refetch — but the member list can change shape once JIT is toggled.
    onSuccess: () => void client.invalidateQueries({ queryKey: ssoKeys.all }),
  });
}

export function useParseIdpMetadata() {
  return useMutation({ mutationFn: (metadata: string) => ssoApi.parseMetadata(metadata) });
}

export function useGenerateSpKeypair() {
  const client = useQueryClient();

  return useMutation({
    mutationFn: () => ssoApi.generateKeypair(),
    onSuccess: () => void client.invalidateQueries({ queryKey: ssoKeys.overview() }),
  });
}

export function useTestSsoConnection() {
  return useMutation({ mutationFn: (samlResponse?: string) => ssoApi.test(samlResponse) });
}

export function useScimTokens(enabled = true) {
  return useQuery({
    queryKey: ssoKeys.tokens(),
    queryFn: () => ssoApi.tokens(),
    enabled,
  });
}

export function useMintScimToken() {
  const client = useQueryClient();

  return useMutation({
    mutationFn: (name: string) => ssoApi.mintToken(name),
    onSuccess: () => void client.invalidateQueries({ queryKey: ssoKeys.tokens() }),
  });
}

export function useRevokeScimToken() {
  const client = useQueryClient();

  return useMutation({
    mutationFn: (id: number) => ssoApi.revokeToken(id),
    onSuccess: () => void client.invalidateQueries({ queryKey: ssoKeys.tokens() }),
  });
}

export function useProvisionedMembers(page: number, enabled = true) {
  return useQuery({
    queryKey: ssoKeys.members(page),
    queryFn: () => ssoApi.members(page),
    enabled,
  });
}
