// "Marcar evento aqui": which charts offer it, and what date a click yields.
//
// The offer has to be conservative. A chart whose x-axis is not really a date
// axis — product names, or dates ordered by value — must NOT invite the user
// to pin an event to a position that means nothing; the same rule the backend
// annotator applies before it draws anything.

import { describe, expect, it } from 'vitest';
import { eventDateAt, temporalAxisOf } from '../lib/mark-event';
import type { BarBlock, BarsBlock, DonutBlock, LineBlock, TrendBlock } from '@/shared/blocks/types';

const line = (xLabels: string[]): LineBlock => ({
  type: 'line',
  xLabels,
  series: [{ name: 'a', color: 'var(--c-1)', points: xLabels.map(() => 1) }],
});

describe('temporalAxisOf', () => {
  it('accepts an ascending date axis', () => {
    expect(temporalAxisOf(line(['2026-08-12', '2026-08-13', '2026-08-14']))).toEqual([
      '2026-08-12',
      '2026-08-13',
      '2026-08-14',
    ]);
  });

  it('accepts the timestamp shape a Postgres date_trunc returns', () => {
    expect(temporalAxisOf(line(['2026-08-12 00:00:00', '2026-08-13 00:00:00']))).not.toBeNull();
  });

  it('accepts month and year buckets', () => {
    expect(temporalAxisOf(line(['2026-01', '2026-02', '2026-03']))).not.toBeNull();
    expect(temporalAxisOf(line(['2024', '2025', '2026']))).not.toBeNull();
  });

  it('refuses a category axis', () => {
    expect(temporalAxisOf(line(['BR', 'DE', 'JP']))).toBeNull();
  });

  it('refuses a date axis that is not ascending — a chart ordered by value', () => {
    expect(temporalAxisOf(line(['2026-08-15', '2026-08-12', '2026-08-14']))).toBeNull();
  });

  it('refuses numeric categories that merely look like years', () => {
    expect(temporalAxisOf(line(['1000', '2000', '3000']))).toBeNull();
  });

  it('refuses an axis of fewer than two buckets', () => {
    expect(temporalAxisOf(line(['2026-08-12']))).toBeNull();
  });

  it('refuses a horizontal bar chart — its category axis is vertical', () => {
    const block: BarBlock = {
      type: 'bar',
      horizontal: true,
      data: [
        { label: '2026-08-12', value: 1 },
        { label: '2026-08-13', value: 2 },
      ],
    };
    expect(temporalAxisOf(block)).toBeNull();
  });

  it('reads categories on bars and labels on bar', () => {
    const bars: BarsBlock = {
      type: 'bars',
      categories: ['2026-08-12', '2026-08-13'],
      series: [{ name: 'a', color: 'var(--c-1)', values: [1, 2] }],
    };
    const bar: BarBlock = {
      type: 'bar',
      data: [
        { label: '2026-08-12', value: 1 },
        { label: '2026-08-13', value: 2 },
      ],
    };

    expect(temporalAxisOf(bars)).toEqual(['2026-08-12', '2026-08-13']);
    expect(temporalAxisOf(bar)).toEqual(['2026-08-12', '2026-08-13']);
  });

  it('refuses block types that carry no temporal axis at all', () => {
    const donut: DonutBlock = {
      type: 'donut',
      data: [
        { label: '2026-08-12', value: 1 },
        { label: '2026-08-13', value: 2 },
      ],
    };
    expect(temporalAxisOf(donut)).toBeNull();
    expect(temporalAxisOf(undefined)).toBeNull();
  });

  it('offers the flow on a trend sparkline too', () => {
    const trend: TrendBlock = {
      type: 'trend',
      value: 2,
      points: [1, 2],
      xLabels: ['2026-08-12', '2026-08-13'],
    };
    expect(temporalAxisOf(trend)).not.toBeNull();
  });
});

describe('eventDateAt', () => {
  const labels = ['2026-08-12', '2026-08-13 00:00:00', '2026-08', '2026'];

  it('yields a plain date for a day bucket', () => {
    expect(eventDateAt(labels, 0)).toBe('2026-08-12');
  });

  it('drops the midnight a day bucket carries — 00:00 is the bucket, not a time', () => {
    expect(eventDateAt(labels, 1)).toBe('2026-08-13');
  });

  it('completes a month or year bucket to its first day', () => {
    expect(eventDateAt(labels, 2)).toBe('2026-08-01');
    expect(eventDateAt(labels, 3)).toBe('2026-01-01');
  });

  it('keeps a real time of day (an hourly axis)', () => {
    expect(eventDateAt(['2026-08-12 09:00:00'], 0)).toBe('2026-08-12T09:00');
  });

  it('returns null outside the axis', () => {
    expect(eventDateAt(labels, 99)).toBeNull();
  });
});
