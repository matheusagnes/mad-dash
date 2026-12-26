import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterEach, beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import type { OrganizationRole } from '@/features/organizations/types';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { AccountsPage } from '../AccountsPage';
import type { Account, AccountTable, Connection, Run, Service } from '../api';
import { CallbackPage } from '../CallbackPage';
import { NewAccountPage } from '../NewAccountPage';
import { RunsDialog } from '../RunsDialog';
import { tableName } from '../TableChooser';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
afterEach(() => window.history.replaceState(null, '', '/'));

const base = '*/api/v1/connectors';
const field = (name: string, change = {}) => ({
  name,
  secret: false,
  address: false,
  required: false,
  choices: [],
  default: '',
  long: false,
  ...change,
});
const services: Service[] = [
  {
    name: 'rest',
    title: 'API (JSON)',
    category: 'files',
    docs: '',
    ends: null,
    app: null,
    ready: true,
    fields: [
      field('url', { address: true, required: true }),
      field('auth', { choices: ['none', 'bearer'], default: 'none' }),
      field('key', { secret: true }),
    ],
    options: [],
    explores: true,
    board: false,
    samples: [],
    writesToo: false,
    takes: false,
    rhythms: [1, 24],
  },
  {
    name: 'google_sheets',
    title: 'Google Sheets',
    category: 'files',
    docs: '',
    ends: null,
    app: 'google',
    ready: false,
    fields: [],
    options: [],
    explores: true,
    board: false,
    samples: [],
    writesToo: false,
    takes: false,
    rhythms: [1, 24],
  },
];
const connection: Connection = {
  ulid: 'C1',
  connector: 'rest',
  name: 'Loja',
  identity: 'api.loja.example',
  fields: { url: 'https://api.loja.example', auth: 'bearer' },
  status: 'active',
  error: null,
  errorReason: null,
  endsAt: null,
  accounts: 1,
  createdAt: '2026-12-01T10:00:00+00:00',
};
const run = (change: Partial<Run> = {}): Run => ({
  ulid: 'R1',
  table: 'orders',
  kind: 'scheduled',
  status: 'done',
  rows: 10,
  parts: 1,
  from: null,
  until: null,
  at: null,
  error: null,
  errorReason: null,
  readyAt: '2026-12-01T10:00:00+00:00',
  startedAt: '2026-12-01T10:00:00+00:00',
  finishedAt: '2026-12-01T10:01:00+00:00',
  notes: [],
  ...change,
});
const table = (change: Partial<AccountTable> = {}): AccountTable => ({
  stream: 'orders',
  name: 'orders',
  mode: 'whole',
  enabled: true,
  personal: [],
  personalColumns: [],
  rows: 10,
  since: null,
  syncedAt: '2026-12-01T10:01:00+00:00',
  missing: [],
  fresh: [],
  lastRun: run(),
  ...change,
});
const account = (change: Partial<Account> = {}): Account => ({
  ulid: 'A1',
  connector: 'rest',
  name: 'Pedidos',
  reference: '',
  currency: null,
  timezone: null,
  options: null,
  everyHours: 24,
  enabled: true,
  nextAt: null,
  dataSource: { ulid: 'D1', name: 'Loja' },
  customer: null,
  ready: false,
  dashboard: null,
  connection: { ulid: null, name: 'Loja', status: 'active' },
  titles: {},
  tables: [table()],
  canEdit: true,
  canChange: false,
  personalChoice: false,
  ...change,
});

function given(role: OrganizationRole, accounts: Account[], connections: Connection[] = []) {
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(base, () => HttpResponse.json({ data: services })),
    http.get(`${base}/accounts`, () => HttpResponse.json({ data: accounts })),
    http.get(`${base}/connections`, () => HttpResponse.json({ data: connections })),
    http.get(`${base}/apps`, () =>
      HttpResponse.json({
        data: [
          {
            app: 'google',
            from: '',
            clientId: '',
            fields: [],
            callback: 'https://bi.example/connectors/callback',
            public: false,
            connections: 0,
          },
        ],
      }),
    ),
  );
}

it('says how each account is, in words, and shows what a service sends as text', async () => {
  const attack = '<img src=x onerror="window.hacked = true">';
  given('editor', [
    account({ name: attack }),
    account({
      ulid: 'A2',
      name: 'Estoque',
      tables: [
        table({
          syncedAt: null,
          lastRun: run({
            status: 'waiting',
            error: 'connector.limited',
            errorReason: 'never-shown',
          }),
        }),
      ],
    }),
    account({
      ulid: 'A3',
      name: 'Folha',
      connection: { ulid: null, name: 'RH', status: 'reconnect' },
      tables: [
        table({
          missing: ['total'],
          lastRun: run({ status: 'failed', error: 'connector.address', errorReason: 'insecure' }),
        }),
      ],
    }),
  ]);
  renderWithProviders(<AccountsPage />);
  expect(await screen.findByText(attack)).toBeInTheDocument();
  expect(document.querySelector('img')).toBeNull();
  expect(screen.getByText('Em dia')).toBeInTheDocument();
  expect(screen.getByText(/O serviço pediu para esperar\. Continua em/)).toBeInTheDocument();
  expect(screen.getByText('Precisa reconectar')).toBeInTheDocument();
  expect(
    screen.getByText('Uma chave ou senha só é enviada com criptografia: https, SFTP ou FTPS.'),
  ).toBeInTheDocument();
  expect(screen.getByText(/deixou de enviar: total/)).toBeInTheDocument();
  expect(document.body.textContent).not.toContain('never-shown');
  expect(screen.getByRole('button', { name: 'Atualizar Folha agora' })).toBeDisabled();
});

it('says that a connection stopped as soon as a reading finds it out', async () => {
  let asked = 0;
  given('admin', [account({ tables: [table({ lastRun: run({ status: 'reading' }) })] })]);
  server.use(
    http.get(`${base}/accounts`, () =>
      HttpResponse.json({
        data: [
          account({
            tables: [table({ lastRun: run({ status: asked++ === 0 ? 'reading' : 'failed' }) })],
            connection: { ulid: 'C1', name: 'Loja', status: asked === 1 ? 'active' : 'reconnect' },
          }),
        ],
      }),
    ),
    http.get(`${base}/connections`, () =>
      HttpResponse.json({
        data: [{ ...connection, status: asked < 2 ? 'active' : 'reconnect' }],
      }),
    ),
  );
  renderWithProviders(<AccountsPage />);
  const row = within(await screen.findByRole('region', { name: 'Conexões' }));
  expect(await row.findByText('Loja')).toBeInTheDocument();
  expect(row.queryByText('Precisa reconectar')).toBeNull();
  expect(await row.findByText('Precisa reconectar', {}, { timeout: 10_000 })).toBeInTheDocument();
}, 15_000);

it('makes the ready dashboard once there are rows, and opens the one that there is', async () => {
  const user = userEvent.setup();
  given('editor', [
    account({
      name: 'Anúncios',
      ready: true,
      customer: { ulid: 'C1', name: '<img src=x onerror=1>' },
    }),
    account({ ulid: 'A2', name: 'Nova', ready: true, tables: [table({ syncedAt: null })] }),
    account({ ulid: 'A3', name: 'Site', ready: true, dashboard: { ulid: 'B3', name: 'Site' } }),
  ]);
  const asked: string[] = [];
  server.use(
    http.post(`${base}/accounts/:ulid/dashboard`, ({ params }) => {
      asked.push(String(params.ulid));
      return HttpResponse.json({ data: { ulid: 'B1', name: 'Meta Ads' } }, { status: 201 });
    }),
  );
  renderWithProviders(<AccountsPage />);
  await user.click(await screen.findByRole('button', { name: 'Criar painel de Anúncios' }));
  await waitFor(() => expect(asked).toEqual(['A1']));
  expect(screen.getByText(/<img src=x onerror=1>/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Criar painel de Nova' })).toBeNull();
  expect(screen.getByRole('link', { name: 'Abrir painel de Site' })).toHaveAttribute(
    'href',
    '/dashboards/B3',
  );
});

it('says in the history why a table may not add up', async () => {
  given('viewer', []);
  server.use(
    http.get(`${base}/accounts/A1/runs`, () =>
      HttpResponse.json({ data: [run({ notes: ['grouped', 'hidden'] })] }),
    ),
  );
  renderWithProviders(<RunsDialog account={account()} onClose={() => {}} />);
  expect(await screen.findByText(/grupos menores em “\(other\)”/)).toBeInTheDocument();
  expect(screen.getByText(/linhas com poucas pessoas/)).toBeInTheDocument();
});

it('gives a reader nothing to change, and asks for nothing that is refused to them', async () => {
  given('viewer', [account({ canEdit: false })]);
  const refused = vi.fn(() => new HttpResponse(null, { status: 403 }));
  server.use(http.get(`${base}/connections`, refused), http.get(`${base}/apps`, refused));
  renderWithProviders(<AccountsPage />);
  expect(await screen.findByText('Pedidos')).toBeInTheDocument();
  expect(screen.queryByRole('button')).toBeNull();
  expect(screen.queryByRole('link', { name: 'Conectar conta' })).toBeNull();
  expect(refused).not.toHaveBeenCalled();
});

it('says that the rules of access hide the accounts, and does not offer to try again', async () => {
  given('editor', []);
  server.use(
    http.get(`${base}/accounts`, () =>
      HttpResponse.json(
        {
          error: {
            code: 'auth.forbidden',
            message: 'No.',
            details: { reason: 'row_scope_connected_accounts' },
          },
        },
        { status: 403 },
      ),
    ),
  );
  renderWithProviders(<AccountsPage />);
  expect(
    await screen.findByText(/só quem administra a organização vê as contas conectadas/),
  ).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Conectar conta' })).toBeNull();
});

it('lets an editor stop personal data and not begin, nor change what is read', async () => {
  given('editor', [
    account({
      personalChoice: true,
      tables: [table({ personal: ['email'], personalColumns: ['email', 'phone'] })],
    }),
  ]);
  const sent: unknown[] = [];
  server.use(
    http.patch(`${base}/accounts/A1`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: account() });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AccountsPage />);
  await user.click(await screen.findByRole('button', { name: 'Mais opções de Pedidos' }));
  await user.click(await screen.findByRole('menuitem', { name: 'Configurar' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(dialog.getByRole('checkbox', { name: /phone/ })).toBeDisabled();
  expect(await dialog.findByText(/Só quem fez a conexão/)).toBeInTheDocument();
  expect(dialog.queryByRole('button', { name: 'Mudar o que é lido' })).toBeNull();
  await user.click(dialog.getByRole('checkbox', { name: /email/ }));
  await user.click(dialog.getByRole('button', { name: 'Salvar' }));
  await waitFor(() => expect(sent).toHaveLength(1));
  expect(sent[0]).toMatchObject({ hours: 24, enabled: true, personal: { orders: [] } });
});

it('asks for what each kind of server of files needs', async () => {
  given('editor', []);
  const file: Service = {
    ...services[0]!,
    name: 'file',
    title: 'CSV, XLSX',
    fields: [
      field('url', { address: true, required: true }),
      field('auth', { choices: ['none', 'bearer', 'basic', 'sshKey'], default: 'none' }),
      field('username'),
      field('key', { secret: true }),
      field('privateKey', { secret: true, long: true }),
      field('hostKey'),
    ],
  };
  let sent: unknown;
  server.use(
    http.get(base, () => HttpResponse.json({ data: [file] })),
    http.post(`${base}/connections`, async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json(
        {
          error: {
            code: 'connector.unauthorized',
            message: '',
            details: { reason: 'private_key' },
          },
        },
        { status: 422 },
      );
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<NewAccountPage />);
  await user.click(await screen.findByRole('button', { name: /CSV, XLSX/ }));
  const address = await screen.findByLabelText('Endereço');
  const ways = () =>
    within(screen.getByLabelText('Acesso'))
      .getAllByRole<HTMLOptionElement>('option')
      .map((option) => option.value);
  await user.type(address, 'https://loja.example/vendas.csv');
  expect(ways()).toEqual(['none', 'bearer', 'basic']);
  expect(screen.queryByLabelText(/Chave do servidor/)).toBeNull();
  await user.selectOptions(screen.getByLabelText('Acesso'), 'bearer');

  await user.clear(address);
  await user.type(address, 'ftp://loja.example/vendas.csv');
  expect(ways()).toEqual(['none', 'basic']);
  expect(screen.getByLabelText('Acesso')).toHaveValue('none');

  await user.clear(address);
  await user.type(address, 'sftp://loja.example/vendas.csv');
  expect(ways()).toEqual(['basic', 'sshKey']);
  expect(screen.getByLabelText('Chave ou senha')).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText('Acesso'), 'sshKey');
  expect(screen.queryByLabelText('Chave ou senha')).toBeNull();
  await user.type(screen.getByLabelText('Usuário'), 'ana');
  await user.type(screen.getByLabelText('Chave privada'), 'linha 1{Enter}linha 2');
  expect(screen.getByLabelText(/Chave do servidor/)).toHaveValue('');
  await user.click(screen.getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Esta chave privada não pôde ser lida',
  );
  expect(sent).toMatchObject({
    connector: 'file',
    fields: { auth: 'sshKey', username: 'ana', privateKey: 'linha 1\nlinha 2' },
  });
});

it('asks somebody to confirm the columns when the file lost one', async () => {
  const stopped = account({
    connector: 'file',
    canChange: true,
    connection: { ulid: 'C1', name: 'Loja', status: 'active' },
    options: { table: 'orders', columns: [] },
    tables: [
      table({
        lastRun: run({
          status: 'failed',
          error: 'connector.columns',
          errorReason: 'valor_total',
        }),
      }),
    ],
  });
  given('editor', [stopped, account({ ...stopped, ulid: 'A2', name: 'Outra', canChange: false })]);
  const user = userEvent.setup();
  renderWithProviders(<AccountsPage />);
  expect(await screen.findAllByText(/não tem mais a coluna “valor total”/)).toHaveLength(2);
  // Only who may choose what is read is offered to.
  await user.click(screen.getByRole('button', { name: 'Conferir as colunas' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(dialog.getByRole('button', { name: 'Ver os dados' })).toBeInTheDocument();
});

it('connects an API, from its address to the first reading', async () => {
  let connections: Connection[] = [];
  given('editor', []);
  const sent: Record<string, unknown>[] = [];
  const keep = async (request: Request) => sent.push((await request.json()) as never);
  const column = (name: string, change = {}) => ({
    name,
    from: name,
    type: 'text',
    label: name,
    money: false,
    percent: false,
    comma: false,
    personal: false,
    ...change,
  });
  server.use(
    http.get(`${base}/connections`, () => HttpResponse.json({ data: connections })),
    http.post(`${base}/connections`, async ({ request }) => {
      await keep(request);
      connections = [connection];
      return HttpResponse.json({ data: connection }, { status: 201 });
    }),
    http.post(`${base}/connections/C1/explore`, async ({ request }) => {
      await keep(request);
      return HttpResponse.json({
        data: {
          places: ['data'],
          columns: [column('id', { type: 'integer' }), column('email', { personal: true })],
          rows: [['1', 'a@private.example']],
          key: ['id'],
        },
      });
    }),
    http.post(`${base}/accounts`, async ({ request }) => {
      await keep(request);
      return HttpResponse.json({ data: [account()] }, { status: 201 });
    }),
  );
  server.use(
    http.get('*/api/v1/customers', () =>
      HttpResponse.json({ data: [{ ulid: 'CU1', name: 'Padaria', archivedAt: null }] }),
    ),
  );
  const user = userEvent.setup();
  renderWithProviders(<NewAccountPage />);
  await user.click(await screen.findByRole('button', { name: /API \(JSON\)/ }));
  await user.type(await screen.findByLabelText('Endereço'), 'https://api.loja.example');
  expect(screen.queryByLabelText('Chave ou senha')).toBeNull();
  await user.selectOptions(screen.getByLabelText('Acesso'), 'bearer');
  expect(screen.getByLabelText('Chave ou senha')).toHaveAttribute('type', 'password');
  await user.type(screen.getByLabelText('Chave ou senha'), 'k3y');
  await user.click(screen.getByRole('button', { name: 'Conectar' }));

  await user.type(await screen.findByLabelText('Caminho'), 'pedidos');
  await user.click(screen.getByRole('button', { name: 'Ver os dados' }));
  expect(await screen.findByRole('checkbox', { name: 'Ler id' })).toBeChecked();
  expect(screen.getByRole('checkbox', { name: 'Ler email' })).not.toBeChecked();
  await user.type(screen.getByLabelText('Nome da tabela'), 'Últimos pedidos');
  await user.click(screen.getByRole('button', { name: 'Continuar' }));

  expect(await screen.findByLabelText('Nome da conexão de dados')).toHaveValue('Últimos pedidos');
  await user.selectOptions(await screen.findByLabelText('Cliente'), 'Padaria');
  await user.click(screen.getByRole('button', { name: 'Começar a ler' }));
  await waitFor(() => expect(sent).toHaveLength(3));
  expect(sent[0]).toEqual({
    connector: 'rest',
    fields: { url: 'https://api.loja.example', auth: 'bearer', key: 'k3y' },
  });
  expect(sent[2]).toMatchObject({
    connection: 'C1',
    dataSourceName: 'Últimos pedidos',
    customerUlid: 'CU1',
    restricted: false,
    hours: 24,
    accounts: [
      {
        name: 'Últimos pedidos',
        options: {
          table: 'ultimos_pedidos',
          path: 'pedidos',
          key: ['id'],
          columns: [{ name: 'id' }],
        },
      },
    ],
  });
});

it('tells an editor to ask, and shows an administrator how to register', async () => {
  given('editor', []);
  const user = userEvent.setup();
  const { unmount } = renderWithProviders(<NewAccountPage />, {
    route: '/connectors/new?service=google_sheets',
  });
  expect(await screen.findByText(/Peça a um administrador/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Configurar' })).toBeNull();
  unmount();

  given('admin', []);
  renderWithProviders(<NewAccountPage />, { route: '/connectors/new?service=google_sheets' });
  await user.click(await screen.findByRole('button', { name: 'Configurar' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(await dialog.findByLabelText('Endereço de retorno')).toHaveValue(
    'https://bi.example/connectors/callback',
  );
  expect(dialog.getAllByRole('listitem')).toHaveLength(6);
});

it('asks somebody to try again when the service is out, since nothing was saved to try alone', async () => {
  given('admin', []);
  server.use(
    http.post(`${base}/connections`, () =>
      HttpResponse.json(
        { error: { code: 'connector.unavailable', message: 'x' } },
        { status: 422 },
      ),
    ),
  );
  const user = userEvent.setup();
  renderWithProviders(<NewAccountPage />, { route: '/connectors/new?service=rest' });
  await user.type(await screen.findByRole('textbox', { name: /Endereço/ }), 'https://a.example');
  await user.click(screen.getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Tente de novo daqui a pouco.');
});

it('takes the code out of the address, sends it once and says why it failed', async () => {
  const sent: unknown[] = [];
  server.use(
    http.post(`${base}/logins/finish`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json(
        { error: { code: 'connector.login_expired', message: 'x' } },
        { status: 422 },
      );
    }),
  );
  window.history.replaceState(null, '', '/connectors/callback?state=s1&code=c1');
  renderWithProviders(<CallbackPage />);
  expect(window.location.search).toBe('');
  expect(await screen.findByRole('alert')).toHaveTextContent('começada por outra pessoa');
  expect(sent).toEqual([{ state: 's1', code: 'c1' }]);
});

it('names a table as the server takes it', () => {
  expect(tableName('Últimos pedidos (2026)')).toBe('ultimos_pedidos_2026');
  expect(tableName('123 ação')).toBe('acao');
  expect(tableName('!!!')).toBe('');
});

it('says that a permission also writes, and waits for a yes before the login', async () => {
  let asked = 0;
  const ads: Service = {
    ...services[1]!,
    name: 'google_ads',
    title: 'Google Ads',
    category: 'ads',
    ready: true,
    explores: false,
    writesToo: true,
  };
  given('editor', []);
  server.use(
    http.get(base, () => HttpResponse.json({ data: [ads] })),
    http.post(`${base}/logins`, () => {
      asked += 1;
      return HttpResponse.json({ data: { url: `${window.location.origin}/#entered` } });
    }),
  );
  renderWithProviders(<NewAccountPage />, { route: '/connectors/new?service=google_ads' });
  expect(await screen.findByText(/permissão que também altera campanhas/)).toBeInTheDocument();
  expect(screen.queryByText(/Pedimos só leitura/)).not.toBeInTheDocument();
  const enter = screen.getByRole('button', { name: 'Entrar em Google Ads' });
  expect(enter).toBeDisabled();
  await userEvent.click(screen.getByRole('checkbox', { name: 'Entendi' }));
  await userEvent.click(enter);
  await waitFor(() => expect(asked).toBe(1));
});
