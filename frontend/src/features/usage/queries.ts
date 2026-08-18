/**
 * TanStack Query layer for usage analytics.
 *
 * The period is part of the query KEY, so switching 7 → 30 → 90 refetches
 * once per period and then serves the answer from cache on the way back —
 * which is exactly the behavior a period toggle wants.
 *
 * `enabled` carries the admin gate: a viewer must never fire the request at
 * all, or every settings visit would log a guaranteed 403 server-side.
 */
import { useQuery } from '@tanstack/react-query';
import { usageApi } from './api';
import type { UsagePeriod } from './types';

/** Usage is append-only and grows by the minute; a minute of staleness is fine. */
const STALE_MS = 60_000;

export const usageKeys = {
  all: ['usage'] as const,
  summary: (days: UsagePeriod) => [...usageKeys.all, 'summary', days] as const,
};

export function useUsageSummary(days: UsagePeriod, enabled = true) {
  return useQuery({
    queryKey: usageKeys.summary(days),
    queryFn: () => usageApi.summary(days),
    staleTime: STALE_MS,
    enabled,
  });
}
