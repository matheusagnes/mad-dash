import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it } from 'vitest';
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import { ReaderInfo } from './ReaderInfo';
import { readerInfoText, readerUnits } from './reader-info';

const i18n = createInstance();

beforeAll(async () => {
  await i18n
    .use(initReactI18next)
    .init({ lng: 'pt-BR', resources: { 'pt-BR': { translation: {} } } });
});

it('explains declared meaning and actual mixed formats without interpreting markup', async () => {
  render(
    <ReaderInfo
      block={{
        type: 'kpis',
        items: [
          { label: 'Vendas', value: '10', format: { kind: 'currency', currency: 'BRL' } },
          { label: 'Conversão', value: '2', format: { kind: 'percent' } },
        ],
      }}
      notes={{ definition: '<script>não executar</script>', source: 'ERP · pedidos pagos' }}
    />,
  );
  const text = screen.getByText('<script>não executar</script>');
  expect(text).not.toBeVisible();
  await userEvent.setup().click(screen.getByText('Sobre esta análise'));
  expect(text).toBeVisible();
  expect(text.querySelector('script')).toBeNull();
  expect(screen.getByText('ERP · pedidos pagos')).toBeVisible();
  expect(screen.getByText(/Moeda \(BRL\)/)).toBeVisible();
  expect(screen.getByText(/Percentual/)).toBeVisible();
});

it('states what is missing and never infers a unit from a metric name', () => {
  render(
    <ReaderInfo
      expanded
      block={{ type: 'bar', data: [{ label: 'revenue_usd', value: 10 }] }}
      notes={{ definition: { internal: 'hidden' }, source: 123 }}
    />,
  );
  expect(screen.getByText('O autor ainda não informou a definição.')).toBeVisible();
  expect(screen.getByText('O autor ainda não descreveu a origem.')).toBeVisible();
  expect(screen.getByText(/Unidade não informada/)).toBeVisible();
  expect(screen.queryByText(/USD/)).not.toBeInTheDocument();
});

it('covers named series, table columns and all supported locales consistently', () => {
  expect(
    readerUnits(
      {
        type: 'combo',
        categories: ['Jan'],
        bars: [
          {
            name: 'Receita',
            values: [10],
            color: '#123',
            format: { kind: 'currency', currency: 'EUR' },
          },
        ],
        lines: [{ name: 'Margem', points: [1], color: '#456', format: { kind: 'percent' } }],
      },
      'en',
    ),
  ).toEqual([
    { label: 'Receita', unit: 'Currency (EUR)' },
    { label: 'Margem', unit: 'Percentage' },
  ]);
  expect(
    readerUnits(
      {
        type: 'table',
        columns: [{ key: 'amount', label: 'Total', format: { kind: 'number' } }],
        rows: [],
      },
      'es',
    ),
  ).toEqual([{ label: 'Total', unit: 'Número' }]);
  expect(Object.keys(readerInfoText('pt-BR'))).toEqual(Object.keys(readerInfoText('en')));
  expect(Object.keys(readerInfoText('es'))).toEqual(Object.keys(readerInfoText('en')));
});
