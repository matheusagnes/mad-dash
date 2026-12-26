import { describe, expect, it } from 'vitest';
import type { Block } from '../types';
import { echarts } from './core';
import { blockToOption, heightFor, type EChartableBlock } from './options';

type Option = Record<string, never> & {
  series: Array<Record<string, never>>;
  tooltip: { formatter: (params: object) => string };
};
const draw = (block: object) => blockToOption(block as EChartableBlock) as unknown as Option;

const extras = [
  { name: '<img src=x onerror=alert(1)>', values: [3, null], format: { kind: 'percent' } },
];
const bars = {
  type: 'bars',
  categories: ['a', 'b'],
  series: [
    { name: 'x', color: '', values: [1, 2] },
    { name: 'y', color: '', values: [100, 200] },
  ],
};

describe('columns that are only in the tooltip', () => {
  it('go on a scale that nobody sees, and not in the legend', () => {
    const { series, yAxis, legend } = draw({ ...bars, extras });
    expect(yAxis).toHaveLength(2);
    expect(yAxis[1]).toMatchObject({ show: false });
    expect(series.at(-1)).toMatchObject({ yAxisIndex: 1, data: [3, null], silent: true });
    expect(legend).toMatchObject({ data: ['x', 'y'] });
  });

  it('are text in the tooltip of a slice', () => {
    const data = [
      { label: 'a', value: 1 },
      { label: 'b', value: 2 },
    ];
    for (const block of [
      { type: 'donut', data, extras },
      { type: 'funnel', steps: data, extras },
    ]) {
      const said = draw(block).tooltip.formatter({ name: '<b>a', value: 1, dataIndex: 0 });
      expect(said).not.toMatch(/<img|<b>a/);
      expect(said).toContain('300%');
    }
  });
});

describe('panels', () => {
  it('have the names of their series written, as text', () => {
    const series = [
      { name: 'Lojas', color: '', values: [1, 2] },
      { ...bars.series[1], name: '<b>' },
    ];
    const chart = echarts.init(null, null, { renderer: 'svg', ssr: true, width: 400, height: 300 });
    chart.setOption(draw({ ...bars, series, panels: true }));
    const drawn = chart.renderToSVGString();
    chart.dispose();
    expect(drawn).toContain('Lojas');
    expect(drawn).toContain('&lt;b&gt;');
  });

  it('have one chart for each series, each on its own scale', () => {
    const { series, grid, xAxis, yAxis, title } = draw({ ...bars, stacked: true, panels: true });
    expect(grid).toHaveLength(2);
    expect(xAxis).toHaveLength(2);
    expect(yAxis).toHaveLength(2);
    expect(title).toMatchObject([{ text: 'x' }, { text: 'y' }]);
    expect(series).toMatchObject([
      { xAxisIndex: 0, yAxisIndex: 0, stack: undefined },
      { xAxisIndex: 1, yAxisIndex: 1 },
    ]);
  });

  it('are taller with more series, and nothing for a single one', () => {
    const many = { ...bars, panels: true, series: Array.from({ length: 8 }, () => bars.series[0]) };
    expect(heightFor(many as Block as EChartableBlock)).toBe(520);
    expect(draw({ ...bars, panels: true, series: [bars.series[0]] }).grid).not.toBeInstanceOf(
      Array,
    );
  });
});
