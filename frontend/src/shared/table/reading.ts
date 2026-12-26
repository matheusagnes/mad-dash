/**
 * How somebody reads a table. The server applies it to all its rows, and
 * answers with a page and with what there is to choose (TableMeta).
 */
export interface Condition {
  column: string;
  op: string;
  value?: string | number | boolean | string[];
}

export interface Reading {
  page?: number;
  size?: number;
  sort?: { column: string; dir: 'asc' | 'desc' };
  where?: Condition[];
}

/** Empty for a column that the database cannot compare, like a list. */
export type ColumnType = 'string' | 'number' | 'date' | 'datetime' | 'boolean' | '';

export interface TableMeta {
  page: number;
  size: number;
  more: boolean;
  /** Rows of the whole table, or null while nobody counted them. */
  rows: number | null;
  columns: Array<{ key: string; type: ColumnType }>;
}

export interface ColumnSummary {
  rows: number;
  filled: number;
  distinct: number;
  min: string | number | null;
  max: string | number | null;
  sum: number | null;
  average: number | null;
}

/** What a table needs to be read over all its rows. */
export interface TableReader {
  reading: Reading;
  meta: TableMeta | undefined;
  busy: boolean;
  /** Where the days of a filter of dates begin. */
  zone: string | null | undefined;
  onRead: (next: Reading) => void;
  summarize: (column: string) => Promise<ColumnSummary>;
}

/** The most rows that the server gives at once, for a file made in the browser. */
export const MOST_ROWS = 1000;

/** The next order of a click: up, down, and then the one of the table. */
export function sortedNext(reading: Reading, column: string): Reading {
  const now = reading.sort?.column === column ? reading.sort.dir : null;
  if (now === null) return sorted(reading, { column, dir: 'asc' });
  return sorted(reading, now === 'asc' ? { column, dir: 'desc' } : undefined);
}

export function sorted(reading: Reading, sort: Reading['sort']): Reading {
  return { ...reading, page: undefined, sort };
}

/** One condition for each column; undefined takes it away. */
export function filtered(reading: Reading, column: string, next: Condition | undefined): Reading {
  const where = (reading.where ?? []).filter((one) => one.column !== column);
  if (next) where.push(next);
  return { ...reading, page: undefined, where: where.length > 0 ? where : undefined };
}

export function turned(reading: Reading, page: number): Reading {
  return { ...reading, page: page > 1 ? page : undefined };
}

/** Whether the table has more rows than the ones that came. */
export function isPart(meta: TableMeta | undefined): meta is TableMeta {
  return meta !== undefined && (meta.page > 1 || meta.more);
}

/** The same rows from the first one, as many as a file made in the browser may have. */
export function wholeOf(reading: Reading): Reading {
  return { ...turned(reading, 1), size: MOST_ROWS };
}

/** Tells one way of reading from another, and is empty for the first page as it comes. */
export function readingKey(reading: Reading | undefined): string {
  const key = JSON.stringify(reading ?? {});
  return key === '{}' ? '' : key;
}

/** The reader of a table whose way of being read is kept with its cell, in a store. */
export function readerOf(
  widget: string,
  cell: { reading?: Reading; meta?: { table?: TableMeta }; status: string } | undefined,
  zone: string | null | undefined,
  readTable: (widget: string, next: Reading) => void,
  summarize: (widget: string, column: string) => Promise<ColumnSummary>,
): TableReader {
  return {
    reading: cell?.reading ?? {},
    meta: cell?.meta?.table,
    busy: cell?.status === 'loading',
    zone,
    onRead: (next) => readTable(widget, next),
    summarize: (column) => summarize(widget, column),
  };
}
