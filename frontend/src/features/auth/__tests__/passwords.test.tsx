import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterEach, beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { ForgotPasswordPage } from '../ForgotPasswordPage';
import { LoginPage } from '../LoginPage';
import { ResetPasswordPage } from '../ResetPasswordPage';
import { useSessionStore } from '../session-store';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
afterEach(() => {
  window.location.hash = '';
  useSessionStore.setState({ user: null, token: null, phase: 'unauthed', ended: false });
});

function options(passwordReset: boolean) {
  server.use(
    http.get('*/api/v1/auth/sso-config', () =>
      HttpResponse.json({ data: { enabled: false, label: 'SSO', passwordMin: 8, passwordReset } }),
    ),
  );
}

const refusal = (status: number, code: string, details?: object) =>
  HttpResponse.json({ error: { code, message: '', details } }, { status });

describe('a lost password', () => {
  it('asks for the link, and does not say whether the account exists', async () => {
    options(true);
    const asked: unknown[] = [];
    server.use(
      http.post('*/api/v1/auth/password/forgot', async ({ request }) => {
        asked.push(await request.json());
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<ForgotPasswordPage />);
    await user.type(await screen.findByLabelText('E-mail'), 'ana@example.com');
    await user.click(screen.getByRole('button', { name: 'Enviar o link' }));
    expect(await screen.findByRole('status')).toHaveTextContent('Se ana@example.com tem uma conta');
    expect(asked).toEqual([{ email: 'ana@example.com' }]);
  });

  it('sends the person to the administrator when the server has no email', async () => {
    options(false);
    renderWithProviders(<ForgotPasswordPage />);
    expect(await screen.findByText(/Peça uma nova senha a quem administra/)).toBeInTheDocument();
    expect(screen.queryByLabelText('E-mail')).not.toBeInTheDocument();
  });

  it('uses the secret once and takes it out of the address', async () => {
    options(true);
    const sent: unknown[] = [];
    server.use(
      http.post('*/api/v1/auth/password/reset', async ({ request }) => {
        sent.push(await request.json());
        return refusal(422, 'auth.reset_invalid');
      }),
    );
    window.location.hash = '#token=secret';
    const user = userEvent.setup();
    renderWithProviders(<ResetPasswordPage />);
    await waitFor(() => expect(window.location.hash).toBe(''));
    await user.type(screen.getByLabelText('Nova senha'), 'another horse');
    await user.type(screen.getByLabelText('Repita a nova senha'), 'another horse');
    await user.click(screen.getByRole('button', { name: 'Salvar a nova senha' }));
    expect(await screen.findByText('Este link não vale mais')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Pedir outro link' })).toHaveAttribute(
      'href',
      '/forgot-password',
    );
    expect(sent).toEqual([{ token: 'secret', password: 'another horse' }]);
  });
});

describe('signing in', () => {
  it.each([
    [refusal(401, 'auth.unauthenticated'), 'E-mail ou senha incorretos.'],
    [refusal(429, 'auth.too_many_attempts', { retryAfterSeconds: 290 }), /Tente de novo em 5 min/],
  ])('says what went wrong', async (answer, message) => {
    options(true);
    server.use(http.post('*/api/v1/auth/login', () => answer));
    const user = userEvent.setup();
    renderWithProviders(<LoginPage />);
    // A short one is for the server to refuse: the rule may have been another when it was made.
    await user.type(screen.getByLabelText('E-mail'), 'ana@example.com');
    await user.type(screen.getByLabelText('Senha'), 'short');
    await user.click(screen.getByRole('button', { name: 'Entrar' }));
    expect(await screen.findByText(message)).toBeInTheDocument();
  });

  it('explains a session that the server ended', async () => {
    options(true);
    useSessionStore.setState({ ended: true });
    renderWithProviders(<LoginPage />);
    expect(await screen.findByRole('status')).toHaveTextContent('Sua sessão expirou');
    expect(screen.getByRole('link', { name: 'Esqueci a senha' })).toBeInTheDocument();
  });
});
