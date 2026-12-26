/**
 * Canonical fixtures for the datasets feature tests: a two-table schema
 * (orders → customers via FK), a well-formed definition and the API payload
 * shapes. Self-contained so the suite never depends on another feature's
 * test files (types are imported from the datasources contract, which the
 * feature itself already depends on).
 */
import type { DataSource, SchemaColumn, SchemaTable } from '@/features/datasources/types';
import type { Dataset, DatasetDefinition, SqlDatasetDefinition } from '../types';

export const DS_ULID = '01J00000000000000000000001';
export const DATASET_ULID = '01J000000000000000000000D1';

function column(overrides: Partial<SchemaColumn> & { name: string; type: string }): SchemaColumn {
  return {
    isPrimary: false,
    isForeign: false,
    allowNull: true,
    references: null,
    ...overrides,
  };
}

export function makeSchemaTables(): SchemaTable[] {
  return [
    {
      name: 'orders',
      type: 'table',
      rowCount: 120,
      columns: [
        column({ name: 'id', type: 'int', isPrimary: true, allowNull: false }),
        column({
          name: 'customer_id',
          type: 'int',
          isForeign: true,
          allowNull: false,
          references: { table: 'customers', column: 'id' },
        }),
        column({ name: 'total', type: 'decimal(10,2)' }),
        column({ name: 'created_at', type: 'datetime' }),
      ],
      indexes: [],
    },
    {
      name: 'customers',
      type: 'table',
      rowCount: 40,
      columns: [
        column({ name: 'id', type: 'int', isPrimary: true, allowNull: false }),
        column({ name: 'name', type: 'varchar(255)' }),
        column({ name: 'country', type: 'varchar(2)' }),
      ],
      indexes: [],
    },
  ];
}

export function makeDatasource(overrides: Partial<DataSource> = {}): DataSource {
  return {
    ulid: DS_ULID,
    name: 'Produção',
    engine: 'mysql',
    mode: 'direct',
    host: 'db.acme.com',
    port: 3306,
    database: 'shop',
    username: 'app',
    sshHost: null,
    sshPort: null,
    sshUser: null,
    sshUseKey: false,
    sync: { kind: 'interval', minutes: 360 },
    syncAt: null,
    tables: { only: [], except: [] },
    readOnly: true,
    restricted: false,
    options: null,
    status: 'online',
    serverVersion: '8.0.36',
    lastCheckedAt: '2026-08-01T12:00:00Z',
    hasPassword: true,
    hasSshKey: false,
    hasCredentials: false,
    createdAt: '2026-07-01T09:00:00Z',
    updatedAt: '2026-08-01T12:00:00Z',
    ...overrides,
  };
}

export function makeDefinition(overrides: Partial<DatasetDefinition> = {}): DatasetDefinition {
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
      { name: 'id', label: 'Id', type: 'number', table: 'orders', column: 'id' },
      { name: 'total', label: 'Total', type: 'number', table: 'orders', column: 'total' },
      { name: 'country', label: 'Country', type: 'string', table: 'customers', column: 'country' },
    ],
    metrics: [{ name: 'revenue', label: 'Revenue', agg: 'sum', field: 'total' }],
    ...overrides,
  };
}

export function makeSqlDefinition(
  overrides: Partial<SqlDatasetDefinition> = {},
): SqlDatasetDefinition {
  return {
    base: 'sql',
    sql: 'SELECT country, count(*) AS total FROM customers WHERE country = :country GROUP BY country',
    params: [{ name: 'country', type: 'string' }],
    fields: [
      { name: 'country', label: 'Country', type: 'string', column: 'country' },
      { name: 'total', label: 'Total', type: 'number', column: 'total' },
    ],
    metrics: [{ name: 'orders', label: 'Orders', agg: 'sum', field: 'total' }],
    ...overrides,
  };
}

/** SQL-based dataset — the definition union member is cast through the
 * `Dataset.definition` tables-typed slot (see the types.ts naming caveat). */
export function makeSqlDataset(overrides: Partial<Dataset> = {}): Dataset {
  return makeDataset({
    definition: makeSqlDefinition() as unknown as DatasetDefinition,
    ...overrides,
  });
}

export function makeDataset(overrides: Partial<Dataset> = {}): Dataset {
  return {
    ulid: DATASET_ULID,
    name: 'Vendas',
    slug: 'vendas',
    description: null,
    dataSource: { ulid: DS_ULID, name: 'Produção', engine: 'mysql' },
    definition: makeDefinition(),
    version: 1,
    status: 'draft',
    updatedAt: '2026-08-10T12:00:00Z',
    ...overrides,
  };
}
