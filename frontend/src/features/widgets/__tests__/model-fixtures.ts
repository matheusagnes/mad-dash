/**
 * Canonical fixtures for the widgets feature's MODEL-kind tests: a dataset
 * with every field type the builder branches on (date, string, number,
 * boolean, calculated) plus two named metrics. Self-contained so the suite
 * never depends on another feature's test files.
 */
import type { Dataset, DatasetDefinition } from '@/features/datasets/types';

export const DS_ULID = '01J00000000000000000000001';
export const DATASET_ULID = '01J000000000000000000000D1';

export function makeModelDefinition(
  overrides: Partial<DatasetDefinition> = {},
): DatasetDefinition {
  return {
    primary: 'orders',
    tables: [
      { alias: 'orders', name: 'orders' },
      { alias: 'customers', name: 'customers' },
    ],
    joins: [
      {
        left: 'orders',
        right: 'customers',
        type: 'left',
        on: [{ left: 'customer_id', right: 'id' }],
      },
    ],
    fields: [
      { name: 'order_date', label: 'Order date', type: 'date', table: 'orders', column: 'created_at' },
      { name: 'total', label: 'Total', type: 'number', table: 'orders', column: 'total' },
      { name: 'country', label: 'Country', type: 'string', table: 'customers', column: 'country' },
      { name: 'active', label: 'Active', type: 'boolean', table: 'customers', column: 'active' },
      { name: 'margin', label: 'Margin', type: 'number', expression: 'total * 0.3' },
    ],
    metrics: [
      { name: 'revenue', label: 'Revenue', agg: 'sum', field: 'total' },
      {
        name: 'br_orders',
        label: 'BR orders',
        agg: 'count',
        field: '*',
        filter: [{ field: 'country', op: 'eq', value: 'BR' }],
      },
    ],
    ...overrides,
  };
}

export function makeModelDataset(overrides: Partial<Dataset> = {}): Dataset {
  return {
    ulid: DATASET_ULID,
    name: 'Vendas',
    slug: 'vendas',
    description: null,
    dataSource: { ulid: DS_ULID, name: 'Produção', engine: 'mysql' },
    definition: makeModelDefinition(),
    version: 1,
    status: 'draft',
    updatedAt: '2026-08-10T12:00:00Z',
    ...overrides,
  };
}
