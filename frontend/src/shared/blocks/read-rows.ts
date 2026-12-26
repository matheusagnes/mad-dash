// What blockToRows gives, for who reads it: numbers with their formats, and texts of numbers.

import { blockToRows, type Cell } from './blockToRows';
import { canonicalValue, columnFormat, formatNumber } from './format';
import { measureFormats } from './pivot-model';
import { tableModel } from './table-model';
import type { Block, BlockFormat, ListBlock } from './types';

type Formats = Array<BlockFormat | undefined>;

/** The texts at the right of a list, one under the other. */
export function rightTexts({ items, format }: ListBlock): Array<string | undefined> {
  const even = format && columnFormat(items.map(({ right }) => (right ? Number(right) : null)), format);
  return items.map(({ right }) =>
    right === undefined ? undefined : (canonicalValue({ value: right, format: even }) ?? ''),
  );
}

/** How the author wants each column of blockToRows. */
function chosen(block: Block, size: number): Formats {
  const series = (all: Array<{ format?: BlockFormat }>): Formats => [
    undefined,
    ...all.map((one) => one.format),
  ];
  switch (block.type) {
    case 'line':
    case 'area':
    case 'bars':
    case 'radar':
      return series(block.series);
    case 'combo':
      return series([...block.bars, ...block.lines]);
    case 'boxplot':
      return [undefined, undefined, ...Array<BlockFormat | undefined>(size - 2).fill(block.format)];
    default:
      return Array<BlockFormat | undefined>(size).fill(
        'format' in block ? (block.format as BlockFormat | undefined) : undefined,
      );
  }
}

/** The format of each column of blockToRows, with the same decimals in all of its numbers. */
export function columnFormats(block: Block, rows: Cell[][]): Formats {
  if (block.type === 'table') {
    const formats = new Map(
      tableModel({ ...block, groupBy: undefined }).cols.map((c) => [c.key, c.format]),
    );
    return block.columns.map((c) => formats.get(c.key));
  }
  if (block.type === 'pivot') {
    const formats = [...measureFormats(block).values()];
    const first = block.rowFields.length;
    return (rows[0] ?? []).map((_, i) =>
      i < first ? undefined : formats[(i - first) % formats.length],
    );
  }
  const size = Math.max(0, ...rows.map((row) => row.length));
  return chosen(block, size).map((format, i) =>
    columnFormat(rows.map((row) => row[i]), format),
  );
}

export interface ReadCell {
  text: string;
  isNumber: boolean;
}

/** The rows as the page writes them. */
export function readRows(block: Block): { headers: string[]; rows: ReadCell[][] } | null {
  const data = blockToRows(block);
  if (data === null) return null;
  if (block.type === 'kpis') {
    // Each one counts something else.
    const texts = block.items.flatMap((k) => [
      (canonicalValue(k) ?? '') + (k.delta ? ` (${k.delta})` : ''),
      ...(k.comparisons ?? []).map((c) => canonicalValue(c) ?? ''),
    ]);
    return {
      headers: data.headers,
      rows: data.rows.map(([label], i) => [
        { text: String(label), isNumber: false },
        { text: texts[i] ?? '', isNumber: true },
      ]),
    };
  }
  const formats = columnFormats(block, data.rows);
  return {
    headers: data.headers,
    rows: data.rows.map((row) =>
      row.map((cell, i) =>
        typeof cell === 'number'
          ? { text: formatNumber(cell, formats[i]), isNumber: true }
          : { text: cell, isNumber: false },
      ),
    ),
  };
}
