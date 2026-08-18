import { api, http } from '@/lib/http';
import type { TrashFilters, TrashItem, TrashListResult, TrashRestoreResult } from './types';

const BASE = '/api/v1/trash';

/** Only non-empty filters are sent, so the unfiltered list stays one key. */
function queryString(filters: TrashFilters): string {
  const params = new URLSearchParams();
  if (filters.type) params.set('type', filters.type);
  if (filters.search) params.set('search', filters.search);
  if (filters.page && filters.page > 1) params.set('page', String(filters.page));
  const query = params.toString();
  return query === '' ? '' : `?${query}`;
}

export const trashApi = {
  /**
   * The listing reads `meta` as well as `data` — the retention window lives
   * there, so it goes through `http` rather than the unwrapping `api.get`.
   */
  list: async (filters: TrashFilters = {}): Promise<TrashListResult> => {
    const envelope = await http<TrashItem[]>(`${BASE}${queryString(filters)}`);
    return {
      items: envelope.data,
      meta: (envelope.meta ?? {
        page: 1,
        perPage: 25,
        total: envelope.data.length,
        retentionDays: 30,
        types: [],
      }) as TrashListResult['meta'],
    };
  },

  restore: (type: string, ulid: string) =>
    api.post<TrashRestoreResult>(`${BASE}/${type}/${ulid}/restore`),

  /** Permanent. Admin-only server-side; the UI confirms by typed name. */
  destroy: (type: string, ulid: string) => api.delete<null>(`${BASE}/${type}/${ulid}`),
};
