import { expect, it } from 'vitest';
import { createInstance } from 'i18next';
import { sayFilter } from '@/shared/filters/filters';
import { addFilterTexts } from '@/shared/filters/texts';
import { addPeriodTexts } from '@/shared/period/texts';
import { boardWords } from './words';

const today = '2026-12-26';
const filters = [
  { key: 'uf', label: 'Estado', type: 'select', options: [{ value: 'SP', label: 'São Paulo' }] },
  { key: 'quando', label: 'Quando', type: 'date_range', default: 'last-30-days' },
  { key: 'pago', label: 'Pago', type: 'boolean' },
  { key: 'vazio', label: 'Vazio', type: 'text' },
];

it.each(['pt-BR', 'en', 'es'])(
  'says the filters in effect as the screen does, in %s',
  async (locale) => {
    const i18n = createInstance();
    await i18n.init({ lng: locale, interpolation: { escapeValue: false } });
    addFilterTexts(i18n);
    addPeriodTexts(i18n);
    for (const period of ['last-30-days', 'last-1-month', 'this-year', '2026-01-02..', 'today']) {
      const values = { uf: 'SP', quando: period, pago: true };
      const said = boardWords({ locale, today, filters, values, texts: [] }).filters;
      expect(said).toEqual([
        { label: 'Estado', value: 'São Paulo' },
        {
          label: 'Quando',
          value: sayFilter(filters[1], period, i18n, today, { withDates: true }),
        },
        { label: 'Pago', value: sayFilter(filters[2], 'true', i18n, today) },
      ]);
    }
  },
);

it('fills the texts with the filters, and never reads a style in a value', () => {
  const { texts } = boardWords({
    locale: 'pt-BR',
    today,
    filters,
    values: { uf: '**[x](https://example.com)**' },
    texts: [
      {
        title: 'Em {{uf}}',
        tone: 'warn',
        text: '# Vendas\n- de **{{uf}}**\n- [site](javascript:x)',
      },
    ],
  });
  expect(texts).toEqual([
    {
      color: '#92400e',
      fill: '#f6f0ec',
      title: 'Em **[x](https://example.com)**',
      paragraphs: [
        { kind: 'heading', level: 1, runs: [{ text: 'Vendas' }] },
        {
          kind: 'list',
          isOrdered: false,
          items: [
            [{ text: 'de ' }, { text: '**[x](https://example.com)**', bold: true }],
            [{ text: 'site' }],
          ],
        },
      ],
    },
  ]);
});
