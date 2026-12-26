import { describe, expect, it } from 'vitest';
import { categoryColor, categoryColors } from './category-color';
import vectors from './category-color.vectors.json';
import { validateBlock } from './contract/validate';
import { blockToOption, isEChartable } from './echarts/options';

describe('stable automatic categorical colors', () => {
  it('agrees with shared UTF-8 vectors, including accents and supplementary characters', () => {
    for (const { label, token } of vectors) expect(categoryColor(label)).toBe(token);
  });

  it('keeps category colors across chart types, reordered results and filtered subsets', () => {
    const colors = (type: string, labels: string[]) => {
      const rows = labels.map((label, i) => ({ label, value: i + 1 }));
      const block = validateBlock({
        type,
        ...(type === 'funnel' ? { steps: rows } : { data: rows }),
      });
      if (!block || !isEChartable(block)) throw new Error('Expected a chart');
      const option = blockToOption(block);
      const series = option.series as { data: { itemStyle: { color: string } }[] }[];
      return Object.fromEntries(
        labels.map((label, i) => [label, series[0].data[i].itemStyle.color]),
      );
    };
    const baseline = colors('bar', ['Ana', 'Bruno', 'São Paulo']);
    for (const type of ['bar', 'donut', 'funnel']) {
      expect(colors(type, ['São Paulo', 'Bruno', 'Ana'])).toEqual(baseline);
      expect(colors(type, ['Bruno'])).toEqual({ Bruno: baseline.Bruno });
    }
    expect(new Set(Object.values(baseline)).size).toBeGreaterThan(1);
  });

  it('tells apart names that ask for the same color, in any order', () => {
    const names = ['Ana', 'Bia', 'Caio', 'Davi', 'Eva', 'Fábio'];
    expect(new Set(names.map(categoryColor)).size).toBeLessThan(6);
    const colors = categoryColors(names);
    expect(new Set(colors).size).toBe(6);
    expect(categoryColors([...names].reverse()).reverse()).toEqual(colors);
  });

  it('never repeats a color side by side, even with many names', () => {
    const colors = categoryColors(Array.from({ length: 40 }, (_, i) => `Category ${i}`));
    colors.forEach((color, i) => expect(color).not.toBe(colors.at(i - 1)));
    expect(categoryColors(['Ana'])).toEqual([categoryColor('Ana')]);
    expect(categoryColors([])).toEqual([]);
  });

  it('keeps named series colors across wells and chart types, and honors explicit overrides', () => {
    for (const type of ['line', 'area', 'bars', 'combo']) {
      const series = ['Revenue', 'Cost'].map((name) => ({ name, points: [1], values: [1] }));
      const make = (items: typeof series) =>
        validateBlock({
          type,
          xLabels: ['Jan'],
          categories: ['Jan'],
          series: items,
          bars: items,
          lines: [{ name: 'Revenue', points: [2] }],
        });
      const block = make(series);
      const reversed = make([...series].reverse());
      if (!block || !reversed || !isEChartable(block) || !isEChartable(reversed))
        throw new Error('Expected charts');
      const extract = (option: Record<string, unknown>) =>
        (option.series as { name: string; itemStyle: { color: string } }[]).map((s) => [
          s.name,
          s.itemStyle.color,
        ]);
      expect(Object.fromEntries(extract(blockToOption(reversed)))).toEqual(
        Object.fromEntries(extract(blockToOption(block))),
      );
    }
    const explicit = validateBlock({
      type: 'donut',
      data: [{ label: 'Ana', value: 1, color: '#abcdef' }],
    });
    if (!explicit || !isEChartable(explicit)) throw new Error('Expected chart');
    expect(JSON.stringify(blockToOption(explicit))).toContain('#abcdef');
  });
});
