import { expect, it } from 'vitest';
import { readingOf } from './reader';

it('keeps the order of a table with other filters, but not the page', () => {
  const sort = { column: 'a', dir: 'asc' as const };
  const kept = { paramsKey: 'uf=SP', reading: { page: 3, sort } };
  expect(readingOf(undefined, 'uf=SP')).toEqual({});
  expect(readingOf(kept, 'uf=SP')).toEqual({ page: 3, sort });
  expect(readingOf(kept, 'uf=RJ')).toEqual({ sort });
});
