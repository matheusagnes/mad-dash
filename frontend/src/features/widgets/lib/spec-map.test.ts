/**
 * Two-well model ⇄ spec.map for the display types added with the
 * scatter/combo/trend renderers. The derived shapes must match what
 * the server reads for each type (backend/engine/block pins the other side).
 */
import { describe, expect, it } from 'vitest';
import { deriveMap, drawnMapping, mappingFromSpec, mappingSatisfies } from './spec-map';
import type { SqlWidgetSpec, WellMapping, WidgetMap } from '../types';

const wells = (labelCol: string | null, ...valueCols: string[]): WellMapping => ({
  labelCol,
  valueCols,
});

const sqlSpec = (map: WidgetMap): SqlWidgetSpec => ({
  sql: 'SELECT 1',
  params: [],
  display: { type: 'table', style: {} },
  map,
});

describe('deriveMap — scatter', () => {
  it('takes the two axes from the metric well', () => {
    expect(deriveMap('scatter', wells(null, 'spend', 'revenue'))).toEqual({
      xCol: 'spend',
      yCol: 'revenue',
    });
  });

  it('uses a third metric as the bubble weight', () => {
    expect(deriveMap('scatter', wells(null, 'spend', 'revenue', 'orders'))).toEqual({
      xCol: 'spend',
      yCol: 'revenue',
      sizeCol: 'orders',
    });
  });

  it('lets the dimension both name and color the points', () => {
    expect(deriveMap('scatter', wells('city', 'spend', 'revenue'))).toEqual({
      xCol: 'spend',
      yCol: 'revenue',
      labelCol: 'city',
      colorCol: 'city',
    });
  });

  it('falls back to the server auto-map with a single metric', () => {
    expect(deriveMap('scatter', wells('city', 'spend'))).toBeUndefined();
  });
});

describe('deriveMap — combo', () => {
  it('emits every metric as a series and NO role', () => {
    // Roles ride in display.style.comboRoles so the same control works for
    // kind=model, whose spec carries no map at all.
    expect(deriveMap('combo', wells('month', 'revenue', 'margin'))).toEqual({
      labelCol: 'month',
      series: [
        { name: 'revenue', col: 'revenue' },
        { name: 'margin', col: 'margin' },
      ],
    });
  });

  it('needs a dimension and two metrics', () => {
    expect(deriveMap('combo', wells('month', 'revenue'))).toBeUndefined();
    expect(deriveMap('combo', wells(null, 'revenue', 'margin'))).toBeUndefined();
  });
});

describe('deriveMap — trend', () => {
  it('maps the dimension to the temporal axis and the first metric to the value', () => {
    expect(deriveMap('trend', wells('month', 'revenue'))).toEqual({
      xCol: 'month',
      valueCol: 'revenue',
    });
  });

  it('needs both wells', () => {
    expect(deriveMap('trend', wells('month'))).toBeUndefined();
    expect(deriveMap('trend', wells(null, 'revenue'))).toBeUndefined();
  });
});

describe('mappingFromSpec — round trip', () => {
  it('rebuilds the wells from a scatter map without swallowing the label', () => {
    const map = deriveMap('scatter', wells('city', 'spend', 'revenue', 'orders'))!;
    expect(mappingFromSpec(sqlSpec(map))).toEqual({
      labelCol: 'city',
      valueCols: ['spend', 'revenue', 'orders'],
    });
  });

  it('does not mistake a scatter xCol for the dimension', () => {
    const map = deriveMap('scatter', wells(null, 'spend', 'revenue'))!;
    expect(mappingFromSpec(sqlSpec(map))).toEqual({
      labelCol: null,
      valueCols: ['spend', 'revenue'],
    });
  });

  it('rebuilds the wells from a combo map', () => {
    const map = deriveMap('combo', wells('month', 'revenue', 'margin'))!;
    expect(mappingFromSpec(sqlSpec(map))).toEqual({
      labelCol: 'month',
      valueCols: ['revenue', 'margin'],
    });
  });

  it('rebuilds the wells from a trend map (xCol IS the dimension there)', () => {
    const map = deriveMap('trend', wells('month', 'revenue'))!;
    expect(mappingFromSpec(sqlSpec(map))).toEqual({
      labelCol: 'month',
      valueCols: ['revenue'],
    });
  });
});

describe('mappingSatisfies', () => {
  it('requires two metrics for scatter, and a dimension too for combo', () => {
    expect(mappingSatisfies('scatter', wells(null, 'a', 'b'))).toBe(true);
    expect(mappingSatisfies('scatter', wells('c', 'a'))).toBe(false);
    expect(mappingSatisfies('combo', wells('c', 'a', 'b'))).toBe(true);
    expect(mappingSatisfies('combo', wells(null, 'a', 'b'))).toBe(false);
    expect(mappingSatisfies('combo', wells('c', 'a'))).toBe(false);
  });

  it('treats trend like any other dimension+metric type', () => {
    expect(mappingSatisfies('trend', wells('month', 'revenue'))).toBe(true);
    expect(mappingSatisfies('trend', wells('month'))).toBe(false);
  });
});

describe('charts with more than one group', () => {
  const mapping: WellMapping = {
    labelCol: 'region',
    groupCols: ['month', 'city'],
    valueCols: ['total'],
  };
  it.each([
    ['heatmap', { xCol: 'region', yCol: 'month', valueCol: 'total' }],
    ['sankey', { labelCol: 'region', toCol: 'month', valueCol: 'total' }],
    ['treemap', { levels: ['region', 'month', 'city'], valueCol: 'total' }],
    ['line', { xCol: 'region', splitCol: 'month', series: [{ name: 'total', col: 'total' }] }],
    ['radar', { labelCol: 'region', splitCol: 'month', series: [{ name: 'total', col: 'total' }] }],
    ['calendar', { xCol: 'region', valueCol: 'total' }],
    ['map_br', { labelCol: 'region', valueCol: 'total' }],
    ['gantt', undefined],
  ] as const)('%s', (type, map) => {
    expect(deriveMap(type, mapping)).toEqual(map);
  });

  it.each(['heatmap', 'sankey', 'treemap', 'bars', 'area'] as const)(
    '%s opens again as it was saved',
    (type) => {
      const map = deriveMap(type, mapping)!;
      const saved = { ...sqlSpec(map), display: { type, style: {} } };
      expect(deriveMap(type, mappingFromSpec(saved))).toEqual(map);
    },
  );

  it('needs its groups', () => {
    expect(mappingSatisfies('heatmap', wells('region', 'total'))).toBe(false);
    expect(mappingSatisfies('heatmap', mapping)).toBe(true);
    expect(mappingSatisfies('gantt', mapping)).toBe(true);
  });
});

it('a goal is not one of the series', () => {
  expect(
    drawnMapping(wells('month', 'total', 'target'), { goals: [{ col: 'target' }] }).valueCols,
  ).toEqual(['total']);
});
