import { api, getBlob } from '@/lib/http';
import type {
  CachePolicyPayload,
  CachePolicyState,
  CurrentOrganization,
  ModelPlan,
  OrganizationPayload,
  WarmResult,
} from './types';

const BASE = '/api/v1/organizations';
const CACHE = '/api/v1/cache';
const SEMANTIC_CODE = '/api/v1/semantic-code';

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

  /** Runs inline and answers with the counts — see CachePolicyController. */
  warmDashboard: (ulid: string) => api.post<WarmResult>(`${CACHE}/dashboards/${ulid}/warm`),
};

function archiveForm(file: File, prune: boolean): FormData {
  const form = new FormData();
  form.append('file', file);
  if (prune) form.append('prune', '1');

  return form;
}

/**
 * Models as code. The archive is the SAME bytes `mad-dash:export` writes, so a
 * file downloaded here can be committed to a repository unchanged, and one
 * pulled out of a repository can be uploaded back.
 *
 * `plan` is a dry run and stores nothing server-side, which is why `apply`
 * sends the file again rather than referring to a staged upload: a staging
 * area would be a whole lifecycle (expiry, quotas, cleanup) bought for one
 * saved upload of a few kilobytes.
 */
export const semanticCodeApi = {
  archive: () => getBlob(`${SEMANTIC_CODE}/archive`),

  plan: (file: File, prune: boolean) =>
    api.post<ModelPlan>(`${SEMANTIC_CODE}/plan`, archiveForm(file, prune)),

  apply: (file: File, prune: boolean) =>
    api.post<ModelPlan>(`${SEMANTIC_CODE}/import`, archiveForm(file, prune)),
};
