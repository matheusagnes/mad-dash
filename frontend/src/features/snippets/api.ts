import { api } from '@/lib/http';
import type { SnippetParam, SqlSnippet, SqlSnippetPayload } from './types';

const BASE = '/api/v1/snippets';

export const snippetsApi = {
  /**
   * `search` is matched server-side against name and description. It is sent
   * only when non-empty so the unfiltered list stays one cache entry.
   */
  list: (search = '') =>
    api.get<SqlSnippet[]>(search === '' ? BASE : `${BASE}?search=${encodeURIComponent(search)}`),

  create: (payload: SqlSnippetPayload) => api.post<SqlSnippet>(BASE, payload),

  update: (ulid: string, payload: Partial<SqlSnippetPayload>) =>
    api.patch<SqlSnippet>(`${BASE}/${ulid}`, payload),

  /** The SQL with the tables and the columns that the person chose, between the quotes of the database. */
  write: (ulid: string, dataSourceUlid: string, names: Record<string, string>) =>
    api.post<{ sql: string; params: SnippetParam[] }>(`${BASE}/${ulid}/write`, {
      dataSourceUlid,
      names,
    }),

  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),
};
