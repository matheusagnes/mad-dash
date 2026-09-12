/**
 * TanStack Query layer for the server-side query history.
 *
 * The history is append-only and grows by the minute, so nothing here is
 * cached aggressively: the editor panel refetches when it opens (that is what
 * "what did I just run?" means) and the admin rollup tolerates a minute of
 * staleness, exactly like the usage summary it sits next to.
 *
 * `enabled` carries the two gates: the editor panel only fires while its
 * popover is open, and the stats query only fires once the caller is known to
 * be an admin — otherwise every settings visit would log a guaranteed 403.
 */
import { useQuery } from '@tanstack/react-query';
import { queryHistoryApi } from './api';
import type { QueryRunFilters, QueryStatsPeriod } from './types';

const STATS_STALE_MS = 60_000;

export const queryHistoryKeys = {
  all: ['query-runs'] as const,
  lists: () => [...queryHistoryKeys.all, 'list'] as const,
  list: (filters: QueryRunFilters = {}) =>
    [
      ...queryHistoryKeys.lists(),
      filters.dataSource ?? null,
      filters.source ?? null,
      filters.status ?? null,
      filters.search ?? '',
      filters.sort ?? 'recent',
      filters.page ?? 1,
      filters.perPage ?? null,
    ] as const,
  detail: (id: number) => [...queryHistoryKeys.all, 'detail', id] as const,
  stats: (days: QueryStatsPeriod) => [...queryHistoryKeys.all, 'stats', days] as const,
};

export function useQueryRuns(filters: QueryRunFilters = {}, enabled = true) {
  return useQuery({
    queryKey: queryHistoryKeys.list(filters),
    queryFn: () => queryHistoryApi.list(filters),
    staleTime: 0,
    enabled,
  });
}

/**
 * One run in full. Disabled until an id is picked — the statement is fetched
 * on demand, never prefetched for a list the user may never click.
 */
export function useQueryRun(id: number | null) {
  return useQuery({
    queryKey: queryHistoryKeys.detail(id ?? 0),
    queryFn: () => queryHistoryApi.detail(id as number),
    staleTime: 0,
    enabled: id !== null,
  });
}

export function useQueryRunStats(days: QueryStatsPeriod, enabled = true) {
  return useQuery({
    queryKey: queryHistoryKeys.stats(days),
    queryFn: () => queryHistoryApi.stats(days),
    staleTime: STATS_STALE_MS,
    enabled,
  });
}
