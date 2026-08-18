// Tests for the public page's own copy of the param helpers (deliberate
// duplication of features/dashboards/lib/params — see params.ts header).
// Semantics must stay in lockstep with the studio and embed copies.
import { describe, expect, it } from 'vitest';
import { defaultValueOf, paramsForWidget, stableParamsKey } from './params';
import type { PublicFilterDef, PublicLayoutItem } from '../types';

const def = (over: Partial<PublicFilterDef> = {}): PublicFilterDef => ({
  key: 'region',
  label: 'Region',
  type: 'select',
  ...over,
});

const item = (over: Partial<PublicLayoutItem> = {}): PublicLayoutItem => ({
  widget: 'w1',
  x: 0,
  y: 0,
  w: 6,
  h: 4,
  ...over,
});

describe('defaultValueOf', () => {
  it('is empty without a default', () => {
    expect(defaultValueOf(def())).toBe('');
  });

  it('stringifies scalars', () => {
    expect(defaultValueOf(def({ default: 42 }))).toBe('42');
    expect(defaultValueOf(def({ default: true }))).toBe('true');
  });

  it('joins list defaults with commas', () => {
    expect(defaultValueOf(def({ default: ['a', 'b', 3] }))).toBe('a,b,3');
  });
});

describe('paramsForWidget', () => {
  it('auto-binds by def key when the item has no binding', () => {
    expect(paramsForWidget([def()], { region: 'south' }, item())).toEqual({ region: 'south' });
  });

  it('falls back to the def default when the session has no value', () => {
    expect(paramsForWidget([def({ default: 'north' })], {}, item())).toEqual({ region: 'north' });
  });

  it('skips unset filters entirely', () => {
    expect(paramsForWidget([def()], {}, item())).toEqual({});
  });

  it('renames through an explicit param binding', () => {
    const it2 = item({ bindings: { region: { target: 'param', param: 'uf' } } });
    expect(paramsForWidget([def()], { region: 'south' }, it2)).toEqual({ uf: 'south' });
  });

  it("sends nothing for 'ignore' and 'field' bindings", () => {
    const ignored = item({ bindings: { region: { target: 'ignore' } } });
    const fieldBound = item({ bindings: { region: { target: 'field', field: 'uf' } } });
    expect(paramsForWidget([def()], { region: 'south' }, ignored)).toEqual({});
    expect(paramsForWidget([def()], { region: 'south' }, fieldBound)).toEqual({});
  });

  it('a def default resolves when the session has no value yet', () => {
    // The public channel pins nothing, so a default is the only source of a
    // starting value — and it must land in the params key, or the first
    // render and the first filter change would disagree about the baseline.
    expect(paramsForWidget([def({ default: 'north' })], {}, item())).toEqual({
      region: 'north',
    });
  });
});

describe('stableParamsKey', () => {
  it('is empty for no params', () => {
    expect(stableParamsKey({})).toBe('');
  });

  it('is insensitive to key insertion order', () => {
    expect(stableParamsKey({ b: '2', a: '1' })).toBe(stableParamsKey({ a: '1', b: '2' }));
  });

  it('differs when a value differs', () => {
    expect(stableParamsKey({ a: '1' })).not.toBe(stableParamsKey({ a: '2' }));
  });
});
