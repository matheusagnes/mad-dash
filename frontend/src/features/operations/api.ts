import { useQuery } from '@tanstack/react-query';
import { http } from '@/lib/http';

export interface OperationalHealth {
  ulid: string;
  name: string;
  status: 'attention' | 'unverified' | 'recorded_ok';
  issues: number;
  connections: { total: number; failed: number; unverified: number };
  localUpdates: { total: number; failed: number; stale: number; unverified: number };
  lake: { total: number; needsReview: number; running: number; unverified: number };
  transforms: { total: number; needsReview: number; running: number; unverified: number };
  tests: { total: number; needsReview: number; running: number; unverified: number };
  alerts: { total: number; needsReview: number; running: number; unverified: number };
  reports: { total: number; needsReview: number; running: number; unverified: number };
}

export const operationKeys = ['operational-monitoring'] as const;

export const operationCategories = [
  'connections',
  'localUpdates',
  'lake',
  'transforms',
  'tests',
  'alerts',
  'reports',
] as const;
export type OperationCategory = (typeof operationCategories)[number];
export interface OperationalDiagnostic {
  ulid: string;
  resourceUlid: string;
  name: string;
  canEdit: boolean;
  state: 'attention' | 'unverified' | 'recorded_ok' | 'running';
  code: string;
  checkedAt: string | null;
}

export function useOperationalDiagnostics(
  category: OperationCategory,
  state: string,
  search: string,
  page: number,
) {
  return useQuery({
    queryKey: [...operationKeys, 'diagnostics', category, state, search, page],
    queryFn: () =>
      http<OperationalDiagnostic[]>(
        `/api/v1/organizations/current/operational-diagnostics?${new URLSearchParams({ category, state, search, page: String(page) })}`,
      ),
    staleTime: 0,
    refetchInterval: 30_000,
  });
}

export function useOperationalHealth(search: string, page: number) {
  return useQuery({
    queryKey: [...operationKeys, search, page],
    queryFn: () =>
      http<OperationalHealth[]>(
        `/api/v1/operations/organizations?${new URLSearchParams({ search, page: String(page) })}`,
      ),
    staleTime: 0,
    refetchInterval: 30_000,
  });
}
