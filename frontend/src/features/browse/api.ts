/**
 * Browse + X-ray API client.
 *
 * The list, preview and profile endpoints all carry a meaningful `meta`
 * member (pagination, truncation, why a profile is missing), so they go
 * through http() rather than the data-only `api` verbs.
 */
import { api, http } from '@/lib/http';
import type {
  BrowseDataSource,
  BrowsePageMeta,
  BrowseTableRow,
  ModelLabels,
  TableDictionary,
  TablePreview,
  TableProfile,
  XrayLabels,
  XrayResult,
  XrayRunInfo,
} from './types';

const BASE = '/api/v1/browse';

/** (connection, table) — the pair that addresses one table. */
export interface TableAddress {
  datasource: string;
  table: string;
}

function tableQuery({ datasource, table }: TableAddress): string {
  return `datasource=${encodeURIComponent(datasource)}&table=${encodeURIComponent(table)}`;
}

export const browseApi = {
  dataSources: () => api.get<BrowseDataSource[]>(`${BASE}/datasources`),

  /** Live introspection for a cold connection (throttled server-side). */
  sync: (ulid: string) =>
    api.post<BrowseDataSource>(`${BASE}/datasources/${encodeURIComponent(ulid)}/sync`),

  tables: async (filters: {
    datasource?: string;
    q?: string;
    library?: boolean;
    page?: number;
    perPage?: number;
  }): Promise<{ tables: BrowseTableRow[]; meta: BrowsePageMeta }> => {
    const params = new URLSearchParams();
    if (filters.datasource) params.set('datasource', filters.datasource);
    if (filters.q) params.set('q', filters.q);
    if (filters.library) params.set('library', '1');
    if (filters.page) params.set('page', String(filters.page));
    if (filters.perPage) params.set('perPage', String(filters.perPage));

    const envelope = await http<BrowseTableRow[]>(`${BASE}/tables?${params.toString()}`, {
      method: 'GET',
    });

    return {
      tables: envelope.data,
      meta: (envelope.meta ?? { page: 1, perPage: 0, total: 0 }) as unknown as BrowsePageMeta,
    };
  },

  dictionary: (address: TableAddress) =>
    api.get<TableDictionary>(`${BASE}/tables/dictionary?${tableQuery(address)}`),

  preview: async (address: TableAddress): Promise<TablePreview> => {
    const envelope = await http<Omit<TablePreview, 'meta'>>(
      `${BASE}/tables/preview?${tableQuery(address)}`,
      { method: 'GET' },
    );

    return { ...envelope.data, meta: (envelope.meta ?? {}) as TablePreview['meta'] };
  },

  profile: async (address: TableAddress): Promise<TableProfile> => {
    const envelope = await http<Omit<TableProfile, 'meta'>>(
      `${BASE}/tables/profile?${tableQuery(address)}`,
      { method: 'GET' },
    );

    return { ...envelope.data, meta: (envelope.meta ?? {}) as TableProfile['meta'] };
  },

  /**
   * "Criar modelo a partir desta tabela" — returns the saved model. `labels`
   * is the metric-naming vocabulary; without it the generated metrics read
   * "Sum of total" in a pt-BR studio.
   */
  createModel: (address: TableAddress & { name?: string; labels?: ModelLabels }) =>
    api.post<{ ulid: string; name: string }>(`${BASE}/models`, address),

  xray: async (
    payload: (TableAddress | { dataset: string }) & {
      name?: string;
      modelName?: string;
      labels?: XrayLabels;
    },
  ): Promise<XrayResult> => {
    const envelope = await http<{ ulid: string }>(`${BASE}/xray`, {
      method: 'POST',
      body: payload,
    });

    const meta = (envelope.meta ?? {}) as { xray?: XrayRunInfo };

    return {
      dashboardUlid: envelope.data.ulid,
      run: meta.xray as XrayRunInfo,
    };
  },

  xrayRun: (dashboardUlid: string) =>
    api.get<XrayRunInfo | null>(`${BASE}/xray/${encodeURIComponent(dashboardUlid)}`),

  discard: (dashboardUlid: string) =>
    api.delete<void>(`${BASE}/xray/${encodeURIComponent(dashboardUlid)}`),
};
