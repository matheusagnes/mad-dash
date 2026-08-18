import { describe, expect, it } from 'vitest';
import { blockToOption, isEChartable } from './options';
import type { ComboBlock, GaugeBlock, ScatterBlock, TrendBlock } from '../types';

/** Narrow the loosely-typed option tree in assertions. */
type Series = Record<string, unknown>;
const seriesOf = (option: Record<string, unknown>): Series[] => option.series as Series[];

describe('isEChartable', () => {
  it('accepts the chart types and rejects the DOM-rendered ones', () => {
    expect(isEChartable({ type: 'scatter', points: [{ x: 1, y: 2 }] })).toBe(true);
    expect(
      isEChartable({ type: 'combo', categories: [], bars: [], lines: [] } as unknown as ComboBlock),
    ).toBe(true);
    expect(isEChartable({ type: 'gauge', value: 1, max: 2 })).toBe(true);

    // These have nothing to rasterize — the PNG action must stay hidden.
    expect(isEChartable({ type: 'progress', items: [] })).toBe(false);
    expect(isEChartable({ type: 'kpis', items: [] })).toBe(false);
    expect(isEChartable({ type: 'table', columns: [], rows: [] })).toBe(false);
    expect(isEChartable({ type: 'trend', value: 1, points: [] } as TrendBlock)).toBe(false);
    // stages is a hand-rolled DOM ladder (see Stages.tsx) — this assertion is
    // what keeps the PNG button off it.
    expect(isEChartable({ type: 'stages', steps: [{ label: 'A', value: 1 }] })).toBe(false);
  });
});

describe('scatter option', () => {
  const block = (over: Partial<ScatterBlock> = {}): ScatterBlock => ({
    type: 'scatter',
    xLabel: 'Spend',
    yLabel: 'Revenue',
    points: [
      { x: 1, y: 10 },
      { x: 2, y: 20 },
    ],
    ...over,
  });

  it('uses the base symbol size when no point carries a weight', () => {
    const sizes = (seriesOf(blockToOption(block()))[0].data as Series[]).map((d) => d.symbolSize);
    expect(sizes).toEqual([8, 8]);
  });

  it('honours the pointSize style', () => {
    const sizes = (
      seriesOf(blockToOption(block({ pointSize: 14 })))[0].data as Series[]
    ).map((d) => d.symbolSize);
    expect(sizes).toEqual([14, 14]);
  });

  it('scales bubbles against the LARGEST point, not the raw magnitude', () => {
    const withSizes = block({
      points: [
        { x: 1, y: 1, size: 50 },
        { x: 2, y: 2, size: 100 },
      ],
    });
    const sizes = (seriesOf(blockToOption(withSizes))[0].data as Series[]).map((d) => d.symbolSize);
    // base 8 + ratio × 16 → half-weight is 16, full weight is 24.
    expect(sizes).toEqual([16, 24]);
  });

  it('carries per-point category colors and names the axes', () => {
    const colored = block({ points: [{ x: 1, y: 2, label: 'SMB', color: '#abc' }] });
    const option = blockToOption(colored);
    const point = (seriesOf(option)[0].data as Series[])[0];
    expect((point.itemStyle as Series).color).toBe('#abc');
    expect(point.name).toBe('SMB');
    expect((option.xAxis as Series).name).toBe('Spend');
    expect((option.yAxis as Series).name).toBe('Revenue');
  });
});

describe('combo option', () => {
  const block = (over: Partial<ComboBlock> = {}): ComboBlock => ({
    type: 'combo',
    categories: ['Jan', 'Feb'],
    bars: [{ name: 'Revenue', color: 'var(--c-1)', values: [10, 20] }],
    lines: [{ name: 'Margin', color: 'var(--c-2)', points: [1, 2] }],
    ...over,
  });

  it('emits the bars first, then the lines', () => {
    const series = seriesOf(blockToOption(block()));
    expect(series.map((s) => s.type)).toEqual(['bar', 'line']);
    expect(series.map((s) => s.name)).toEqual(['Revenue', 'Margin']);
  });

  it('keeps a single shared axis by default', () => {
    const option = blockToOption(block());
    expect(Array.isArray(option.yAxis)).toBe(false);
    expect(seriesOf(option)[1].yAxisIndex).toBe(0);
  });

  it('gives the lines their own axis when dualAxis is set', () => {
    const option = blockToOption(block({ dualAxis: true }));
    expect(Array.isArray(option.yAxis)).toBe(true);
    expect((option.yAxis as unknown[]).length).toBe(2);
    // Only the LINE moves to the second axis; the bars keep the first.
    expect(seriesOf(option)[0].yAxisIndex).toBeUndefined();
    expect(seriesOf(option)[1].yAxisIndex).toBe(1);
  });

  it('draws a dashed line when the series asks for it', () => {
    const dashed = block({ lines: [{ name: 'M', color: 'var(--c-2)', points: [1, 2], dashed: true }] });
    expect((seriesOf(blockToOption(dashed))[1].lineStyle as Series).type).toBe('dashed');
  });
});

describe('gauge option', () => {
  const block = (over: Partial<GaugeBlock> = {}): GaugeBlock => ({
    type: 'gauge',
    value: 70,
    max: 100,
    ...over,
  });

  it('spans the configured min/max', () => {
    const series = seriesOf(blockToOption(block({ min: 20, max: 80 })))[0];
    expect(series.min).toBe(20);
    expect(series.max).toBe(80);
  });

  it('turns bands into axisLine color stops normalized over the range', () => {
    const banded = block({
      min: 0,
      max: 200,
      zones: [
        { upTo: 50, tone: 'neg' },
        { upTo: 200, tone: 'pos' },
      ],
    });
    const series = seriesOf(blockToOption(banded))[0];
    const stops = ((series.axisLine as Series).lineStyle as Series).color as Array<[number, string]>;
    expect(stops.map((s) => s[0])).toEqual([0.25, 1]);
    // With explicit bands the solid progress arc gives way to the bands.
    expect(series.progress).toBeUndefined();
  });

  it('pads the last band to the full arc when it stops short', () => {
    const banded = block({ min: 0, max: 100, zones: [{ upTo: 50, tone: 'warn' }] });
    const series = seriesOf(blockToOption(banded))[0];
    const stops = ((series.axisLine as Series).lineStyle as Series).color as Array<[number, string]>;
    expect(stops.map((s) => s[0])).toEqual([0.5, 1]);
  });

  it('shows a plain progress arc with no bands', () => {
    const series = seriesOf(blockToOption(block()))[0];
    expect((series.progress as Series).show).toBe(true);
  });
});
