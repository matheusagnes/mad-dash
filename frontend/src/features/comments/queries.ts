import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { commentsApi, type Asked, type Changed, type Written } from './api';

/** Another person may be writing while it is open. */
const LISTEN_MS = 30_000;

const keys = {
  all: (dashboard: string) => ['comments', dashboard] as const,
  list: (dashboard: string, asked: Asked) => ['comments', dashboard, 'list', asked] as const,
};

export function useConversations(dashboard: string, asked: Asked, isOpen: boolean) {
  return useInfiniteQuery({
    queryKey: keys.list(dashboard, asked),
    queryFn: ({ pageParam }) => commentsApi.list(dashboard, asked, pageParam),
    initialPageParam: 1,
    getNextPageParam: ({ page, perPage, total }) => (page * perPage < total ? page + 1 : undefined),
    refetchInterval: isOpen ? LISTEN_MS : false,
  });
}

/** How many conversations go on, by what they are about. */
export function useOpenConversations(dashboard: string, draft: boolean) {
  return useQuery({
    queryKey: [...keys.all(dashboard), 'open', draft],
    queryFn: async () => (await commentsApi.list(dashboard, { draft }, 1)).open,
    enabled: dashboard !== '',
  });
}

export function usePeople(
  dashboard: string,
  asked: { search: string; about?: string; replyTo?: string; draft?: boolean } | null,
) {
  return useQuery({
    queryKey: [...keys.all(dashboard), 'people', asked],
    queryFn: () => commentsApi.people(dashboard, asked!),
    enabled: asked !== null,
    placeholderData: (before) => before,
    staleTime: 60_000,
  });
}

function useChange<T>(dashboard: string, change: (sent: T) => Promise<unknown>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: () => client.invalidateQueries({ queryKey: keys.all(dashboard) }),
  });
}

export const useWrite = (dashboard: string, draft: boolean) =>
  useChange(dashboard, (sent: Written) => commentsApi.write(dashboard, { ...sent, draft }));

export const useChangeComment = (dashboard: string, draft: boolean) =>
  useChange(dashboard, ({ ulid, ...sent }: Changed & { ulid: string }) =>
    commentsApi.change(dashboard, ulid, { ...sent, draft }),
  );

export const useRemoveComment = (dashboard: string, draft: boolean) =>
  useChange(dashboard, (ulid: string) => commentsApi.remove(dashboard, ulid, draft));
