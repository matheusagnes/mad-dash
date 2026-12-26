import { describe, expect, it } from 'vitest';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import type { ResultColumn } from '@/features/widgets/types';
import {
  columnSteps,
  joinedFormula,
  partFormula,
  partsOf,
  readableColumns,
} from '../lib/header-steps';
import { emptySource, type ExploreQuestion, type ExploreStep } from '../types';

const field = (name: string, type: CatalogItem['type']): CatalogItem => ({
  kind: 'field',
  name,
  label: name,
  type,
  origin: 'o',
});
const catalog = [field('day', 'date'), field('email', 'string')];
const question = (...steps: ExploreStep[]): ExploreQuestion => ({
  source: { ...emptySource(), datasetUlid: 'm' },
  steps,
  viz: 'table',
});
const byDay: ExploreStep = { id: 'g', kind: 'group', field: 'day' };
const byMonth: ExploreStep = { id: 'b', kind: 'group', field: 'day', bucket: 'month' };
const count: ExploreStep = {
  id: 'c',
  kind: 'measure',
  measure: { name: 'n', label: 'N', agg: 'count', field: '*' },
};
const month = {
  label: 'Mês',
  type: 'number' as const,
  write: ([name]: string[]) => partFormula('month', name),
};
const day = { ref: 'day', nth: 1, label: 'Day', type: 'date' as const };

describe('a column from a header', () => {
  it('is one more group of the same question, which keeps its numbers', () => {
    expect(columnSteps(question(byDay, count), [day], month, catalog)).toEqual([
      {
        kind: 'column',
        column: { name: 'mes', label: 'Mês', type: 'number', expression: 'extract(month, day)' },
      },
      { kind: 'group', field: 'mes' },
    ]);
  });

  it('is about the answer when the question groups by a range, or stops at a limit', () => {
    const twice = { ...day, nth: 2 };
    const steps = columnSteps(question(byDay, byMonth, count), [twice], month, catalog);
    expect(steps?.[0]).toEqual({ kind: 'next' });
    expect(steps?.[1]).toMatchObject({ column: { expression: 'extract(month, day_2)' } });
    const limited = question(byDay, count, { id: 'l', kind: 'limit', n: 5 });
    expect(columnSteps(limited, [day], month, catalog)?.[0]).toEqual({ kind: 'next' });
  });

  it('is not offered after a calculation, which is always the last thing', () => {
    const calculated = question(byDay, count, {
      id: 'k',
      kind: 'calculate',
      calculation: { name: 'x', metric: 'n', kind: 'share' },
    } as ExploreStep);
    expect(columnSteps(calculated, [day], month, catalog)).toBeNull();
  });
});

it('reads the fields of the answer, and not its numbers', () => {
  const columns: ResultColumn[] = [
    { name: '', key: 'd0', ref: 'day', label: 'Day', type: 'date' },
    { name: '', key: 'd1', ref: 'day', label: 'Month', type: 'date' },
    { name: '', key: 'm0', ref: 'n', label: 'N', type: 'number' },
  ];
  const readable = readableColumns(columns, catalog);
  expect([...readable.keys()]).toEqual(['day', 'd1']);
  expect(readable.get('d1')?.nth).toBe(2);
});

it('tells what a text is from its values', () => {
  const text = { ref: 'email', nth: 1, label: 'Email', type: 'string' as const };
  expect(partsOf(text, [null, 'ana@shop.com'])).toEqual(['domain']);
  expect(partsOf(text, ['https://shop.com/a'])).toEqual(['site']);
  expect(partsOf(text, ['Ana Lima'])).toEqual(['firstWord']);
  expect(partsOf(text, ['Ana'])).toEqual([]);
  expect(partsOf({ ...day, type: 'datetime' }, [])).toContain('hour');
  expect(joinedFormula([text, day], ['email', 'day'])).toBe(
    "trim(concat(coalesce(email, ''), ' ', coalesce(cast(day as text), '')))",
  );
});
