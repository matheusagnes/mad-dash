import { api } from '@/lib/http';
import type {
  McpAuthorization,
  McpConfig,
  McpLog,
  McpToken,
  McpTokenCreated,
  McpTokenPayload,
  McpToolCatalog,
} from './types';

const BASE = '/api/v1/mcp';

export const mcpApi = {
  config: () => api.get<McpConfig>(`${BASE}/config`),
  saveConfig: (payload: { everyone: boolean }) => api.put<McpConfig>(`${BASE}/config`, payload),
  toolCatalog: () => api.get<McpToolCatalog>(`${BASE}/tool-catalog`),
  tokens: () => api.get<McpToken[]>(`${BASE}/tokens`),

  /** Admin-only. The response carries the plaintext secret exactly once. */
  createToken: (payload: McpTokenPayload) => api.post<McpTokenCreated>(`${BASE}/tokens`, payload),

  authorization: (search: string) => api.get<McpAuthorization>(`${BASE}/authorization${search}`),
  authorize: (payload: Record<string, unknown>) =>
    api.post<{ goTo: string }>(`${BASE}/authorization`, payload),

  revokeToken: (id: number) => api.delete<void>(`${BASE}/tokens/${id}`),

  logs: (id: number) => api.get<McpLog[]>(`${BASE}/tokens/${id}/logs`),
};
