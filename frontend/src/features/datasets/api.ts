/**
 * Datasets API client — kept thin: the backend CRUD lands after this UI, so
 * every call maps 1:1 onto the plan contract and nothing else.
 *
 * - GET/POST   /api/v1/datasets
 * - GET/PATCH/DELETE /api/v1/datasets/{ulid}
 * - POST       /api/v1/datasets/probe  {dataSourceUlid, sql, params?}
 *              → {data:{columns:[{name,type}], rows(≤20)}, meta}
 * - POST       /api/v1/datasets/{ulid}/preview  {query:{dimensions,metrics,
 *              filters,orderBy,limit}} → {data:{columns,rows}, meta}
 */
import { api, http } from '@/lib/http';
import type {
  AnyDatasetDefinition,
  Dataset,
  DatasetCreatePayload,
  DatasetPreviewData,
  DatasetPreviewMeta,
  DatasetPreviewQuery,
  DatasetPreviewResult,
  DatasetProbeData,
  DatasetProbePayload,
  DatasetProbeResult,
  DatasetUpdatePayload,
} from './types';

const BASE = '/api/v1/datasets';

export const datasetsApi = {
  /** `collection`: '' = every model, 'none' = uncollected, else a ulid. */
  /** `governance` narrows to my stars and/or officially verified models. */
  list: (collection = '', governance: { favorite?: boolean; verified?: boolean } = {}) => {
    const params = new URLSearchParams();
    if (collection) params.set('collection', collection);
    if (governance.favorite) params.set('favorite', '1');
    if (governance.verified) params.set('verified', '1');
    const qs = params.toString();

    return api.get<Dataset[]>(qs ? `${BASE}?${qs}` : BASE);
  },

  get: (ulid: string) => api.get<Dataset>(`${BASE}/${ulid}`),

  create: (payload: DatasetCreatePayload) => api.post<Dataset>(BASE, payload),

  update: (ulid: string, payload: DatasetUpdatePayload) =>
    api.patch<Dataset>(`${BASE}/${ulid}`, payload),

  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),

  /**
   * POST …/probe — runs the DRAFT base SQL against a data source (≤20 sample
   * rows) and returns the result-set columns; powers "Detectar campos" in the
   * sql-mode builder. Envelope kept whole for the results grid meta.
   */
  probe: async (payload: DatasetProbePayload): Promise<DatasetProbeResult> => {
    const envelope = await http<DatasetProbeData>(`${BASE}/probe`, {
      method: 'POST',
      body: payload,
    });
    return { data: envelope.data, meta: (envelope.meta ?? {}) as DatasetPreviewMeta };
  },

  /**
   * POST …/preview — runs the query spec against the dataset (≤100
   * rows server-side). Uses http() directly because the UI renders the meta
   * (rowCount / truncated / execMs) alongside the rows.
   */
  preview: async (
    ulid: string,
    query: DatasetPreviewQuery,
    /** The draft to try. Without one, the saved model answers. */
    definition?: AnyDatasetDefinition,
  ): Promise<DatasetPreviewResult> => {
    const envelope = await http<DatasetPreviewData>(`${BASE}/${ulid}/preview`, {
      method: 'POST',
      body: { query, ...(definition ? { definition } : {}) },
    });
    return { data: envelope.data, meta: (envelope.meta ?? {}) as DatasetPreviewMeta };
  },

  /**
   * GET …/field-values?field= — SELECT DISTINCT (≤200, cached server-side).
   * Feeds dashboard global filters whose options come from a dataset field.
   */
  fieldValues: (ulid: string, field: string, limit?: number) =>
    api.get<{ field: string; values: Array<string | number | boolean | null> }>(
      `${BASE}/${ulid}/field-values?field=${encodeURIComponent(field)}${
        limit !== undefined ? `&limit=${limit}` : ''
      }`,
    ),
};
