import { api } from '@/lib/http';
import type { SqlSnippet, SqlSnippetPayload } from './types';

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

  remove: (ulid: string) => api.delete<null>(`${BASE}/${ulid}`),
};
