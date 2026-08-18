/**
 * Registry invariants: every backend-supported block type has a VizMeta, and
 * every accepts() reason is an i18n key that actually exists in BOTH locale
 * bundles (a dimmed viz must always be able to explain itself).
 */
import { describe, expect, it } from 'vitest';
import en from '@/app/i18n/en.json';
import ptBR from '@/app/i18n/pt-BR.json';
import { blockShape } from './lib/spec-hash';
import { BLOCK_TYPES, type WellMapping } from './types';
import { VIZ_REGISTRY, vizMeta } from './viz-registry';

function lookup(bundle: Record<string, unknown>, key: string): unknown {
  // 'builder:viz.reasons.x' → bundle.builder.viz.reasons.x
  const [ns, path] = key.split(':');
  return path
    .split('.')
    .reduce<unknown>(
      (node, part) =>
        node && typeof node === 'object' ? (node as Record<string, unknown>)[part] : undefined,
      bundle[ns],
    );
}

/** Mappings that exercise every arity branch. */
const MAPPINGS: WellMapping[] = [
  { labelCol: null, valueCols: [] },
  { labelCol: 'country', valueCols: [] },
  { labelCol: null, valueCols: ['total'] },
  { labelCol: 'country', valueCols: ['total'] },
  { labelCol: 'country', valueCols: ['total', 'buyers', 'orders'] },
];

describe('viz-registry', () => {
  it('covers every backend-supported block type exactly once', () => {
    expect(VIZ_REGISTRY.map((v) => v.id).sort()).toEqual([...BLOCK_TYPES].sort());
    for (const type of BLOCK_TYPES) {
      expect(vizMeta(type).id).toBe(type);
    }
  });

  it('every meta carries icon, label key and a family matching blockShape', () => {
    for (const meta of VIZ_REGISTRY) {
      expect(meta.icon).toBeTruthy();
      expect(meta.labelKey).toBe(`builder:viz.${meta.id}`);
      expect(meta.family).toBe(blockShape(meta.id));
      expect(lookup(ptBR, meta.labelKey)).toBeTypeOf('string');
      expect(lookup(en, meta.labelKey)).toBeTypeOf('string');
    }
  });

  it('accepts() reasons are i18n keys present in pt-BR and en', () => {
    for (const meta of VIZ_REGISTRY) {
      for (const mapping of MAPPINGS) {
        const result = meta.accepts(mapping);
        if (!result.ok) {
          expect(result.reasonKey, `${meta.id} reason`).toMatch(/^builder:/);
          expect(
            lookup(ptBR, result.reasonKey),
            `${result.reasonKey} missing in pt-BR`,
          ).toBeTypeOf('string');
          expect(lookup(en, result.reasonKey), `${result.reasonKey} missing in en`).toBeTypeOf(
            'string',
          );
        }
      }
    }
  });

  it('arity behaves per type on the canonical mappings', () => {
    const full: WellMapping = { labelCol: 'country', valueCols: ['total'] };
    const none: WellMapping = { labelCol: null, valueCols: [] };
    const multi: WellMapping = { labelCol: 'country', valueCols: ['a', 'b'] };

    expect(vizMeta('table').accepts(none).ok).toBe(true);
    expect(vizMeta('kpis').accepts(none).ok).toBe(false);
    expect(vizMeta('kpis').accepts({ labelCol: null, valueCols: ['total'] }).ok).toBe(true);
    expect(vizMeta('bar').accepts(full).ok).toBe(true);
    expect(vizMeta('bar').accepts(multi).ok).toBe(false); // single metric only
    expect(vizMeta('bars').accepts(multi).ok).toBe(true);
    expect(vizMeta('line').accepts({ labelCol: null, valueCols: ['total'] }).ok).toBe(false);
    expect(vizMeta('gauge').accepts({ labelCol: null, valueCols: ['total'] }).ok).toBe(true);
    expect(vizMeta('list').accepts({ labelCol: 'country', valueCols: [] }).ok).toBe(true);

    // scatter/combo fill TWO wells from the metric list.
    expect(vizMeta('scatter').accepts(full).ok).toBe(false);
    expect(vizMeta('scatter').accepts(multi).ok).toBe(true);
    expect(vizMeta('scatter').accepts({ labelCol: null, valueCols: ['a', 'b'] }).ok).toBe(true);
    expect(vizMeta('scatter').accepts({ labelCol: 'c', valueCols: ['a', 'b', 'c', 'd'] }).ok).toBe(
      false,
    );
    expect(vizMeta('combo').accepts(full).ok).toBe(false);
    expect(vizMeta('combo').accepts(multi).ok).toBe(true);
    expect(vizMeta('combo').accepts({ labelCol: null, valueCols: ['a', 'b'] }).ok).toBe(false);
  });

  it('scatter and combo explain that TWO metrics are needed', () => {
    const one: WellMapping = { labelCol: 'country', valueCols: ['total'] };
    for (const id of ['scatter', 'combo'] as const) {
      const result = vizMeta(id).accepts(one);
      expect(result.ok).toBe(false);
      if (!result.ok) expect(result.reasonKey).toBe('builder:viz.reasons.needTwoMetrics');
    }
  });

  it('trend requires a temporal dimension when the column type is known', () => {
    const mapping: WellMapping = { labelCol: 'month', valueCols: ['total'] };

    // No column metadata (SQL not run yet) → stay permissive.
    expect(vizMeta('trend').accepts(mapping).ok).toBe(true);
    expect(vizMeta('trend').accepts(mapping, [{ name: 'month', type: 'date' }]).ok).toBe(true);
    expect(vizMeta('trend').accepts(mapping, [{ name: 'month', type: 'datetime' }]).ok).toBe(true);

    const rejected = vizMeta('trend').accepts(mapping, [{ name: 'month', type: 'string' }]);
    expect(rejected.ok).toBe(false);
    if (!rejected.ok) expect(rejected.reasonKey).toBe('builder:viz.reasons.needTemporal');
  });
});
