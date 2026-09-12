import { useIsFetching, useQueryClient, type Query } from '@tanstack/react-query';

/** Refresh only this dashboard's reading results. Drafts and other dashboards
 * keep their cache; inactive filter/tab variants become stale for their next use. */
export function useDashboardRefresh(ulid: string) {
  const client = useQueryClient();
  const predicate = ({ queryKey }: Query) =>
    queryKey[0] === 'widgets' &&
    queryKey[2] === 'render' &&
    queryKey[4] === ulid &&
    queryKey[5] === null;
  const fetching = useIsFetching({ predicate });
  return {
    refreshing: fetching > 0,
    refresh: () => client.invalidateQueries({ predicate }),
  };
}
