import { api } from '@/lib/http';
import type {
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
  toolCatalog: () => api.get<McpToolCatalog>(`${BASE}/tool-catalog`),
  tokens: () => api.get<McpToken[]>(`${BASE}/tokens`),

  /** Admin-only. The response carries the plaintext secret exactly once. */
  createToken: (payload: McpTokenPayload) => api.post<McpTokenCreated>(`${BASE}/tokens`, payload),

  revokeToken: (id: number) => api.delete<void>(`${BASE}/tokens/${id}`),

  logs: (id: number) => api.get<McpLog[]>(`${BASE}/tokens/${id}/logs`),
};
