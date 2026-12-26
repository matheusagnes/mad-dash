import { describe, expect, it } from 'vitest';
import type { FigureSeries, LayoutDoc } from '../types';
import { apartFromCited, figureKey, sentencesOf, withCited } from './figures';

const revenue: FigureSeries = {
  key: 's1',
  metric: 'Receita',
  figures: {
    's1.name': 'Receita',
    's1.total': 'R$ 30,00',
    's1.max': 'R$ 20,00',
    's1.max.at': 'Sul',
  },
};
const cost: FigureSeries = {
  key: 's2',
  metric: 'Custo',
  figures: { 's2.name': 'Custo', 's2.total': 'R$ 9,00' },
};

describe('the name of a question', () => {
  it('has only what the server takes', () => {
    expect(figureKey('Receita por região (R$)', [])).toBe('receita_por_regiao_r');
    expect(figureKey('2026: metas', [])).toBe('n_2026_metas');
    expect(figureKey('売上', [])).toMatch(/^[A-Za-z_][A-Za-z0-9_]*$/);
  });

  it('is of one question only', () => {
    const figures = [
      { key: 'receita', widget: 'w1' },
      { key: 'receita_2', widget: 'w2' },
    ];
    expect(figureKey('Receita', figures)).toBe('receita_3');
  });
});

describe('ready sentences', () => {
  it('are only the ones that have all their numbers, about each series', () => {
    expect(
      sentencesOf(['[name]: [total]', '[max] em [max.at]'], [revenue, cost], 'vendas'),
    ).toEqual([
      { text: '{{vendas.s1.name}}: {{vendas.s1.total}}', preview: 'Receita: R$ 30,00' },
      { text: '{{vendas.s1.max}} em {{vendas.s1.max.at}}', preview: 'R$ 20,00 em Sul' },
      { text: '{{vendas.s2.name}}: {{vendas.s2.total}}', preview: 'Custo: R$ 9,00' },
    ]);
  });

  it('compare two series once', () => {
    const template = '[s1.name] [s1.total], [s2.name] [s2.total]';
    expect(sentencesOf([template], [revenue], 'v')).toEqual([]);
    expect(sentencesOf([template], [revenue, cost], 'v').map((one) => one.preview)).toEqual([
      'Receita R$ 30,00, Custo R$ 9,00',
    ]);
  });
});

it('keeps the filters of a question that is only in the texts apart from the cards', () => {
  const doc: LayoutDoc = {
    tabs: [],
    items: [{ widget: 'w1', x: 0, y: 0, w: 12, h: 4 }],
    figures: [
      { key: 'a', widget: 'w1' },
      { key: 'b', widget: 'w2' },
    ],
  };
  const all = withCited(doc);
  expect(all).toHaveLength(2);
  const bound = all.map((item) => ({ ...item, bindings: { uf: { target: 'ignore' as const } } }));
  const { items, figures } = apartFromCited(bound, doc.figures);
  expect(items).toEqual([bound[0]]);
  expect(figures).toEqual([
    { key: 'a', widget: 'w1' },
    { key: 'b', widget: 'w2', bindings: { uf: { target: 'ignore' } } },
  ]);
});
