/**
 * Table metadata API client.
 *
 * The MAP endpoint is the one every non-admin screen calls (the data browser,
 * the model builder, the schema tree): one request per connection, cached
 * server-side, keyed by physical name. Everything else is the admin editor and
 * answers 403 for anyone below admin.
 */
import { api, http } from '@/lib/http';
import type {
  MetadataColumnsPayload,
  MetadataMap,
  MetadataMapMeta,
  MetadataOrphans,
  MetadataPageMeta,
  MetadataTableRow,
  MetadataUpdate,
} from './types';

const BASE = '/api/v1/metadata/datasources';

function connection(ulid: string): string {
  return `${BASE}/${encodeURIComponent(ulid)}`;
}

export const metadataApi = {
  /** The whole connection's overrides — one request, readable by any member. */
  map: async (ulid: string): Promise<{ map: MetadataMap; meta: MetadataMapMeta }> => {
    const envelope = await http<MetadataMap>(connection(ulid), { method: 'GET' });

    return {
      map: envelope.data,
      meta: (envelope.meta ?? {
        orphanedTables: 0,
        orphanedColumns: 0,
        fingerprint: 'none',
      }) as unknown as MetadataMapMeta,
    };
  },

  tables: async (
    ulid: string,
    filters: { q?: string; hidden?: string; page?: number; perPage?: number },
  ): Promise<{ tables: MetadataTableRow[]; meta: MetadataPageMeta }> => {
    const params = new URLSearchParams();
    if (filters.q) params.set('q', filters.q);
    if (filters.hidden && filters.hidden !== 'all') params.set('hidden', filters.hidden);
    if (filters.page) params.set('page', String(filters.page));
    if (filters.perPage) params.set('perPage', String(filters.perPage));

    const envelope = await http<MetadataTableRow[]>(
      `${connection(ulid)}/tables?${params.toString()}`,
      { method: 'GET' },
    );

    return {
      tables: envelope.data,
      meta: (envelope.meta ?? { page: 1, perPage: 0, total: 0 }) as unknown as MetadataPageMeta,
    };
  },

  columns: (ulid: string, table: string) =>
    api.get<MetadataColumnsPayload>(
      `${connection(ulid)}/columns?table=${encodeURIComponent(table)}`,
    ),

  orphans: (ulid: string) => api.get<MetadataOrphans>(`${connection(ulid)}/orphans`),

  /** One table's patch — table attributes and/or a list of column patches. */
  update: (ulid: string, payload: MetadataUpdate) =>
    api.put<{ table: unknown; columns: unknown[] }>(connection(ulid), payload),

  /** "Restaurar padrão": the whole table, or one column of it. */
  reset: (ulid: string, table: string, column?: string) => {
    const params = new URLSearchParams({ table });
    if (column) params.set('column', column);

    return api.delete<void>(`${connection(ulid)}?${params.toString()}`);
  },

  pruneOrphans: (ulid: string) =>
    api.delete<{ tables: number; columns: number }>(`${connection(ulid)}/orphans`),
};
