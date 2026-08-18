// REST client for CSV uploads. One endpoint, multipart — the file is streamed
// and parsed SERVER-side; nothing the browser parsed is ever sent along.
import { api } from '@/lib/http';
import type { CsvUploadPayload, CsvUploadResult } from './types';

export const uploadsApi = {
  csv: ({ file, table, mode }: CsvUploadPayload) => {
    const form = new FormData();
    form.append('file', file);
    form.append('table', table);
    form.append('mode', mode);

    return api.post<CsvUploadResult>('/api/v1/uploads/csv', form);
  },
};
