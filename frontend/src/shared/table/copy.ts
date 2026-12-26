/**
 * What goes to the clipboard from a table: the cells that are selected, or all
 * of them when none is. A spreadsheet has to get rows, columns and numbers, and
 * the text of a cell ("R$ 1.234,50") is not a number everywhere.
 */
import { getBlockLocale } from '../blocks/format';

export interface CopiedCell {
  text: string;
  number?: number;
}

/** A text of the database must not run as a formula in the spreadsheet of who reads. */
function harmless(text: string): string {
  return /^[=+\-@＝＋－＠]/.test(text) && !/^[+-]?\d+([.,]\d+)*$/.test(text) ? `'${text}` : text;
}

/** The number as a spreadsheet in the language of the page reads it: all its digits. */
function plain(value: number): string {
  return new Intl.NumberFormat(getBlockLocale(), {
    useGrouping: false,
    maximumFractionDigits: 20,
  }).format(value);
}

export function asText(rows: CopiedCell[][]): string {
  const cell = ({ text, number }: CopiedCell) =>
    number === undefined ? harmless(text).replace(/[\t\r\n]+/g, ' ') : plain(number);
  return rows.map((row) => row.map(cell).join('\t')).join('\r\n');
}

export function asHtml(rows: CopiedCell[][]): string {
  const table = document.createElement('table');
  for (const row of rows) {
    const line = table.insertRow();
    for (const { text, number } of row) {
      const cell = line.insertCell();
      cell.textContent = number === undefined ? harmless(text) : plain(number);
      if (number !== undefined) {
        cell.setAttribute('x:num', String(number));
        cell.setAttribute('data-sheets-value', JSON.stringify({ 1: 3, 3: number }));
      }
    }
  }
  return table.outerHTML;
}

function read(cell: HTMLTableCellElement): CopiedCell {
  const { value } = cell.dataset;
  return value === undefined
    ? { text: cell.dataset.label ?? cell.textContent ?? '' }
    : { text: '', number: Number(value) };
}

/** A selection that only touches the edge of a cell has nothing of it. */
function reaches(range: Range, cell: HTMLTableCellElement): boolean {
  if (!range.intersectsNode(cell)) return false;
  const within = document.createRange();
  within.selectNodeContents(cell);
  if (within.toString() === '') return true;
  if (cell.contains(range.startContainer)) within.setStart(range.startContainer, range.startOffset);
  if (cell.contains(range.endContainer)) within.setEnd(range.endContainer, range.endOffset);
  return within.toString() !== '';
}

/** Null leaves the copy to the browser: a part of one text is only a text. */
export function selectedCells(table: HTMLTableElement): CopiedCell[][] | null {
  const selection = window.getSelection();
  // The number of a line is not of the data.
  const lines = Array.from(table.rows, (row) =>
    Array.from(row.cells).filter((cell) => !cell.classList.contains('tbl-n')),
  );
  if (!selection || selection.isCollapsed) return lines.map((cells) => cells.map(read));

  const ranges = Array.from({ length: selection.rangeCount }, (_, i) => selection.getRangeAt(i));
  const inside = (cell: HTMLTableCellElement) => ranges.some((range) => reaches(range, cell));
  const chosen = lines
    .filter((cells) => cells.some(inside))
    .map((cells) => cells.map((cell) => ({ cell, chosen: inside(cell) })));
  if (chosen.flat().filter((one) => one.chosen).length < 2) return null;

  if (chosen.length === 1)
    return [chosen[0].filter((one) => one.chosen).map((one) => read(one.cell))];
  // The first and the last row may be there in part. What is missing stays empty, so that
  // no value moves to another column.
  return chosen.map((cells) => cells.map((one) => (one.chosen ? read(one.cell) : { text: '' })));
}
