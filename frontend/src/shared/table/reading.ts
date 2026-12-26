export interface Condition {
  column: string;
  op: string;
  value?: string | number | boolean | string[];
}

/** A click on a point of a card, and what it opened. */
export interface Step {
  /** The value of each group of the point, as "@0", and its metric as "#". */
  at: Record<string, string | number | boolean | null>;
  by?: { field: string; bucket?: string };
  records?: string;
  rest?: { field: string; bucket?: string };
  /** What the reader sees of it in the way back. The server is not told. */
  title?: string;
}

/**
 * How somebody reads a card. The server applies it to all the rows of a table, and
 * answers with a page and with what there is to choose (TableMeta).
 */
export interface Reading {
  /** Another question for the model of the card, before any click. */
  ask?: Ask;
  /** The clicks that lead from the card to what is on the screen. */
  path?: Step[];
  page?: number;
  size?: number;
  sort?: { column: string; dir: 'asc' | 'desc' };
  where?: Condition[];
  /** Where the fields of a pivot are, each by its place in the pivot of the author. */
  pivot?: PivotOrder;
}

export interface PivotOrder {
  rows: number[];
  cols: number[];
}

/** What a visitor asks in place of what the card does, when their credential lets them. */
export interface Ask {
  metrics: string[];
  by: Array<{ field: string; bucket?: string }>;
  where?: Array<{ field: string; op: string; value?: string | number | boolean }>;
  type: string;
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
  /** The card, whose columns each reader may arrange. */
  widget?: string;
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

/** The same reading with other filters: the first page, of the card that nobody clicked on. */
export function carried(reading: Reading): Reading {
  return reading.path ? base(reading) : turned(reading, 1);
}

/** What the card shows after one more click. The order and the page were of another table. */
export function opened(reading: Reading, step: Step): Reading {
  return { ...base(reading), path: [...(reading.path ?? []), step] };
}

/** The card as it was after so many clicks. */
export function backTo(reading: Reading, clicks: number): Reading {
  return clicks > 0 ? { ...base(reading), path: reading.path?.slice(0, clicks) } : base(reading);
}

/** The question of the reader, and the pivot as they arranged it: the places in the path are of it. */
const base = ({ ask, pivot }: Reading): Reading => ({
  ...(ask ? { ask } : {}),
  ...(pivot ? { pivot } : {}),
});

/** The order that somebody gave to the tables of a dashboard, by their cards. */
export type Sorts = Record<string, NonNullable<Reading['sort']>>;

/** Only of the tables of the author: after a click a card shows another one, with other columns. */
export function sortsOf(cards: Record<string, { reading?: Reading }>): Sorts {
  const sorts: Sorts = {};
  for (const [widget, { reading }] of Object.entries(cards)) {
    if (reading?.sort && !reading.path && !reading.ask) sorts[widget] = reading.sort;
  }
  return sorts;
}

/** What the server is told of a reading. */
export function written(reading: Reading): string {
  return JSON.stringify(reading, (key, value: unknown) => (key === 'title' ? undefined : value));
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
    widget,
    reading: cell?.reading ?? {},
    meta: cell?.meta?.table,
    busy: cell?.status === 'loading',
    zone,
    onRead: (next) => readTable(widget, next),
    summarize: (column) => summarize(widget, column),
  };
}
