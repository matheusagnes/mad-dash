// Files with all the rows of a table. The server makes them in the background.
import { type AskedWidget, asked } from '@/features/dashboards/api';
import { api, getBlob } from '@/lib/http';

export const EXPORT_FORMATS = ['xlsx', 'csv', 'json', 'pdf'] as const;
export type ExportFormat = (typeof EXPORT_FORMATS)[number];

export interface TableExport {
  ulid: string;
  widgetUlid: string;
  name: string;
  format: ExportFormat;
  /** Numbers as they are stored, and not as the screen shows them. */
  raw: boolean;
  status: 'waiting' | 'running' | 'ready' | 'failed';
  rows: number;
  /** Of the table. Some databases take too long to say. */
  total: number | null;
  bytes: number;
  /** The table has more rows than a file may have. */
  truncated: boolean;
  /** An error code. */
  error: string | null;
  expiresAt: string;
  createdAt: string;
}

export interface NewExport {
  format: ExportFormat;
  raw: boolean;
  locale: string;
}

export const isUnfinished = ({ status }: TableExport) =>
  status === 'waiting' || status === 'running';

const root = '/api/v1/exports';

export const exportsApi = {
  list: () => api.get<TableExport[]>(root),
  create: ({ widget, params, dashUlid, mode, filters, reading }: AskedWidget, chosen: NewExport) =>
    api.post<TableExport>(`/api/v1/widgets/${widget}/exports`, {
      ...asked(params, dashUlid, mode, filters ?? {}, reading ?? {}),
      ...chosen,
    }),
  file: (ulid: string) => getBlob(`${root}/${ulid}/file`),
  delete: (ulid: string) => api.delete<void>(`${root}/${ulid}`),
};
