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
      { path: '/goals/:ulid', Component: GoalPage },
      { path: '/goals', element: <p>lista</p> },
    ],
    { initialEntries: ['/goals/g1'] },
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
