import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import type { Connection, Service } from '@/features/connectors/api';
import { goTo } from '@/features/connectors/login';
import { setupTestServer } from '@/test/msw';
import { WIDGET_ULID, renderWithProviders } from '../__tests__/test-utils';
import type { Outlet } from '../outlets';
import { tableFrom } from './OutletForm';
import { OutletsModal } from './OutletsModal';

vi.mock('@/features/connectors/login', () => ({ goTo: vi.fn() }));

const field = {
  secret: false,
  address: false,
  required: true,
  choices: [],
  default: '',
  long: false,
};
const service = (one: Partial<Service>): Service => ({
  name: 'bigquery',
  title: 'BigQuery',
  category: 'files',
  docs: 'https://example.com/docs',
  ends: null,
  app: null,
  ready: true,
  board: false,
  fields: [
    { ...field, name: 'keyFile', secret: true, long: true },
    { ...field, name: 'dataset' },
  ],
  options: [{ ...field, name: 'table' }],
  explores: false,
  samples: [],
  takes: true,
  writesToo: false,
  rhythms: [],
  ...one,
});
const sheets = service({
  name: 'google_sheets_out',
  title: 'Google Sheets',
  app: 'google',
  fields: [],
  options: [],
});
const connection: Connection = {
  ulid: 'c-1',
  connector: 'bigquery',
  name: 'Armazém',
  identity: 'acme-data.sales',
  fields: {},
  status: 'active',
  error: null,
  errorReason: null,
  endsAt: null,
  accounts: 0,
  createdAt: '2026-12-26T10:00:00+00:00',
};
const outlet: Outlet = {
  ulid: 'o-1',
  name: 'Vendas do dia',
  connector: 'bigquery',
  service: 'BigQuery',
  connection: { ulid: 'c-1', name: 'Armazém' },
  table: 'vendas',
  url: 'https://console.cloud.google.com/bigquery?t=vendas',
  scheduleKind: 'daily',
  hour: 7,
  weekday: null,
  monthday: null,
  timezone: 'UTC',
  enabled: true,
  needsAccessReview: false,
  delivery: {
    status: 'accepted',
    startedAt: '2026-12-26T07:00:00+00:00',
    finishedAt: '2026-12-26T07:00:09+00:00',
  },
  lastSentAt: '2026-12-26T07:00:09+00:00',
  rows: 1250,
};

const list = (outlets: Outlet[]) =>
  http.get('*/api/v1/widgets/:widget/outlets', () => HttpResponse.json({ data: outlets }));
const connections = (all: Connection[]) =>
  http.get('*/api/v1/connectors/connections', () => HttpResponse.json({ data: all }));
const server = setupTestServer(
  list([]),
  connections([connection]),
  http.get('*/api/v1/connectors', () =>
    HttpResponse.json({
      data: [service({ name: 'shopify', title: 'Shopify', takes: false }), sheets, service({})],
    }),
  ),
  http.post('*/api/v1/widgets/:widget/alerts/preview', () =>
    HttpResponse.json({ data: { metrics: [], perCustomer: false } }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const show = () =>
  renderWithProviders(
    <OutletsModal widgetUlid={WIDGET_ULID} widgetName="Vendas por região" onOpenChange={vi.fn()} />,
  );

it('keeps the rows of a card in a table of BigQuery', async () => {
  let sent: unknown = null;
  server.use(
    http.post('*/api/v1/widgets/:widget/outlets', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json({ data: outlet }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  show();
  await user.click(await screen.findByRole('button', { name: 'Novo envio' }));
  expect(await screen.findByRole('radio', { name: /BigQuery/ })).toBeChecked();
  expect(screen.queryByRole('radio', { name: /Shopify/ })).not.toBeInTheDocument();
  expect(screen.getByLabelText('Tabela no BigQuery')).toHaveValue('vendas_por_regiao');
  await user.selectOptions(screen.getByLabelText('Horário'), '07:00');
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() =>
    expect(sent).toMatchObject({
      connection: 'c-1',
      name: 'Vendas por região',
      table: 'vendas_por_regiao',
      scheduleKind: 'daily',
      hour: 7,
      enabled: true,
    }),
  );
  expect(sent).not.toHaveProperty('customerUlid');
  await waitFor(() => expect(screen.queryByLabelText('Horário')).not.toBeInTheDocument());
});

it('comes back to this page from the one of Google', async () => {
  server.use(
    http.post('*/api/v1/connectors/logins', () =>
      HttpResponse.json({ data: { url: 'https://accounts.google.com/?state=s' } }),
    ),
  );
  const user = userEvent.setup();
  show();
  await user.click(await screen.findByRole('button', { name: 'Novo envio' }));
  await user.click(await screen.findByRole('radio', { name: /Google Sheets/ }));
  expect(screen.getByText(/só aos arquivos que o mad-dash criar/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Entrar em Google Sheets' }));
  await waitFor(() =>
    expect(goTo).toHaveBeenCalledWith(
      'https://accounts.google.com/?state=s',
      { back: expect.stringContaining('outlets=1') },
    ),
  );
});

it('says how the last time went and why it failed', async () => {
  server.use(
    list([
      outlet,
      {
        ...outlet,
        ulid: 'o-2',
        name: 'Clientes',
        delivery: { ...outlet.delivery!, status: 'failed', reason: 'table_taken' },
      },
      {
        ...outlet,
        ulid: 'o-3',
        name: 'Estoque',
        delivery: { ...outlet.delivery!, status: 'failed', reason: 'unauthorized' },
      },
    ]),
  );
  show();
  const rows = await screen.findAllByRole('listitem');
  expect(rows[0]).toHaveTextContent('1.250 linhas enviadas');
  expect(rows[1]).toHaveTextContent('Já existe no BigQuery uma tabela com este nome');
  expect(rows[2]).toHaveTextContent('O serviço recusou o acesso');
  expect(within(rows[0]!).getByRole('link', { name: /Abrir em BigQuery/ })).toHaveAttribute(
    'rel',
    'noopener noreferrer',
  );
});

it('sends now and stops', async () => {
  const asked: string[] = [];
  server.use(
    list([outlet]),
    http.post('*/api/v1/widgets/:widget/outlets/:outlet/send', () => {
      asked.push('send');
      return HttpResponse.json({ data: outlet }, { status: 202 });
    }),
    http.delete('*/api/v1/widgets/:widget/outlets/:outlet', () => {
      asked.push('delete');
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const user = userEvent.setup();
  show();
  await user.click(await screen.findByRole('button', { name: 'Enviar Vendas do dia agora' }));
  await waitFor(() => expect(asked).toEqual(['send']));
  await user.click(screen.getByRole('button', { name: 'Excluir Vendas do dia' }));
  const confirm = await screen.findByRole('alertdialog');
  expect(confirm).toHaveTextContent('O que já está em BigQuery continua lá');
  await user.click(within(confirm).getByRole('button', { name: 'Excluir' }));
  await waitFor(() => expect(asked).toEqual(['send', 'delete']));
});

it.each([
  ['Vendas por região', 'vendas_por_regiao'],
  ['  Total (R$) 2026 ', 'total_r_2026'],
  ['売上', ''],
])('makes a name of a table from %s', (name, table) => {
  expect(tableFrom(name)).toBe(table);
});
