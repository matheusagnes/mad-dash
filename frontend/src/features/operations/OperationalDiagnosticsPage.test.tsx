import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeEach, afterEach, it, expect, vi } from 'vitest';
import i18n from '@/app/i18n';
import { OperationalDiagnosticsPage } from './OperationalDiagnosticsPage';

const item = {
  ulid: 'task-1',
  resourceUlid: 'source-1',
  name: 'Sales database',
  canEdit: false,
  state: 'attention',
  code: 'connection_failed',
  checkedAt: null,
};
const response = (data = [item], total = data.length) =>
  Response.json({
    data,
    meta: { total, page: 1, perPage: 25, organization: { name: 'Client A' } },
  });
function show(path = '/operations/details?category=connections') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <OperationalDiagnosticsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}
beforeEach(async () => {
  await i18n.changeLanguage('pt-BR');
});
afterEach(() => vi.restoreAllMocks());

it('shows an actionable named failure and a direct resource link without editing controls for a reader', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response());
  show();
  const card = await screen.findByRole('article');
  expect(within(card).getByRole('heading', { name: 'Sales database' })).toBeVisible();
  expect(within(card).getByText(/O último teste falhou/)).toBeVisible();
  expect(within(card).getByRole('link', { name: 'Abrir recurso' })).toHaveAttribute(
    'href',
    '/connections/source-1',
  );
  expect(screen.queryByRole('button', { name: 'Revisar alertas' })).not.toBeInTheDocument();
  expect(screen.getByText(/totais da carteira incluem toda a organização/)).toBeVisible();
});

it('keeps an empty restricted result distinct from a healthy workspace', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response([]));
  show();
  expect(
    await screen.findByRole('heading', { name: 'Nenhum recurso visível neste filtro' }),
  ).toBeVisible();
  expect(screen.getByRole('status')).toHaveTextContent('0 recursos visíveis neste filtro');
  expect(screen.getByText(/não comprova que todo o ambiente está sem falhas/)).toBeVisible();
});

it('explains a missing scheduled run without claiming a particular process failed', async () => {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () =>
    response([
      { ...item, resourceUlid: 'dashboard-1', name: 'Relatório de vendas', code: 'report_overdue' },
    ]),
  );
  show('/operations/details?category=reports');
  const card = await screen.findByRole('article');
  expect(within(card).getByText(/30 minutos do horário previsto/)).toBeVisible();
  expect(within(card).getByText(/Revise o agendador, a fila/)).toBeVisible();
  expect(within(card).getByRole('link', { name: 'Abrir recurso' })).toHaveAttribute(
    'href',
    '/dashboards/dashboard-1',
  );
  expect(screen.queryByRole('button', { name: 'Revisar relatórios' })).not.toBeInTheDocument();
});

it('resets pagination when changing filters and searches only the selected category', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response([item], 26));
  show('/operations/details?category=connections&page=2');
  await screen.findByRole('article');
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Categoria' }), 'reports');
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Situação' }), 'unverified');
  await userEvent.type(screen.getByRole('textbox', { name: 'Buscar recurso' }), 'Sales');
  const url = String(fetch.mock.lastCall?.[0]);
  expect(url).toContain('category=reports');
  expect(url).toContain('state=unverified');
  expect(url).toContain('search=Sales');
  expect(url).toContain('page=1');
});

it('removes cached names after authorization is revoked and allows a fresh retry', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => response());
  show();
  await screen.findByRole('article');
  fetch.mockImplementation(async () =>
    Response.json({ error: { code: 'resource.not_found' } }, { status: 404 }),
  );
  await userEvent.click(screen.getByRole('button', { name: 'Atualizar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('autorização pode ter sido revogada');
  expect(screen.queryByRole('heading', { name: 'Sales database' })).not.toBeInTheDocument();
  fetch.mockImplementation(async () => response([]));
  await userEvent.click(screen.getByRole('button', { name: 'Tentar novamente' }));
  expect(
    await screen.findByRole('heading', { name: 'Nenhum recurso visível neste filtro' }),
  ).toBeVisible();
});
