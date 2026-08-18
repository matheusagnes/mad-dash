/**
 * querySpecHash for the pivot kind — Tier A ONLY in v1: EVERYTHING in the
 * spec is query-affecting (zones, buckets, values, OPTIONS — the server
 * computes totals — and filters). Nothing is display-only yet.
 */
import { describe, expect, it } from 'vitest';
import type { PivotQuery, PivotWidgetSpec } from '../types';
import { querySpecHash } from './spec-hash';

function spec(over: Partial<PivotQuery> = {}, params?: PivotWidgetSpec['params']): PivotWidgetSpec {
  return {
    pivot: {
      rows: [{ field: 'country' }],
      cols: [{ field: 'order_date', bucket: 'quarter' }],
      values: [{ metric: 'revenue' }],
      options: { rowTotals: true, colTotals: true, grandTotal: true, rowSubtotals: false },
      filters: [],
      ...over,
    },
    ...(params !== undefined ? { params } : {}),
  };
}

describe('querySpecHash (pivot)', () => {
  it('is stable for an identical spec', () => {
    expect(querySpecHash(spec())).toBe(querySpecHash(spec()));
  });

  it('changes when an OPTION toggles (totals are server-computed)', () => {
    const base = querySpecHash(spec());
    expect(
      querySpecHash(spec({ options: { rowTotals: true, colTotals: true, grandTotal: true, rowSubtotals: true } })),
    ).not.toBe(base);
    expect(
      querySpecHash(spec({ options: { rowTotals: false, colTotals: true, grandTotal: true, rowSubtotals: false } })),
    ).not.toBe(base);
  });

  it('normalizes ABSENT options to the defaults (same hash)', () => {
    const explicitDefaults = spec();
    const absent: PivotWidgetSpec = { pivot: { ...spec().pivot } };
    delete absent.pivot.options;
    delete absent.pivot.filters;
    expect(querySpecHash(absent)).toBe(querySpecHash(explicitDefaults));
  });

  it('changes on zone edits: fields, order, bucket, values', () => {
    const base = querySpecHash(spec());
    expect(querySpecHash(spec({ rows: [{ field: 'active' }] }))).not.toBe(base);
    expect(
      querySpecHash(spec({ rows: [{ field: 'country' }, { field: 'active' }] })),
    ).not.toBe(base);
    expect(querySpecHash(spec({ cols: [{ field: 'order_date', bucket: 'month' }] }))).not.toBe(
      base,
    );
    expect(querySpecHash(spec({ values: [{ metric: 'br_orders' }] }))).not.toBe(base);
    // Axis order is meaning (nesting order).
    const ab = querySpecHash(spec({ rows: [{ field: 'a' }, { field: 'b' }] }));
    const ba = querySpecHash(spec({ rows: [{ field: 'b' }, { field: 'a' }] }));
    expect(ab).not.toBe(ba);
  });

  it('changes when a filter or a param default changes', () => {
    const base = querySpecHash(spec());
    expect(
      querySpecHash(spec({ filters: [{ field: 'total', op: '>', value: 100 }] })),
    ).not.toBe(base);
    const withParam = querySpecHash(spec({}, [{ name: 'min_total' }]));
    expect(withParam).not.toBe(base);
    expect(querySpecHash(spec({}, [{ name: 'min_total', default: 5 }]))).not.toBe(withParam);
    // Param label is presentation-only — no refetch.
    expect(querySpecHash(spec({}, [{ name: 'min_total', label: 'Mínimo' }]))).toBe(withParam);
  });
});
