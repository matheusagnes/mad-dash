// Asks for a whole dashboard in PDF, waits for it and saves it.
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { downloadBlob } from '@/lib/download';
import { ApiError } from '@/lib/http';
import { exportFileName } from '@/shared/export/filename';
import { FileFailed, followFile } from '@/shared/export/follow';
import type { FilterValues } from '@/shared/filters/filters';
import { toast } from '@/shared/ui/sonner';
import { exportsApi } from './api';
import { exportsKey } from './queries';

/** Of the cards. Total is zero while the file waits for its turn. */
export interface PdfProgress {
  done: number;
  total: number;
}

export function useDashboardPdf(dashUlid: string) {
  const { t, i18n } = useTranslation('dash');
  const client = useQueryClient();
  const [progress, setProgress] = useState<PdfProgress | null>(null);
  const waiting = useRef<AbortController | null>(null);

  // Who leaves finds the file in the list of exports, so it is not thrown away.
  useEffect(() => () => waiting.current?.abort('left'), [dashUlid]);

  const start = async (filters: FilterValues) => {
    if (waiting.current) return;
    const { signal } = (waiting.current = new AbortController());
    setProgress({ done: 0, total: 0 });
    let ulid: string | undefined;
    try {
      const asked = await exportsApi.createOfDashboard(dashUlid, filters, i18n.language);
      ulid = asked.ulid;
      void client.invalidateQueries({ queryKey: exportsKey });
      const file = await followFile(
        asked,
        exportsApi.find,
        ({ rows, total }) => setProgress({ done: rows, total: total ?? 0 }),
        signal,
      );
      downloadBlob(await exportsApi.file(file.ulid), `${exportFileName(file.name)}.pdf`);
      toast.success(t('pdf.done'));
    } catch (error) {
      if (!signal.aborted) {
        const code = error instanceof ApiError || error instanceof FileFailed ? error.code : '';
        toast.error(t(`errors:${code}`, { defaultValue: t('pdf.failed') }));
      } else if (signal.reason !== 'left') {
        if (ulid) await exportsApi.delete(ulid).catch(() => undefined);
        toast.info(t('pdf.cancelled'));
      }
    } finally {
      waiting.current = null;
      setProgress(null);
      void client.invalidateQueries({ queryKey: exportsKey });
    }
  };

  return { progress, start, cancel: () => waiting.current?.abort('cancelled') };
}
