import { describe, expect, it } from 'vitest';
import { conditionOf } from './DateFilterValue';

describe('conditionOf', () => {
  it.each([
    ['last-30-days', '=', 'last-30-days', ''],
    ['2026-01-01..2026-01-31', 'between', '2026-01-01', '2026-01-31'],
    ['2026-01-01..', '>=', '2026-01-01', ''],
    ['..2026-01-31', '<=', '2026-01-31', ''],
    ['', '=', '', ''],
  ])('%j is %s %s %s', (picked, op, value, value2) => {
    expect(conditionOf(picked)).toEqual({ op, value, value2 });
  });
});
