import { api, http } from '@/lib/http';
import type {
  ConnectionTestResult,
  CustomerDatabases,
  CustomerDatabasesPayload,
  DataSource,
  DataSourcePayload,
  DataSourceSchemaPayload,
  ReplacementPlan,
  SchemaMeta,
  SchemaResult,
} from './types';

const BASE = '/api/v1/datasources';

export const datasourcesApi = {
  list: () => api.get<DataSource[]>(BASE),

  get: (ulid: string) => api.get<DataSource>(`${BASE}/${ulid}`),

  /** The servers that the installation enters with its own identity in a cloud. */
  identity: () => api.get<{ hosts: string[] }>(`${BASE}/identity`),

  create: (payload: DataSourcePayload) => api.post<DataSource>(BASE, payload),

  update: (ulid: string, payload: Partial<DataSourcePayload>) =>
    api.patch<DataSource>(`${BASE}/${ulid}`, payload),

  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),

  databases: (ulid: string) => api.get<CustomerDatabases>(`${BASE}/${ulid}/databases`),

  saveDatabases: (ulid: string, payload: CustomerDatabasesPayload) =>
    api.put<CustomerDatabases>(`${BASE}/${ulid}/databases`, payload),

  planReplacement: (ulid: string, to: string) =>
    api.post<ReplacementPlan>(`${BASE}/${ulid}/replacement/plan`, { to }),

  replace: (ulid: string, payload: { to: string; review: string; allowBroken: boolean }) =>
    api.post<ReplacementPlan>(`${BASE}/${ulid}/replacement`, payload),

  /** POST …/test — multi-step connectivity check (dns → tcp → connect → query). */
  test: (ulid: string) => api.post<ConnectionTestResult>(`${BASE}/${ulid}/test`),

  /** The same for one that is not stored yet, and nothing of it is. */
  try: (payload: DataSourcePayload) => api.post<ConnectionTestResult>(`${BASE}/test`, payload),

  /**
   * GET …/schema — cached introspection; `refresh` bypasses the cache
   * (?refresh=1). Uses http() directly because the UI needs the meta
   * (cached / introspectedAt / tablesCount) alongside the schema.
   */
  schema: async (ulid: string, refresh = false): Promise<SchemaResult> => {
    const envelope = await http<DataSourceSchemaPayload>(
      `${BASE}/${ulid}/schema${refresh ? '?refresh=1' : ''}`,
      { method: 'GET' },
    );
    return { schema: envelope.data, meta: (envelope.meta ?? {}) as unknown as SchemaMeta };
  },
};
