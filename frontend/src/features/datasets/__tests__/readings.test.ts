import { describe, expect, it } from 'vitest';
import { documentFields, fieldsInside, isPath, readingsOf } from '../lib/readings';

describe('documentFields', () => {
  it('finds the single values of the documents and what each one is', () => {
    expect(
      documentFields([
        '{"name":"Ana","age":30,"vip":true,"address":{"city":"Porto"},"tags":["a"],"born":"1990-01-31","code":1}',
        { name: 'Bia', since: '2025-12-31T23:59:59Z', gone: null, code: 'x' },
        'not json',
        null,
        '[1, 2]',
      ]),
    ).toEqual([
      { path: 'name', type: 'string' },
      { path: 'age', type: 'number' },
      { path: 'vip', type: 'boolean' },
      { path: 'address.city', type: 'string' },
      { path: 'born', type: 'date' },
      { path: 'code', type: 'string' },
      { path: 'since', type: 'datetime' },
      { path: 'gone', type: 'string' },
    ]);
  });

  it('leaves out the keys that the server refuses', () => {
    expect(
      documentFields([{ "a'b": 1, 'a.b': 2, '<img src=x onerror=alert(1)>': 3, ok: 4 }]),
    ).toEqual([{ path: 'ok', type: 'number' }]);
    expect(isPath('address.city')).toBe(true);
    expect(isPath('address..city')).toBe(false);
    expect(isPath("a') or 1=1 --")).toBe(false);
    expect(isPath('a.b.c.d.e.f.g')).toBe(false);
  });
});

it('makes a field with a name of its own for each path', () => {
  const made = fieldsInside(
    { table: 'o', column: 'doc' },
    [
      { path: 'address.zip code', type: 'string' },
      { path: 'age', type: 'number' },
    ],
    ['doc_age'],
  );
  expect(made).toEqual([
    {
      name: 'doc_address_zip_code',
      label: 'Zip code',
      type: 'string',
      table: 'o',
      column: 'doc',
      path: 'address.zip code',
    },
    { name: 'doc_age_2', label: 'Age', type: 'number', table: 'o', column: 'doc', path: 'age' },
  ]);
});

it('only offers what a type can be read as', () => {
  expect(readingsOf('boolean')).toEqual([]);
  expect(readingsOf('number').map(({ read }) => read)).not.toContain('dmy');
  expect(readingsOf('string')).toContainEqual({ type: 'number', read: 'decimal_comma' });
});
