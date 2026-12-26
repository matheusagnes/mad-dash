import { afterEach, expect, it } from 'vitest';
import { blockToRows } from './blockToRows';
import { validateBlock } from './contract/validate';
import { blockToOption, type EChartableBlock } from './echarts/options';
import { formatNumber, setBlockLocale } from './format';
import { labeled, named } from './names';
import type { Block } from './types';

afterEach(() => setBlockLocale(null));

const read = (raw: unknown) => validateBlock(raw) as Block;

it('writes the names of the numbers in the language of the reader', () => {
  const line = read({
    type: 'line',
    labelFormat: { kind: 'weekday' },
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

it('writes the names in every chart, whatever its shape', () => {
  setBlockLocale('en');
  const weekday = { kind: 'weekday' };
  const cases: Array<[object, object]> = [
    [
      {
        type: 'heatmap',
        labelFormat: { kind: 'hour' },
        yFormat: weekday,
        xLabels: ['9'],
        yLabels: ['1'],
        values: [[5]],
        shades: [[null]],
      },
      { xLabels: ['09:00'], yLabels: ['Monday'] },
    ],
    [
      {
        type: 'treemap',
        labelFormat: { kind: 'month' },
        levelFormats: [weekday],
        nodes: [{ label: '1', value: 5, children: [{ label: '1', value: 5 }] }],
      },
      { nodes: [{ label: 'January', children: [{ label: 'Monday' }] }] },
    ],
    [
      {
        type: 'sankey',
        labelFormat: weekday,
        toFormat: { kind: 'month' },
        links: [{ from: '1', to: '1', value: 5 }],
      },
      { links: [{ from: 'Monday', to: 'January' }] },
    ],
    [
      {
        type: 'boxplot',
        labelFormat: weekday,
        boxes: [{ label: '7', count: 1, low: 1, q1: 1, median: 1, q3: 1, high: 1 }],
      },
      { boxes: [{ label: 'Sunday' }] },
    ],
    [
      { type: 'pie', labelFormat: weekday, data: [{ label: '7', value: 1 }] },
      { data: [{ label: 'Sunday' }] },
    ],
  ];
  for (const [raw, want] of cases) expect(named(read(raw))).toMatchObject(want);
});

it('writes the dates for a reader and leaves them as they are in a file', () => {
  setBlockLocale('en');
  const list = read({
    type: 'list',
    labelFormat: { kind: 'date', date: 'month' },
    items: [{ title: '2026-03-01', right: '4' }],
  });
  expect(labeled(list)).toMatchObject({ items: [{ title: 'Mar 2026' }] });
  expect(named(list)).toMatchObject({ items: [{ title: '2026-03-01' }] });
});

it('writes the series that a group makes, and not what follows their name', () => {
  setBlockLocale('en');
  const bars = read({
    type: 'bars',
    categories: ['BR'],
    seriesFormat: { kind: 'weekday' },
    series: [
      { name: '1 · Orders', values: [3] },
      { name: '—', values: [1] },
    ],
  });
  expect(named(bars)).toMatchObject({ series: [{ name: 'Monday · Orders' }, { name: '—' }] });
  expect(JSON.stringify(blockToOption(bars as EChartableBlock))).toContain('"Monday · Orders"');
});
