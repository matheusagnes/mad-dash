import { api } from '@/lib/http';
import type { UsagePeriod, UsageSummary } from './types';

export const usageApi = {
  /**
   * Admin-only; a non-admin gets a 403 that the panel reports rather than
   * swallows — the gate is enforced server-side and the UI only mirrors it.
   */
  summary: (days: UsagePeriod) => api.get<UsageSummary>(`/api/v1/usage/summary?days=${days}`),
};
