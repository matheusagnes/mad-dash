// Files with all the rows of a table, or with a whole dashboard. The server makes them in the background.
import { type AskedWidget, asked } from '@/features/dashboards/api';
import { api, getBlob } from '@/lib/http';
import type { FileInTheMaking } from '@/shared/export/follow';
import type { FilterValues } from '@/shared/filters/filters';

export const EXPORT_FORMATS = ['xlsx', 'csv', 'json', 'pdf', 'html'] as const;
export type ExportFormat = (typeof EXPORT_FORMATS)[number];

export interface ExportedFile extends FileInTheMaking {
  /** Null for a whole dashboard. */
  widgetUlid: string | null;
  dashboardUlid: string | null;
  name: string;
  format: ExportFormat;
  /** Numbers as they are stored, and not as the screen shows them. */
  raw: boolean;
  bytes: number;
  /** The table has more rows than a file may have. */
  truncated: boolean;
  expiresAt: string;
  createdAt: string;
}

export interface NewExport {
  format: ExportFormat;
  raw: boolean;
  locale: string;
}

export const isUnfinished = ({ status }: ExportedFile) =>
  status === 'waiting' || status === 'running';

const root = '/api/v1/exports';

export const exportsApi = {
  list: () => api.get<ExportedFile[]>(root),
  create: ({ widget, params, dashUlid, mode, filters, reading }: AskedWidget, chosen: NewExport) =>
    api.post<ExportedFile>(`/api/v1/widgets/${widget}/exports`, {
      ...asked(params, dashUlid, mode, filters ?? {}, reading ?? {}),
      ...chosen,
    }),
  createOfDashboard: (ulid: string, filters: FilterValues, locale: string) =>
    api.post<ExportedFile>(`/api/v1/dashboards/${ulid}/exports`, { filters, locale }),
  find: (ulid: string) => api.get<ExportedFile>(`${root}/${ulid}`),
  file: (ulid: string) => getBlob(`${root}/${ulid}/file`),
  delete: (ulid: string) => api.delete<void>(`${root}/${ulid}`),
};
