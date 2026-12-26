// Follows a file that the server makes in the background until it is there.
import type { Sorts } from '@/shared/table/reading';

export interface FileInTheMaking {
  ulid: string;
  status: 'waiting' | 'running' | 'ready' | 'failed';
  /** How much of it is done: rows of a table, or cards of a dashboard. */
  rows: number;
  total: number | null;
  /** An error code. */
  error: string | null;
}

export class FileFailed extends Error {
  constructor(readonly code: string) {
    super(code);
    this.name = 'FileFailed';
  }
}

export async function followFile<F extends FileInTheMaking>(
  asked: F,
  look: (ulid: string) => Promise<F>,
  onProgress: (file: F) => void,
  signal: AbortSignal,
  everyMs = 1_000,
): Promise<F> {
  let file = asked;
  for (;;) {
    signal.throwIfAborted();
    if (file.status === 'ready') return file;
    if (file.status === 'failed') throw new FileFailed(file.error ?? 'export.failed');
    onProgress(file);
    await new Promise((resolve) => {
      const wait = setTimeout(resolve, everyMs);
      signal.addEventListener('abort', () => (clearTimeout(wait), resolve(null)), { once: true });
    });
    signal.throwIfAborted();
    file = await look(file.ulid);
  }
}

/** A dashboard as its reader has it. */
export interface AsSeen {
  filters: Record<string, string>;
  sorts: Sorts;
}

/** Where a channel of people without an account asks for the dashboard in PDF. */
export interface PdfSource {
  askPdf(seen: AsSeen, locale: string): Promise<FileInTheMaking>;
  findPdf(ulid: string): Promise<FileInTheMaking>;
  pdf(ulid: string): Promise<Blob>;
}

export async function makePdf(
  from: PdfSource,
  seen: AsSeen,
  locale: string,
  onProgress: (file: FileInTheMaking) => void,
  signal: AbortSignal,
): Promise<Blob> {
  const asked = await from.askPdf(seen, locale);
  const { ulid } = await followFile(asked, (one) => from.findPdf(one), onProgress, signal);
  return from.pdf(ulid);
}
