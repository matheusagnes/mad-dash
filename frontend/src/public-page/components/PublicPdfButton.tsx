// The dashboard in PDF, for who only has the link. The server makes it, with the filters as
// they are now.
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { downloadBlob } from '@/lib/download';
import { exportFileName } from '@/shared/export/filename';
import { FileFailed } from '@/shared/export/follow';
import { PublicApiError } from '../api';
import { usePublicStore } from '../store';
import { PIcon } from './icons';

const SAID: Record<string, string> = {
  'download.forbidden': 'pdf.unavailable',
  'export.no_pdf': 'pdf.unavailable',
  'export.too_large': 'pdf.tooLarge',
  'export.too_many': 'pdf.busy',
  'rate_limit.exceeded': 'pdf.busy',
};

export function PublicPdfButton() {
  const { t, i18n } = useTranslation('pub');
  const name = usePublicStore((s) => s.dashboard?.name);
  const mayDownload = usePublicStore((s) => s.dashboard?.downloads !== false);
  const pdf = usePublicStore((s) => s.pdf);
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const waiting = useRef<AbortController | null>(null);

  useEffect(() => () => waiting.current?.abort(), []);

  if (name === undefined || !mayDownload) return null;

  const run = async () => {
    if (waiting.current) return;
    const { signal } = (waiting.current = new AbortController());
    setProblem(null);
    setProgress({ done: 0, total: 0 });
    try {
      const file = await pdf(
        i18n.language,
        ({ rows, total }) => setProgress({ done: rows, total: total ?? 0 }),
        signal,
      );
      downloadBlob(file, `${exportFileName(name)}.pdf`);
    } catch (error) {
      const code = error instanceof PublicApiError || error instanceof FileFailed ? error.code : '';
      setProblem(signal.aborted ? 'pdf.cancelled' : (SAID[code] ?? 'pdf.failed'));
    } finally {
      waiting.current = null;
      setProgress(null);
    }
  };

  if (progress !== null) {
    return (
      <span className="pub-pdf" role="status" aria-live="polite">
        <span className="pub-pdf-progress">
          {progress.total > 0 ? t('pdf.progress', progress) : t('pdf.waiting')}
        </span>
        <button type="button" className="embed-btn" onClick={() => waiting.current?.abort()}>
          {t('pdf.cancel')}
        </button>
      </span>
    );
  }

  return (
    <span className="pub-pdf">
      {problem !== null && (
        <span className="pub-pdf-error" role="alert">
          {t(problem)}
        </span>
      )}
      <button type="button" className="embed-btn" onClick={() => void run()}>
        <PIcon name="file" size={12} />
        {t('pdf.button')}
      </button>
    </span>
  );
}
