import { describe, expect, it } from 'vitest';
import type { DateBucket } from '../types';
import { makeModelDefinition } from '../__tests__/model-fixtures';
import {
  calculationContext,
  calculationName,
  problemOf,
  unitsFor,
  wholesFor,
  type Calculation,
} from './calculations';
import { catalogFromDefinition } from './model-fields';

const catalog = catalogFromDefinition(makeModelDefinition());
const by = (bucket?: DateBucket) =>
  calculationContext(catalog, ['revenue'], [{ field: 'order_date', bucket }]);

describe('calculations', () => {
  it('compares groups only with units that they fill', () => {
    expect(unitsFor(by())).toEqual(['day', 'week', 'month', 'quarter', 'year']);
    expect(unitsFor(by('week'))).toEqual(['week', 'month', 'quarter', 'year']);
    expect(unitsFor(by('quarter'))).toEqual(['quarter', 'year']);
  });

  it('finds what a change of the question broke', () => {
    const calculation = (change: Partial<Calculation>): Calculation => ({
      name: 'a',
      metric: 'revenue',
      kind: 'change',
      ...change,
    });
    expect(problemOf(calculation({ unit: 'week', back: 1 }), by('month'))).toBe('unit');
    expect(problemOf(calculation({ unit: 'year', back: 1 }), by('month'))).toBeNull();
    expect(problemOf(calculation({ kind: 'share', within: ['country'] }), by())).toBe('within');
    expect(problemOf(calculation({ metric: 'gone' }), by())).toBe('metric');
  });

  it('gives a pivot the shares of its rows and of its columns', () => {
    const groups = [{ field: 'country' }, { field: 'order_date' }];
    const sides = { rows: ['country'], cols: ['order_date'] };
    expect(wholesFor(calculationContext(catalog, [], groups, sides)).map((w) => w.within)).toEqual([
      [],
      ['country'],
      ['order_date'],
    ]);
    expect(wholesFor(calculationContext(catalog, [], groups.slice(1)))).toHaveLength(1);
  });

  it('never repeats a name', () => {
    const one = { metric: 'revenue', kind: 'share' } as const;
    expect(calculationName(one, ['revenue_share', 'revenue_share_2'])).toBe('revenue_share_3');
  });
});
