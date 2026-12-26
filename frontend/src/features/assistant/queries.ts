/**
 * What the server knows of the assistant: the accounts at the providers, the settings of the
 * organization, its use and the history. The chat itself is streamed, and is in `chat-store.ts`.
 */
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  assistantApi,
  type AccountOwner,
  type AssistantSettingsPatch,
  type LlmAccountChange,
  type LlmProvider,
  type ReviewFilters,
} from './api';

export const assistantKeys = {
  all: ['assistant'] as const,
  accounts: (owner: AccountOwner) => [...assistantKeys.all, 'accounts', owner] as const,
  models: (provider: LlmProvider) => [...assistantKeys.all, 'models', provider] as const,
  info: () => [...assistantKeys.all, 'info'] as const,
  settings: () => [...assistantKeys.all, 'settings'] as const,
  usage: (period: string) => [...assistantKeys.all, 'usage', period] as const,
  reviews: () => [...assistantKeys.all, 'reviews'] as const,
  conversations: () => [...assistantKeys.all, 'conversations'] as const,
  conversation: (id: string) => [...assistantKeys.all, 'conversation', id] as const,
};

export function useAccounts(owner: AccountOwner, enabled = true) {
  return useQuery({
    queryKey: assistantKeys.accounts(owner),
    queryFn: () => assistantApi.accounts(owner),
    enabled,
    staleTime: 60_000,
  });
}

/** Name, picture, limits and who may read: always asked again when the dock opens. */
export function useAssistantInfo(enabled = true) {
  return useQuery({
    queryKey: assistantKeys.info(),
    queryFn: () => assistantApi.info(),
    enabled,
    refetchOnMount: 'always',
    // People have to know who reads before they write, also when it changes meanwhile.
    refetchInterval: 60_000,
  });
}

/** Whether there is an account to ask with: of the person, or one that the organization shares. */
export function useCanAsk(enabled = true): { canAsk: boolean; isPending: boolean } {
  const accounts = useAccounts('person', enabled);
  const info = useAssistantInfo(enabled);
  const own = (accounts.data ?? []).some((account) => account.ready);
  return {
    canAsk: own || info.data?.sharedKey === true,
    isPending: enabled && !own && (accounts.isPending || info.isPending),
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

export function useSaveAccount(owner: AccountOwner, provider: LlmProvider) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (change: LlmAccountChange) => assistantApi.saveAccount(owner, provider, change),
    onSuccess: async () => {
      // Another key may open another list of models.
      void queryClient.invalidateQueries({ queryKey: assistantKeys.models(provider) });
      void queryClient.invalidateQueries({ queryKey: assistantKeys.info() });
      await queryClient.invalidateQueries({ queryKey: assistantKeys.accounts(owner) });
    },
  });
}

export function useRemoveAccount(owner: AccountOwner, provider: LlmProvider) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => assistantApi.removeAccount(owner, provider),
    onSuccess: async () => {
      queryClient.removeQueries({ queryKey: assistantKeys.models(provider) });
      void queryClient.invalidateQueries({ queryKey: assistantKeys.info() });
      await queryClient.invalidateQueries({ queryKey: assistantKeys.accounts(owner) });
    },
  });
}

export function useAssistantSettings() {
  return useQuery({
    queryKey: assistantKeys.settings(),
    queryFn: () => assistantApi.settings(),
  });
}

export function useUpdateAssistantSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (patch: AssistantSettingsPatch) => assistantApi.updateSettings(patch),
    onSuccess: (result) => {
      queryClient.setQueryData(assistantKeys.settings(), result);
      void queryClient.invalidateQueries({ queryKey: assistantKeys.info() });
      void queryClient.invalidateQueries({ queryKey: assistantKeys.reviews() });
    },
  });
}

export function useAssistantUsage(period: string) {
  return useQuery({
    queryKey: assistantKeys.usage(period),
    queryFn: () => assistantApi.usage(period),
    placeholderData: keepPreviousData,
  });
}

export function useReviews(filters: ReviewFilters, page: number) {
  return useQuery({
    queryKey: [...assistantKeys.reviews(), filters, page],
    queryFn: () => assistantApi.reviews(filters, page),
    placeholderData: keepPreviousData,
  });
}

/** Each reading is written down in the audit trail, so it is asked for only once. */
export function useReview(id: string | null) {
  return useQuery({
    queryKey: [...assistantKeys.reviews(), 'one', id],
    queryFn: () => assistantApi.review(id as string),
    enabled: id !== null,
    staleTime: Infinity,
    retry: false,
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
