import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { browseKeys } from '@/features/browse/queries';
import { datasourceKeys } from '@/features/datasources/queries';
import { transformsApi } from './api';
import { isRunning } from './lib/state';
import type { Transform, Wish } from './types';

const keys = {
  all: ['transforms'] as const,
  list: () => [...keys.all, 'list'] as const,
  one: (ulid: string) => [...keys.all, 'one', ulid] as const,
  runs: (ulid: string) => [...keys.all, 'runs', ulid] as const,
  limits: () => [...keys.all, 'limits'] as const,
  python: () => [...keys.all, 'python'] as const,
};

const soon = (all: (Transform | undefined)[]) =>
  all.some((one) => one && isRunning(one)) ? 2_000 : 30_000;

export function useTransforms() {
  return useQuery({
    queryKey: keys.list(),
    queryFn: transformsApi.list,
    refetchInterval: ({ state }) => soon(state.data ?? []),
  });
}

export function useTransform(ulid: string) {
  return useQuery({
    queryKey: keys.one(ulid),
    queryFn: () => transformsApi.get(ulid),
    refetchInterval: ({ state }) => soon([state.data]),
  });
}

/** The runs are asked for again when the last one is another, or in another state. */
export function useTransformRuns(made: Transform, page: number) {
  return useQuery({
    queryKey: [...keys.runs(made.ulid), page, made.lastRun?.ulid, made.lastRun?.status],
    queryFn: () => transformsApi.runs(made.ulid, page),
    placeholderData: (before) => before,
  });
}

export const useLimits = () =>
  useQuery({ queryKey: keys.limits(), queryFn: transformsApi.limits, staleTime: Infinity });

function useChange<T>(change: (input: T) => Promise<Transform | null>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: (made) => {
      if (made) client.setQueryData(keys.one(made.ulid), made);
    },
    onSettled: () => {
      void client.invalidateQueries({ queryKey: keys.list() });
      // The table is one more in its data source, or one less.
      void client.invalidateQueries({ queryKey: datasourceKeys.all });
      void client.invalidateQueries({ queryKey: browseKeys.all });
    },
  });
}

export const useCreateTransform = () => useChange(transformsApi.create);
export const useUpdateTransform = (ulid: string) =>
  useChange((wish: Wish) => transformsApi.update(ulid, wish));
export const useRemoveTransform = () => useChange(transformsApi.remove);
export const useStartTransform = () =>
  useChange(({ ulid, whole }: { ulid: string; whole: boolean }) =>
    transformsApi.start(ulid, whole),
  );
export const useCancelTransform = () =>
  useChange(({ ulid, run }: { ulid: string; run: string }) => transformsApi.cancel(ulid, run));

export const useTryCode = () => useMutation({ mutationFn: transformsApi.try });

export const usePython = () => useQuery({ queryKey: keys.python(), queryFn: transformsApi.python });

export function useTurnPython() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: transformsApi.turnPython,
    onSuccess: (saved) => {
      client.setQueryData(keys.python(), saved);
      void client.invalidateQueries({ queryKey: keys.limits() });
    },
  });
}
