// Minimal CSV builder + browser download trigger (RFC 4180 quoting).
// Dependency-free and local to shared/ — pairs with blockToRows the same way
// the xlsx writer does.

import type { Cell } from '../blocks/blockToRows';

/** Build a CSV string from headers + rows. Fields containing the delimiter,
 *  quotes or newlines are quoted; quotes are doubled. CRLF line endings. */
export function buildCsv(headers: string[], rows: Cell[][], delimiter = ','): string {
  const field = (v: Cell): string => {
    const s = v == null ? '' : String(v);
    return /["\r\n]/.test(s) || s.includes(delimiter) ? '"' + s.replace(/"/g, '""') + '"' : s;
  };
  const lines: string[] = [];
  // An all-empty header row (chart exports use unlabeled key columns) is omitted.
  if (headers.some((h) => h !== '')) lines.push(headers.map(field).join(delimiter));
  for (const row of rows) lines.push(row.map(field).join(delimiter));
  return lines.join('\r\n') + '\r\n';
}

/** Trigger the .csv download in the browser (UTF-8 BOM so Excel detects the encoding). */
export function downloadCsv(filename: string, headers: string[], rows: Cell[][]): void {
  const blob = new Blob(['\ufeff' + buildCsv(headers, rows)], { type: 'text/csv;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename.endsWith('.csv') ? filename : `${filename}.csv`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
}
