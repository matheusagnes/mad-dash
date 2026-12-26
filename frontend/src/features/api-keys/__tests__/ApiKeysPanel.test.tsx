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
  prefix: 'mdkey_0123456789',
  lastUsedAt: null,
  expiresAt: null,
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

it('tells an expired key, and revokes one only after a question', async () => {
  let keys = [key(1), key(2, { name: 'Old', expiresAt: '2020-01-01T00:00:00+00:00' })];
  server.use(
    http.get(path, () => HttpResponse.json({ data: keys })),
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
  await user.click(question.getByRole('button', { name: 'Revogar' }));
  await waitFor(() => expect(screen.queryByText('Old')).not.toBeInTheDocument());
  expect(screen.getByText('Portal')).toBeInTheDocument();
});
