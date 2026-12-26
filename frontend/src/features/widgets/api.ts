/**
 * Widgets API — CRUD (+ preview and the SQL studio run).
 * list() and preview() go through http() directly because the UI needs the
 * meta member (pagination / rowCount·execMs·truncated) next to the data.
 */
import { api, http } from '@/lib/http';
import type {
  PageMeta,
  PreviewMeta,
  PreviewResult,
  SqlRead,
  SqlRunResult,
  Widget,
  WidgetKind,
  WidgetListFilters,
  WidgetParam,
  WidgetPayload,
  WidgetSpec,
  WidgetSummary,
} from './types';

const BASE = '/api/v1/widgets';

export interface SqlRun {
  sql: string;
  params?: WidgetParam[];
  reads?: SqlRead[];
}

export const widgetsApi = {
  list: async (
    filters: WidgetListFilters = {},
  ): Promise<{ widgets: WidgetSummary[]; meta: PageMeta }> => {
    const params = new URLSearchParams();
    if (filters.kind) params.set('kind', filters.kind);
    if (filters.search) params.set('search', filters.search);
    if (filters.collection) params.set('collection', filters.collection);
    if (filters.favorite) params.set('favorite', '1');
    if (filters.page) params.set('page', String(filters.page));
    if (filters.perPage) params.set('perPage', String(filters.perPage));
    const qs = params.toString();
    const envelope = await http<WidgetSummary[]>(`${BASE}${qs ? `?${qs}` : ''}`, {
      method: 'GET',
    });
    return { widgets: envelope.data, meta: (envelope.meta ?? {}) as unknown as PageMeta };
  },

  get: (ulid: string) => api.get<Widget>(`${BASE}/${ulid}`),

  create: (payload: WidgetPayload) => api.post<Widget>(BASE, payload),

  update: (ulid: string, payload: Partial<WidgetPayload>) =>
    api.patch<Widget>(`${BASE}/${ulid}`, payload),

  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),

  /**
   * POST /widgets/preview — renders an UNSAVED spec (never persisted).
   * kind=sql sends dataSourceUlid; kind=model sends datasetUlid.
   */
  preview: async (input: {
    dataSourceUlid?: string;
    datasetUlid?: string;
    kind: WidgetKind;
    spec: WidgetSpec;
    params?: Record<string, unknown>;
  }): Promise<PreviewResult> => {
    const envelope = await http<{
      block: PreviewResult['block'];
      columns: PreviewResult['columns'];
    }>(`${BASE}/preview`, { method: 'POST', body: input });
    return {
      block: envelope.data.block,
      // The columns of a model have the key of the query and the name that people gave them.
      columns: envelope.data.columns.map((c) => ({ ...c, name: c.ref ?? c.name })),
      meta: (envelope.meta ?? {}) as unknown as PreviewMeta,
    };
  },

  /** The cover, if there is one, and the first page of a report that was not saved, as images. */
  previewReport: (
    input: { kind: WidgetKind; spec: WidgetSpec; name: string; locale: string } & (
      | { dataSourceUlid: string }
      | { datasetUlid: string }
    ),
    signal?: AbortSignal,
  ) => http<{ pages: string[] }>(`${BASE}/preview/report`, { method: 'POST', body: input, signal }),

  /** POST /datasources/{ulid}/query — the explicit "Run" of the SQL tab, with the defaults. */
  runQuery: (dataSourceUlid: string, asked: SqlRun) =>
    api.post<SqlRunResult>(`/api/v1/datasources/${dataSourceUlid}/query`, asked),

  /** The assistant writes a SELECT, or corrects the one that is there. It runs nothing. */
  draftSql: (dataSourceUlid: string, asked: { ask?: string; sql: string; error?: string }) =>
    api.post<{ sql: string }>(`/api/v1/datasources/${dataSourceUlid}/draft`, asked),
};
