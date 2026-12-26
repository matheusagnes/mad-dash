/**
 * TanStack Query layer for usage analytics.
 *
 * The filters are part of the query KEY, so switching 7 → 30 → 90 refetches
 * once per period and then serves the answer from cache on the way back —
 * which is exactly the behavior a period toggle wants.
 *
 * `enabled` carries the admin gate: a viewer must never fire the request at
 * all, or every settings visit would log a guaranteed 403 server-side.
 */
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { usageApi } from './api';
import type { UsageFilters } from './types';

/** Usage is append-only and grows by the minute; a minute of staleness is fine. */
const STALE_MS = 60_000;

export const usageKeys = {
  all: ['usage'] as const,
  summary: (filters: UsageFilters) => [...usageKeys.all, 'summary', filters] as const,
};

export function useUsageSummary(filters: UsageFilters, enabled = true) {
  return useQuery({
    queryKey: usageKeys.summary(filters),
    queryFn: () => usageApi.summary(filters),
    // Not the whole panel again for one more filter.
    placeholderData: keepPreviousData,
    staleTime: STALE_MS,
    enabled,
  });
}
