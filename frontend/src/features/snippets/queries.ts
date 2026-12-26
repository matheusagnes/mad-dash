/**
 * TanStack Query layer for SQL snippets — query-key factory + hooks.
 *
 * Snippets are org-shared and change rarely, so the list is the only cached
 * read; every write invalidates ALL list variants (the search filter runs
 * server-side, so a rename can move a snippet in or out of any of them).
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { snippetsApi } from './api';
import type { SqlSnippet, SqlSnippetPayload } from './types';

export const snippetKeys = {
  all: ['snippets'] as const,
  /** Every list variant — the invalidation target. */
  lists: () => [...snippetKeys.all, 'list'] as const,
  /** One variant: '' = the whole library, else the server-side search term. */
  list: (search = '') => [...snippetKeys.lists(), search] as const,
};

/** `enabled` keeps the request behind the dropdown that needs it. */
export function useSnippets(search = '', enabled = true) {
  return useQuery({
    queryKey: snippetKeys.list(search),
    queryFn: () => snippetsApi.list(search),
    enabled,
  });
}

export function useCreateSnippet() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: SqlSnippetPayload) => snippetsApi.create(payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: snippetKeys.lists() });
    },
  });
}

export function useUpdateSnippet() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, ...payload }: Partial<SqlSnippetPayload> & { ulid: string }) =>
      snippetsApi.update(ulid, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: snippetKeys.lists() });
    },
  });
}

export function useWriteSnippet() {
  return useMutation({
    mutationFn: ({
      ulid,
      dataSourceUlid,
      names,
    }: {
      ulid: string;
      dataSourceUlid: string;
      names: Record<string, string>;
    }) => snippetsApi.write(ulid, dataSourceUlid, names),
  });
}

export function useDeleteSnippet() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => snippetsApi.remove(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: snippetKeys.lists() });
    },
  });
}

export type { SqlSnippet, SqlSnippetPayload };
