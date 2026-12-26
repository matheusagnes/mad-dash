// Files with all the rows of a table, or with a whole dashboard. The server makes them in the background.
import { type AskedWidget, asked } from '@/features/dashboards/api';
import { api, getBlob } from '@/lib/http';
import type { FileInTheMaking } from '@/shared/export/follow';
import type { FilterValues } from '@/shared/filters/filters';

export const EXPORT_FORMATS = ['xlsx', 'csv', 'pdf', 'html', 'ods', 'rtf', 'xls', 'json'] as const;
/** A file of Word only comes out of a template. */
export type ExportFormat = (typeof EXPORT_FORMATS)[number] | 'docx';

/** What a whole dashboard may be. */
export type DashboardFormat = Extract<ExportFormat, 'pdf' | 'xlsx'>;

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
  /** The template to fill. */
  document?: string;
}

export const isUnfinished = ({ status }: ExportedFile) =>
  status === 'waiting' || status === 'running';

/** Sheets of labels. Sizes are in millimeters, and the one of the letters in points. */
export interface Labels {
  paper: 'a4' | 'letter' | 'roll';
  columns: number;
  rows: number;
  width: number;
  height: number;
  top: number;
  left: number;
  gapX: number;
  gapY: number;
  size: number;
  center: boolean;
  border: boolean;
  lines: string[];
  code?: 'qr' | 'barcode';
  /** The column that the code has, and the one that says how many of each. */
  of?: string;
  copies?: string;
}

/** Makes documents from the rows of a table: a file of Word, or labels. */
export interface DocumentTemplate {
  ulid: string;
  name: string;
  kind: 'word' | 'labels';
  /** Only for who may change them. */
  labels?: Labels;
}

export interface NewTemplate {
  ulid?: string;
  name: string;
  file?: File;
  labels?: Labels;
}

const root = '/api/v1/exports';
const templates = (widget: string) => `/api/v1/widgets/${widget}/documents`;

function templateBody({ name, file, labels }: NewTemplate) {
  if (!file) return labels ? { name, labels } : { name };
  const form = new FormData();
  form.append('name', name);
  form.append('file', file);
  return form;
}
const shelf = (widget: string) => `/api/v1/widgets/${widget}/closed-reports`;

export const exportsApi = {
  list: () => api.get<ExportedFile[]>(root),
  create: ({ widget, params, dashUlid, mode, filters, reading }: AskedWidget, chosen: NewExport) =>
    api.post<ExportedFile>(`/api/v1/widgets/${widget}/exports`, {
      ...asked(params, dashUlid, mode, filters ?? {}, reading ?? {}),
      ...chosen,
    }),
  createOfDashboard: (
    ulid: string,
    format: DashboardFormat,
    filters: FilterValues,
    locale: string,
  ) => api.post<ExportedFile>(`/api/v1/dashboards/${ulid}/exports`, { format, filters, locale }),
  find: (ulid: string) => api.get<ExportedFile>(`${root}/${ulid}`),
  file: (ulid: string) => getBlob(`${root}/${ulid}/file`),
  delete: (ulid: string) => api.delete<void>(`${root}/${ulid}`),
  close: (ulid: string, name: string) => api.post<ClosedReport>(`${root}/${ulid}/close`, { name }),
  closed: (widget: string) =>
    api.get<{ reports: ClosedReport[]; mayClose: boolean }>(shelf(widget)),
  closedFile: (widget: string, ulid: string) => getBlob(`${shelf(widget)}/${ulid}/file`),
  templates: (widget: string) =>
    api.get<{ documents: DocumentTemplate[]; mayEdit: boolean; asPdf: boolean }>(templates(widget)),
  templateFields: (widget: string) => api.get<string[]>(`${templates(widget)}/fields`),
  saveTemplate: (widget: string, { ulid, ...template }: NewTemplate) =>
    ulid
      ? api.patch<DocumentTemplate>(`${templates(widget)}/${ulid}`, templateBody(template))
      : api.post<DocumentTemplate>(templates(widget), templateBody(template)),
  starter: (widget: string, locale: string) =>
    getBlob(`${templates(widget)}/starter?locale=${encodeURIComponent(locale)}`),
  templateFile: (widget: string, ulid: string) => getBlob(`${templates(widget)}/${ulid}/file`),
  deleteTemplate: (widget: string, ulid: string) =>
    api.delete<void>(`${templates(widget)}/${ulid}`),
  deleteClosed: (widget: string, ulid: string) => api.delete<void>(`${shelf(widget)}/${ulid}`),
};
