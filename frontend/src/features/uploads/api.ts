// REST client for CSV uploads. One endpoint, multipart — the file is streamed
// and parsed SERVER-side; nothing the browser parsed is ever sent along.
import { api, http } from '@/lib/http';
import type {
  CsvUploadPayload,
  CsvUploadResult,
  SentTable,
  SpreadsheetPreview,
  UploadHistoryItem,
} from './types';

function uploadForm({ file, table, mode, sheet, types, reviewToken }: CsvUploadPayload) {
  const form = new FormData();
  form.append('file', file);
  form.append('table', table);
  form.append('mode', mode);
  if (sheet) form.append('sheet', sheet);
  if (types?.length) form.append('types', JSON.stringify(types));
  if (reviewToken) form.append('reviewToken', reviewToken);
  return form;
}

export const uploadsApi = {
  csv: (payload: CsvUploadPayload) =>
    api.post<CsvUploadResult>(
      payload.reviewToken ? '/api/v1/uploads/spreadsheet' : '/api/v1/uploads/csv',
      uploadForm(payload),
    ),
  preview: (payload: CsvUploadPayload) =>
    api.post<SpreadsheetPreview>('/api/v1/uploads/preview', uploadForm(payload)),
  tables: () => api.get<SentTable[]>('/api/v1/uploads/tables'),
  remove: (table: string) =>
    // The person saw what uses it before saying yes.
    api.delete<null>(`/api/v1/uploads/tables/${encodeURIComponent(table)}?anyway=1`),
  history: (page = 1) =>
    http<UploadHistoryItem[]>(`/api/v1/uploads/history?page=${page}`, { method: 'GET' }),
};
