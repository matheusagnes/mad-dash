/** The goals of the organization: one number of a model, with what is wanted of it in each period. */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';
import type { GoalKind } from '@/shared/blocks/types';

export const GOAL_UNITS = ['year', 'month', 'day'] as const;
export type GoalUnit = (typeof GOAL_UNITS)[number];

export interface GoalValue {
  unit: GoalUnit;
  /** The first day of its period, as 2026-12-01. */
  startsOn: string;
  value: number;
}

export interface Goal {
  ulid: string;
  name: string;
  metric: string;
  /** How people know the metric. */
  metricLabel: string;
  /** The date that says which period a row is of. */
  field: string;
  kind: GoalKind;
  dataset: { ulid: string; name: string };
  canEdit: boolean;
  updatedAt: string | null;
}

export interface OpenGoal extends Goal {
  values: GoalValue[];
}

export type NewGoal = Pick<Goal, 'name' | 'metric' | 'field' | 'kind'> & { dataset: string };

/** What a spreadsheet has. Nothing of it is saved. */
export interface ReadGoals {
  values: GoalValue[];
  skipped: { text: string; reason: string }[];
}

const BASE = '/api/v1/goals';
/** As many as the server takes at once. */
const MOST_VALUES = 400;

export const goalKeys = {
  all: ['goals'] as const,
  one: (ulid: string) => ['goals', ulid] as const,
};

export const useGoals = (enabled = true) =>
  useQuery({ queryKey: goalKeys.all, queryFn: () => api.get<Goal[]>(BASE), enabled });

export const useGoal = (ulid: string) =>
  useQuery({ queryKey: goalKeys.one(ulid), queryFn: () => api.get<OpenGoal>(`${BASE}/${ulid}`) });

/** What the data source says of the period that today is in, or nothing when it has no value. */
export const useGoalNow = (ulid: string, enabled: boolean) =>
  useQuery({
    queryKey: [...goalKeys.one(ulid), 'now'],
    queryFn: () => api.get<{ unit: GoalUnit; block: unknown } | null>(`${BASE}/${ulid}/now`),
    enabled,
  });

function useWrite<T, R>(write: (value: T) => Promise<R>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    // Cards draw them, so their numbers are asked again too.
    onSettled: () =>
      Promise.all(
        [goalKeys.all, ['widgets'], ['dashboards']].map((queryKey) =>
          client.invalidateQueries({ queryKey }),
        ),
      ),
  });
}

export const useCreateGoal = () => useWrite((goal: NewGoal) => api.post<OpenGoal>(BASE, goal));

export const useChangeGoal = () =>
  useWrite(({ ulid, ...goal }: Omit<NewGoal, 'dataset'> & { ulid: string }) =>
    api.patch<OpenGoal>(`${BASE}/${ulid}`, goal),
  );

export const useDeleteGoal = () => useWrite((ulid: string) => api.delete<null>(`${BASE}/${ulid}`));

/** A null is for a period without a goal any more. */
export type GoalChange = Omit<GoalValue, 'value'> & { value: number | null };

export const useSaveValues = (ulid: string) =>
  useWrite(async (values: GoalChange[]) => {
    for (let i = 0; i < values.length; i += MOST_VALUES) {
      await api.put<OpenGoal>(`${BASE}/${ulid}/values`, {
        values: values.slice(i, i + MOST_VALUES),
      });
    }
  });

export const useReadGoals = () =>
  useMutation({
    mutationFn: ({ file, unit, locale }: { file: File; unit: GoalUnit; locale: string }) => {
      const form = new FormData();
      form.append('file', file);
      form.append('unit', unit);
      form.append('locale', locale);
      return api.post<ReadGoals>(`${BASE}/spreadsheet`, form);
    },
  });
