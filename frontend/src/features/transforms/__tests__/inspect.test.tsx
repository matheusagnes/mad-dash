import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { attentionOf } from '../lib/attention';
import { InspectPage } from '../pages/InspectPage';
import type { InspectedColumn, InspectedJoin, Inspection } from '../types';

vi.mock('@/shared/blocks/echarts/EChart', () => ({
  EChart: ({ block }: { block: { data: { label: string }[] } }) => (
    <div data-testid="chart">{block.data.map(({ label }) => label).join('|')}</div>
  ),
}));

const EVIL = '<img src=x onerror=alert(1)>';
const column = (edited: Partial<InspectedColumn> = {}): InspectedColumn => ({
  name: 'cliente',
  type: 'string',
  rows: 7,
  emptyPercent: 14.3,
  distinct: 3,
  min: null,
  max: null,
  common: [
    { value: EVIL, rows: 4 },
    { value: '', rows: 1 },
  ],
  spread: [],
  origin: {
    table: 'orders',
    column: 'customer',
    sampledRows: null,
    filled: { rows: 5, emptyPercent: 20, distinct: 3, min: null, max: null },
  },
  ...edited,
});
const join = (edited: Partial<InspectedJoin> = {}): InspectedJoin => ({
  kind: 'left',
  left: 'orders',
  right: 'people',
  on: [{ left: 'customer', right: 'name' }],
  unknown: null,
  found: {
    left: { rows: 5, empty: 1, matched: 3, many: 2, most: 2 },
    right: { rows: 4, empty: 0, matched: 3, many: 2, most: 2 },
    after: 7,
    oneIn: 1,
  },
  ...edited,
});
const table = (name: string, rows: number) => ({
  name,
  label: name.toUpperCase(),
  rows,
  columns: 2,
  publishedAt: '2026-12-26T09:00:00Z',
  newer: false,
});
const inspection = (edited: Partial<Inspection> = {}): Inspection => ({
  table: table('sales', 7),
  query: 'read',
  from: [table('orders', 5), { ...table('people', 4), newer: true }],
  sampledRows: null,
  columns: [column()],
  moreColumns: 0,
  hiddenColumns: 0,
  problem: null,
  joins: [join()],
  otherJoins: 0,
  ...edited,
});

const server = setupTestServer();
beforeAll(() => i18n.changeLanguage('pt-BR'));

function open(answer: () => Response, publishedAt: string | null = '2026-12-26T09:01:00Z') {
  server.use(
    http.get('*/api/v1/transforms/T1', () =>
      HttpResponse.json({ data: { ulid: 'T1', label: 'Vendas', publishedAt, lastRun: null } }),
    ),
    http.get('*/api/v1/transforms/T1/inspection', answer),
  );
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={['/transforms/T1/inspect']}>
        <Routes>
          <Route path="/transforms/:ulid/inspect" element={<InspectPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}
const ok = (seen: Inspection) => () => HttpResponse.json({ data: seen });

describe('InspectPage', () => {
  it('tells what repeats, beside the tables and the columns of each', async () => {
    const { container } = open(ok(inspection()));
    const worth = (await screen.findByText('Vale conferir')).closest('section')!;
    expect(worth).toHaveTextContent('2 linhas de orders acharam mais de uma em people, até 2');
    expect(worth).toHaveTextContent('PEOPLE mudou depois');
    expect(
      screen.getByText(
        /Esta junção repete linhas: 2 linhas acharam mais de uma. Eram 5 linhas, e são 7 linhas/,
      ),
    ).toBeVisible();
    expect(screen.getByText('orders.customer = people.name')).toBeVisible();
    expect(screen.getAllByText('3 · 60%')).toHaveLength(1);
    // One that stays because all of the left side does, and one that is left out.
    expect(screen.getByText('Sem par: fica, sem nada da outra')).toBeVisible();
    expect(screen.getByText('Sem par: fica de fora')).toBeVisible();

    const one = screen.getByRole('heading', { name: 'cliente' }).closest('li')!;
    expect(one).toHaveTextContent('Vazio14,3%');
    expect(one).toHaveTextContent('Veio de orders.customer');
    expect(within(one).getByText('(texto em branco)')).toBeVisible();
    // What is in the data is text, whatever it says.
    expect(within(one).getByText(EVIL)).toBeVisible();
    expect(container.querySelector('img')).toBeNull();
  });

  it('says that it is a sample, and what it does not know', async () => {
    open(
      ok(
        inspection({
          sampledRows: 200000,
          moreColumns: 3,
          hiddenColumns: 1,
          otherJoins: 2,
          joins: [
            join({ found: { ...join().found!, oneIn: 8 } }),
            join({ unknown: 'condition', on: [], found: null }),
            join({ unknown: 'query.timeout', found: null }),
          ],
          columns: [
            column({
              name: 'dia',
              type: 'date',
              min: '2026-01-01',
              max: '2026-12-31',
              common: [],
              spread: [{ from: '2026-01-01', to: '2026-02-01', rows: 3 }],
              origin: null,
            }),
          ],
        }),
      ),
    );
    expect(await screen.findByText(/amostra de 200\.000 linhas/)).toBeVisible();
    expect(screen.getByText(/1 em cada 8 valores/)).toBeVisible();
    expect(screen.getByText(/A condição não é só de colunas iguais/)).toBeVisible();
    expect(screen.getByText(/Há mais 2 junções/)).toBeVisible();
    expect(screen.getByText('Mais 3 colunas não estão aqui.')).toBeVisible();
    expect(screen.getByText('1 coluna está escondida no catálogo.')).toBeVisible();
    expect(screen.getByText('01/01/2026')).toBeVisible();
    expect(screen.getByTestId('chart')).toHaveTextContent('01/01/2026 – 01/02/2026');
    expect(screen.getByRole('button', { name: 'Tentar de novo o que faltou' })).toBeEnabled();
  });

  it('says nothing of the origins while the rows are of another query', async () => {
    open(ok(inspection({ query: 'changed', from: [], joins: [] })));
    expect(await screen.findByText(/as linhas ainda são da anterior/)).toBeVisible();
    expect(screen.queryByText('A consulta não lê nenhuma tabela do lake.')).toBeNull();
    expect(screen.queryByText('Junções')).toBeNull();
  });

  it('offers to try again when it fails', async () => {
    let asked = 0;
    open(() =>
      ++asked === 1
        ? HttpResponse.json({ error: { code: 'query.timeout', message: 'x' } }, { status: 504 })
        : HttpResponse.json({ data: inspection() }),
    );
    await userEvent.click(await screen.findByRole('button', { name: /tentar/i }));
    expect(await screen.findByText('Vale conferir')).toBeVisible();
  });

  it('asks nothing of a table that has no rows yet', async () => {
    let asked = 0;
    open(() => {
      asked++;
      return HttpResponse.json({ data: inspection() });
    }, null);
    expect(await screen.findByText(/ainda não foi gerada/)).toBeVisible();
    expect(asked).toBe(0);
  });
});

describe('attentionOf', () => {
  it('is empty when all is well, and names each thing that is not', () => {
    const calm = {
      left: { rows: 5, empty: 0, matched: 5, many: 0, most: 1 },
      right: { rows: 2, empty: 0, matched: 2, many: 2, most: 3 },
      after: 5,
      oneIn: 1,
    };
    const well = inspection({ from: [table('orders', 5)], joins: [join({ found: calm })] });
    expect(attentionOf(well)).toEqual([]);
    const kinds = attentionOf({
      ...well,
      query: 'changed',
      joins: [join({ found: { ...calm, left: { ...calm.left, matched: 0 } } })],
      columns: [column({ emptyPercent: 100 })],
    }).map(({ kind }) => kind);
    expect(kinds).toEqual(['changed', 'noPairs', 'allEmpty']);
  });
});
