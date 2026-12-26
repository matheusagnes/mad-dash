/** The cells that somebody writes in a sheet of a dashboard, and what they look like in a field. */
import type { Sheet, SheetCell } from '../types';

/** The same limits of the server. */
export const MAX_SHEET_COLUMNS = 20;
export const MAX_SHEET_ROWS = 200;
export const MAX_CELL = 500;

export const columnName = (at: number) => String.fromCharCode(65 + at);
export const cellName = (row: number, column: number) => `${columnName(column)}${row + 1}`;

export const newSheet = (): Sheet => ({
  columns: Array.from({ length: 3 }, () => ({ label: '' })),
  rows: Array.from({ length: 5 }, () => [null, null, null]),
});

function marksOf(locale: string) {
  const parts = new Intl.NumberFormat(locale, { useGrouping: 'always' }).formatToParts(12345.6);
  const of = (type: string) => parts.find((part) => part.type === type)?.value ?? '';
  return { group: of('group'), decimal: of('decimal') || '.' };
}

/**
 * Reads a cell as the person writes numbers: "1.234,5", "R$ 10" and "12%" are numbers in
 * Portuguese. What may be a code, such as 007, stays a text, and so does everything else.
 */
export function readCell(written: string, locale: string): SheetCell {
  const text = written.trim();
  if (text === '') return null;
  if (text.startsWith('=')) return text.slice(0, MAX_CELL);
  const { group, decimal } = marksOf(locale);
  const plain = text
    .replace(/^([+-]?)\s*(?:R\$|US\$|[$€£])\s*/, '$1')
    .replace(/[\s\u00a0\u202f]/g, /\s/.test(group) ? '' : ' ');
  const isPercent = plain.endsWith('%');
  const digits = (isPercent ? plain.slice(0, -1) : plain).trim();
  const escaped = (mark: string) => mark.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const whole =
    /\s/.test(group) || group === '' ? '\\d+' : `(?:\\d{1,3}(?:${escaped(group)}\\d{3})+|\\d+)`;
  if (!new RegExp(`^[+-]?${whole}(?:${escaped(decimal)}\\d+)?$`).test(digits)) {
    return text.slice(0, MAX_CELL);
  }
  if (/^[+-]?0\d/.test(digits)) return text;
  const number = Number(
    (group === '' ? digits : digits.replaceAll(group, '')).replace(decimal, '.'),
  );
  // A percent is moved by the text, so that 7% is 0.07 and not 0.07000000000000001.
  return isPercent ? Number(`${number}e-2`) : number;
}

/** The number without separators of thousands, for a field. */
export function writeCell(cell: SheetCell, locale: string): string {
  if (cell === null) return '';
  if (typeof cell === 'string') return cell;
  return String(cell).replace('.', marksOf(locale).decimal);
}

/** Puts what was copied from another spreadsheet from a cell on, with more rows and columns when it
 *  needs them. */
export function paste(
  sheet: Sheet,
  row: number,
  column: number,
  text: string,
  locale: string,
): Sheet {
  const copied = text
    .replace(/\r\n?/g, '\n')
    .replace(/\n$/, '')
    .split('\n')
    .map((line) => line.split('\t').map((cell) => readCell(cell, locale)));
  const wide = Math.min(
    MAX_SHEET_COLUMNS,
    Math.max(sheet.columns.length, column + Math.max(...copied.map((line) => line.length))),
  );
  const tall = Math.min(MAX_SHEET_ROWS, Math.max(sheet.rows.length, row + copied.length));
  return {
    columns: Array.from({ length: wide }, (_, at) => sheet.columns[at] ?? { label: '' }),
    rows: Array.from({ length: tall }, (_, y) =>
      Array.from({ length: wide }, (_, x) => {
        const cell = copied[y - row]?.[x - column];
        return cell === undefined ? (sheet.rows[y]?.[x] ?? null) : cell;
      }),
    ),
  };
}

export const withCell = (sheet: Sheet, row: number, column: number, cell: SheetCell): Sheet => ({
  ...sheet,
  rows: sheet.rows.map((cells, y) =>
    y === row ? cells.map((old, x) => (x === column ? cell : old)) : cells,
  ),
});

/** They come and go only at the end, so that a formula never starts to mean another cell. */
export const withRows = (sheet: Sheet, count: number): Sheet => ({
  ...sheet,
  rows: Array.from({ length: count }, (_, y) => sheet.rows[y] ?? sheet.columns.map(() => null)),
});

export const withColumns = (sheet: Sheet, count: number): Sheet => ({
  columns: Array.from({ length: count }, (_, x) => sheet.columns[x] ?? { label: '' }),
  rows: sheet.rows.map((cells) => Array.from({ length: count }, (_, x) => cells[x] ?? null)),
});
