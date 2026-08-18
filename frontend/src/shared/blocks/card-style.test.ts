/**
 * The per-placement override is applied CLIENT-SIDE over an already-validated
 * block, so these are the guarantees the three canvases rely on: pure, total,
 * and silent about keys the block type does not understand.
 */
import { describe, expect, it } from 'vitest';
import { applyCardStyle } from './card-style';
import type { Block } from './types';

const trend = (): Block => ({ type: 'trend', value: 10, points: [8, 10], invert: false });
const kpis = (): Block => ({ type: 'kpis', items: [{ label: 'A', value: '1' }] });
const table = (): Block => ({ type: 'table', columns: [{ key: 'a', label: 'a' }], rows: [] });

describe('applyCardStyle', () => {
  it('is the identity without an override', () => {
    const block = trend();
    expect(applyCardStyle(block, undefined)).toBe(block);
    expect(applyCardStyle(block, {})).toBe(block);
  });

  it('overlays only the keys the block type understands', () => {
    const out = applyCardStyle(trend(), {
      accent: 'var(--c-4)',
      variant: 'kpi',
      spark: 'area',
      columns: 4, // kpis-only — must not land on a trend
    }) as Extract<Block, { type: 'trend' }>;

    expect(out.accent).toBe('var(--c-4)');
    expect(out.variant).toBe('kpi');
    expect(out.spark).toBe('area');
    expect((out as unknown as Record<string, unknown>).columns).toBeUndefined();
  });

  it('applies columns to kpis and never an accent', () => {
    const out = applyCardStyle(kpis(), { columns: 4, variant: 'boxed', accent: '#fff' }) as Extract<
      Block,
      { type: 'kpis' }
    >;

    expect(out.columns).toBe(4);
    expect(out.variant).toBe('boxed');
    expect((out as unknown as Record<string, unknown>).accent).toBeUndefined();
  });

  it('leaves a block that understands nothing untouched', () => {
    const block = table();
    expect(applyCardStyle(block, { accent: '#fff', variant: 'kpi' })).toBe(block);
  });

  it('never carries hideTitle onto the block (it is cell chrome)', () => {
    const out = applyCardStyle(trend(), { hideTitle: true }) as unknown as Record<string, unknown>;
    expect(out.hideTitle).toBeUndefined();
  });

  it('does not mutate its input', () => {
    const block = trend();
    const copy = JSON.parse(JSON.stringify(block));
    applyCardStyle(block, { accent: '#abcdef' });
    expect(block).toEqual(copy);
  });
});
