import { expect, it } from 'vitest';
import { createInstance } from 'i18next';
import { sayFilter } from '@/shared/filters/filters';
import { addFilterTexts } from '@/shared/filters/texts';
import { addPeriodTexts } from '@/shared/period/texts';
import { boardWords, type ChosenCondition } from './words';

const today = '2026-12-26';
const filters = [
  { key: 'uf', label: 'Estado', type: 'select', options: [{ value: 'SP', label: 'São Paulo' }] },
  { key: 'quando', label: 'Quando', type: 'date_range', default: 'last-30-days' },
  { key: 'pago', label: 'Pago', type: 'boolean' },
  { key: 'vazio', label: 'Vazio', type: 'text' },
];

it.each(['pt-BR', 'en', 'es', 'fr'])(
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
        url: 'https://example.com/{{uf}}?a=1',
      },
    ],
  });
  expect(texts).toEqual([
    {
      color: '#92400e',
      fill: '#f6f0ec',
      title: 'Em **[x](https://example.com)**',
      url: 'https://example.com/**%5Bx%5D(https%3A%2F%2Fexample.com)**?a=1',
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

it('says what the reader of a table chose, and never as more than text', () => {
  const said = (locale: string, conditions: ChosenCondition[]) =>
    boardWords({ locale, today, filters: [], values: {}, texts: [], conditions }).filters.map(
      ({ label, value }) => `${label}: ${value}`,
    );
  const asked = [
    { label: 'Cliente', type: 'string', op: 'contains', value: '<img src=x>' },
    { label: 'UF', type: 'string', op: 'in', value: ['SP', 'RJ'] },
    { label: 'Valor', type: 'number', op: '>=', value: 1234.5 },
    { label: 'Dia', type: 'date', op: '=', value: '2026-01-02..2026-01-31' },
    { label: 'Pago', type: 'boolean', op: '=', value: true },
    { label: 'Obs', type: 'string', op: 'is_null', value: null },
    { label: 'loja', type: 'string', op: '', value: 'Centro' },
  ];
  expect(said('pt-BR', asked)).toEqual([
    'Cliente: contém <img src=x>',
    'UF: SP, RJ',
    'Valor: maior ou igual a 1.234,5',
    expect.stringMatching(/^Dia: .*2026/),
    'Pago: Sim',
    'Obs: está vazio',
    'loja: Centro',
  ]);
  expect(said('en', asked.slice(2, 3))).toEqual(['Valor: is at least 1,234.5']);
});
