/**
 * pivot-spec: draft → canonical kind=pivot spec (filters via the model
 * mechanism verbatim) and spec → draft hydration (edit path).
 */
import { describe, expect, it } from 'vitest';
import { PIVOT_OPTION_DEFAULTS, type PivotWidgetSpec } from '../types';
import type { ModelFilterDraft } from './model-spec';
import {
  emptyPivot,
  hydratePivotDraft,
  isPivotRunnable,
  pivotDraftSpec,
  PIVOT_ZONE_CAPS,
  type PivotDraft,
} from './pivot-spec';

const filterDraft = (over: Partial<ModelFilterDraft> = {}): ModelFilterDraft => ({
  id: 'f1',
  field: 'total',
  fieldType: 'number',
  op: '>',
  value: '100',
  value2: '',
  useParam: false,
  param: '',
  ...over,
});

function draft(over: Partial<PivotDraft> = {}): PivotDraft {
  return { ...emptyPivot(), datasetUlid: 'DS1', ...over };
}

describe('isPivotRunnable', () => {
  it('needs ≥1 row AND ≥1 value', () => {
    expect(isPivotRunnable(draft())).toBe(false);
    expect(isPivotRunnable(draft({ rows: [{ id: 'r', field: 'country' }] }))).toBe(false);
    expect(isPivotRunnable(draft({ values: [{ id: 'v', metric: 'revenue' }] }))).toBe(false);
    expect(
      isPivotRunnable(
        draft({
          rows: [{ id: 'r', field: 'country' }],
          values: [{ id: 'v', metric: 'revenue' }],
        }),
      ),
    ).toBe(true);
  });
});

describe('pivotDraftSpec', () => {
  it('emits the canonical wire shape (options always in full, filters compiled)', () => {
    const spec = pivotDraftSpec(
      draft({
        rows: [{ id: 'r1', field: 'country' }],
        cols: [{ id: 'c1', field: 'order_date', bucket: 'quarter' }],
        values: [{ id: 'v1', metric: 'revenue' }],
        options: { ...PIVOT_OPTION_DEFAULTS, rowSubtotals: true },
        filters: [filterDraft()],
      }),
    );
    expect(spec).toEqual({
      pivot: {
        rows: [{ field: 'country' }],
        cols: [{ field: 'order_date', bucket: 'quarter' }],
        values: [{ metric: 'revenue' }],
        options: { rowTotals: true, colTotals: true, grandTotal: true, rowSubtotals: true },
        filters: [{ field: 'total', op: '>', value: 100 }],
      },
    });
  });

  it('declares spec.params for param-backed filters (model mechanism verbatim)', () => {
    const spec = pivotDraftSpec(
      draft({
        rows: [{ id: 'r1', field: 'country' }],
        values: [{ id: 'v1', metric: 'revenue' }],
        filters: [
          filterDraft({ useParam: true, param: 'min_total' }),
          filterDraft({ id: 'f2', field: '', useParam: true, param: 'ignored' }), // incomplete
        ],
      }),
    );
    expect(spec.params).toEqual([{ name: 'min_total' }]);
    expect(spec.pivot.filters).toEqual([{ field: 'total', op: '>', param: 'min_total' }]);
  });

  it('prunes incomplete filter rows and omits params when none declared', () => {
    const spec = pivotDraftSpec(
      draft({
        rows: [{ id: 'r1', field: 'country' }],
        values: [{ id: 'v1', metric: 'revenue' }],
        filters: [filterDraft({ value: '' })],
      }),
    );
    expect(spec.pivot.filters).toEqual([]);
    expect('params' in spec).toBe(false);
  });
});

describe('hydratePivotDraft', () => {
  it('round-trips a spec through the draft', () => {
    const spec: PivotWidgetSpec = {
      pivot: {
        rows: [{ field: 'country' }, { field: 'active' }],
        cols: [{ field: 'order_date', bucket: 'month' }],
        values: [{ metric: 'revenue' }, { metric: 'total' }],
        options: { rowTotals: false, colTotals: true, grandTotal: true, rowSubtotals: true },
        filters: [{ field: 'total', op: '>', value: 100 }],
      },
    };
    const hydrated = hydratePivotDraft(spec, 'DS1');
    expect(hydrated.datasetUlid).toBe('DS1');
    expect(hydrated.rows.map((r) => r.field)).toEqual(['country', 'active']);
    expect(hydrated.cols[0]).toMatchObject({ field: 'order_date', bucket: 'month' });
    expect(hydrated.values.map((v) => v.metric)).toEqual(['revenue', 'total']);
    expect(hydrated.options).toEqual(spec.pivot.options);
    expect(hydrated.filters[0]).toMatchObject({ field: 'total', op: '>', value: '100' });
    // Stable per-session ids exist on every hydrated row.
    expect(new Set([...hydrated.rows, ...hydrated.cols, ...hydrated.values].map((e) => e.id)).size).toBe(5);
    expect(pivotDraftSpec(hydrated)).toEqual({ ...spec, pivot: { ...spec.pivot } });
  });

  it('defaults absent options and filters', () => {
    const hydrated = hydratePivotDraft(
      { pivot: { rows: [{ field: 'country' }], cols: [], values: [{ metric: 'revenue' }] } },
      null,
    );
    expect(hydrated.options).toEqual(PIVOT_OPTION_DEFAULTS);
    expect(hydrated.filters).toEqual([]);
  });
});

describe('PIVOT_ZONE_CAPS', () => {
  it('mirrors the server caps (≤3 rows / ≤2 cols / ≤5 values)', () => {
    expect(PIVOT_ZONE_CAPS).toEqual({ rows: 3, cols: 2, values: 5 });
  });
});
