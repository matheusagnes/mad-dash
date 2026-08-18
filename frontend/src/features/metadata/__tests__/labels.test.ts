/**
 * The label helpers are what the data browser, the schema tree and the model
 * builder call while rendering, so the two properties that matter are pinned
 * here rather than re-tested in each of those features:
 *
 *  1. NO METADATA CHANGES NOTHING. Every helper falls back to the physical
 *     name and to the full column list — a connection nobody curated must look
 *     exactly as it did before the feature existed.
 *  2. "Renamed" is distinguishable from "not renamed" (`columnDisplayName`
 *     returns undefined), which is what lets the model builder keep humanizing
 *     `order_date` into "Order date" instead of seeding the raw name.
 */
import { describe, expect, it } from 'vitest';
import {
  columnDisplayName,
  columnLabel,
  isColumnHidden,
  isRenamed,
  tableLabel,
  visibleColumns,
  visibleTables,
} from '../lib/labels';
import type { MetadataMap } from '../types';

const map: Pick<MetadataMap, 'tables' | 'columns'> = {
  tables: {
    orders: {
      displayName: 'Pedidos',
      description: null,
      hidden: false,
      labelColumn: null,
      orphanedAt: null,
    },
    audit_log: {
      displayName: null,
      description: null,
      hidden: true,
      labelColumn: null,
      orphanedAt: null,
    },
  },
  columns: {
    orders: {
      total_cents: {
        displayName: 'Valor total',
        description: null,
        hidden: false,
        semanticType: 'currency',
        formatOptions: { currency: 'BRL' },
        fkTable: null,
        fkKeyColumn: null,
        fkLabelColumn: null,
        orphanedAt: null,
      },
      is_del: {
        displayName: null,
        description: null,
        hidden: true,
        semanticType: null,
        formatOptions: null,
        fkTable: null,
        fkKeyColumn: null,
        fkLabelColumn: null,
        orphanedAt: null,
      },
    },
  },
};

const columns = [{ name: 'total_cents' }, { name: 'is_del' }, { name: 'status' }];
const tables = [{ name: 'orders' }, { name: 'audit_log' }];

describe('metadata labels', () => {
  it('falls back to physical names with no metadata at all', () => {
    expect(tableLabel(undefined, 'orders')).toBe('orders');
    expect(columnLabel(undefined, 'orders', 'total_cents')).toBe('total_cents');
    expect(isColumnHidden(undefined, 'orders', 'is_del')).toBe(false);
    expect(visibleColumns(undefined, 'orders', columns)).toHaveLength(3);
    expect(visibleTables(undefined, tables)).toHaveLength(2);
  });

  it('falls back to the physical name for anything nobody renamed', () => {
    expect(tableLabel(map, 'audit_log')).toBe('audit_log');
    expect(columnLabel(map, 'orders', 'status')).toBe('status');
    expect(columnLabel(map, 'unknown_table', 'whatever')).toBe('whatever');
  });

  it('uses the display name where one was set', () => {
    expect(tableLabel(map, 'orders')).toBe('Pedidos');
    expect(columnLabel(map, 'orders', 'total_cents')).toBe('Valor total');
    expect(isRenamed(map, 'orders')).toBe(true);
    expect(isRenamed(map, 'orders', 'status')).toBe(false);
  });

  it('distinguishes "renamed" from "not renamed"', () => {
    expect(columnDisplayName(map, 'orders', 'total_cents')).toBe('Valor total');
    // Undefined, not the raw name — the caller humanizes instead.
    expect(columnDisplayName(map, 'orders', 'status')).toBeUndefined();
  });

  it('removes hidden entries from what a picker offers', () => {
    expect(visibleColumns(map, 'orders', columns).map((column) => column.name)).toEqual([
      'total_cents',
      'status',
    ]);
    expect(visibleTables(map, tables).map((table) => table.name)).toEqual(['orders']);
  });
});
