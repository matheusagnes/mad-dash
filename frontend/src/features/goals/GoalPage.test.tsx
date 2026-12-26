import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { OpenGoal } from './api';
import { GoalPage } from './GoalPage';
import { thisPage } from './periods';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      observe() {}
      disconnect() {}
    },
  );
});

const { year } = thisPage();
const goal: OpenGoal = {
  ulid: 'g1',
  name: 'Vendas',
  metric: 'revenue',
  metricLabel: 'Receita',
  field: 'paid_at',
  kind: 'reach',
  by: null,
  dataset: { ulid: 'd1', name: 'Pedidos' },
  canEdit: true,
  updatedAt: null,
  values: [
    { unit: 'month', startsOn: `${year}-01-01`, value: 100 },
    { unit: 'month', startsOn: `${year}-02-01`, value: 200 },
  ],
};

function open(changes: Partial<OpenGoal> = {}) {
  server.use(
    http.get('*/api/v1/goals/g1', () => HttpResponse.json({ data: { ...goal, ...changes } })),
  );
  const router = createMemoryRouter(
    [
      { path: '/metas/:ulid', Component: GoalPage },
      { path: '/metas', element: <p>lista</p> },
    ],
    { initialEntries: ['/metas/g1'] },
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

it('sends only what changed, and an emptied period as one without a goal', async () => {
  const sent: unknown[] = [];
  open();
  server.use(
    http.put('*/api/v1/goals/g1/values', async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: goal });
    }),
  );
  const user = userEvent.setup();
  expect(await screen.findByLabelText('janeiro')).toHaveValue(100);
  expect(screen.getByRole('button', { name: 'Salvar' })).toBeDisabled();
  await user.clear(screen.getByLabelText('janeiro'));
  await user.type(screen.getByLabelText('março'), '300.5');
  await user.click(screen.getByRole('button', { name: 'Salvar 2 valores' }));
  await waitFor(() =>
    expect(sent).toEqual([
      {
        values: [
          { unit: 'month', startsOn: `${year}-01-01`, value: null },
          { unit: 'month', startsOn: `${year}-03-01`, value: 300.5 },
        ],
      },
    ]),
  );
});

it('puts a spreadsheet in the grid, unsaved, and says what it left out', async () => {
  open();
  const text = '<img src=x onerror=alert(1)> · 5';
  server.use(
    http.post('*/api/v1/goals/spreadsheet', () =>
      HttpResponse.json({
        data: {
          values: [{ unit: 'month', startsOn: '2031-05-01', value: 900 }],
          skipped: [{ text, reason: 'period' }],
        },
      }),
    ),
  );
  const file = await screen.findByLabelText('Trazer de uma planilha', { selector: 'input' });
  fireEvent.change(file, { target: { files: [new File(['a;b'], 'metas.csv')] } });
  expect(await screen.findByText('2031')).toBeInTheDocument();
  expect(screen.getByLabelText('maio')).toHaveValue(900);
  expect(screen.getByText(`${text}: não é um período`)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Salvar 1 valor' })).toBeEnabled();
  // Leaving would lose it.
  await userEvent.click(screen.getByRole('link', { name: 'Voltar para as metas' }));
  expect(await screen.findByText('Sair sem salvar?')).toBeInTheDocument();
});

it('fills only the empty periods', async () => {
  open();
  await userEvent.click(await screen.findByRole('button', { name: 'Pôr 100 nos vazios' }));
  expect(screen.getByLabelText('dezembro')).toHaveValue(100);
  expect(screen.getByLabelText('fevereiro')).toHaveValue(200);
});

it('shows the numbers to who may not change them', async () => {
  open({ canEdit: false });
  expect(await screen.findByLabelText('janeiro')).toHaveAttribute('readonly');
  expect(screen.queryByRole('button', { name: /Salvar|Editar|planilha/ })).not.toBeInTheDocument();
});

it('writes the goal of one branch, and says who a spreadsheet is of', async () => {
  const sent: unknown[] = [];
  open({
    by: 'branch',
    byLabel: 'Filial',
    values: [{ part: 'Norte', unit: 'month', startsOn: `${year}-01-01`, value: 40 }],
  });
  server.use(
    http.get('*/api/v1/datasets/d1/field-values', () =>
      HttpResponse.json({ data: { field: 'branch', values: ['Sul', 'Norte', null] } }),
    ),
    http.post('*/api/v1/goals/spreadsheet', async ({ request }) => {
      sent.push((await request.formData()).get('parts'));
      return HttpResponse.json({
        data: {
          values: [{ part: 'Leste', unit: 'month', startsOn: `${year}-03-01`, value: 9 }],
          skipped: [],
        },
      });
    }),
    http.put('*/api/v1/goals/g1/values', async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: goal });
    }),
  );
  const user = userEvent.setup();
  expect(await screen.findByText(/para cada Filial/)).toBeInTheDocument();
  const whose = screen.getByLabelText('Meta de');
  expect(whose).toHaveValue('Norte');
  expect(screen.getByLabelText('janeiro')).toHaveValue(40);
  await user.selectOptions(whose, await screen.findByRole('option', { name: 'Sul' }));
  await user.type(screen.getByLabelText('janeiro'), '70');
  await user.selectOptions(whose, 'Tudo junto');
  expect(screen.getByLabelText('janeiro')).toHaveValue(null);
  const file = screen.getByLabelText('Trazer de uma planilha', { selector: 'input' });
  fireEvent.change(file, { target: { files: [new File(['a;b;c'], 'metas.csv')] } });
  await waitFor(() => expect(whose).toHaveValue('Leste'));
  await user.click(screen.getByRole('button', { name: 'Salvar 2 valores' }));
  await waitFor(() =>
    expect(sent).toEqual([
      '1',
      {
        values: [
          { part: 'Sul', unit: 'month', startsOn: `${year}-01-01`, value: 70 },
          { part: 'Leste', unit: 'month', startsOn: `${year}-03-01`, value: 9 },
        ],
      },
    ]),
  );
});

it('knows the customers of a spreadsheet by their names', async () => {
  open({ by: '@customer', customers: [{ ulid: 'kilo', name: 'Kilo Ltda' }], values: [] });
  server.use(
    http.post('*/api/v1/goals/spreadsheet', () =>
      HttpResponse.json({
        data: {
          values: [
            { part: 'kilo ltda', unit: 'month', startsOn: `${year}-01-01`, value: 5 },
            { part: 'Ninguém', unit: 'month', startsOn: `${year}-01-01`, value: 6 },
          ],
          skipped: [],
        },
      }),
    ),
  );
  const file = await screen.findByLabelText('Trazer de uma planilha', { selector: 'input' });
  fireEvent.change(file, { target: { files: [new File(['a;b;c'], 'metas.csv')] } });
  await waitFor(() => expect(screen.getByLabelText('Meta de')).toHaveValue('kilo'));
  expect(screen.getByLabelText('janeiro')).toHaveValue(5);
  expect(screen.getByText(/Ninguém · .*: ninguém tem este nome aqui/)).toBeInTheDocument();
});
