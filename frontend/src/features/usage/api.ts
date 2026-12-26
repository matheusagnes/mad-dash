import { api, getBlob } from '@/lib/http';
import type { UsageFilters, UsageSummary } from './types';

const asked = (filters: UsageFilters) =>
  new URLSearchParams(
    Object.entries(filters).flatMap(([name, value]) => (value ? [[name, String(value)]] : [])),
  ).toString();

export const usageApi = {
  /**
   * Admin-only; a non-admin gets a 403 that the panel reports rather than
   * swallows — the gate is enforced server-side and the UI only mirrors it.
   */
  summary: (filters: UsageFilters) =>
    api.get<UsageSummary>(`/api/v1/usage/summary?${asked(filters)}`),

  /** Each time that somebody looked at something, as CSV. */
  file: (filters: UsageFilters) => getBlob(`/api/v1/usage/file?${asked(filters)}`),
};
