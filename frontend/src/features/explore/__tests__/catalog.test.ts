/**
 * The ad-hoc catalog is a CONTRACT with the backend: the client derives the
 * field and metric names that engine/sqlgen synthesizes, so every ref
 * the UI offers is one the server resolves. These assertions pin the naming
 * rule on this side; AdhocExplorePreviewTest pins it on the other.
 */
import { describe, expect, it } from 'vitest';
import type { SchemaTable } from '@/features/datasources/types';
import { adhocFieldType, catalogFromTable, humanize, isExplorableTable } from '../lib/catalog';
import i18n from '@/app/i18n';
import { adhocDefinition } from '../lib/save';

const column = (name: string, type: string) => ({
  name,
  type,
  isPrimary: false,
  isForeign: false,
  allowNull: true,
  references: null,
});

const ORDERS: SchemaTable = {
  name: 'orders',
  type: 'table',
  rowCount: 6,
  indexes: [],
  columns: [
    column('id', 'INTEGER'),
    column('order_date', 'TEXT'),
    column('status', 'VARCHAR(20)'),
    column('total', 'REAL'),
    column('weird column', 'TEXT'),
  ],
};

describe('ad-hoc table catalog', () => {
  it('exposes every identifier-named column as a field', () => {
    const fields = catalogFromTable(ORDERS).filter((item) => item.kind === 'field');

    expect(fields.map((field) => field.name)).toEqual(['id', 'order_date', 'status', 'total']);
    // A column nobody can address by ref is left out, not sent and refused.
    expect(fields.some((field) => field.name.includes(' '))).toBe(false);
  });

  it('synthesizes the row count and one metric per aggregation of each numeric column', () => {
    const metrics = catalogFromTable(ORDERS).filter((item) => item.kind === 'metric');

    expect(metrics.map((metric) => metric.name)).toEqual([
      'rows',
      'sum_id',
      'avg_id',
      'min_id',
      'max_id',
      'sum_total',
      'avg_total',
      'min_total',
      'max_total',
    ]);
    expect(metrics.every((metric) => metric.type === 'number')).toBe(true);
  });

  it('steps aside when a column already owns the count metric name', () => {
    const table: SchemaTable = { ...ORDERS, columns: [column('rows', 'INTEGER')] };

    const names = catalogFromTable(table)
      .filter((item) => item.kind === 'metric')
      .map((metric) => metric.name);

    expect(names).toContain('row_count');
    expect(names).not.toContain('rows');
  });

  it('maps raw driver types the way the server does', () => {
    expect(adhocFieldType('BIGINT')).toBe('number');
    expect(adhocFieldType('DECIMAL(10,2)')).toBe('number');
    expect(adhocFieldType('TIMESTAMP WITH TIME ZONE')).toBe('datetime');
    expect(adhocFieldType('date')).toBe('date');
    expect(adhocFieldType('BOOLEAN')).toBe('boolean');
    expect(adhocFieldType('varchar')).toBe('string');
  });

  it('humanizes a column name for its label', () => {
    expect(humanize('order_date')).toBe('Order date');
    expect(humanize('total')).toBe('Total');
  });

  it('only offers tables whose name is a plain identifier', () => {
    expect(isExplorableTable({ name: 'orders' })).toBe(true);
    expect(isExplorableTable({ name: 'order items' })).toBe(false);
    expect(isExplorableTable({ name: 'schema.orders' })).toBe(false);
  });
});

describe('promoting an ad-hoc table into a real model', () => {
  it('writes the same definition the preview ran against', () => {
    const definition = adhocDefinition(ORDERS, i18n.getFixedT('pt-BR', 'explore'));
    const catalog = catalogFromTable(ORDERS);

    expect(definition.primary).toBe('t');
    expect(definition.tables).toEqual([{ alias: 't', name: 'orders' }]);
    expect(definition.joins).toEqual([]);
    expect(definition.fields.map((field) => field.name)).toEqual(
      catalog.filter((item) => item.kind === 'field').map((item) => item.name),
    );
    expect(definition.metrics.map((metric) => metric.name)).toEqual(
      catalog.filter((item) => item.kind === 'metric').map((item) => item.name),
    );
    // They have the names that the person saw while asking.
    expect(definition.metrics[1].label).toMatch(/^Soma de /);
    expect(definition.metrics[0]).toEqual({
      name: 'rows',
      label: 'Quantidade de registros',
      agg: 'count',
      field: '*',
    });
  });

  it('reads the dates that a text was found to have, unless somebody said that it is a text', () => {
    const column = {
      type: 'TEXT',
      isPrimary: false,
      isForeign: false,
      allowNull: true,
      references: null,
    };
    const table = {
      ...ORDERS,
      columns: [
        { ...column, name: 'seen_on', readAs: { type: 'date', read: 'iso' } },
        { ...column, name: 'code', readAs: { type: 'string', read: '' } },
      ],
    } satisfies typeof ORDERS;
    expect(catalogFromTable(table).filter((item) => item.kind === 'field')).toMatchObject([
      { type: 'date' },
      { type: 'string' },
    ]);
    const [date, text] = adhocDefinition(table, i18n.getFixedT('pt-BR', 'explore')).fields;
    expect(date).toMatchObject({ type: 'date', read: 'iso' });
    expect(text).not.toHaveProperty('read');
  });
});
