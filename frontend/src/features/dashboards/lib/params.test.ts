import { describe, expect, it } from 'vitest';
import type { DashboardFilterDef, LayoutItem, WidgetParamDef } from '../types';
import {
  defaultValueOf,
  effectiveFilterDefs,
  filterTargetsWidget,
  paramsForWidget,
  dashboardFiltersForWidget,
  renderParamsKey,
  stableParamsKey,
} from './params';

const item = (widget: string, bindings?: LayoutItem['bindings']): LayoutItem => ({
  widget,
  x: 0,
  y: 0,
  w: 6,
  h: 4,
  ...(bindings ? { bindings } : {}),
});

const def = (key: string, extra: Partial<DashboardFilterDef> = {}): DashboardFilterDef => ({
  key,
  label: key,
  type: 'text',
  ...extra,
});

describe('effectiveFilterDefs', () => {
  it('returns the persisted defs when the dashboard has filters', () => {
    const filters = [def('country', { type: 'select' })];
    const result = effectiveFilterDefs(filters, [item('w1')], {
      w1: [{ name: 'city' }],
    });
    expect(result.persisted).toBe(true);
    expect(result.defs).toBe(filters);
  });

  it('falls back to the union of widget params, deduped in layout order', () => {
    const w1: WidgetParamDef[] = [
      { name: 'country', label: 'Country', kind: 'select', options: ['BR', 'US'] },
      { name: 'q', kind: 'search' },
    ];
    const w2: WidgetParamDef[] = [{ name: 'country' }, { name: 'status' }];
    const result = effectiveFilterDefs([], [item('w1'), item('w2')], { w1, w2 });

    expect(result.persisted).toBe(false);
    expect(result.defs.map((d) => d.key)).toEqual(['country', 'q', 'status']);
    expect(result.defs[0]).toMatchObject({
      key: 'country',
      label: 'Country',
      type: 'select',
      options: [
        { value: 'BR', label: 'BR' },
        { value: 'US', label: 'US' },
      ],
    });
    // search params become text filters; missing label falls back to the name
    expect(result.defs[1]).toMatchObject({ key: 'q', label: 'q', type: 'text' });
  });

  it('returns no defs when nothing is persisted and no params are known (M1)', () => {
    expect(effectiveFilterDefs(undefined, [item('w1')], {})).toEqual({
      defs: [],
      persisted: false,
    });
  });
});

describe('paramsForWidget', () => {
  const defs = [def('country', { default: 'BR' }), def('q')];

  it('auto-binds by key and falls back to the def default', () => {
    expect(paramsForWidget(defs, {}, item('w1'))).toEqual({ country: 'BR' });
  });

  it('session values win over defaults', () => {
    expect(paramsForWidget(defs, { country: 'US', q: 'acme' }, item('w1'))).toEqual({
      country: 'US',
      q: 'acme',
    });
  });

  it('routes through an explicit param binding', () => {
    const bound = item('w1', { country: { target: 'param', param: 'country_code' } });
    expect(paramsForWidget(defs, { country: 'US' }, bound)).toEqual({ country_code: 'US' });
  });

  it('keeps ignored and field-bound values out of SQL parameters', () => {
    const bound = item('w1', {
      country: { target: 'ignore' },
      q: { target: 'field', field: 'name' },
    });
    expect(paramsForWidget(defs, { country: 'US', q: 'acme' }, bound)).toEqual({});
  });

  it('normalizes list defaults and omits empty values', () => {
    const multi = def('status', { default: ['open', 'won'] });
    expect(defaultValueOf(multi)).toBe('open,won');
    expect(paramsForWidget([multi, def('q')], {}, item('w1'))).toEqual({ status: 'open,won' });
  });
});

describe('filterTargetsWidget', () => {
  const country = def('country');

  it('explicit binding decides first — ignore means unreachable', () => {
    expect(
      filterTargetsWidget(country, item('w1', { country: { target: 'param', param: 'c' } }), []),
    ).toBe(true);
    expect(filterTargetsWidget(country, item('w1', { country: { target: 'ignore' } }), [])).toBe(
      false,
    );
  });

  it('without a binding, a homonymous declared param matches', () => {
    expect(filterTargetsWidget(country, item('w1'), [{ name: 'country' }])).toBe(true);
    expect(filterTargetsWidget(country, item('w1'), [{ name: 'city' }])).toBe(false);
    expect(filterTargetsWidget(country, item('w1'), [])).toBe(false);
  });
});

describe('stableParamsKey', () => {
  it('is key-order insensitive and empty for no params', () => {
    expect(stableParamsKey({ b: '2', a: '1' })).toBe(stableParamsKey({ a: '1', b: '2' }));
    expect(stableParamsKey({})).toBe('');
    expect(stableParamsKey({ a: '1' })).not.toBe(stableParamsKey({ a: '2' }));
  });
});

describe('field binding request identity', () => {
  it('keeps SQL parameter names separate and includes empty/default field selections', () => {
    const defs = [{ key: 'country', label: 'Country', type: 'text' as const, default: 'BR' }];
    const bound = {
      widget: 'w1',
      x: 0,
      y: 0,
      w: 12,
      h: 4,
      bindings: {
        country: { target: 'field' as const, field: 'country' },
      },
    };
    expect(paramsForWidget(defs, { country: 'JP' }, bound)).toEqual({});
    expect(dashboardFiltersForWidget(defs, {}, bound)).toEqual({ country: 'BR' });
    expect(dashboardFiltersForWidget(defs, { country: '' }, bound)).toEqual({ country: '' });
    const br = renderParamsKey({ country: 'paid' }, dashboardFiltersForWidget(defs, {}, bound));
    const jp = renderParamsKey(
      { country: 'paid' },
      dashboardFiltersForWidget(defs, { country: 'JP' }, bound),
    );
    expect(br).not.toBe(jp);
    expect(renderParamsKey({ country: 'paid' }, {})).toBe(stableParamsKey({ country: 'paid' }));
    expect(
      dashboardFiltersForWidget(
        defs,
        { country: 'JP' },
        {
          ...bound,
          bindings: {
            country: { target: 'ignore' as const },
          },
        },
      ),
    ).toEqual({});
  });
});

it('serializes a date-range default as calendar bounds rather than a multi-select', () => {
  expect(
    defaultValueOf({
      key: 'period',
      label: 'Period',
      type: 'date_range',
      default: ['2025-01-01', '2025-01-31'],
    }),
  ).toBe('2025-01-01..2025-01-31');
});

it('sends a mapped filter under its dashboard key and distinguishes absence from clearing', () => {
  const defs = [{ key: 'country', label: 'Country', type: 'text' as const }];
  const item = {
    widget: 'w1',
    x: 0,
    y: 0,
    w: 12,
    h: 4,
    bindings: { country: { target: 'param' as const, param: 'country_code' } },
  };
  expect(dashboardFiltersForWidget(defs, {}, item)).toEqual({});
  expect(dashboardFiltersForWidget(defs, { country: 'BR' }, item)).toEqual({ country: 'BR' });
  expect(dashboardFiltersForWidget(defs, { country: '' }, item)).toEqual({ country: '' });
  expect(paramsForWidget(defs, { country: 'BR' }, item)).toEqual({ country_code: 'BR' });
});
