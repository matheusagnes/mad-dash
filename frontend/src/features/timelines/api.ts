// REST client for timelines & events.
//
// Reading is open to every member (a viewer sees the markers on a dashboard,
// so hiding the list that explains them would only make them unexplainable);
// every write is editor+ server-side.
import { api, http } from '@/lib/http';
import type { PublicLink, PublicLinkPayload } from '@/features/dashboards/types';
import type {
  EventListResult,
  EventPayload,
  ImportResult,
  Timeline,
  TimelineEvent,
  TimelineListResult,
  TimelinePayload,
} from './types';

const BASE = '/api/v1/timelines';

const PAGE_META = { page: 1, perPage: 25, total: 0 };

export interface TimelineFilters {
  search?: string;
  archived?: boolean;
  page?: number;
}

/** Only non-empty filters are sent, so the unfiltered list stays one key. */
function queryString(filters: TimelineFilters): string {
  const params = new URLSearchParams();
  if (filters.search) params.set('search', filters.search);
  if (filters.archived) params.set('archived', '1');
  if (filters.page && filters.page > 1) params.set('page', String(filters.page));
  const query = params.toString();
  return query === '' ? '' : `?${query}`;
}

export const timelinesApi = {
  /** Reads `meta` as well as `data` (pagination), so it goes through `http`. */
  list: async (filters: TimelineFilters = {}): Promise<TimelineListResult> => {
    const envelope = await http<Timeline[]>(`${BASE}${queryString(filters)}`);
    return {
      items: envelope.data,
      meta: (envelope.meta ?? {
        ...PAGE_META,
        total: envelope.data.length,
      }) as TimelineListResult['meta'],
    };
  },

  create: (payload: TimelinePayload) => api.post<Timeline>(BASE, payload),

  update: (ulid: string, payload: Partial<TimelinePayload>) =>
    api.patch<Timeline>(`${BASE}/${ulid}`, payload),

  /** Soft delete — the timeline and its events land in the trash together. */
  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),

  links: (ulid: string) => api.get<PublicLink[]>(`${BASE}/${ulid}/public-links`),

  /** Makes the public link, or changes the one there is without another address. */
  saveLink: (ulid: string, payload: PublicLinkPayload) =>
    api.post<PublicLink>(`${BASE}/${ulid}/public-link`, payload),

  revokeLink: (ulid: string, customerUlid: string) =>
    api.delete<null>(
      `${BASE}/${ulid}/public-link${customerUlid === '' ? '' : `?customerUlid=${customerUlid}`}`,
    ),
};

export const timelineEventsApi = {
  list: async (timelineUlid?: string): Promise<EventListResult> => {
    const query = timelineUlid ? `?timeline=${timelineUlid}` : '';
    const envelope = await http<TimelineEvent[]>(`${BASE}/events${query}`);
    return {
      items: envelope.data,
      meta: (envelope.meta ?? {
        ...PAGE_META,
        total: envelope.data.length,
      }) as EventListResult['meta'],
    };
  },

  create: (timelineUlid: string, payload: EventPayload) =>
    api.post<TimelineEvent>(`${BASE}/${timelineUlid}/events`, payload),

  update: (ulid: string, payload: Partial<EventPayload> & { timeline?: string }) =>
    api.patch<TimelineEvent>(`${BASE}/events/${ulid}`, payload),

  remove: (ulid: string) => api.delete<null>(`${BASE}/events/${ulid}`),

  /**
   * Bulk import. Resolves with `{imported, skipped}` — a row whose date could
   * not be read comes back in `skipped` with its line number instead of
   * failing the whole request.
   */
  import: (timelineUlid: string, csv: string) =>
    api.post<ImportResult>(`${BASE}/${timelineUlid}/import`, { csv }),
};
