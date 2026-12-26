import { expect, it } from 'vitest';
import type { LineBlock } from '@/shared/blocks/types';
import type { Metric } from '../api';
import { readAddress } from '../lib/address';
import { isSameKind, joined, questionOf, sharedDimensions } from '../lib/view';

const metric = (over: Partial<Metric> = {}): Metric => ({
  dataset: { ulid: '01A', name: 'Sales' },
  name: 'revenue',
  label: 'Revenue',
  description: '',
  library: false,
  owner: null,
  verification: null,
  dataSource: null,
  permissions: { canEdit: false },
  dateField: 'sold_at',
  dimensions: [
    { name: 'country', label: 'Country', type: 'string' },
    { name: 'seller', label: 'Seller', type: 'string' },
  ],
  ...over,
});

it('asks for the days of the period in the date of the metric', () => {
  expect(
    questionOf(metric(), { grain: 'month' }, 'last-7-days', '2026-12-26')?.query,
  ).toMatchObject({
    metrics: ['revenue'],
    dimensions: [{ field: 'sold_at', bucket: 'month' }],
    filters: [{ field: 'sold_at', op: 'between', value: ['2026-12-19', '2026-12-25'] }],
  });
  expect(questionOf(metric(), null, '', '2026-12-26')?.query).toMatchObject({
    dimensions: [],
    filters: [],
  });
});

it('asks nothing that the model cannot answer', () => {
  const today = '2026-12-26';
  expect(questionOf(metric({ dateField: null }), { grain: 'day' }, '', today)).toBeNull();
  // Showing all the days would pass for the answer of the period.
  expect(questionOf(metric({ dateField: null }), null, 'last-7-days', today)).toBeNull();
  expect(questionOf(metric(), { field: 'secret' }, '', today)).toBeNull();
});

it('compares by what every metric has', () => {
  const other = metric({ dimensions: [{ name: 'country', label: 'Country', type: 'string' }] });
  expect(sharedDimensions([metric(), other]).map(({ name }) => name)).toEqual(['country']);
  expect(isSameKind([metric(), other])).toBe(true);
  expect(isSameKind([metric(), metric({ semanticType: 'percent' })])).toBe(false);
});

it('joins lines of different days, and leaves a gap where one has no number', () => {
  const line = (xLabels: string[], points: number[]): LineBlock => ({
    type: 'line',
    xLabels,
    series: [{ name: 'x', color: 'red', points }],
  });
  const one = joined(
    [line(['2026-02-01', '2026-01-01'], [2, 1]), line(['2026-02-01', '2026-03-01'], [20, 30])],
    ['A', 'B'],
  );
  expect(one?.xLabels).toEqual(['2026-01-01', '2026-02-01', '2026-03-01']);
  expect(one?.series).toMatchObject([
    { name: 'A', points: [1, 2, 0], missing: [2] },
    { name: 'B', points: [0, 20, 30], missing: [0] },
  ]);
  expect(joined([{ type: 'kpis', items: [] }], ['A'])).toBeNull();
});

it('reads an address that somebody wrote by hand', () => {
  const params = new URLSearchParams('m=01A.revenue&m=broken&grain=century&period=');
  expect(readAddress(params)).toEqual({
    metrics: [{ dataset: '01A', name: 'revenue' }],
    view: { grain: 'month' },
    period: '',
  });
});
