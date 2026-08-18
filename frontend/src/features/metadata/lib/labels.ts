/**
 * The three questions every screen asks of the metadata map, in one place:
 * "what should this be called?", "should it be shown at all?", and "what did
 * the admin write about it?".
 *
 * Pure functions over the already-fetched map — no hooks, no requests, no
 * per-column lookups against the server. A screen fetches the map ONCE
 * (`useMetadataMap`) and calls these while rendering.
 *
 * ADVISORY. `isColumnHidden` means "do not offer this in a picker or show it
 * in a preview". It never means "this column does not exist": a saved widget
 * that already selects it keeps working, and nothing here is consulted while
 * building a query.
 */
import type { ColumnMetadataEntry, MetadataMap, TableMetadataEntry } from '../types';

/** The map a screen falls back to before/if the request resolves. */
export const EMPTY_METADATA: Pick<MetadataMap, 'tables' | 'columns'> = { tables: {}, columns: {} };

type AnyMap = Pick<MetadataMap, 'tables' | 'columns'> | undefined;

export function tableEntry(map: AnyMap, table: string): TableMetadataEntry | undefined {
  return map?.tables?.[table];
}

export function columnEntry(
  map: AnyMap,
  table: string,
  column: string,
): ColumnMetadataEntry | undefined {
  return map?.columns?.[table]?.[column];
}

/** What a human should read for this table — the physical name by default. */
export function tableLabel(map: AnyMap, table: string): string {
  const displayName = tableEntry(map, table)?.displayName;

  return displayName && displayName !== '' ? displayName : table;
}

/** What a human should read for this column — the physical name by default. */
export function columnLabel(map: AnyMap, table: string, column: string): string {
  const displayName = columnEntry(map, table, column)?.displayName;

  return displayName && displayName !== '' ? displayName : column;
}

/**
 * The display name ONLY when one was set. Callers that must distinguish
 * "renamed" from "not renamed" need the undefined — seeding a model field, for
 * instance, falls back to its own humanizer (`order_date` → `Order date`)
 * rather than to the raw column name.
 */
export function columnDisplayName(
  map: AnyMap,
  table: string,
  column: string,
): string | undefined {
  const displayName = columnEntry(map, table, column)?.displayName;

  return displayName && displayName !== '' ? displayName : undefined;
}

/** True when a label was actually set (the physical name is worth showing too). */
export function isRenamed(map: AnyMap, table: string, column?: string): boolean {
  const entry = column === undefined ? tableEntry(map, table) : columnEntry(map, table, column);

  return Boolean(entry?.displayName);
}

export function isTableHidden(map: AnyMap, table: string): boolean {
  return Boolean(tableEntry(map, table)?.hidden);
}

export function isColumnHidden(map: AnyMap, table: string, column: string): boolean {
  return Boolean(columnEntry(map, table, column)?.hidden);
}

/**
 * `columns` minus whatever an admin hid — the one call a picker needs.
 * Presentation only: the columns are removed from the OFFER, not from the
 * table.
 */
export function visibleColumns<T extends { name: string }>(
  map: AnyMap,
  table: string,
  columns: readonly T[],
): T[] {
  if (!map) return [...columns];

  return columns.filter((column) => !isColumnHidden(map, table, column.name));
}

/**
 * `tables` minus whatever an admin hid, for a picker that lists a whole
 * connection.
 */
export function visibleTables<T extends { name: string }>(
  map: AnyMap,
  tables: readonly T[],
): T[] {
  if (!map) return [...tables];

  return tables.filter((table) => !isTableHidden(map, table.name));
}
