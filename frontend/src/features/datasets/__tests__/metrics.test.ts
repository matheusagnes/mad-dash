import { describe, expect, it } from 'vitest';
import { dropMetrics, putMetric } from '../lib/metrics';
import type { NamedMetric } from '../types';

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
