import { expect, it } from 'vitest';
import { readyQuestions } from '../lib/ready-questions';
import type { DictionaryColumn } from '../types';

const column = (over: Partial<DictionaryColumn>): DictionaryColumn => ({
  name: 'id',
  label: over.name ?? 'id',
  description: null,
  nativeType: 'integer',
  type: 'number',
  semanticType: null,
  isPrimary: false,
  notAdditive: false,
  fk: null,
  ...over,
});

const orders = [
  column({ isPrimary: true }),
  column({ name: 'customer_id', fk: { table: 'customers' } }),
  column({ name: 'rate', nativeType: 'numeric', notAdditive: true }),
  column({ name: 'total', nativeType: 'numeric' }),
  column({ name: 'country', nativeType: 'varchar(2)', type: 'string' }),
  column({ name: 'sold_at', nativeType: 'date', type: 'date' }),
];

it('asks about what the columns are', () => {
  const questions = readyQuestions('orders', orders);
  expect(questions.map(({ key }) => key)).toEqual(['total', 'trend', 'ranking', 'sum', 'sumBy']);
  // Never the sum of a key or of a rate.
  expect(questions[3].steps).toContainEqual({ kind: 'aggregate', metric: 'sum_total' });
});

it('asks only what the table has', () => {
  expect(readyQuestions('orders', [orders[0]]).map(({ key }) => key)).toEqual(['total']);
  expect(readyQuestions('bad name; --', orders)).toEqual([]);
});
