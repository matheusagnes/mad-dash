import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { Rhythm } from '@/features/lake/types';
import { api } from '@/lib/http';

/** What is expected of a number of a model. The shape is in backend/models/datatest.go. */
export interface DataTest {
  ulid: string;
  name: string;
  /** Or null for how many rows there are. */
  metric: string | null;
  segment: string | null;
  least: number | null;
  most: number | null;
  schedule: Rhythm | null;
  nextAt: string | null;
  status: 'passed' | 'broken' | 'failed' | null;
  value: number | null;
  error: string | null;
  checkedAt: string | null;
}

export type TestWish = Pick<
  DataTest,
  'name' | 'metric' | 'segment' | 'least' | 'most' | 'schedule'
>;

const base = (model: string) => `/api/v1/datasets/${model}/tests`;
const keyOf = (model: string) => ['data-tests', model] as const;

export const useDataTests = (model: string) =>
  useQuery({ queryKey: keyOf(model), queryFn: () => api.get<DataTest[]>(base(model)) });

function useChange<I, O>(model: string, change: (input: I) => Promise<O>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSettled: () => client.invalidateQueries({ queryKey: keyOf(model) }),
  });
}

export const useSaveTest = (model: string, ulid: string | null) =>
  useChange(model, (wish: TestWish) =>
    ulid === null
      ? api.post<DataTest>(base(model), wish)
      : api.put<DataTest>(`${base(model)}/${ulid}`, wish),
  );
export const useRunTest = (model: string) =>
  useChange(model, (ulid: string) => api.post<DataTest>(`${base(model)}/${ulid}/runs`));
export const useRemoveTest = (model: string) =>
  useChange(model, (ulid: string) => api.delete<null>(`${base(model)}/${ulid}`));
