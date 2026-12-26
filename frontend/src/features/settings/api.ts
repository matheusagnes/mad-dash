import { api } from '@/lib/http';
import type {
  CachePolicyPayload,
  CachePolicyState,
  CurrentOrganization,
  OrganizationPayload,
  WarmResult,
} from './types';

const BASE = '/api/v1/organizations';
const CACHE = '/api/v1/cache';

export const settingsApi = {
  /** The organization the caller is currently working in. */
  organization: () => api.get<CurrentOrganization>(`${BASE}/current`),

  /** Admin-only; a viewer gets a 403 that surfaces as an error message. */
  updateOrganization: (payload: OrganizationPayload) =>
    api.patch<CurrentOrganization>(`${BASE}/current`, payload),

  /**
   * Every IANA identifier the server accepts, common zones FIRST
   * (America/Sao_Paulo, other BR zones, UTC, US, EU, Asia…). Server-owned on
   * purpose: a hardcoded bundle list would drift from the validator.
   */
  timezones: () => api.get<string[]>(`${BASE}/timezones`),
};

/**
 * Cache policies. Every GET returns `{policy, effective}` — the level's own
 * document and the one that actually applies — so a screen can show both what
 * was set here and what is inherited from where.
 *
 * Reads are open to any member; the organization default is admin-only and the
 * other two are editor-only, enforced server-side.
 */
export const cacheApi = {
  organization: () => api.get<CachePolicyState>(`${CACHE}/organization`),
  updateOrganization: (payload: CachePolicyPayload) =>
    api.put<CachePolicyState>(`${CACHE}/organization`, payload),

  dataSource: (ulid: string) => api.get<CachePolicyState>(`${CACHE}/datasources/${ulid}`),
  updateDataSource: (ulid: string, payload: CachePolicyPayload) =>
    api.put<CachePolicyState>(`${CACHE}/datasources/${ulid}`, payload),

  dashboard: (ulid: string) => api.get<CachePolicyState>(`${CACHE}/dashboards/${ulid}`),
  updateDashboard: (ulid: string, payload: CachePolicyPayload) =>
    api.put<CachePolicyState>(`${CACHE}/dashboards/${ulid}`, payload),

  /** Leaves aside every kept answer: of the organization, one connection or one dashboard. */
  clear: (of: string) => api.post<{ clearedAt: string }>(`${CACHE}/${of}/clear`),

  /** Runs inline and answers with the counts. */
  warmDashboard: (ulid: string) => api.post<WarmResult>(`${CACHE}/dashboards/${ulid}/warm`),
};
