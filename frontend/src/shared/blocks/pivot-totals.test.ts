import { expect, it } from 'vitest';
import { blockToRows } from './blockToRows';
import { buildPivotModel } from './pivot-model';
import type { PivotBlock } from './types';

it.each(
  [false, true].flatMap((rows) =>
    [false, true].flatMap((cols) => [false, true].map((grand) => ({ rows, cols, grand }))),
  ),
)('preserves independent server totals: $rows / $cols / $grand', ({ rows, cols, grand }) => {
  const block: PivotBlock = {
    type: 'pivot',
    rowFields: ['Country'],
    colFields: ['Year'],
    rowHeaders: [['BR']],
    colHeaders: [['2025'], ['2026']],
    measures: [
      { key: 'avg', label: 'Average' },
      { key: 'amount', label: 'Amount' },
    ],
    cells: [[10, 20, 30, 40]],
    ...(rows ? { rowTotals: [[23.4, 60]] } : {}),
    ...(cols ? { colTotals: [10, 20, 30, 40] } : {}),
    ...(grand ? { grandTotal: [23.4, null] } : {}),
  };
  const model = buildPivotModel(block);
  const exported = blockToRows(block)!;
  for (const row of model.footerRows)
    expect(row.reduce((sum, cell) => sum + cell.colSpan, 0)).toBe(model.colCount);
  for (const row of exported.rows) expect(row).toHaveLength(exported.headers.length);
  expect(model.footerRows.length > 0).toBe(cols || grand);
  expect(exported.rows).toHaveLength(cols || grand ? 2 : 1);
  if (grand) {
    expect(
      model.footerRows.flat().some((cell) => cell.value === 23.4 && cell.measure === 'avg'),
    ).toBe(true);
    expect(exported.rows.at(-1)?.slice(-2)).toEqual([23.4, '']);
    if (!rows)
      expect(model.footerRows.flat().some((cell) => cell.text === 'Total — Average')).toBe(true);
  }
});
