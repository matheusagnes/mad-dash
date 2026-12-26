// The rows of a table with its groups and totals, for who draws them: the screen and the pages
// that the server makes.

import { columnFormat, formatLabel, formatNumber } from './format';
import type { BadgeItem, TableBlock, TableColumn } from './types';

export type Row = TableBlock['rows'][number];

export interface TableGroup {
  /** The value of the rows, as the server names the totals of the group. */
  label: string;
  /** What the reader sees. */
  name: string;
  rows: Row[];
  /** The places of the rows in the block. */
  indices: number[];
}

export interface TableModel {
  /** Without the one that groups, which is the band. Each with the decimals of all its numbers. */
  cols: TableColumn[];
  /** The columns with a total. */
  totals: string[];
  /** In the order of their first row; null for a table without groups. */
  groups: TableGroup[] | null;
  showGrand: boolean;
}

/** `partial`: the rows are only a page of the table. */
export function tableModel(block: TableBlock, partial = false): TableModel {
  const { groupBy } = block;
  const known = [block.sums, block.totalRow, ...(block.subtotalRows ?? []).map((r) => r.values)];
  const cols = block.columns
    .filter((c) => groupBy === undefined || c.key !== groupBy)
    .map((c) => ({
      ...c,
      format: columnFormat(
        [...block.rows, ...known].map((row) => row?.[c.key]),
        c.format,
      ),
    }));
  const totals = (block.totals ?? []).filter((k) => cols.some((c) => c.key === k));
  // The sum of a page would look like the one of the table.
  const showGrand = totals.length > 0 && block.grandTotal !== false && (!partial || !!block.sums);
  if (groupBy === undefined) return { cols, totals, groups: null, showGrand };

  const by = block.columns.find((c) => c.key === groupBy);
  const groups = new Map<string, TableGroup>();
  block.rows.forEach((row, index) => {
    const v = row[groupBy];
    const label = typeof v === 'object' && v !== null ? v.label : String(v ?? '—');
    const group = groups.get(label) ?? {
      label,
      name: (by && written(v, by)) || label,
      rows: [],
      indices: [],
    };
    groups.set(label, group);
    group.rows.push(row);
    group.indices.push(index);
  });
  return { cols, totals, groups: [...groups.values()], showGrand };
}

/**
 * The total of a column: the sum of the rows, or of `sums` when they are not all here. An
 * average or a ratio has no sum: its total is the one `known` by the server.
 */
export function totalOf(
  { key, format }: TableColumn,
  rows: Row[],
  sums?: Record<string, number>,
  known?: Record<string, number>,
): number | undefined {
  if (format?.noSum) return known?.[key];
  const add = (sum: number, row: Row) => sum + (typeof row[key] === 'number' ? row[key] : 0);
  return sums?.[key] ?? rows.reduce(add, 0);
}

/** What a cell says. */
export function written(v: string | number | BadgeItem | undefined, c: TableColumn): string {
  if (typeof v === 'object' && v !== null) return v.label;
  if (typeof v === 'number' && c.format?.kind !== 'date') return formatNumber(v, c.format);
  return formatLabel(String(v ?? ''), c.format);
}
