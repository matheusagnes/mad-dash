/**
 * Fan-out metadata on the client: the introspection assist (cardinality and
 * key suggestions read off the cached schema), the risk analysis that drives
 * the inline warning, and the store action that writes the confirmed key.
 *
 * The risk analysis mirrors the backend JoinPlanner — every case here has a
 * twin in tests/Unit/Semantic/JoinPlannerTest.php.
 */
import { describe, expect, it, beforeEach } from 'vitest';
import type { SchemaTable } from '@/features/datasources/types';
import {
  fanoutRisks,
  primaryKeyOf,
  suggestCardinality,
  suggestTableKey,
} from '../lib/definition';
import { useModelStore } from '../model-store';
import type { DatasetDefinition } from '../types';
import { makeDefinition, makeSchemaTables } from './fixtures';

/** orders(pk id) ─→ customers(pk id), plus order_items(pk id, no unique fk). */
function schema(): SchemaTable[] {
  return [
    ...makeSchemaTables(),
    {
      name: 'order_items',
      type: 'table',
      rowCount: 500,
      columns: [
        { name: 'id', type: 'int', isPrimary: true, isForeign: false, allowNull: false, references: null },
        {
          name: 'order_id',
          type: 'int',
          isPrimary: false,
          isForeign: true,
          allowNull: false,
          references: { table: 'orders', column: 'id' },
        },
        { name: 'sku', type: 'varchar(64)', isPrimary: false, isForeign: false, allowNull: false, references: null },
      ],
      indexes: [{ name: 'order_items_sku_unique', columns: ['sku'], unique: true }],
    },
  ];
}

const tables = [
  { alias: 'o', name: 'orders' },
  { alias: 'c', name: 'customers' },
  { alias: 'i', name: 'order_items' },
];

describe('suggestCardinality', () => {
  it('suggests one when the right-side match covers a primary key', () => {
    const join = { right: 'c', on: [{ left: 'customer_id', right: 'id' }] };

    expect(suggestCardinality(join, tables, schema())).toBe('one');
  });

  it('suggests one when the match covers a unique index', () => {
    const join = { right: 'i', on: [{ left: 'sku', right: 'sku' }] };

    expect(suggestCardinality(join, tables, schema())).toBe('one');
  });

  it('suggests many for a non-unique right-side column', () => {
    const join = { right: 'i', on: [{ left: 'id', right: 'order_id' }] };

    expect(suggestCardinality(join, tables, schema())).toBe('many');
  });

  it('falls back to many without schema, without a table or without columns', () => {
    const join = { right: 'c', on: [{ left: 'customer_id', right: 'id' }] };

    expect(suggestCardinality(join, tables, undefined)).toBe('many');
    expect(suggestCardinality({ right: 'nope', on: join.on }, tables, schema())).toBe('many');
    expect(suggestCardinality({ right: 'c', on: [{ left: '', right: '' }] }, tables, schema())).toBe(
      'many',
    );
  });
});

describe('suggestTableKey', () => {
  it('prefills with the introspected primary key', () => {
    expect(suggestTableKey('orders', schema())).toEqual(['id']);
    expect(primaryKeyOf(schema().find((table) => table.name === 'customers'))).toEqual(['id']);
  });

  it('returns nothing for an unknown table or an unknown schema', () => {
    expect(suggestTableKey('ghost', schema())).toEqual([]);
    expect(suggestTableKey('orders', undefined)).toEqual([]);
  });
});

describe('fanoutRisks', () => {
  const withItems = (overrides: Partial<DatasetDefinition> = {}): DatasetDefinition =>
    makeDefinition({
      primary: 'o',
      tables: [
        { alias: 'o', name: 'orders' },
        { alias: 'i', name: 'order_items' },
      ],
      joins: [
        { left: 'o', right: 'i', type: 'left', cardinality: 'many', on: [{ left: 'id', right: 'order_id' }] },
      ],
      ...overrides,
    });

  it('flags the table a to-many join repeats when it has no key', () => {
    expect(fanoutRisks(withItems())).toEqual(['o']);
  });

  it('clears once the repeated table declares a key', () => {
    expect(
      fanoutRisks(
        withItems({
          tables: [
            { alias: 'o', name: 'orders', key: ['id'] },
            { alias: 'i', name: 'order_items' },
          ],
        }),
      ),
    ).toEqual([]);
  });

  it('never flags a declared to-one join', () => {
    expect(
      fanoutRisks(
        withItems({
          joins: [
            { left: 'o', right: 'i', type: 'left', cardinality: 'one', on: [{ left: 'id', right: 'order_id' }] },
          ],
        }),
      ),
    ).toEqual([]);
  });

  it('treats an undeclared join as to-many, like the compiler does', () => {
    expect(
      fanoutRisks(
        withItems({
          joins: [{ left: 'o', right: 'i', type: 'left', on: [{ left: 'id', right: 'order_id' }] }],
        }),
      ),
    ).toEqual(['o']);
  });

  it('leaves the to-many side itself alone — it is at the query grain', () => {
    // order_items is the fanned table; ITS rows are not repeated.
    expect(fanoutRisks(withItems())).not.toContain('i');
  });

  it('is empty when nothing is joined', () => {
    expect(fanoutRisks(makeDefinition({ joins: [] }))).toEqual([]);
  });
});

describe('setTableKey', () => {
  beforeEach(() => {
    useModelStore.getState().init({ dataSourceUlid: 'ds' });
    useModelStore.getState().commit({
      primary: 'o',
      tables: [
        { alias: 'o', name: 'orders' },
        { alias: 'i', name: 'order_items' },
      ],
    });
  });

  it('stores the confirmed key on the right table only', () => {
    useModelStore.getState().setTableKey('o', ['id']);

    const [orders, items] = useModelStore.getState().definition.tables;
    expect(orders.key).toEqual(['id']);
    expect(items.key).toBeUndefined();
  });

  it('OMITS the key when every column is cleared (never sends [])', () => {
    useModelStore.getState().setTableKey('o', ['id']);
    useModelStore.getState().setTableKey('o', []);

    const [orders] = useModelStore.getState().definition.tables;
    expect('key' in orders).toBe(false);
  });

  it('is undoable like every other definition edit', () => {
    useModelStore.getState().setTableKey('o', ['id', 'tenant_id']);
    useModelStore.getState().undo();

    expect(useModelStore.getState().definition.tables[0].key).toBeUndefined();
  });
});
