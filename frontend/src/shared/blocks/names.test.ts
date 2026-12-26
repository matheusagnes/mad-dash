import { afterEach, expect, it } from 'vitest';
import { blockToRows } from './blockToRows';
import { validateBlock } from './contract/validate';
import { formatNumber, setBlockLocale } from './format';
import { named } from './names';
import type { Block } from './types';

afterEach(() => setBlockLocale(null));

const read = (raw: unknown) => validateBlock(raw) as Block;

it('writes the names of the numbers in the language of the reader', () => {
  const line = read({
    type: 'line',
    labels: { kind: 'weekday' },
    xLabels: ['1', '7', ''],
    series: [{ name: 'n', color: 'red', points: [1, 2, 3] }],
  });
  setBlockLocale('pt-BR');
  expect(named(line)).toMatchObject({ xLabels: ['segunda-feira', 'domingo', ''] });
  setBlockLocale('en');
  expect(named(line)).toMatchObject({ xLabels: ['Monday', 'Sunday', ''] });
  expect(named(line)).toBe(named(line));
  expect(line).toMatchObject({ xLabels: ['1', '7', ''] });
});

it('writes the same names as the server', () => {
  const cases: Array<[number, Parameters<typeof formatNumber>[1], string, string, string]> = [
    [3, { kind: 'month' }, 'março', 'March', 'marzo'],
    [9, { kind: 'hour' }, '09:00', '09:00', '09:00'],
    [8, { kind: 'weekday' }, '8', '8', '8'],
    [2000, { kind: 'range', step: 1000 }, '2.000 – 3.000', '2,000 – 3,000', '2000 – 3000'],
    [0.2, { kind: 'range', step: 0.1 }, '0,2 – 0,3', '0.2 – 0.3', '0,2 – 0,3'],
  ];
  for (const [value, format, pt, en, es] of cases) {
    for (const [locale, want] of Object.entries({ 'pt-BR': pt, en, es })) {
      setBlockLocale(locale);
      expect(formatNumber(value, format)).toBe(want);
    }
  }
});

it('names the headers of a pivot and the cells of a table, also in a file', () => {
  setBlockLocale('en');
  const pivot = read({
    type: 'pivot',
    rowFields: ['Day', 'Rate'],
    colFields: [],
    rowFormats: [{ kind: 'weekday' }, null],
    rowHeaders: [['2', '5']],
    colHeaders: [],
    measures: [{ key: 'n', label: 'n' }],
    cells: [[4]],
    rowSubtotals: [{ path: ['2'], cells: [4] }],
  });
  expect(named(pivot)).toMatchObject({
    rowHeaders: [['Tuesday', '5']],
    rowSubtotals: [{ path: ['Tuesday'] }],
  });
  expect(blockToRows(pivot)?.rows).toEqual([['Tuesday', '5', 4]]);

  const table = read({
    type: 'table',
    columns: [{ key: 'spent', label: 'Spent', format: { kind: 'range', step: 10 } }],
    rows: [{ spent: 20 }],
  });
  expect(blockToRows(table)?.rows).toEqual([['20 – 30']]);
});
