import { expect, it } from 'vitest';
import { newSheet, paste, readCell, withColumns, withRows, writeCell } from './sheet';

it('reads numbers as each language writes them', () => {
  for (const [locale, text, value] of [
    ['pt-BR', '1.234,5', 1234.5],
    ['pt-BR', 'R$ 1.234.567,89', 1234567.89],
    ['pt-BR', '-12', -12],
    ['pt-BR', '7%', 0.07],
    ['pt-BR', '0,5', 0.5],
    ['pt-BR', '1234,5', 1234.5],
    ['es', '1.234,5', 1234.5],
    ['en', '1,234.5', 1234.5],
    ['en', '-$10', -10],
    // What is not surely a number stays as it was written.
    ['pt-BR', '1.5', '1.5'],
    ['en', '1,5', '1,5'],
    ['pt-BR', '007', '007'],
    ['pt-BR', '12/10', '12/10'],
    ['pt-BR', ' Loja sul ', 'Loja sul'],
    ['pt-BR', '=B1*1.1', '=B1*1.1'],
    ['pt-BR', '  ', null],
  ] as const) {
    expect(readCell(text, locale), `${locale} ${text}`).toBe(value);
  }
  for (const value of [1234.5, -0.07, 'Loja', '=A1', null]) {
    expect(readCell(writeCell(value, 'pt-BR'), 'pt-BR')).toBe(value);
  }
});

it('pastes from another spreadsheet, and grows to hold it', () => {
  const sheet = paste(newSheet(), 4, 2, 'Sul\t10,5\r\nNorte\t\r\n', 'pt-BR');
  expect(sheet.columns).toHaveLength(4);
  expect(sheet.rows).toHaveLength(6);
  expect(sheet.rows[4]).toEqual([null, null, 'Sul', 10.5]);
  expect(sheet.rows[5]).toEqual([null, null, 'Norte', null]);
  const largest = paste(
    newSheet(),
    0,
    0,
    Array(300).fill(Array(30).fill('1').join('\t')).join('\n'),
    'en',
  );
  expect([largest.rows.length, largest.rows[0].length, largest.columns.length]).toEqual([
    200, 20, 20,
  ]);
});

it('grows and shrinks at the end', () => {
  const sheet = withRows(withColumns(newSheet(), 1), 6);
  expect(sheet.rows).toEqual(Array(6).fill([null]));
  expect(sheet.columns).toHaveLength(1);
});
