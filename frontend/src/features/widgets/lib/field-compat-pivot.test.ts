/**
 * Pivot zone accept rules: rows/cols take fields only (one axis at a time),
 * values take named metrics or numeric fields, a zone AT ITS SERVER CAP
 * rejects (the UI dims it 40% with the reason).
 */
import { describe, expect, it } from 'vitest';
import { pivotDefaultZone, pivotZoneAccepts, type PivotZonesState } from './field-compat';
import type { CatalogItem } from './model-fields';

const field = (name: string, type: CatalogItem['type'] = 'string'): CatalogItem => ({
  kind: 'field',
  name,
  label: name,
  type,
  origin: 'orders',
});

const metric = (name: string): CatalogItem => ({
  kind: 'metric',
  name,
  label: name,
  type: 'number',
  origin: '__metrics__',
});

const state = (over: Partial<PivotZonesState> = {}): PivotZonesState => ({
  rows: [],
  cols: [],
  values: [],
  ...over,
});

describe('pivotZoneAccepts', () => {
  it('rows/cols take any field, never a named metric', () => {
    expect(pivotZoneAccepts('rows', field('country'), state()).ok).toBe(true);
    expect(pivotZoneAccepts('cols', field('order_date', 'date'), state()).ok).toBe(true);
    expect(pivotZoneAccepts('rows', field('total', 'number'), state()).ok).toBe(true);
    expect(pivotZoneAccepts('rows', metric('revenue'), state())).toEqual({
      ok: false,
      reasonKey: 'builder:pivot.reasons.fieldsOnly',
    });
    expect(pivotZoneAccepts('cols', metric('revenue'), state()).ok).toBe(false);
  });

  it('values take named metrics and numeric fields (sum default), nothing else', () => {
    expect(pivotZoneAccepts('values', metric('revenue'), state()).ok).toBe(true);
    expect(pivotZoneAccepts('values', field('total', 'number'), state()).ok).toBe(true);
    expect(pivotZoneAccepts('values', field('country'), state())).toEqual({
      ok: false,
      reasonKey: 'builder:pivot.reasons.valuesNumeric',
    });
  });

  it('a field lives on ONE axis at a time (duplicate across rows+cols)', () => {
    const s = state({ rows: [{ id: 'r1', field: 'country' }] });
    expect(pivotZoneAccepts('cols', field('country'), s)).toEqual({
      ok: false,
      reasonKey: 'builder:pivot.reasons.duplicate',
    });
    expect(pivotZoneAccepts('rows', field('country'), s).ok).toBe(false);
    expect(pivotZoneAccepts('values', metric('revenue'), state({
      values: [{ id: 'v1', metric: 'revenue' }],
    }))).toEqual({ ok: false, reasonKey: 'builder:pivot.reasons.duplicate' });
  });

  it('a zone at its cap rejects with the zone-full reason', () => {
    const fullRows = state({
      rows: [
        { id: 'r1', field: 'a' },
        { id: 'r2', field: 'b' },
        { id: 'r3', field: 'c' },
      ],
    });
    expect(pivotZoneAccepts('rows', field('d'), fullRows)).toEqual({
      ok: false,
      reasonKey: 'builder:pivot.reasons.rowsFull',
    });
    const fullCols = state({
      cols: [
        { id: 'c1', field: 'a' },
        { id: 'c2', field: 'b' },
      ],
    });
    expect(pivotZoneAccepts('cols', field('d'), fullCols)).toEqual({
      ok: false,
      reasonKey: 'builder:pivot.reasons.colsFull',
    });
    const fullValues = state({
      values: ['m1', 'm2', 'm3', 'm4', 'm5'].map((m, i) => ({ id: `v${i}`, metric: m })),
    });
    expect(pivotZoneAccepts('values', metric('m6'), fullValues)).toEqual({
      ok: false,
      reasonKey: 'builder:pivot.reasons.valuesFull',
    });
  });
});

describe('pivotDefaultZone', () => {
  it('routes metrics and numeric fields to values, other fields to rows then cols', () => {
    expect(pivotDefaultZone(metric('revenue'), state())).toBe('values');
    expect(pivotDefaultZone(field('total', 'number'), state())).toBe('values');
    expect(pivotDefaultZone(field('country'), state())).toBe('rows');
    const fullRows = state({
      rows: [
        { id: 'r1', field: 'a' },
        { id: 'r2', field: 'b' },
        { id: 'r3', field: 'c' },
      ],
    });
    expect(pivotDefaultZone(field('country'), fullRows)).toBe('cols');
  });
});
