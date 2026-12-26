import { api } from '@/lib/http';
import type { TableAddress } from '@/features/browse/api';

export const KIT_IDS = [
  'sales',
  'invoicing',
  'receivables',
  'payables',
  'cash',
  'operations',
  'tickets',
  'people',
] as const;
export type KitId = (typeof KIT_IDS)[number];
export interface KitField {
  name: string;
  label: string;
  type: 'date' | 'datetime' | 'number' | 'string' | 'boolean';
}
/** Which kit, and the texts of the dashboard in the language of the person. */
export interface KitTexts {
  kit: KitId;
  name: string;
  description: string;
  labels: Record<string, string>;
  locale?: string;
  readerSource?: string;
}
export interface KitPayload extends TableAddress, KitTexts {
  mapping: { date: string; value: string; group?: string; status?: string };
  statusValue?: string;
  currency?: string;
}
const BASE = '/api/v1/browse/business-kits';
export const businessKitsApi = {
  fields: (address: TableAddress) =>
    api.get<KitField[]>(`${BASE}/fields?${new URLSearchParams({ ...address })}`),
  preview: (payload: KitPayload) =>
    api.post<{
      cards: {
        name: string;
        type: string;
        readerNotes?: { definition?: string; source?: string };
      }[];
    }>(`${BASE}/preview`, payload),
  create: (payload: KitPayload) => api.post<{ ulid: string }>(BASE, payload),
  example: (texts: KitTexts) => api.post<{ ulid: string }>(`${BASE}/example`, texts),
};
