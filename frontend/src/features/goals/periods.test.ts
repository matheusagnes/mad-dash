import { expect, it } from 'vitest';
import { pageOf, periodsOf, titleOf, turn } from './periods';

it('has the periods of a page, by their first day', () => {
  const page = { year: 2028, month: 1 };
  expect(periodsOf('month', page, 'pt-BR').map((p) => p.startsOn)).toHaveLength(12);
  expect(periodsOf('month', page, 'pt-BR')[2]).toEqual({ startsOn: '2028-03-01', label: 'março' });
  const days = periodsOf('day', page, 'en');
  expect(days).toHaveLength(29);
  expect(days[28].startsOn).toBe('2028-02-29');
  expect(periodsOf('year', page, 'en').map((p) => p.label)).toEqual([
    '2027',
    '2028',
    '2029',
    '2030',
    '2031',
    '2032',
  ]);
  expect(titleOf('year', page, 'en')).toBe('2027 – 2032');
});

it('turns the page, and finds the one of a day', () => {
  expect(turn('day', { year: 2026, month: 11 }, 1)).toEqual({ year: 2027, month: 0 });
  expect(turn('month', { year: 2026, month: 11 }, -1)).toEqual({ year: 2025, month: 11 });
  expect(turn('year', { year: 2026, month: 0 }, 1).year).toBe(2032);
  expect(pageOf('2026-12-01')).toEqual({ year: 2026, month: 11 });
});
