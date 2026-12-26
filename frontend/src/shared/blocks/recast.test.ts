import { describe, expect, it } from 'vitest';
import { applyCardStyle } from './card-style';
import { blockToOption, type EChartableBlock } from './echarts/options';
import { combine, recast, recastsOf } from './recast';
import type { Block } from './types';

const money = { kind: 'currency', currency: 'BRL' } as const;
const bar = {
  type: 'bar',
  title: 'Receita',
  data: [
    { label: 'Sul', value: 10, k: { uf: 'S' } },
    { label: 'Norte', value: 4, k: { uf: 'N' } },
  ],
  format: money,
} as Block;
const line = {
  type: 'line',
  xLabels: ['2026-02-01', '2026-03-01'],
  series: [{ name: 'Pedidos', color: '', points: [5, 7] }],
} as Block;

describe('recast', () => {
  it('draws the same numbers in another chart, with the same clicks', () => {
    expect(recast(bar, 'donut')).toMatchObject({
      type: 'donut',
      data: [{ value: 10 }, { value: 4 }],
    });
    expect(recast(bar, 'funnel')).toMatchObject({ steps: [{ label: 'Sul' }, { label: 'Norte' }] });
    expect(recast(bar, 'line')).toMatchObject({
      type: 'line',
      xLabels: ['Sul', 'Norte'],
      k: [{ uf: 'S' }, { uf: 'N' }],
      series: [{ name: 'Receita', points: [10, 4], format: money }],
    });
    expect(recast(line, 'bars')).toMatchObject({
      categories: ['2026-02-01', '2026-03-01'],
      series: [{ name: 'Pedidos', values: [5, 7] }],
    });
  });

  it('leaves alone what has a shape of its own, or many series', () => {
    expect(recastsOf('gauge')).toEqual([]);
    expect(recastsOf('line')).not.toContain('donut');
    expect(recast(line, 'donut')).toBe(line);
  });

  it('is part of the style of a card, with what that chart understands', () => {
    expect(applyCardStyle(bar, { type: 'bars', stacked: true, legend: 'off' })).toMatchObject({
      type: 'bars',
      stacked: true,
      legend: 'off',
    });
    expect(applyCardStyle(bar, { stacked: true })).not.toHaveProperty('stacked');
  });
});

describe('combine', () => {
  it('puts the numbers of many cards side by side', () => {
    const trend = { type: 'trend', value: 12, points: [1, 12] } as unknown as Block;
    const { block, left } = combine(
      { name: 'A', block: { type: 'kpis', items: [{ label: 'Receita', value: '10' }] } },
      [
        { name: 'Pedidos', block: trend },
        { name: 'Por estado', block: bar },
      ],
    );
    expect(block).toMatchObject({
      type: 'kpis',
      items: [{ label: 'Receita' }, { label: 'Pedidos', value: '12' }],
    });
    expect(left).toEqual(['Por estado']);
  });

  it('puts bars and lines over all of their dates, and says where there is no number', () => {
    const months = {
      type: 'bar',
      data: [
        { label: '2026-03-01', value: 30 },
        { label: '2026-01-01', value: 10 },
      ],
      format: money,
    } as Block;
    const { block } = combine({ name: 'Receita', block: months }, [
      { name: 'Pedidos', block: line },
    ]);
    expect(block).toMatchObject({
      type: 'combo',
      dualAxis: true,
      categories: ['2026-01-01', '2026-02-01', '2026-03-01'],
      bars: [{ name: 'Receita', values: [10, 0, 30], missing: [1] }],
      lines: [{ name: 'Pedidos', points: [0, 5, 7], missing: [0] }],
    });
    expect(JSON.stringify(block)).not.toContain('"k"');
  });

  it('keeps what each one only has in the tooltip, at its own labels', () => {
    const margin = { name: 'Margem', values: [0.2, 0.3], format: { kind: 'percent' as const } };
    const { block } = combine({ name: 'Pedidos', block: { ...line, extras: [margin] } as Block }, [
      {
        name: 'Meta',
        block: {
          type: 'bar',
          data: ['2026-01-01', '2026-03-01', '2026-01-01'].map((label) => ({ label, value: 1 })),
          extras: [{ name: 'Peso', values: [1, 2, 3] }],
        } as Block,
      },
    ]);
    expect(block).toMatchObject({
      categories: ['2026-01-01', '2026-02-01', '2026-03-01'],
      extras: [
        { ...margin, name: 'Pedidos · Margem', values: [null, 0.2, 0.3] },
        { name: 'Meta · Peso', values: [null, null, 2] },
      ],
    });
    // And the chart has them: a scale of its own beside the two of bars and lines.
    const { series } = blockToOption(block as EChartableBlock) as { series: { name: string }[] };
    expect(series.map(({ name }) => name)).toContain('Pedidos · Margem');
    expect(
      combine({ name: 'A', block: line }, [{ name: 'B', block: line }]).block,
    ).not.toHaveProperty('extras.0');
  });

  it('names the series of each one, and gives them different colors', () => {
    const { block } = combine({ name: 'Este ano', block: line }, [{ name: 'Meta', block: line }]);
    const { series } = block as Extract<Block, { type: 'line' }>;
    expect(series.map(({ name }) => name)).toEqual(['Este ano', 'Meta']);
    expect(series[0]!.color).not.toBe(series[1]!.color);
  });
});
