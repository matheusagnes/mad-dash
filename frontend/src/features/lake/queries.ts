import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { browseKeys } from '@/features/browse/queries';
import { datasourceKeys } from '@/features/datasources/queries';
import { lakeApi } from './api';
import type { Decision, Erasure, LakeTable, Period, Place, Wish } from './types';

export const lakeKeys = {
  all: ['lake'] as const,
  state: () => [...lakeKeys.all, 'state'] as const,
  tables: () => [...lakeKeys.all, 'tables'] as const,
  table: (ulid: string) => [...lakeKeys.all, 'table', ulid] as const,
  runs: (ulid: string) => [...lakeKeys.all, 'runs', ulid] as const,
  offer: (source: string, table: string) => [...lakeKeys.all, 'offer', source, table] as const,
  plans: () => [...lakeKeys.all, 'plans'] as const,
  plan: (ulid: string) => [...lakeKeys.plans(), ulid] as const,
  erasures: () => [...lakeKeys.all, 'erasures'] as const,
  pace: (source: string) => [...lakeKeys.all, 'pace', source] as const,
};

/** While something is being copied, how far it is. */
const soon = (tables: (LakeTable | undefined)[]) =>
  tables.some((table) => table?.state === 'running') ? 2_000 : 30_000;

export function useLake() {
  return useQuery({ queryKey: lakeKeys.state(), queryFn: lakeApi.state });
}

export function useLakeTables(enabled = true) {
  return useQuery({
    queryKey: lakeKeys.tables(),
    queryFn: lakeApi.tables,
    enabled,
    refetchInterval: ({ state }) => soon(state.data ?? []),
  });
}

export function useLakeTable(ulid: string) {
  return useQuery({
    queryKey: lakeKeys.table(ulid),
    queryFn: () => lakeApi.table(ulid),
    refetchInterval: ({ state }) => soon([state.data]),
  });
}

/** The runs are asked for again when the last one is another, or in another state. */
export function useRuns(table: LakeTable | undefined, page: number) {
  return useQuery({
    queryKey: [
      ...lakeKeys.runs(table?.ulid ?? ''),
      page,
      table?.lastRun?.ulid,
      table?.lastRun?.status,
    ],
    queryFn: () => lakeApi.runs(table?.ulid ?? '', page),
    enabled: table !== undefined,
    placeholderData: (before) => before,
  });
}

/** It reads some rows of the database, and how the table is seldom changes. */
export function useOffer(source: string, table: string, enabled = true) {
  return useQuery({
    queryKey: lakeKeys.offer(source, table),
    queryFn: () => lakeApi.offer(source, table),
    enabled,
    staleTime: 10 * 60_000,
    retry: false,
  });
}

export function usePace(source: string) {
  return useQuery({
    queryKey: lakeKeys.pace(source),
    queryFn: () => lakeApi.pace(source),
    enabled: source !== '',
  });
}

/** Whatever changes a copy gives the table back, or nothing when it is gone. */
function useChange<T>(change: (input: T) => Promise<LakeTable | null>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: (table) => {
      if (table) client.setQueryData(lakeKeys.table(table.ulid), table);
    },
    onSettled: () => {
      void client.invalidateQueries({ queryKey: lakeKeys.tables() });
      void client.invalidateQueries({ queryKey: lakeKeys.state() });
      // The first table brings the data source of the lake.
      void client.invalidateQueries({ queryKey: datasourceKeys.list() });
      void client.invalidateQueries({ queryKey: browseKeys.all });
    },
  });
}

export const useCreateTable = () => useChange(lakeApi.create);

export const useUpdateTable = (ulid: string) =>
  useChange((wish: Wish) => lakeApi.update(ulid, wish));

export const useRemoveTable = () => useChange(lakeApi.remove);

export const useStart = () =>
  useChange(({ ulid, whole, period }: { ulid: string; whole?: boolean; period?: Period }) =>
    lakeApi.start(ulid, whole, period),
  );

export const useGoBack = () =>
  useChange(({ ulid, run }: { ulid: string; run: string }) => lakeApi.back(ulid, run));

/** How many rows of some days the lake has. */
export function useRowsIn(ulid: string, period: Period, enabled: boolean) {
  return useQuery({
    queryKey: [...lakeKeys.table(ulid), 'period', period],
    queryFn: () => lakeApi.rowsIn(ulid, period),
    enabled,
    retry: false,
  });
}

export const useDecide = () =>
  useChange(
    ({ ulid, run, what }: { ulid: string; run: string; what: 'cancel' | 'publish' | 'discard' }) =>
      lakeApi.decide(ulid, run, what),
  );

export const useSettle = () =>
  useChange(({ ulid, column, decision }: { ulid: string; column: string; decision: Decision }) =>
    lakeApi.settle(ulid, column, decision),
  );

export function usePlans(enabled: boolean) {
  return useQuery({
    queryKey: lakeKeys.plans(),
    queryFn: lakeApi.plans,
    enabled,
    refetchInterval: 30_000,
  });
}

export function usePlan(ulid: string) {
  return useQuery({ queryKey: lakeKeys.plan(ulid), queryFn: () => lakeApi.plan(ulid) });
}

export function useDecidePlan() {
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
    }) => lakeApi.decidePlan(ulid, what, seal),
    // One that is refused because something changed is another plan now, for the person to read.
    onSettled: () => client.invalidateQueries({ queryKey: lakeKeys.all }),
  });
}

export function useErasures() {
  return useQuery({
    queryKey: lakeKeys.erasures(),
    queryFn: lakeApi.erasures,
    refetchInterval: ({ state }) =>
      state.data?.some((one) => one.status === 'erasing') ? 3_000 : false,
  });
}

function useErasing<T>(erase: (input: T) => Promise<Erasure>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: erase,
    onSettled: () => client.invalidateQueries({ queryKey: lakeKeys.erasures() }),
  });
}

export const useErase = () =>
  useErasing(({ values, places }: { values: string[]; places: Place[] }) =>
    lakeApi.erase(
      values,
      places.map(({ tableUlid, column }) => ({ tableUlid, column })),
    ),
  );

export const useEraseAgain = () => useErasing(lakeApi.eraseAgain);
