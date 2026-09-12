/**
 * A deliberately small CSV reader — for the PREVIEW ONLY.
 *
 * The server re-parses the whole file and owns every decision that matters
 * (delimiter, header slugs, column types, row caps). This exists so the user
 * can see that their file was understood before they commit to loading it,
 * which is the difference between "upload and hope" and "upload".
 *
 * It therefore reads only the first few kilobytes, handles quoted fields and
 * embedded separators/newlines, and stops. Anything it cannot express — an
 * exotic encoding, a ragged tail — simply shows fewer rows; it never blocks
 * the upload, because it is not the authority.
 */

/** Delimiters tried, in preference order — same set as the server's sniffer. */
const DELIMITERS = [',', ';', '\t'] as const;

/** Only this much of the file is read for the preview. */
export const PREVIEW_BYTES = 64 * 1024;

/** Data rows shown under the header. */
export const PREVIEW_ROWS = 20;

export interface CsvPreview {
  delimiter: string;
  headers: string[];
  rows: string[][];
  /** True when the sample ended mid-file — the row count shown is a floor. */
  partial: boolean;
}

/** The delimiter that splits the header line into the most fields. */
export function sniffDelimiter(headerLine: string): string {
  let best: string = DELIMITERS[0];
  let bestCount = 0;

  for (const delimiter of DELIMITERS) {
    let count = 0;
    let inQuotes = false;
    for (const char of headerLine) {
      if (char === '"') inQuotes = !inQuotes;
      else if (!inQuotes && char === delimiter) count += 1;
    }
    if (count > bestCount) {
      best = delimiter;
      bestCount = count;
    }
  }

  return best;
}

/** Splits a whole sample into records, honoring quotes (RFC 4180-ish). */
function parseRecords(text: string, delimiter: string, maxRecords: number): string[][] {
  const records: string[][] = [];
  let row: string[] = [];
  let field = '';
  let inQuotes = false;

  const endField = () => {
    row.push(field);
    field = '';
  };
  const endRow = () => {
    endField();
    // A blank line is not a record.
    if (!(row.length === 1 && row[0].trim() === '')) records.push(row);
    row = [];
  };

  for (let i = 0; i < text.length && records.length < maxRecords; i += 1) {
    const char = text[i];

    if (inQuotes) {
      if (char === '"') {
        if (text[i + 1] === '"') {
          field += '"';
          i += 1;
        } else {
          inQuotes = false;
        }
      } else {
        field += char;
      }
      continue;
    }

    if (char === '"') inQuotes = true;
    else if (char === delimiter) endField();
    else if (char === '\n') endRow();
    else if (char !== '\r') field += char;
  }

  // The trailing partial record is dropped on purpose: the sample was cut at
  // a byte boundary, so its last row is probably truncated.
  return records;
}

/** Reads the head of a File and returns what it understood. */
export async function previewCsv(file: File): Promise<CsvPreview> {
  const slice = file.slice(0, PREVIEW_BYTES);
  const text = await slice.text();

  const firstLine = text.split(/\r?\n/, 1)[0] ?? '';
  const delimiter = sniffDelimiter(firstLine);
  const records = parseRecords(text, delimiter, PREVIEW_ROWS + 1);

  const [headers = [], ...rows] = records;

  return {
    delimiter,
    headers: headers.map((h) => h.trim()),
    rows,
    partial: slice.size < file.size,
  };
}

/**
 * A table name suggestion from a filename: `Vendas 2025 (final).csv` →
 * `vendas_2025_final`. Matches the server's `[a-z0-9_]{1,40}` rule, so the
 * prefilled value is always valid — the user renames by choice, never
 * because the suggestion was rejected.
 */
export function tableNameFrom(filename: string): string {
  const base = filename.replace(/\.[^./\\]+$/, '');
  const slug = base
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 40)
    .replace(/_+$/, '');

  if (slug === '' || /^(?:\d|sqlite_|mat_|rollup_)/.test(slug))
    return `t_${slug}`.slice(0, 40).replace(/_+$/, '');
  return slug;
}

/** Mirror of the server rule, so the dialog can refuse before the round trip. */
export function isValidTableName(name: string): boolean {
  return /^(?!sqlite_|mat_|rollup_)[a-z0-9_]{1,40}$/.test(name);
}
