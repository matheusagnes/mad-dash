import { describe, expect, it } from 'vitest';
import type { ResultColumn } from '../types';
import { defaultWell, modelDefaultWell, modelWellAccepts, wellAccepts } from './field-compat';
import type { CatalogItem } from './model-fields';

const col = (type: ResultColumn['type']): ResultColumn => ({ name: 'c', type });

describe('wellAccepts', () => {
  it('metric well only takes numeric columns', () => {
    expect(wellAccepts('metric', col('number'))).toEqual({ ok: true });
    for (const type of ['string', 'boolean', 'date', 'datetime', 'json', 'binary'] as const) {
      const result = wellAccepts('metric', col(type));
      expect(result.ok).toBe(false);
      if (!result.ok) {
        expect(result.reasonKey).toBe('builder:wells.reasons.metricNumeric');
      }
    }
  });

  it('dimension well takes any column', () => {
    for (const type of ['number', 'string', 'boolean', 'date', 'datetime', 'json', 'binary'] as const) {
      expect(wellAccepts('dimension', col(type))).toEqual({ ok: true });
    }
  });
});

describe('defaultWell', () => {
  it('numbers land in metrics, everything else in the dimension', () => {
    expect(defaultWell(col('number'))).toBe('metric');
    expect(defaultWell(col('string'))).toBe('dimension');
    expect(defaultWell(col('date'))).toBe('dimension');
  });
});

// ---- model kind (catalog items) ----

const fieldItem = (type: CatalogItem['type']): CatalogItem => ({
  kind: 'field',
  name: 'f',
  label: 'F',
  type,
  origin: 'orders',
});

const metricItem = (): CatalogItem => ({
  kind: 'metric',
  name: 'revenue',
  label: 'Revenue',
  type: 'number',
  origin: '__metrics__',
});

describe('modelWellAccepts', () => {
  it('a named metric goes ONLY in the metric well', () => {
    expect(modelWellAccepts('metric', metricItem())).toEqual({ ok: true });
    const result = modelWellAccepts('dimension', metricItem());
    expect(result.ok).toBe(false);
    if (!result.ok) {
      expect(result.reasonKey).toBe('builder:wells.reasons.metricNotDimension');
    }
  });

  it('the metric well takes numeric fields OR named metrics', () => {
    expect(modelWellAccepts('metric', fieldItem('number'))).toEqual({ ok: true });
    for (const type of ['string', 'boolean', 'date', 'datetime'] as const) {
      const result = modelWellAccepts('metric', fieldItem(type));
      expect(result.ok).toBe(false);
      if (!result.ok) {
        expect(result.reasonKey).toBe('builder:wells.reasons.metricNumeric');
      }
    }
  });

  it('the dimension well takes any field (numeric included)', () => {
    for (const type of ['number', 'string', 'boolean', 'date', 'datetime'] as const) {
      expect(modelWellAccepts('dimension', fieldItem(type))).toEqual({ ok: true });
    }
  });
});

describe('modelDefaultWell', () => {
  it('metrics and numeric fields land in metrics, everything else in dimensions', () => {
    expect(modelDefaultWell(metricItem())).toBe('metric');
    expect(modelDefaultWell(fieldItem('number'))).toBe('metric');
    expect(modelDefaultWell(fieldItem('string'))).toBe('dimension');
    expect(modelDefaultWell(fieldItem('date'))).toBe('dimension');
    expect(modelDefaultWell(fieldItem('boolean'))).toBe('dimension');
  });
});
