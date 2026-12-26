import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { DataTest } from '../api';
import { ModelTestsPage } from '../ModelTestsPage';

const test = (edited: Partial<DataTest> = {}): DataTest => ({
  ulid: 'T1',
  name: 'Faturamento',
  metric: 'revenue',
  segment: null,
  least: 0,
  most: null,
  schedule: null,
  nextAt: null,
  status: null,
  value: null,
  error: null,
  checkedAt: null,
  ...edited,
});

const server = setupTestServer();
let sent: unknown[];
function open(all: DataTest[]) {
  const base = '*/api/v1/datasets/M';
  server.use(
    http.get(base, () =>
      HttpResponse.json({
        data: {
          ulid: 'M',
          name: 'Vendas',
          dataSource: { ulid: 'S', name: 'ERP', engine: 'mysql' },
          definition: {
            primary: 'o',
            tables: [],
            fields: [],
            metrics: [{ name: 'revenue', label: 'Receita', agg: 'sum', field: 'total' }],
            segments: [{ name: 'lost', label: 'Sem cliente', filter: [] }],
          },
        },
      }),
    ),
    http.get(`${base}/tests`, () => HttpResponse.json({ data: all })),
    http.post(`${base}/tests`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: test() });
    }),
    http.post(`${base}/tests/:ulid/runs`, ({ params }) => {
      sent.push({ ran: params.ulid });
      return HttpResponse.json({ data: test() });
    }),
  );
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/models/M/tests']}>
        <Routes>
          <Route path="/models/:ulid/tests" element={<ModelTestsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeAll(async () => void (await i18n.changeLanguage('pt-BR')));
beforeEach(() => {
  sent = [];
});

it('expects no row in a segment: an empty box is no limit, and 0 is one', async () => {
  open([]);
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Novo teste' }));
  await user.type(screen.getByLabelText('Nome'), 'Pedido sem cliente');
  await user.selectOptions(screen.getByLabelText('Só no segmento'), 'lost');
  const save = screen.getByRole('button', { name: 'Salvar' });
  expect(save).toBeDisabled();
  await user.type(screen.getByLabelText('No máximo'), '0');
  await user.click(save);
  await waitFor(() =>
    expect(sent[0]).toMatchObject({ metric: null, segment: 'lost', least: null, most: 0 }),
  );
});

it('shows the number that was found, and why there is none', async () => {
  open([
    test({ status: 'broken', value: -1500.5, checkedAt: '2026-12-26T09:00:00Z' }),
    test({ ulid: 'T2', name: 'Outro', status: 'failed', error: 'data_test.no_source' }),
  ]);
  expect(await screen.findByText('Fora do esperado')).toBeInTheDocument();
  expect(screen.getAllByText('Receita: no mínimo 0')).toHaveLength(2);
  expect(screen.getByText(/Encontrado: -1\.500,5/)).toBeInTheDocument();
  expect(screen.getByText(/A conexão está na lixeira/)).toBeInTheDocument();
  await userEvent.click(screen.getAllByRole('button', { name: 'Testar agora' })[0]);
  await waitFor(() => expect(sent).toEqual([{ ran: 'T1' }]));
});
