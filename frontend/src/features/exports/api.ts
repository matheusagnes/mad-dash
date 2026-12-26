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

/** A file that stays as it was made, for whoever may read the same rows. */
export interface ClosedReport {
  ulid: string;
  name: string;
  format: ExportFormat;
  rows: number;
  bytes: number;
  truncated: boolean;
  /** The ones that leave only some of the rows in it, in words. */
  filters: string[];
  /** Null after they left. */
  closedBy: { ulid: string; name: string } | null;
  closedAt: string;
}

export interface NewExport {
  format: ExportFormat;
  raw: boolean;
  locale: string;
}

export const isUnfinished = ({ status }: ExportedFile) =>
  status === 'waiting' || status === 'running';

const root = '/api/v1/exports';
const shelf = (widget: string) => `/api/v1/widgets/${widget}/closed-reports`;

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
  close: (ulid: string, name: string) => api.post<ClosedReport>(`${root}/${ulid}/close`, { name }),
  closed: (widget: string) =>
    api.get<{ reports: ClosedReport[]; mayClose: boolean }>(shelf(widget)),
  closedFile: (widget: string, ulid: string) => getBlob(`${shelf(widget)}/${ulid}/file`),
  deleteClosed: (widget: string, ulid: string) => api.delete<void>(`${shelf(widget)}/${ulid}`),
};
