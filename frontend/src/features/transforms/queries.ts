import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { browseKeys } from '@/features/browse/queries';
import { datasetKeys } from '@/features/datasets/queries';
import { datasourceKeys } from '@/features/datasources/queries';
import { schedulesApi, transformsApi } from './api';
import { isRunning } from './lib/state';
import type { ScheduleWish, Transform, Wish } from './types';

const keys = {
  all: ['transforms'] as const,
  list: () => [...keys.all, 'list'] as const,
  one: (ulid: string) => [...keys.all, 'one', ulid] as const,
  runs: (ulid: string) => [...keys.all, 'runs', ulid] as const,
  versions: (ulid: string) => [...keys.all, 'versions', ulid] as const,
  schedules: () => [...keys.all, 'schedules'] as const,
  plans: () => [...keys.all, 'plans'] as const,
  plan: (ulid: string) => [...keys.all, 'plan', ulid] as const,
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

/** The server keeps the answer until a table is published, so asking again is for what failed. */
export function useInspection(made: Transform) {
  return useQuery({
    queryKey: [...keys.all, 'inspection', made.ulid, made.publishedAt],
    queryFn: () => transformsApi.inspect(made.ulid),
    enabled: made.publishedAt !== null,
    retry: false,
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
      void client.invalidateQueries({ queryKey: [...keys.all, 'versions'] });
      void client.invalidateQueries({ queryKey: keys.schedules() });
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
  useChange(({ ulid, ...how }: { ulid: string; whole?: boolean; anyway?: boolean }) =>
    transformsApi.start(ulid, how),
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
export const useOpenTransform = () =>
  useChange(({ ulid, open }: { ulid: string; open: boolean }) => transformsApi.open(ulid, open));
export const useRestoreTransform = () =>
  useChange(({ ulid, version }: { ulid: string; version: number }) =>
    transformsApi.restore(ulid, version),
  );
export const useConvertModel = () => useChange(transformsApi.convert);

export function useTableInModel() {
  const client = useQueryClient();
  const change = useChange(transformsApi.readInModel);
  return {
    ...change,
    start: (ulid: string, onSuccess: () => void, onError: (error: unknown) => void) =>
      change.mutate(ulid, {
        onSuccess: () => {
          void client.invalidateQueries({ queryKey: datasetKeys.all });
          onSuccess();
        },
        onError,
      }),
  };
}

export function useTransformVersions(ulid: string, page: number) {
  return useQuery({
    queryKey: [...keys.versions(ulid), page],
    queryFn: () => transformsApi.versions(ulid, page),
    placeholderData: (before) => before,
  });
}

export function useSchedules(enabled: boolean) {
  return useQuery({
    queryKey: keys.schedules(),
    queryFn: schedulesApi.list,
    enabled,
    refetchInterval: ({ state }) =>
      state.data?.some((one) => (one.last?.open ?? 0) > 0) ? 2_000 : 30_000,
  });
}

function useScheduleChange<I, O>(change: (input: I) => Promise<O>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSettled: () => client.invalidateQueries({ queryKey: keys.all }),
  });
}

export const useSaveSchedule = (ulid: string | null) =>
  useScheduleChange((wish: ScheduleWish) =>
    ulid === null ? schedulesApi.create(wish) : schedulesApi.update(ulid, wish),
  );
export const useRemoveSchedule = () => useScheduleChange(schedulesApi.remove);
export const useStartSchedule = () => useScheduleChange(schedulesApi.start);

export const useTransformPlans = (enabled: boolean) =>
  useQuery({
    queryKey: keys.plans(),
    queryFn: transformsApi.plans,
    enabled,
    refetchInterval: 30_000,
  });

export const useTransformPlan = (ulid: string) =>
  useQuery({ queryKey: keys.plan(ulid), queryFn: () => transformsApi.plan(ulid) });

export function useDecideTransformPlan() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({
      ulid,
      what,
      seal,
    }: {
      ulid: string;
      what: 'approve' | 'refuse';
      seal: string;
    }) => transformsApi.decidePlan(ulid, what, seal),
    // One that is refused because something changed is another plan now, for the person to read.
    onSettled: () => {
      void client.invalidateQueries({ queryKey: datasourceKeys.all });
      return client.invalidateQueries({ queryKey: keys.all });
    },
  });
}
