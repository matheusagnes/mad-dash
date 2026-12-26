import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { ApiKey } from '../api';
import { ApiKeysPanel } from '../ApiKeysPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const path = '*/api/v1/organizations/current/api-keys';
const key = (id: number, change: Partial<ApiKey> = {}): ApiKey => ({
  id,
  account: `KEY${id}`,
  name: 'Portal',
  role: 'editor',
  scopes: null,
  prefix: 'mdkey_0123456789',
  lastUsedAt: null,
  requests: 0,
  expiresAt: null,
  previousUntil: null,
  createdAt: '2026-12-01T10:00:00+00:00',
  createdBy: 'Ana',
  ...change,
});

it('shows the secret once and forgets it', async () => {
  let keys: ApiKey[] = [];
  const sent: unknown[] = [];
  server.use(
    http.get(path, () => HttpResponse.json({ data: keys })),
    http.post(path, async ({ request }) => {
      sent.push(await request.json());
      keys = [key(1)];
      return HttpResponse.json({ data: { ...key(1), key: 'mdkey_secret' } }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ApiKeysPanel />);
  expect(await screen.findByText('Nenhuma chave ainda.')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Criar chave' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(dialog.getByRole('radio', { name: 'Edição' })).toBeChecked();
  await user.type(dialog.getByLabelText('Nome'), 'Portal');
  await user.click(dialog.getByRole('radio', { name: 'Leitura' }));
  await user.selectOptions(dialog.getByLabelText('Validade'), 'Não vence');
  await user.click(dialog.getByRole('button', { name: 'Criar chave' }));
  expect(await screen.findByLabelText('Chave')).toHaveValue('mdkey_secret');
  expect(sent).toEqual([{ name: 'Portal', role: 'viewer', ttlDays: null }]);

  await user.click(screen.getByRole('button', { name: 'Já copiei' }));
  expect(await screen.findByText('Portal')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Criar chave' }));
  expect(await screen.findByLabelText('Nome')).toHaveValue('');
  expect(document.body.innerHTML).not.toContain('mdkey_secret');
});

const opened = (publicLinks: unknown[] = [], embedTokens = 0) =>
  http.get(`${path}/:id/opened`, () =>
    HttpResponse.json({
      data: {
        publicLinks,
        embedTokens,
        embedTokensUntil: embedTokens > 0 ? '2026-12-27T10:00:00+00:00' : null,
      },
    }),
  );

it('shows what the key opened, and ends it only when asked to', async () => {
  const asked: string[] = [];
  server.use(
    http.get(path, () => HttpResponse.json({ data: [key(1)] })),
    opened([{ dashboard: 'D', name: 'Vendas', createdAt: '2026-12-02T10:00:00+00:00' }], 2),
    http.delete(`${path}/:id`, ({ request }) => {
      asked.push(new URL(request.url).search);
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ApiKeysPanel />);
  for (const withdraw of [false, true]) {
    await user.click(await screen.findByRole('button', { name: 'Revogar a chave Portal' }));
    const question = within(await screen.findByRole('alertdialog'));
    expect(await question.findByText('Vendas')).toBeInTheDocument();
    expect(question.getByText(/2 tokens de embed/)).toBeInTheDocument();
    const also = question.getByRole('checkbox', { name: /Encerrar também/ });
    expect(also).not.toBeChecked();
    if (withdraw) await user.click(also);
    await user.click(question.getByRole('button', { name: 'Revogar' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
  }
  expect(asked).toEqual(['', '?withdraw=1']);
});

it('tells an expired key, and revokes one only after a question', async () => {
  let keys = [key(1), key(2, { name: 'Old', expiresAt: '2020-01-01T00:00:00+00:00' })];
  server.use(
    http.get(path, () => HttpResponse.json({ data: keys })),
    opened(),
    http.delete(`${path}/:id`, ({ params }) => {
      keys = keys.filter((one) => one.id !== Number(params.id));
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ApiKeysPanel />);
  expect(await screen.findByText('Vencida')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Revogar a chave Old' }));
  const question = within(await screen.findByRole('alertdialog'));
  expect(keys).toHaveLength(2);
  await question.findByText(/não abriu nada/);
  await user.click(question.getByRole('button', { name: 'Revogar' }));
  await waitFor(() => expect(screen.queryByText('Old')).not.toBeInTheDocument());
  expect(screen.getByText('Portal')).toBeInTheDocument();
});

it('limits a key to some parts of the API', async () => {
  const sent: unknown[] = [];
  server.use(
    http.get(path, () => HttpResponse.json({ data: [] })),
    http.post(path, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: { ...key(1), key: 'mdkey_secret' } }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ApiKeysPanel />);
  await user.click(await screen.findByRole('button', { name: 'Criar chave' }));
  const dialog = within(await screen.findByRole('dialog'));
  await user.type(dialog.getByLabelText('Nome'), 'Portal');
  await user.click(dialog.getByRole('checkbox', { name: /Só algumas partes da API/ }));
  expect(dialog.getByRole('button', { name: 'Criar chave' })).toBeDisabled();
  await user.selectOptions(dialog.getByLabelText('Relatórios e arquivos'), 'Ler');
  await user.selectOptions(dialog.getByLabelText('Cartões'), 'Ler e alterar');
  await user.selectOptions(dialog.getByLabelText('Cartões'), 'Nada');
  await user.click(dialog.getByRole('button', { name: 'Criar chave' }));
  await screen.findByLabelText('Chave');
  expect(sent).toEqual([{ name: 'Portal', role: 'editor', ttlDays: 365, scopes: ['files:read'] }]);
});

it('shows what a key asked for', async () => {
  const days = Array.from({ length: 30 }, (_, i) => ({
    day: `2026-12-${String(i + 1).padStart(2, '0')}`,
    requests: i === 29 ? 7 : 0,
    refused: 0,
    failed: 0,
  }));
  server.use(
    http.get(path, () =>
      HttpResponse.json({ data: [key(1, { requests: 7, scopes: ['dashboards:read'] })] }),
    ),
    http.get(`${path}/1/usage`, () =>
      HttpResponse.json({
        data: {
          days,
          scopes: [{ scope: 'dashboards:read', requests: 7, refused: 1, failed: 0 }],
          commands: [{ command: 'export', requests: 3, refused: 0, failed: 0 }],
        },
      }),
    ),
  );
  const user = userEvent.setup();
  renderWithProviders(<ApiKeysPanel />);
  expect(await screen.findByText(/7 pedidos em 30 dias/)).toBeInTheDocument();
  expect(screen.getByText('1 parte da API')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Uso da chave Portal' }));
  const row = await screen.findByRole('row', { name: /Dashboards e linhas do tempo: Ler/ });
  expect(
    within(row)
      .getAllByRole('cell')
      .map((cell) => cell.textContent),
  ).toEqual(['7', '1', '0']);
  expect(screen.getByRole('row', { name: 'mad-dash export 3 0 0' })).toBeInTheDocument();
});

it('gives a key another secret, and says until when the one before works', async () => {
  const sent: unknown[] = [];
  let keys = [key(1, { expiresAt: '2099-01-01T10:00:00+00:00' })];
  server.use(
    http.get(path, () => HttpResponse.json({ data: keys })),
    http.post(`${path}/1/secret`, async ({ request }) => {
      sent.push(await request.json());
      keys = [{ ...keys[0]!, previousUntil: '2098-12-27T10:00:00+00:00' }];
      return HttpResponse.json({ data: { ...keys[0], key: 'mdkey_second' } });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ApiKeysPanel />);
  await user.click(await screen.findByRole('button', { name: 'Trocar o segredo da chave Portal' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(dialog.getByRole('radio', { name: 'Vale por mais 24 horas' })).toBeChecked();
  await user.click(dialog.getByRole('button', { name: 'Trocar' }));
  expect(await screen.findByLabelText('Chave')).toHaveValue('mdkey_second');
  expect(dialog.getByText(/O segredo anterior também funciona até/)).toBeInTheDocument();
  // The end of the key stays unless somebody chooses another.
  expect(sent).toEqual([{ keepHours: 24 }]);

  await user.click(screen.getByRole('button', { name: 'Já copiei' }));
  expect(await screen.findByText(/Segredo anterior vale até/)).toBeInTheDocument();
  expect(document.body.innerHTML).not.toContain('mdkey_second');
});

it('asks for another end when the key expired, and keeps nothing of it', async () => {
  const sent: unknown[] = [];
  server.use(
    http.get(path, () =>
      HttpResponse.json({ data: [key(1, { expiresAt: '2020-01-01T10:00:00+00:00' })] }),
    ),
    http.post(`${path}/1/secret`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: { ...key(1), key: 'mdkey_second' } });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ApiKeysPanel />);
  await user.click(await screen.findByRole('button', { name: 'Trocar o segredo da chave Portal' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(dialog.queryByRole('radio')).not.toBeInTheDocument();
  expect(dialog.queryByRole('option', { name: /A mesma/ })).not.toBeInTheDocument();
  await user.click(dialog.getByRole('button', { name: 'Trocar' }));
  await waitFor(() => expect(sent).toEqual([{ keepHours: 0, ttlDays: 365 }]));
  expect(await screen.findByText('O segredo anterior não funciona mais.')).toBeInTheDocument();
});
