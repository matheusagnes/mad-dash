import { api, http } from '@/lib/http';
import type {
  QueryRun,
  QueryRunDetail,
  QueryRunFilters,
  QueryRunListResult,
  QueryRunStats,
  QueryStatsPeriod,
} from './types';

const BASE = '/api/v1/query-runs';

/** Only meaningful filters travel, so the default list stays one cache entry. */
function queryString(filters: QueryRunFilters): string {
  const params = new URLSearchParams();

  const set = (key: string, value: string | number | null | undefined) => {
    if (value !== null && value !== undefined && value !== '') params.set(key, String(value));
  };

  set('dataSource', filters.dataSource);
  set('user', filters.user);
  set('status', filters.status);
  set('source', filters.source);
  set('search', filters.search);
  set('minMs', filters.minMs);
  set('maxMs', filters.maxMs);
  set('from', filters.from);
  set('to', filters.to);
  if (filters.sort && filters.sort !== 'recent') params.set('sort', filters.sort);
  set('perPage', filters.perPage);
  if (filters.page && filters.page > 1) params.set('page', String(filters.page));

  const query = params.toString();
  return query === '' ? '' : `?${query}`;
}

export const queryHistoryApi = {
  list: async (filters: QueryRunFilters = {}): Promise<QueryRunListResult> => {
    const envelope = await http<QueryRun[]>(`${BASE}${queryString(filters)}`);
    return {
      runs: envelope.data,
      meta: (envelope.meta ?? {
        page: 1,
        perPage: 25,
        total: envelope.data.length,
      }) as QueryRunListResult['meta'],
    };
  },

  /** The ONE endpoint that returns SQL, and only to the run's author or an admin. */
  detail: (id: number) => api.get<QueryRunDetail>(`${BASE}/${id}`),

  /** Admin only; a non-admin gets a 403 the panel reports rather than hides. */
  stats: (days: QueryStatsPeriod) => api.get<QueryRunStats>(`${BASE}/stats?days=${days}`),
};
