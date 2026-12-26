/** The customers side by side, with the same indicators. */
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError, api } from '@/lib/http';
import type { BlockFormat } from '@/shared/blocks/types';
import type { CustomerName } from './api';
import { customerKeys } from './queries';

const BASE = '/api/v1/customers/overview';

export const PERIODS = [7, 15, 30] as const;
export type Period = (typeof PERIODS)[number];

export type CellStatus = 'ok' | 'none' | 'empty' | 'failed' | 'currencies' | 'no_total';

export interface OverviewCell {
  status: CellStatus;
  value: number | null;
  previous: number | null;
  format?: BlockFormat;
  /** The models that are in the number. */
  from: string[];
}

export interface OverviewTotal {
  status: CellStatus;
  /** One for each currency. */
  amounts: { value: number; previous: number | null; format?: BlockFormat }[];
  customers: number;
  failed: number;
}

interface Span {
  from: string;
  to: string;
}

export interface Overview {
  days: Period;
  period: Span;
  before: Span;
  indicators: { key: string; name: string }[];
  rows: (CustomerName & { cells: Record<string, OverviewCell> })[];
  team: CustomerName[];
  page: number;
  pages: number;
  total: number;
}

export interface Reading {
  dataset: string;
  metric: string;
  field: string;
  by?: string;
}

export interface Indicator {
  key: string;
  name: string;
  readings: Reading[];
  formula?: string;
  percent?: boolean;
}

interface Asked {
  days: Period;
  member: string;
}

const query = (asked: Asked & { page?: number }) => {
  const params = new URLSearchParams({ days: String(asked.days) });
  if (asked.member) params.set('member', asked.member);
  if (asked.page) params.set('page', String(asked.page));
  return params.toString();
};

const keys = {
  all: [...customerKeys.all, 'overview'] as const,
  indicators: [...customerKeys.all, 'overview', 'indicators'] as const,
};

export const useOverview = (asked: Asked & { page: number }) =>
  useQuery({
    queryKey: [...keys.all, 'page', asked],
    queryFn: () => api.get<Overview>(`${BASE}?${query(asked)}`),
    placeholderData: keepPreviousData,
  });

export const useOverviewTotals = (asked: Asked, enabled: boolean) =>
  useQuery({
    queryKey: [...keys.all, 'totals', asked],
    queryFn: async () =>
      (await api.get<{ totals: Record<string, OverviewTotal> }>(`${BASE}/totals?${query(asked)}`))
        .totals,
    enabled,
    retry: false,
  });

export const useIndicators = (enabled: boolean) =>
  useQuery({
    queryKey: keys.indicators,
    queryFn: () => api.get<Indicator[]>(`${BASE}/indicators`),
    enabled,
  });

export function useSaveIndicators() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (indicators: Indicator[]) =>
      api.put<Indicator[]>(`${BASE}/indicators`, { indicators }),
    onSuccess: () => client.invalidateQueries({ queryKey: keys.all }),
  });
}

export const isTooMany = (error: unknown) =>
  error instanceof ApiError && error.details?.reason === 'too_many_customers';
