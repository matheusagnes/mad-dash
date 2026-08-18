/**
 * TanStack Query layer for the assistant's SERVER state — BYOK key summaries,
 * the provider model catalog and conversation history. The chat transcript
 * itself is streamed, so it lives in `chat-store.ts`, not here.
 *
 * The model catalog is only reachable with a saved key (the backend proxies
 * the provider API with it), hence the `enabled` gate on `useProviderModels`.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  assistantApi,
  type LlmKeyPayload,
  type LlmKeySummary,
  type LlmProvider,
} from './api';

export const assistantKeys = {
  all: ['assistant'] as const,
  llmKeys: () => [...assistantKeys.all, 'llm-keys'] as const,
  orgKeys: () => [...assistantKeys.all, 'org-keys'] as const,
  models: (provider: LlmProvider) => [...assistantKeys.all, 'models', provider] as const,
  conversations: () => [...assistantKeys.all, 'conversations'] as const,
  conversation: (id: string) => [...assistantKeys.all, 'conversation', id] as const,
};

export function useLlmKeys(enabled = true) {
  return useQuery({
    queryKey: assistantKeys.llmKeys(),
    queryFn: () => assistantApi.llmKeys(),
    enabled,
    staleTime: 60_000,
  });
}

/** True once ANY provider has a key saved — gates the composer and the CTA. */
export function useHasLlmKey(enabled = true): { hasKey: boolean; isPending: boolean } {
  const query = useLlmKeys(enabled);
  return {
    hasKey: (query.data ?? []).some((entry) => entry.hasKey),
    isPending: query.isPending && enabled,
  };
}

export function useProviderModels(provider: LlmProvider, enabled: boolean) {
  return useQuery({
    queryKey: assistantKeys.models(provider),
    queryFn: () => assistantApi.models(provider),
    enabled,
    // Catalogs move slowly and the request costs a provider round-trip.
    staleTime: 30 * 60_000,
    retry: false,
  });
}

export function useSaveLlmKey(provider: LlmProvider) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: LlmKeyPayload) => assistantApi.saveLlmKey(provider, payload),
    onSuccess: (summary: LlmKeySummary) => {
      queryClient.setQueryData<LlmKeySummary[]>(assistantKeys.llmKeys(), (current) => {
        if (!current) return [summary];
        const index = current.findIndex((entry) => entry.provider === provider);
        if (index === -1) return [...current, summary];
        const next = current.slice();
        next[index] = summary;
        return next;
      });
      // A new key means a different catalog (and a different quota).
      void queryClient.invalidateQueries({ queryKey: assistantKeys.models(provider) });
    },
  });
}

export function useRemoveLlmKey(provider: LlmProvider) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => assistantApi.removeLlmKey(provider),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: assistantKeys.models(provider) });
      void queryClient.invalidateQueries({ queryKey: assistantKeys.llmKeys() });
    },
  });
}

/**
 * The ORGANIZATION's key + this month's spend. Admin-only server-side, so the
 * caller passes `enabled: isAdmin` and a member never fires a doomed request.
 * Both mutations invalidate rather than patch: the usage meta rides on the
 * same response and only the GET reports it.
 */
export function useOrgLlmKeys(enabled: boolean) {
  return useQuery({
    queryKey: assistantKeys.orgKeys(),
    queryFn: () => assistantApi.orgLlmKeys(),
    enabled,
    staleTime: 60_000,
    retry: false,
  });
}

export function useSaveOrgLlmKey(provider: LlmProvider) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: LlmKeyPayload) => assistantApi.saveOrgLlmKey(provider, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: assistantKeys.orgKeys() });
    },
  });
}

export function useRemoveOrgLlmKey(provider: LlmProvider) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => assistantApi.removeOrgLlmKey(provider),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: assistantKeys.orgKeys() });
    },
  });
}

export function useConversations(enabled: boolean) {
  return useQuery({
    queryKey: assistantKeys.conversations(),
    queryFn: () => assistantApi.conversations(),
    enabled,
  });
}

export function useConversation(id: string | null) {
  return useQuery({
    queryKey: assistantKeys.conversation(id ?? ''),
    queryFn: () => assistantApi.conversation(id as string),
    enabled: id !== null,
  });
}
