/**
 * How somebody arranges a table for themselves: the order of its columns, the ones that they do
 * not want to see, and how wide each one is. It is about columns that already came, and nobody
 * else sees it.
 */
import { useCallback, useSyncExternalStore } from 'react';

export interface TableView {
  /** The columns in their order. One that is not here is new, and comes last. */
  order?: string[];
  hidden?: string[];
  widths?: Record<string, number>;
  /** Each row as a card, or undefined for what the author chose. */
  list?: boolean;
}

export const NARROWEST = 48;
export const WIDEST = 800;

const PREFIX = 'md.table.';
const EMPTY: TableView = {};
const views = new Map<string, TableView>();
const listeners = new Set<() => void>();
let storage: Storage | null = null;

/** Remembers them from one visit to the next. A page inside of another site does not. */
export function rememberViews(where: Storage): void {
  storage = where;
}

function viewOf(table: string): TableView {
  const known = views.get(table);
  if (known) return known;
  let view = EMPTY;
  try {
    const kept: unknown = JSON.parse(storage?.getItem(PREFIX + table) ?? '{}');
    if (kept && typeof kept === 'object') view = valid(kept);
  } catch {
    // Nobody can read it, so the table is as its author left it.
  }
  views.set(table, view);
  return view;
}

function valid(kept: TableView): TableView {
  const names = (list: unknown) =>
    Array.isArray(list) ? list.filter((one): one is string => typeof one === 'string') : undefined;
  const widths = Object.entries(kept.widths ?? {}).filter(([, width]) => Number.isFinite(width));
  return {
    order: names(kept.order),
    hidden: names(kept.hidden),
    widths: Object.fromEntries(widths.map(([name, width]) => [name, within(width)])),
    list: typeof kept.list === 'boolean' ? kept.list : undefined,
  };
}

function keep(table: string, view: TableView): void {
  views.set(table, view);
  try {
    if (view === EMPTY) storage?.removeItem(PREFIX + table);
    else storage?.setItem(PREFIX + table, JSON.stringify(view));
  } catch {
    // It is full or closed: the choice lasts as long as the page.
  }
  listeners.forEach((tell) => tell());
}

const subscribe = (tell: () => void) => {
  listeners.add(tell);
  return () => void listeners.delete(tell);
};

/** The view of a table, and how to change it. Without a name it stays as it came. */
export function useTableView(
  table: string | undefined,
): [TableView, (next: TableView | null) => void] {
  const view = useSyncExternalStore(subscribe, () => (table ? viewOf(table) : EMPTY));
  const change = useCallback(
    (next: TableView | null) => table && keep(table, next ?? EMPTY),
    [table],
  );
  return [view, change as (next: TableView | null) => void];
}

type Named = { key: string };

/** All the columns, in the order of the reader. */
export function arranged<C extends Named>(columns: C[], { order = [] }: TableView): C[] {
  const place = (column: C) => {
    const at = order.indexOf(column.key);
    return at < 0 ? order.length : at;
  };
  return [...columns].sort((a, b) => place(a) - place(b));
}

/** The ones on the screen. A table with none of them would have no way back. */
export function visible<C extends Named>(columns: C[], view: TableView): C[] {
  const all = arranged(columns, view);
  const shown = all.filter(({ key }) => !view.hidden?.includes(key));
  return shown.length > 0 ? shown : all.slice(0, 1);
}

/** Puts a column so many places to the right among the ones on the screen, or to the left. */
export function moved(columns: Named[], view: TableView, key: string, by: number): TableView {
  const all = arranged(columns, view).map((column) => column.key);
  const shown = visible(columns, view).map((column) => column.key);
  const other = shown[shown.indexOf(key) + by];
  if (other === undefined || by === 0) return view;
  const order = all.filter((name) => name !== key);
  order.splice(order.indexOf(other) + (by > 0 ? 1 : 0), 0, key);
  return { ...view, order };
}

export function shownAs(view: TableView, key: string, isShown: boolean): TableView {
  const hidden = (view.hidden ?? []).filter((name) => name !== key);
  return { ...view, hidden: isShown ? hidden : [...hidden, key] };
}

export function widened(view: TableView, key: string, width: number | null): TableView {
  const widths = { ...view.widths };
  if (width === null) delete widths[key];
  else widths[key] = within(width);
  return { ...view, widths };
}

/** Whether the reader changed anything. */
export function isArranged({ order, hidden = [], widths = {} }: TableView): boolean {
  return order !== undefined || hidden.length > 0 || Object.keys(widths).length > 0;
}

const within = (width: number) => Math.round(Math.min(WIDEST, Math.max(NARROWEST, width)));
