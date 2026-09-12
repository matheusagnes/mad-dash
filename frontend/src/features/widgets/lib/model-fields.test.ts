import { expect, it } from 'vitest';
import type { DatasetDefinition } from '@/features/datasets/types';
import { catalogFromDefinition, QUERY_ORIGIN, searchCatalog } from './model-fields';

it('SQL-backed fields without table aliases or labels stay grouped, named and searchable', () => {
  const definition = {
    base: 'sql',
    sql: 'SELECT 1 AS total',
    fields: [{ name: 'total', column: 'total', type: 'number' }],
    metrics: [{ name: 'revenue', agg: 'sum', field: 'total' }],
  } as unknown as DatasetDefinition;
  const catalog = catalogFromDefinition(definition);
  expect(catalog[0].label).toBe('revenue');
  expect(catalog[1]).toMatchObject({ name: 'total', label: 'total', origin: QUERY_ORIGIN });
  expect(searchCatalog(catalog, 'tot')).toEqual([catalog[1]]);
});
