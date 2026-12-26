import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '@/features/organization/__tests__/test-utils';
import { TemplatePage } from '../TemplatePage';
import { TemplatesPage } from '../TemplatesPage';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const name = (ulid: string) => ({ ulid, name: ulid });
const fixture = {
  ulid: 'monthly',
  name: 'Mensal',
  description: null,
  collection: null,
  permissions: { canEdit: true, canManageAccess: false },
  copies: 1,
  updatedAt: null,
  sources: [{ key: 'source-1', name: 'Base', engine: 'mysql' }],
  customers: [
    {
      customer: name('Kilo'),
      copy: { ulid: 'copy', name: 'Mensal', behind: true, updatedAt: null },
      sources: { 'source-1': 'kilo-db' },
      choices: { 'source-1': [{ ...name('kilo-db'), own: true }] },
      collections: [],
    },
    {
      customer: name('Zulu'),
      copy: null,
      sources: { 'source-1': null },
      choices: {
        'source-1': [
          { ...name('zulu-1'), own: true },
          { ...name('zulu-2'), own: true },
        ],
      },
      collections: [],
    },
    {
      customer: name('Echo'),
      copy: null,
      sources: { 'source-1': null },
      choices: { 'source-1': [] },
      collections: [],
    },
  ],
};

function open() {
  renderWithProviders(<TemplatePage />, {
    route: '/customers/templates/monthly',
    path: '/customers/templates/:ulid',
  });
  return userEvent.setup();
}

it('makes the copy of a customer, after saying what will happen', async () => {
  const sent: unknown[] = [];
  const answer = (status: string) =>
    HttpResponse.json({
      data: [
        { customer: name('Zulu'), status, changed: [], dashboard: null },
        { customer: name('Kilo'), status: 'kept', reason: 'local_changes', changed: ['Receita'] },
      ],
    });
  server.use(
    http.get('*/api/v1/templates/monthly', () => HttpResponse.json({ data: fixture })),
    http.post('*/api/v1/templates/monthly/plan', async ({ request }) => {
      sent.push(await request.json());
      return answer('created');
    }),
    http.post('*/api/v1/templates/monthly/copies', async ({ request }) => {
      sent.push(await request.json());
      return answer('created');
    }),
  );
  const user = open();
  // One without a connection cannot be chosen, and one with two waits for a choice.
  expect(await screen.findByRole('checkbox', { name: 'Echo' })).toBeDisabled();
  expect(screen.getByText(/não tem conexão do tipo mysql/)).toBeInTheDocument();
  expect(screen.getByRole('checkbox', { name: 'Zulu' })).toBeDisabled();
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Conexão de Zulu no lugar de Base' }),
    'zulu-2',
  );
  await user.click(screen.getByRole('checkbox', { name: /Todos os que já têm/ }));
  await user.click(screen.getByRole('button', { name: 'Revisar 2 clientes' }));

  const dialog = await screen.findByRole('dialog');
  expect(await within(dialog).findByText('Vai ser criada')).toBeInTheDocument();
  expect(within(dialog).getByText('Fica como está')).toBeInTheDocument();
  expect(within(dialog).getByText('Receita')).toBeInTheDocument();
  await user.click(within(dialog).getByRole('switch'));
  await user.click(within(dialog).getByRole('button', { name: 'Aplicar em 1 cliente' }));
  expect(await within(dialog).findByText('Criada')).toBeInTheDocument();

  const zulu = { customerUlid: 'Zulu', sources: { 'source-1': 'zulu-2' } };
  expect(sent).toEqual([
    { customers: [{ customerUlid: 'Kilo', sources: { 'source-1': 'kilo-db' } }, zulu] },
    { customers: [zulu], publish: false },
  ]);
});

it('offers to bring up to date the copies that the template left behind', async () => {
  let planned: unknown;
  server.use(
    http.get('*/api/v1/templates/monthly', () => HttpResponse.json({ data: fixture })),
    http.post('*/api/v1/templates/monthly/plan', async ({ request }) => {
      planned = await request.json();
      return HttpResponse.json({
        data: [{ customer: name('Kilo'), status: 'updated', changed: ['Vendas'], dashboard: null }],
      });
    }),
  );
  const user = open();
  await user.click(await screen.findByRole('button', { name: 'Atualizar 1 cópia' }));
  expect(await screen.findByText('Vai ser atualizada')).toBeInTheDocument();
  expect(planned).toEqual({
    customers: [{ customerUlid: 'Kilo', sources: { 'source-1': 'kilo-db' } }],
  });
});

it('says how to make the first one, and that one is not there', async () => {
  server.use(
    http.get('*/api/v1/templates', () => HttpResponse.json({ data: [] })),
    http.get('*/api/v1/templates/monthly', () =>
      HttpResponse.json({ error: { code: 'resource.not_found', message: '' } }, { status: 404 }),
    ),
  );
  renderWithProviders(<TemplatesPage />);
  expect(await screen.findByText('Nenhum modelo ainda')).toBeInTheDocument();
  open();
  await waitFor(() => expect(screen.getByText(/Este modelo não existe/)).toBeInTheDocument());
});

it('offers the dashboards that come with the product, for the accounts that have rows', async () => {
  const account = (ulid: string, more: object) => ({
    ...name(ulid),
    connector: 'meta_ads',
    customer: null,
    ready: true,
    dashboard: null,
    tables: [{ stream: 'totals', enabled: true, lastRun: null, syncedAt: '2027-01-01T00:00:00Z' }],
    ...more,
  });
  const service = { category: 'ads', ready: true };
  const made: string[] = [];
  server.use(
    http.get('*/api/v1/templates', () => HttpResponse.json({ data: [] })),
    http.get('*/api/v1/connectors', () =>
      HttpResponse.json({
        data: [
          { ...service, name: 'meta_ads', title: 'Meta Ads', board: true },
          { ...service, name: 'files', title: 'Planilha', board: false },
        ],
      }),
    ),
    http.get('*/api/v1/connectors/accounts', () =>
      HttpResponse.json({
        data: [
          account('Conta do Kilo', { customer: name('Kilo') }),
          account('Conta do Zulu', { dashboard: name('board-zulu') }),
          account('Sem linhas', { tables: [] }),
        ],
      }),
    ),
    http.post('*/api/v1/connectors/accounts/:ulid/dashboard', ({ params }) => {
      made.push(String(params.ulid));
      return HttpResponse.json({ data: name('board-kilo') });
    }),
  );
  renderWithProviders(<TemplatesPage />);
  const gallery = await screen.findByRole('region', { name: 'Prontos para usar' });
  expect(within(gallery).queryByText('Planilha')).toBeNull();
  expect(
    await within(gallery).findByRole('link', { name: 'Abrir painel de Conta do Zulu' }),
  ).toHaveAttribute('href', '/dashboards/board-zulu');
  expect(within(gallery).queryByText('Sem linhas')).toBeNull();
  await userEvent.click(
    within(gallery).getByRole('button', { name: 'Criar painel de Conta do Kilo' }),
  );
  await waitFor(() => expect(made).toEqual(['Conta do Kilo']));
});
