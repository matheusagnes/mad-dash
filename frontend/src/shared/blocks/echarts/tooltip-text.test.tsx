import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { EventMarker } from '../annotations';
import type { BlockFormat } from '../types';
import { echarts } from './core';
import { blockToOption, ECHARTABLE, type EChartableBlock } from './options';
import { lines, tip } from './tip';

/** Would run if it got into the page as HTML. Each one says where it comes from. */
const evil = (where: string) => `<img src=x onerror=alert(1) title=${where}>`;
const format: BlockFormat = { kind: 'number', prefix: '<svg onload=', suffix: ';hit(1)>' };

const common = {
  title: evil('title'),
  unit: evil('unit'),
  format,
  axes: { x: evil('x'), y: evil('y') },
  goals: [{ value: 4, label: evil('goal'), format }],
  trendLines: [{ name: evil('trend'), points: [1, 2] }],
};
const labels = [evil('label'), 'b'];
const series = [{ name: evil('series'), values: [5, 7], points: [5, 7], color: '#123456', format }];
const nodes = [{ label: labels[0], value: 5, children: [{ label: evil('child'), value: 5 }] }];
const shades = [[{ strength: 0.5 }, { strength: 1 }]];

/** One of each chart. A new one does not pass without being here. */
const charts: Record<EChartableBlock['type'], object> = {
  bar: { data: labels.map((label) => ({ label, value: 5 })) },
  bars: { categories: labels, series },
  line: { xLabels: labels, series },
  area: { xLabels: labels, series },
  combo: { categories: labels, bars: series, lines: series },
  donut: { data: labels.map((label) => ({ label, value: 5 })) },
  pie: { data: labels.map((label) => ({ label, value: 5 })) },
  gauge: { value: 5, max: 10, label: evil('label') },
  funnel: { steps: labels.map((label) => ({ label, value: 5 })) },
  scatter: { points: [{ x: 1, y: 2, label: labels[0] }], xLabel: evil('x'), yLabel: evil('y') },
  heatmap: { xLabels: labels, yLabels: [evil('row')], values: [[5, 7]], shades },
  calendar: { days: [{ date: '2026-01-05', value: 3, shade: { strength: 1 } }] },
  waterfall: {
    total: 5,
    totalLabel: evil('total'),
    steps: [{ label: labels[0], value: 5, from: 0, to: 5, tone: 'pos' }],
  },
  radar: { categories: [...labels, 'c'], max: 9, series: [{ ...series[0], values: [5, 7, 1] }] },
  treemap: { nodes },
  sunburst: { nodes },
  sankey: { links: [{ from: evil('from'), to: evil('to'), value: 5 }] },
  boxplot: {
    boxes: [
      { label: labels[0], low: 1, q1: 2, median: 3, q3: 4, high: 5, count: 9, outliers: [8] },
    ],
  },
};

const markers: EventMarker[] = [
  {
    x: 0,
    events: [{ id: '1', x: 0, date: '2026-01-05', allDay: true, title: evil('event') }],
    overflow: false,
  },
];

function drawn(type: EChartableBlock['type'], percent: boolean) {
  const page = document.createElement('div');
  document.body.append(page);
  const chart = echarts.init(page, undefined, { renderer: 'svg', width: 640, height: 360 });
  const block = { ...common, ...charts[type], type, percent, showValues: true };
  const option = blockToOption(block as unknown as EChartableBlock, markers);
  chart.setOption({ ...option, animation: false });
  return { page, chart, option };
}

/** ECharts does not say how many points a series has. */
interface Inside {
  getModel(): { getSeriesByIndex(i: number): { getData(): { count(): number } } };
}

/** Points at everything there is in a chart, and returns the texts that it said. */
function said({ page, chart, option }: ReturnType<typeof drawn>): string[] {
  const texts = new Set<string>();
  const count = (option.series as object[]).length;
  for (let seriesIndex = 0; seriesIndex < count; seriesIndex++) {
    const inside = (chart as unknown as Inside).getModel().getSeriesByIndex(seriesIndex);
    for (let dataIndex = 0; dataIndex < inside.getData().count(); dataIndex++) {
      for (const dataType of [undefined, 'edge']) {
        chart.dispatchAction({ type: 'showTip', seriesIndex, dataIndex, dataType });
        const { innerHTML, textContent } = page.lastElementChild!;
        expect(innerHTML.match(/<(?!\/?(?:b|br|div|span)\b)[^>]*>/g)).toBeNull();
        texts.add(textContent ?? '');
      }
    }
  }
  return [...texts].filter(Boolean);
}

// Without a canvas ECharts guesses how wide a text is.
beforeEach(() => void vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null));

afterEach(() => {
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

describe('the text of a tooltip', () => {
  it('is tried in every chart', () => {
    expect(Object.keys(charts).sort()).toEqual([...ECHARTABLE].sort());
  });

  it.each(Object.keys(charts) as Array<keyof typeof charts>)('is never HTML in %s', (type) => {
    for (const percent of [false, true]) {
      const chart = drawn(type, percent);
      const texts = said(chart).join('\n');
      expect(texts).toContain(type === 'calendar' ? evil('unit') : '<img src=x');
      // A gauge repeats its number, and the points of a scatter have no format.
      if (type !== 'gauge' && type !== 'scatter') expect(texts).toContain('<svg onload=');
      // Neither is what is written on the chart itself.
      expect(chart.page.querySelector('img, svg svg, [onload], [onerror]')).toBeNull();
      chart.chart.dispose();
    }
  });

  it('keeps the tags of the template and of another tip', () => {
    const all = lines(tip`<b>${'<i>'}</b>`, tip`${tip`<b>${'"&'}</b>`} ${2}`);
    const [html] = Object.getOwnPropertySymbols(all).map((key) => all[key as keyof typeof all]);
    expect(html).toBe('<b>&#60;i&#62;</b><br/><b>&#34;&#38;</b> 2');
  });
});
