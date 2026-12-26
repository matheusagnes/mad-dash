// The dashboard in PDF, for who has no account. The server makes it, with the filters as they
// are now.
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { downloadBlob } from '@/lib/download';
import { exportFileName } from './filename';
import type { FileInTheMaking } from './follow';

const SAID: Record<string, string> = {
  'download.forbidden': 'unavailable',
  'export.no_pdf': 'unavailable',
  'export.too_large': 'tooLarge',
  'export.too_many': 'busy',
  'rate_limit.exceeded': 'busy',
};

export function PdfButton({
  name,
  icon,
  make,
}: {
  /** The name of the dashboard. */
  name: string;
  icon: ReactNode;
  make: (
    locale: string,
    onProgress: (file: FileInTheMaking) => void,
    signal: AbortSignal,
  ) => Promise<Blob>;
}) {
  const { t, i18n } = useTranslation('pdf');
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const waiting = useRef<AbortController | null>(null);

  useEffect(() => () => waiting.current?.abort(), []);

  const run = async () => {
    if (waiting.current) return;
    const { signal } = (waiting.current = new AbortController());
    setProblem(null);
    setProgress({ done: 0, total: 0 });
    try {
      const file = await make(
        i18n.language,
        ({ rows, total }) => setProgress({ done: rows, total: total ?? 0 }),
        signal,
      );
      downloadBlob(file, `${exportFileName(name)}.pdf`);
    } catch (error) {
      const code = (error as { code?: string }).code ?? '';
      setProblem(signal.aborted ? 'cancelled' : (SAID[code] ?? 'failed'));
    } finally {
      waiting.current = null;
      setProgress(null);
    }
  };

  if (progress !== null) {
    return (
      <span className="embed-pdf" role="status" aria-live="polite">
        <span className="embed-pdf-progress">
          {progress.total > 0 ? t('progress', progress) : t('waiting')}
        </span>
        <button type="button" className="embed-btn" onClick={() => waiting.current?.abort()}>
          {t('cancel')}
        </button>
      </span>
    );
  }

  return (
    <span className="embed-pdf">
      {problem !== null && (
        <span className="embed-pdf-error" role="alert">
          {t(problem)}
        </span>
      )}
      <button type="button" className="embed-btn" onClick={() => void run()}>
        {icon}
        {t('button')}
      </button>
    </span>
  );
}
