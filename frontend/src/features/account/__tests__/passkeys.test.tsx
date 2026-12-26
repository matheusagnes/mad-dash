import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { LoginPage } from '@/features/auth/LoginPage';
import { useSessionStore } from '@/features/auth/session-store';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { PasskeysPanel } from '../PasskeysPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

class FakeCredential {
  static parseCreationOptionsFromJSON = (options: unknown) => options;
  static parseRequestOptionsFromJSON = (options: unknown) => options;
  toJSON() {
    return { id: 'abc' };
  }
}
const device = { create: vi.fn(), get: vi.fn() };

beforeEach(() => {
  vi.stubGlobal('PublicKeyCredential', FakeCredential);
  Object.defineProperty(navigator, 'credentials', { configurable: true, value: device });
  device.create.mockReset().mockResolvedValue(new FakeCredential());
  device.get.mockReset().mockResolvedValue(new FakeCredential());
});
afterEach(() => {
  vi.unstubAllGlobals();
  useSessionStore.setState({ user: null, token: null, phase: 'unauthed' });
});

function serve({ mine = true, factor = false } = {}) {
  const sent: Record<string, unknown>[] = [];
  let passkeys = [
    { id: 7, name: 'Celular', createdAt: '2026-12-20T10:00:00+00:00', lastUsedAt: null as null },
  ];
  server.use(
    http.get('*/api/v1/me/account', () =>
      HttpResponse.json({
        data: {
          method: 'password',
          hasPassword: true,
          canChangePassword: true,
          secondFactor: { on: factor, since: null, recoveryCodesLeft: 8, mine: true },
        },
      }),
    ),
    http.get('*/api/v1/me/sessions', () =>
      HttpResponse.json({ data: [{ id: 1, device: 'Chrome, macOS', current: true }] }),
    ),
    http.get('*/api/v1/me/passkeys', () => HttpResponse.json({ data: { mine, passkeys } })),
    http.post('*/api/v1/me/passkeys/question', async ({ request }) => {
      sent.push((await request.json()) as Record<string, unknown>);
      return HttpResponse.json({ data: { question: 'sealed', options: { rpId: 'here' } } });
    }),
    http.post('*/api/v1/me/passkeys', async ({ request }) => {
      sent.push((await request.json()) as Record<string, unknown>);
      return HttpResponse.json({ data: passkeys[0] }, { status: 201 });
    }),
    http.delete('*/api/v1/me/passkeys/7', () => {
      passkeys = [];
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return sent;
}

it('adds one after the password and the code', async () => {
  const sent = serve({ factor: true });
  const user = userEvent.setup();
  renderWithProviders(<PasskeysPanel />);
  await user.click(await screen.findByRole('button', { name: 'Adicionar chave de acesso' }));
  const name = await screen.findByLabelText('Nome, para reconhecer depois');
  await waitFor(() => expect(name).toHaveValue('Chrome, macOS'));
  await user.type(screen.getByLabelText('Senha atual'), 'secret');
  await user.type(screen.getByLabelText('Código do aplicativo'), '123456');
  await user.click(screen.getByRole('button', { name: 'Adicionar chave de acesso' }));
  await waitFor(() => expect(sent).toHaveLength(2));
  expect(sent[0]).toEqual({ currentPassword: 'secret', code: '123456' });
  expect(sent[1]).toEqual({
    name: 'Chrome, macOS',
    question: 'sealed',
    credential: '{"id":"abc"}',
  });
});

it('says why the device did not give one', async () => {
  serve();
  device.create.mockRejectedValue(new DOMException('', 'InvalidStateError'));
  const user = userEvent.setup();
  renderWithProviders(<PasskeysPanel />);
  await user.click(await screen.findByRole('button', { name: 'Adicionar chave de acesso' }));
  await user.type(await screen.findByLabelText('Senha atual'), 'secret');
  expect(screen.queryByLabelText('Código do aplicativo')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Adicionar chave de acesso' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('já tem uma chave de acesso');
});

it('removes one after asking', async () => {
  serve();
  const user = userEvent.setup();
  renderWithProviders(<PasskeysPanel />);
  await user.click(await screen.findByRole('button', { name: 'Remover Celular' }));
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remover' }),
  );
  await waitFor(() => expect(screen.queryByText('Celular')).not.toBeInTheDocument());
});

it('leaves it to the company, or to a newer browser', async () => {
  serve({ mine: false });
  const { unmount } = renderWithProviders(<PasskeysPanel />);
  expect(await screen.findByText(/A sua empresa cuida/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Adicionar/ })).not.toBeInTheDocument();
  unmount();
  vi.stubGlobal('PublicKeyCredential', undefined);
  serve();
  renderWithProviders(<PasskeysPanel />);
  expect(await screen.findByText(/Este navegador não aceita/)).toBeInTheDocument();
});

it('signs in with one, and says when nothing was confirmed', async () => {
  let answer: unknown;
  server.use(
    http.get('*/api/v1/auth/sso-config', () =>
      HttpResponse.json({ data: { enabled: false, label: 'SSO', saml: [], passkeys: true } }),
    ),
    http.post('*/api/v1/auth/passkey/question', () =>
      HttpResponse.json({ data: { question: 'sealed', options: {} } }),
    ),
    http.post('*/api/v1/auth/passkey', async ({ request }) => {
      answer = await request.json();
      return HttpResponse.json({ data: { token: 't', user: { name: 'Ana' } } });
    }),
  );
  device.get.mockRejectedValueOnce(new DOMException('', 'NotAllowedError'));
  const user = userEvent.setup();
  renderWithProviders(<LoginPage />);
  const button = await screen.findByRole('button', { name: 'Entrar com chave de acesso' });
  await user.click(button);
  expect(await screen.findByRole('alert')).toHaveTextContent('Nada foi confirmado');
  await user.click(button);
  await waitFor(() => expect(useSessionStore.getState().token).toBe('t'));
  expect(answer).toEqual({ question: 'sealed', credential: '{"id":"abc"}' });
});
