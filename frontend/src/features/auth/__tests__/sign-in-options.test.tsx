import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { Route, Routes } from 'react-router';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { SecondFactorSetup } from '@/features/second-factor/SecondFactorSetup';
import { setupTestServer } from '@/test/msw';
import { LoginPage } from '../LoginPage';
import { useSessionStore } from '../session-store';
import { SsoCallbackPage } from '../SsoCallbackPage';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
afterEach(() => {
  window.location.hash = '';
  useSessionStore.setState({ user: null, token: null, phase: 'unauthed' });
});

const options = (more: object) =>
  server.use(
    http.get('*/api/v1/auth/sso-config', () =>
      HttpResponse.json({ data: { enabled: false, label: 'SSO', saml: [], ...more } }),
    ),
  );
const refusal = (status: number, code: string) =>
  HttpResponse.json({ error: { code, message: '' } }, { status });

async function signIn(user: ReturnType<typeof userEvent.setup>) {
  await user.type(await screen.findByLabelText('E-mail'), 'ana@example.com');
  await user.type(screen.getByLabelText('Senha'), 'correct horse');
}

it('offers the providers of the installation', async () => {
  options({ social: ['google', 'github'] });
  renderWithProviders(<LoginPage />);
  expect(await screen.findByRole('button', { name: 'Entrar com Google' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Entrar com GitHub' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Entrar com Microsoft' })).not.toBeInTheDocument();
});

it('takes an old password to the page of the new one', async () => {
  options({});
  server.use(
    http.post('*/api/v1/auth/login', () => HttpResponse.json({ data: { renewal: 'S E' } })),
  );
  const user = userEvent.setup();
  renderWithProviders(
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/redefinir-senha" element={<p>The new one</p>} />
    </Routes>,
    { route: '/login' },
  );
  await signIn(user);
  await user.click(screen.getByRole('button', { name: 'Entrar' }));
  expect(await screen.findByText('The new one')).toBeInTheDocument();
  expect(useSessionStore.getState().token).toBeNull();
});

it('asks for the code after a provider', async () => {
  window.location.hash = '#challenge=half';
  const asked: unknown[] = [];
  server.use(
    http.post('*/api/v1/auth/login/code', async ({ request }) => {
      asked.push(await request.json());
      return HttpResponse.json({
        data: { token: 'whole', user: { ulid: 'U', name: 'Ana', email: 'ana@example.com' } },
      });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<SsoCallbackPage />, { route: '/sso/callback' });
  await user.type(await screen.findByLabelText('Código do aplicativo'), '123456');
  expect(window.location.hash).toBe('');
  await user.click(screen.getByRole('button', { name: 'Entrar' }));
  await waitFor(() => expect(useSessionStore.getState().token).toBe('whole'));
  expect(asked).toEqual([{ challenge: 'half', code: '123456' }]);
});

it('does not ask for a password that the person does not have', async () => {
  const sent: string[] = [];
  server.use(
    http.get('*/api/v1/me/account', () =>
      HttpResponse.json({
        data: { method: 'google', hasPassword: false, canChangePassword: false },
      }),
    ),
    http.post('*/api/v1/me/second-factor', async ({ request }) => {
      sent.push(await request.text());
      return refusal(403, 'auth.sign_in_again');
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<SecondFactorSetup onDone={() => {}} />);
  expect(await screen.findByText(/Você não tem senha aqui/)).toBeInTheDocument();
  expect(screen.queryByLabelText('Senha atual')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Continuar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Você entrou há mais de dez minutos');
  expect(sent).toEqual(['{}']);
});

describe('the captcha', () => {
  let answer: (text: string) => void;
  const remove = vi.fn();

  beforeEach(() => {
    remove.mockClear();
    options({ captcha: { provider: 'turnstile', siteKey: 'public' } });
    window.turnstile = {
      render: (_element, settings) => {
        expect(settings.sitekey).toBe('public');
        answer = settings.callback;
        return 'one';
      },
      remove,
    };
  });
  afterEach(() => {
    delete window.turnstile;
  });
  const script = () =>
    waitFor(() => {
      const found = document.querySelector('script[src*="challenges.cloudflare.com"]');
      expect(found).not.toBeNull();
      return found as HTMLScriptElement;
    });

  it('says when it did not load, and tries again', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginPage />);
    (await script()).dispatchEvent(new Event('error'));
    expect(await screen.findByText(/não carregou/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Tentar novamente' }));
    (await script()).dispatchEvent(new Event('load'));
    await waitFor(() => expect(answer).toBeDefined());
  });

  it('goes with the password, and each answer once', async () => {
    const sent: unknown[] = [];
    server.use(
      http.post('*/api/v1/auth/login', async ({ request }) => {
        sent.push(await request.json());
        return refusal(401, 'auth.unauthenticated');
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<LoginPage />);
    await signIn(user);
    (await script()).dispatchEvent(new Event('load'));
    const enter = screen.getByRole('button', { name: 'Entrar' });
    expect(enter).toBeDisabled();
    await waitFor(() => {
      answer('first');
      expect(enter).toBeEnabled();
    });
    await user.click(enter);
    expect(await screen.findByText('E-mail ou senha incorretos.')).toBeInTheDocument();
    expect(sent).toEqual([
      { email: 'ana@example.com', password: 'correct horse', captcha: 'first' },
    ]);
    expect(remove).toHaveBeenCalled();
    expect(enter).toBeDisabled();
  });
});
