// The tables that came from spreadsheets: what uses each one is told before it is deleted.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { SentTable } from '../types';
import { SentTablesPage } from './SentTablesPage';

let role = 'editor';
vi.mock('@/features/organizations/queries', async (original) => ({
  ...(await original<typeof import('@/features/organizations/queries')>()),
  useCurrentRole: () => ({ role }),
}));

const sent = (name: string, usedBy: SentTable['usedBy']): SentTable => ({
  name,
  rowCount: 1200,
  usedBy,
  lastImport: {
    ulid: `I-${name}`,
    table: name,
    fileName: `${name}.xlsx`,
    sheet: 'Jan',
    mode: 'append',
    rowCount: 200,
    columns: [],
    createdAt: '2026-12-26T14:00:00Z',
  },
});

let tables: SentTable[];
const server = setupTestServer(
  http.get('*/api/v1/uploads/tables', () => HttpResponse.json({ data: tables })),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  role = 'editor';
  tables = [
    sent('vendas', {
      items: [{ id: 'dataset:M', type: 'dataset', name: 'Vendas da loja', href: '/models/M' }],
      hidden: 2,
    }),
    sent('metas', { items: [], hidden: 0 }),
  ];
});

it('tells what stops working before it deletes a table', async () => {
  let deleted = '';
  server.use(
    http.delete('*/api/v1/uploads/tables/:table', ({ request, params }) => {
      deleted = String(params.table) + new URL(request.url).search;
      tables = tables.slice(1);
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<SentTablesPage />);
  await user.click(await screen.findByRole('button', { name: 'Excluir vendas' }));
  const dialog = within(await screen.findByRole('alertdialog'));
  expect(dialog.getByRole('link', { name: 'Vendas da loja' })).toBeInTheDocument();
  expect(dialog.getByText('2 que você não pode ver')).toBeInTheDocument();
  expect(deleted).toBe('');
  await user.click(dialog.getByRole('button', { name: 'Excluir' }));
  await waitFor(() => expect(screen.queryByText('vendas')).not.toBeInTheDocument());
  expect(deleted).toBe('vendas?anyway=1');
  expect(screen.getByText('metas')).toBeInTheDocument();
});

it('sends a file to the table that was chosen', async () => {
  const user = userEvent.setup();
  renderWithProviders(<SentTablesPage />);
  await user.click(await screen.findByRole('button', { name: 'Juntar linhas metas' }));
  expect(await screen.findByText(/Juntando linhas em metas/)).toBeInTheDocument();
});

it('only shows them to who cannot change anything', async () => {
  role = 'viewer';
  renderWithProviders(<SentTablesPage />);
  expect(await screen.findByText('Nada usa esta tabela.')).toBeInTheDocument();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
});
