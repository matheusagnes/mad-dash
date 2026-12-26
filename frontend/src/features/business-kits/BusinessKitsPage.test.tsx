import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeTableRow, renderWithProviders } from '@/features/browse/__tests__/test-utils';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { BusinessKitsPage } from './BusinessKitsPage';
import type { KitPayload } from './api';

const server = setupTestServer();
const BASE = '*/api/v1/browse/business-kits';
const address = { datasource: '01J0000000000000000000DS01', table: 'orders' };
const navigate = vi.fn();
vi.mock('react-router', async () => ({
  ...(await vi.importActual<typeof import('react-router')>('react-router')),
  useNavigate: () => navigate,
}));
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function setup(role: 'editor' | 'viewer' = 'editor') {
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership(role) })),
    http.get('*/api/v1/browse/tables', () =>
      HttpResponse.json({ data: [makeTableRow()], meta: { page: 1, perPage: 30, total: 1 } }),
    ),
    http.get(`${BASE}/fields`, () =>
      HttpResponse.json({
        data: [
          { name: 'order_date', label: 'Data', type: 'date' },
          { name: 'total', label: 'Total', type: 'number' },
          { name: 'status', label: 'Situação', type: 'string' },
        ],
      }),
    ),
  );
}
async function mapFields() {
  const user = userEvent.setup();
  await user.selectOptions(await screen.findByLabelText('Data da venda'), 'order_date');
  await user.selectOptions(screen.getByLabelText('Valor da venda'), 'total');
  return user;
}
function renderKit() {
  renderWithProviders(<BusinessKitsPage />, { route: `/kits?${new URLSearchParams(address)}` });
}

describe('business kit mapping and review', () => {
  it('shows the generated definition before creation and requires a new review after changing the reader source', async () => {
    setup();
    const previews: KitPayload[] = [];
    const created: KitPayload[] = [];
    const definition = 'Contagem de linhas após os filtros. <strong>Texto literal</strong>';
    server.use(
      http.post(`${BASE}/preview`, async ({ request }) => {
        const payload = (await request.json()) as KitPayload;
        previews.push(payload);
        return HttpResponse.json({
          data: {
            cards: [
              {
                name: 'Indicadores de vendas',
                type: 'kpis',
                readerNotes: { definition, source: payload.readerSource },
              },
            ],
          },
        });
      }),
      http.post(BASE, async ({ request }) => {
        created.push((await request.json()) as KitPayload);
        return HttpResponse.json({ data: { ulid: 'explained-kit' } }, { status: 201 });
      }),
    );
    renderKit();
    const user = await mapFields();
    const source = screen.getByLabelText('Origem para os leitores (opcional)');
    await user.type(source, 'Vendas do ERP fictício');
    await user.click(screen.getByRole('button', { name: 'Validar mapeamento' }));
    expect(await screen.findByText(definition)).toBeVisible();
    expect(screen.queryByText('Texto literal', { exact: true })).not.toBeInTheDocument();
    expect(previews[0]).toMatchObject({ locale: 'pt-BR', readerSource: 'Vendas do ERP fictício' });
    expect(created).toEqual([]);
    await user.clear(source);
    await user.type(source, 'Fonte revisada');
    expect(screen.queryByText(definition)).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Criar dashboard editável' }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Validar mapeamento' }));
    await user.click(await screen.findByRole('button', { name: 'Criar dashboard editável' }));
    await waitFor(() => expect(created).toHaveLength(1));
    expect(created[0]).toEqual(previews[1]);
    expect(created[0].readerSource).toBe('Fonte revisada');
  });

  it('requires compatible mappings, validates without saving and only creates the reviewed payload', async () => {
    setup();
    const created: KitPayload[] = [];
    server.use(
      http.post(`${BASE}/preview`, () =>
        HttpResponse.json({ data: { cards: [{ name: 'Indicadores de vendas', type: 'kpis' }] } }),
      ),
      http.post(BASE, async ({ request }) => {
        created.push((await request.json()) as KitPayload);
        return HttpResponse.json({ data: { ulid: 'kit-dashboard' } }, { status: 201 });
      }),
    );
    renderKit();
    expect(await screen.findByRole('button', { name: 'Validar mapeamento' })).toBeDisabled();
    const user = await mapFields();
    expect(
      within(screen.getByLabelText('Valor da venda')).queryByRole('option', { name: /Situação/ }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Validar mapeamento' }));
    await screen.findByRole('button', { name: 'Criar dashboard editável' });
    expect(created).toEqual([]);
    // Editing after validation invalidates the review, including filtering.
    await user.selectOptions(screen.getByLabelText('Filtrar por situação (opcional)'), 'status');
    expect(screen.getByRole('button', { name: 'Validar mapeamento' })).toBeDisabled();
    await user.type(screen.getByLabelText('Situação que será incluída'), 'paid');
    await user.click(screen.getByRole('button', { name: 'Validar mapeamento' }));
    await user.click(await screen.findByRole('button', { name: 'Criar dashboard editável' }));
    await waitFor(() => expect(created).toHaveLength(1));
    expect(created[0]).toMatchObject({
      ...address,
      kit: 'sales',
      statusValue: 'paid',
      mapping: { date: 'order_date', value: 'total', status: 'status' },
    });
    expect(created[0].description).toContain('Incluir somente status = paid');
    expect(navigate).toHaveBeenCalledWith('/dashboards/kit-dashboard/edit');
  });

  it('keeps entered mappings after a failed creation and offers a retry', async () => {
    setup();
    server.use(
      http.post(`${BASE}/preview`, () => HttpResponse.json({ data: { cards: [] } })),
      http.post(BASE, () =>
        HttpResponse.json(
          { error: { code: 'http.unavailable', message: 'Unavailable' } },
          { status: 503 },
        ),
      ),
    );
    renderKit();
    const user = await mapFields();
    await user.click(screen.getByRole('button', { name: 'Validar mapeamento' }));
    await user.click(await screen.findByRole('button', { name: 'Criar dashboard editável' }));
    await screen.findByRole('alert');
    expect(screen.getByLabelText('Valor da venda')).toHaveValue('total');
    expect(screen.getByRole('button', { name: 'Criar dashboard editável' })).toBeEnabled();
  });

  it('opens an example of the chosen kit without any table', async () => {
    setup();
    const asked: unknown[] = [];
    server.use(
      http.post(`${BASE}/example`, async ({ request }) => {
        asked.push(await request.json());
        return asked.length === 1
          ? HttpResponse.json(
              {
                error: {
                  code: 'auth.forbidden',
                  message: '',
                  details: { reason: 'row_scope_connection_administration' },
                },
              },
              { status: 403 },
            )
          : HttpResponse.json({ data: { ulid: 'example-board' } });
      }),
    );
    renderWithProviders(<BusinessKitsPage />, { route: '/kits' });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('radio', { name: /Fluxo de caixa/ }));
    await user.click(screen.getByRole('button', { name: 'Ver um exemplo pronto' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('só quem administra');
    await user.click(screen.getByRole('button', { name: 'Ver um exemplo pronto' }));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/dashboards/example-board/edit'));
    expect(asked[1]).toMatchObject({
      kit: 'cash',
      name: 'Fluxo de caixa · exemplo',
      locale: 'pt-BR',
      labels: { in: 'Entradas', out: 'Saídas', sum: 'Saldo do período' },
    });
  });

  it('does not mount schema queries or creation controls for a viewer', async () => {
    setup('viewer');
    let fieldsRead = false;
    server.use(
      http.get(`${BASE}/fields`, () => {
        fieldsRead = true;
        return HttpResponse.json({ data: [] });
      }),
    );
    renderKit();
    expect(await screen.findByRole('alert')).toHaveTextContent('acesso de edição');
    expect(screen.queryByRole('button', { name: 'Validar mapeamento' })).not.toBeInTheDocument();
    expect(fieldsRead).toBe(false);
  });
});
