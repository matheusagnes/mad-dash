import { expect, it } from 'vitest';
import { setBlockLocale } from '../format';
import type { BarBlock, ScatterBlock } from '../types';
import { blockToOption } from './options';
import { bent } from './power';

/* eslint-disable @typescript-eslint/no-explicit-any */
const bar = (more: Partial<BarBlock> = {}): BarBlock => ({
  type: 'bar',
  data: [
    { label: 'a', value: 4 },
    { label: 'b', value: 1000000 },
    { label: 'c', value: -9 },
  ],
  goals: [{ value: 100, label: 'Meta' }],
  showValues: true,
  axes: { scale: 'power', min: -16, max: 2 },
  ...more,
});

it('draws the roots, and writes the numbers', () => {
  setBlockLocale('en');
  const option = blockToOption(bar()) as any;
  const [bars, goal] = option.series;
  expect(bars.data.map((one: any) => one.value)).toEqual([2, 1000, -3]);
  expect(goal.data).toEqual([10, 10, 10]);
  expect(goal.markLine.data).toEqual([{ yAxis: 10 }]);
  expect(goal.markLine.label.formatter).toBe('Meta: 100');
  expect(option.yAxis).toMatchObject({ type: 'value', min: -4, max: Math.SQRT2 });

  expect(bars.label.formatter({ value: -3 })).toBe('-9');
  expect(goal.tooltip.valueFormatter(10)).toBe('100');
  expect(option.tooltip.valueFormatter(null)).toBe('—');
  // What the root loses is not written.
  expect(option.yAxis.axisLabel.formatter(Math.sqrt(3))).toBe('3');
  expect(option.tooltip.valueFormatter(Math.sqrt(7))).toBe('7');
});

it('leaves the other charts as they are', () => {
  const option = blockToOption(bar({ axes: undefined })) as any;
  expect(option.series[0].data[1].value).toBe(1000000);
  const flat = blockToOption(bar({ horizontal: true })) as any;
  expect(flat.xAxis.min).toBe(-4);
  expect(flat.series[1].markLine.data).toEqual([{ xAxis: 10 }]);
});

it('keeps what a point says, and bends a straight line', () => {
  const scatter: ScatterBlock = {
    type: 'scatter',
    points: [{ x: 1, y: 25, label: '<b>' }],
    trendLine: [
      [0, 0],
      [100, 400],
    ],
    axes: { scale: 'power' },
  };
  const option = blockToOption(scatter) as any;
  const [points, line] = option.series;
  expect(points.data[0]).toMatchObject({ value: [1, 5], y: 25 });
  expect(option.tooltip.formatter({ data: points.data[0] })).toContain('<b>25</b>');
  expect(option.tooltip.formatter({ data: points.data[0] })).toContain('&#60;b&#62;');
  expect(line.data[30]).toEqual([50, Math.sqrt(200)]);
  expect(
    bent(
      [
        [0, -10],
        [10, 10],
      ],
      'log',
    ).every(([, y]) => y > 0),
  ).toBe(true);
});
