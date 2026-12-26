import { describe, expect, it } from 'vitest';
import {
  dropFields,
  dropMetrics,
  dropSegments,
  putMetric,
  putSegment,
  renameField,
} from '../lib/metrics';
import type { NamedMetric, Segment } from '../types';

const metrics: NamedMetric[] = [
  { name: 'revenue', label: 'Revenue', agg: 'sum', field: 'value' },
  { name: 'total', label: 'Total', agg: 'count', field: '*' },
  { name: 'ticket', label: 'Ticket', expression: 'revenue / total' },
  { name: 'share', label: 'Share', expression: 'ticket / total(ticket)' },
  { name: 'other', label: 'Other', expression: 'my_revenue + 1' },
];
const names = (list: NamedMetric[]) => list.map((metric) => metric.name);

describe('metrics calculated with others', () => {
  it('follow a metric that changes its name, and leave functions and longer names alone', () => {
    const next: NamedMetric = { name: 'orders', label: 'Orders', agg: 'count', field: '*' };
    expect(putMetric(metrics, 'total', next).slice(1)).toEqual([
      next,
      { ...metrics[2], expression: 'revenue / orders' },
      metrics[3],
      metrics[4],
    ]);
    const renamed = { ...metrics[0], name: 'sales' } as NamedMetric;
    expect(putMetric(metrics, 'revenue', renamed)[4]).toEqual(metrics[4]);
    expect(names(putMetric(metrics, null, next))).toHaveLength(6);
  });

  it('go away with what they were made of', () => {
    expect(names(dropMetrics(metrics, (metric) => metric.name === 'revenue'))).toEqual([
      'total',
      'other',
    ]);
  });
});

describe('segments', () => {
  const active: Segment = {
    name: 'active',
    label: 'Active',
    filter: [{ field: 'status', op: '=', value: 'on' }],
  };
  const big: Segment = {
    name: 'big',
    label: 'Big',
    filter: [{ field: 'value', op: '>', value: 9 }],
  };
  const meaning = {
    segments: [active, big],
    metrics: [
      { name: 'people', label: 'P', agg: 'count', field: '*', filter: [{ segment: 'active' }] },
      { name: 'all', label: 'A', agg: 'count', field: '*' },
      { name: 'share', label: 'S', expression: 'people / all' },
    ] as NamedMetric[],
  };

  it('take their new name into the metrics', () => {
    const next = putSegment(meaning, 'active', { ...active, name: 'alive' });
    expect(next.segments.map(({ name }) => name)).toEqual(['alive', 'big']);
    expect(next.metrics[0]).toMatchObject({ filter: [{ segment: 'alive' }] });
  });

  it('follow a field that changes its name', () => {
    const next = renameField(meaning, 'status', 'state');
    expect(next.segments[0].filter[0].field).toBe('state');
    expect(next.segments[1]).toEqual(big);
    expect(next.metrics).toEqual(meaning.metrics);
  });

  it('take with them the metrics that were made of them', () => {
    const left = { segments: [big], metrics: [meaning.metrics[1]] };
    expect(dropSegments(meaning, ({ name }) => name === 'active')).toEqual(left);
    expect(dropFields(meaning, ['status'])).toEqual(left);
  });
});
