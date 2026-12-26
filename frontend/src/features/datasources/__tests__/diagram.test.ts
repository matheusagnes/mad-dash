import { describe, expect, it } from 'vitest';
import { around, draw, related } from '../lib/diagram';
import type { SchemaTable } from '../types';

function table(name: string, references: Record<string, string> = {}, plain = 0): SchemaTable {
  const column = (column: string, more = {}) => ({
    name: column,
    type: 'int',
    isPrimary: false,
    isForeign: false,
    allowNull: false,
    references: null,
    ...more,
  });
  return {
    name,
    type: 'table',
    rowCount: null,
    indexes: [],
    columns: [
      ...Array.from({ length: plain }, (_, at) => column(`plain${at}`)),
      ...Object.entries(references).map(([key, to]) =>
        column(key, { isForeign: true, references: { table: to, column: 'id' } }),
      ),
      column('id', { isPrimary: true }),
    ],
  };
}

const shop = [
  table('items', { order_id: 'orders', product_id: 'products' }),
  table('orders', { customer_id: 'customers' }, 12),
  table('customers'),
  table('products'),
  table('alone', { gone_id: 'a table that is not there' }),
];

describe('the diagram of a schema', () => {
  it('leaves out what has no relationship', () => {
    expect(related(shop).map((one) => one.name)).toEqual([
      'items',
      'orders',
      'customers',
      'products',
    ]);
    expect(around(shop, 'customers').map((one) => one.name)).toEqual(['orders', 'customers']);
  });

  it('puts who points at the left, and keeps the keys when there are many columns', () => {
    const { boxes, lines } = draw(related(shop));
    const box = Object.fromEntries(boxes.map((one) => [one.table.name, one]));
    expect(box.items.x).toBeLessThan(box.orders.x);
    expect(box.orders.x).toBeLessThan(box.customers.x);
    expect(box.orders.rows.slice(0, 2).map((one) => one.name)).toEqual(['id', 'customer_id']);
    expect(box.orders.hidden).toBe(6);
    expect(lines).toHaveLength(3);
  });

  it('ends when the references go in a circle', () => {
    const { boxes, lines } = draw([
      table('a', { b_id: 'b' }),
      table('b', { a_id: 'a', parent_id: 'b' }),
    ]);
    expect(boxes).toHaveLength(2);
    expect(lines).toHaveLength(3);
    expect(lines.every((line) => !line.path.includes('NaN'))).toBe(true);
  });
});
