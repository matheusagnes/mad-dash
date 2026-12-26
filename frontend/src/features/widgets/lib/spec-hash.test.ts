import { describe, expect, it } from 'vitest';
import type { ModelWidgetSpec, SqlWidgetSpec } from '../types';
import { hashString, querySpecHash, specHash, stableStringify } from './spec-hash';

const baseSpec = (): SqlWidgetSpec => ({
  sql: 'SELECT country, SUM(total) AS total FROM orders GROUP BY country',
  params: [{ name: 'country', kind: 'search', type: 'string', default: null }],
  display: { type: 'bar', style: { title: 'Sales' } },
  map: { labelCol: 'country', valueCol: 'total' },
  limit: 100,
});

describe('stableStringify', () => {
  it('is key-order independent', () => {
    expect(stableStringify({ a: 1, b: { c: 2, d: 3 } })).toBe(
      stableStringify({ b: { d: 3, c: 2 }, a: 1 }),
    );
  });

  it('keeps array order (order is meaning)', () => {
    expect(stableStringify([1, 2])).not.toBe(stableStringify([2, 1]));
  });

  it('prunes undefined object members but keeps null', () => {
    expect(stableStringify({ a: undefined, b: null })).toBe('{"b":null}');
  });
});

describe('hashString / specHash', () => {
  it('is deterministic', () => {
    expect(hashString('abc')).toBe(hashString('abc'));
    expect(hashString('abc')).not.toBe(hashString('abd'));
  });

  it('specHash ignores key order', () => {
    expect(specHash({ x: 1, y: 2 })).toBe(specHash({ y: 2, x: 1 }));
  });
});

describe('querySpecHash', () => {
  it('is stable for an identical spec with different key order', () => {
    const a = baseSpec();
    const b: SqlWidgetSpec = JSON.parse(JSON.stringify(baseSpec()));
    b.map = { valueCol: 'total', labelCol: 'country' };
    expect(querySpecHash(a)).toBe(querySpecHash(b));
  });

  it('does not change on display-only edits (style)', () => {
    const a = baseSpec();
    const b = baseSpec();
    b.display.style = { title: 'Other title', horizontal: true, legend: 'right' };
    expect(querySpecHash(a)).toBe(querySpecHash(b));
  });

  // Tier B proof for the table presentation controls: they live in `style`
  // precisely so a grouping or alignment toggle never refetches. `map` would.
  it('does not change on table grouping / totals / alignment', () => {
    const a = baseSpec();
    const b = baseSpec();
    b.display.style = {
      groupBy: 'country',
      totals: ['total'],
      grandTotal: false,
      align: { country: 'right' },
    };
    expect(querySpecHash(a)).toBe(querySpecHash(b));
  });

  it.each([
    { format: { kind: 'number', compact: true } },
    { formats: { total: { kind: 'currency' } } },
    { conditions: [{ col: 'total', kind: 'bar' }] },
    { goals: [{ value: 10 }] },
    { trendLine: true },
    { byYear: true },
    { axes: { scale: 'log' } },
    { percent: true },
    { order: ['BR'] },
  ])('changes on what the server draws with: %o', (style) => {
    const spec = baseSpec();
    spec.display.style = style as typeof spec.display.style;
    expect(querySpecHash(spec)).not.toBe(querySpecHash(baseSpec()));
  });

  it('changes on every choice of a chart that is drawn whole on the server', () => {
    const spec = (style: Record<string, unknown>) =>
      querySpecHash({ ...baseSpec(), display: { type: 'heatmap', style } });
    expect(spec({ scale: 'good_bad' })).not.toBe(spec({}));
    expect(spec({ title: 'Sales' })).not.toBe(spec({}));
  });

  it('changes on the totals of a table made of a model, which the server may have to calculate', () => {
    const spec = (style: Record<string, unknown>, type: 'table' | 'bar' = 'table') =>
      querySpecHash({
        kind: 'model',
        dataset: 'x',
        query: { dimensions: [], metrics: ['ticket'], filters: [], orderBy: [] },
        display: { type, style },
      } as unknown as ModelWidgetSpec);
    expect(spec({ totals: ['Ticket'] })).not.toBe(spec({}));
    expect(spec({ totals: ['Ticket'], groupBy: 'Country' })).not.toBe(spec({ totals: ['Ticket'] }));
    expect(spec({ totals: ['Ticket'], grandTotal: false })).toBe(spec({ totals: ['Ticket'] }));
    expect(spec({ totals: ['Ticket'] }, 'bar')).toBe(spec({}, 'bar'));
  });

  it('does not change on the stages presentation keys', () => {
    const a = baseSpec();
    const b = baseSpec();
    b.display.style = {
      annotate: ['ratio', 'delta'],
      stageNotes: ['da base'],
      widthMode: 'value',
      indentPct: 4,
    };
    expect(querySpecHash(a)).toBe(querySpecHash(b));
  });

  it('does not change on a type switch WITHIN the conversion family', () => {
    const a = baseSpec(); // bar
    const donut = baseSpec();
    donut.display.type = 'donut';
    const funnel = baseSpec();
    funnel.display.type = 'funnel';
    const stages = baseSpec();
    stages.display.type = 'stages';
    expect(querySpecHash(donut)).toBe(querySpecHash(a));
    expect(querySpecHash(funnel)).toBe(querySpecHash(a));
    expect(querySpecHash(stages)).toBe(querySpecHash(a));
  });

  it('changes on a cross-family type switch', () => {
    const a = baseSpec(); // bar → label-value shape
    const b = baseSpec();
    b.display.type = 'line';
    b.map = { xCol: 'country', series: [{ name: 'total', col: 'total' }] };
    expect(querySpecHash(b)).not.toBe(querySpecHash(a));
  });

  it('changes when sql, limit, map or a param default changes', () => {
    const a = baseSpec();

    const sql = baseSpec();
    sql.sql = 'SELECT 1';
    expect(querySpecHash(sql)).not.toBe(querySpecHash(a));

    const limit = baseSpec();
    limit.limit = 50;
    expect(querySpecHash(limit)).not.toBe(querySpecHash(a));

    const map = baseSpec();
    map.map = { labelCol: 'country', valueCol: 'count' };
    expect(querySpecHash(map)).not.toBe(querySpecHash(a));

    const param = baseSpec();
    param.params = [{ name: 'country', kind: 'search', type: 'string', default: 'BR' }];
    expect(querySpecHash(param)).not.toBe(querySpecHash(a));
  });

  it('ignores param presentation fields (label/kind/required)', () => {
    const a = baseSpec();
    const b = baseSpec();
    b.params = [
      {
        name: 'country',
        label: 'País',
        kind: 'select',
        type: 'string',
        default: null,
        required: true,
      },
    ];
    expect(querySpecHash(b)).toBe(querySpecHash(a));
  });
});

// ---- model kind ----

const baseModelSpec = (): ModelWidgetSpec => ({
  query: {
    dimensions: [{ field: 'order_date', bucket: 'month' }, { field: 'country' }],
    metrics: ['revenue'],
    filters: [{ field: 'country', op: 'in', value: ['BR', 'US'] }],
    orderBy: [{ ref: 'revenue', dir: 'desc' }],
    limit: 100,
  },
  params: [{ name: 'date_range' }],
  display: { type: 'bar', style: { title: 'Sales' } },
});

describe('querySpecHash (model kind)', () => {
  it('is stable for an identical spec with different key order', () => {
    const a = baseModelSpec();
    const b = baseModelSpec();
    // Same dimension, keys swapped.
    b.query.dimensions[0] = JSON.parse('{"bucket":"month","field":"order_date"}');
    expect(querySpecHash(b)).toBe(querySpecHash(a));
  });

  it('does not change on display-only edits (style, incl. label overrides)', () => {
    const a = baseModelSpec();
    const b = baseModelSpec();
    b.display.style = { title: 'Other', legend: 'right', labels: { country: 'País' } };
    expect(querySpecHash(b)).toBe(querySpecHash(a));
  });

  it('does not change on a type switch WITHIN the conversion family', () => {
    const a = baseModelSpec(); // bar
    const donut = baseModelSpec();
    donut.display.type = 'donut';
    expect(querySpecHash(donut)).toBe(querySpecHash(a));
  });

  it('changes on a cross-family type switch', () => {
    const a = baseModelSpec(); // bar → label-value shape
    const b = baseModelSpec();
    b.display.type = 'line';
    expect(querySpecHash(b)).not.toBe(querySpecHash(a));
  });

  it('changes when a bucket changes (or is removed)', () => {
    const a = baseModelSpec();
    const b = baseModelSpec();
    b.query.dimensions[0] = { field: 'order_date', bucket: 'week' };
    expect(querySpecHash(b)).not.toBe(querySpecHash(a));

    const c = baseModelSpec();
    c.query.dimensions[0] = { field: 'order_date' };
    expect(querySpecHash(c)).not.toBe(querySpecHash(a));
  });

  it('changes when dimension order changes (column order is meaning)', () => {
    const a = baseModelSpec();
    const b = baseModelSpec();
    b.query.dimensions = [b.query.dimensions[1], b.query.dimensions[0]];
    expect(querySpecHash(b)).not.toBe(querySpecHash(a));
  });

  it('changes when metrics, filters, orderBy or limit change', () => {
    const a = baseModelSpec();

    const metrics = baseModelSpec();
    metrics.query.metrics = ['revenue', 'br_orders'];
    expect(querySpecHash(metrics)).not.toBe(querySpecHash(a));

    const filterValue = baseModelSpec();
    filterValue.query.filters = [{ field: 'country', op: 'in', value: ['BR'] }];
    expect(querySpecHash(filterValue)).not.toBe(querySpecHash(a));

    const filterParam = baseModelSpec();
    filterParam.query.filters = [{ field: 'country', op: 'in', param: 'countries' }];
    expect(querySpecHash(filterParam)).not.toBe(querySpecHash(a));

    const order = baseModelSpec();
    order.query.orderBy = [{ ref: 'revenue', dir: 'asc' }];
    expect(querySpecHash(order)).not.toBe(querySpecHash(a));

    const limit = baseModelSpec();
    limit.query.limit = 12;
    expect(querySpecHash(limit)).not.toBe(querySpecHash(a));
  });

  it('changes when a param default changes, ignores param presentation', () => {
    const a = baseModelSpec();

    const withDefault = baseModelSpec();
    withDefault.params = [{ name: 'date_range', default: '2026-01' }];
    expect(querySpecHash(withDefault)).not.toBe(querySpecHash(a));

    const presentation = baseModelSpec();
    presentation.params = [
      { name: 'date_range', label: 'Período', kind: 'select', required: true },
    ];
    expect(querySpecHash(presentation)).toBe(querySpecHash(a));
  });

  it('never collides with a SQL spec of similar content', () => {
    expect(querySpecHash(baseModelSpec())).not.toBe(querySpecHash(baseSpec()));
  });
});
