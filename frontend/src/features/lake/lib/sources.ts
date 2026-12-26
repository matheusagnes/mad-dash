import type { DataSource } from '@/features/datasources/types';

/** Whose tables can be copied. A spreadsheet is a table of the files of the organization. */
export const canCopyFrom = (source: DataSource) =>
  ['mysql', 'pgsql', 'sqlite', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'].includes(
    source.engine,
  ) && source.permissions?.canEdit !== false;
