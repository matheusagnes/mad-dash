import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { LoginPage } from '../LoginPage';
import { RegisterPage } from '../RegisterPage';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();
const closed = () =>
  HttpResponse.json({
    data: { enabled: false, label: 'SSO', saml: [], registrationEnabled: false },
  });
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('registration availability', () => {
  it('explains invitation-only access when opening the registration URL directly', async () => {
    server.use(http.get('*/api/v1/auth/sso-config', closed));
    renderWithProviders(<RegisterPage />);
    expect(await screen.findByText('Cadastro por convite')).toBeInTheDocument();
    expect(screen.queryByLabelText('Nome', { exact: true })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Entrar' })).toHaveAttribute('href', '/login');
  });

  it('removes the signup invitation from login while keeping password login', async () => {
    server.use(http.get('*/api/v1/auth/sso-config', closed));
    renderWithProviders(<LoginPage />);
    await waitFor(() =>
      expect(screen.queryByRole('link', { name: 'Criar conta' })).not.toBeInTheDocument(),
    );
    expect(screen.getByLabelText('Senha')).toBeInTheDocument();
  });

  it('allows retry after a config failure and shows the form when registration is enabled', async () => {
    server.use(
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json(
          { error: { code: 'internal.error', message: 'Unavailable' } },
          { status: 503 },
        ),
      ),
    );
    renderWithProviders(<RegisterPage />);
    expect(await screen.findByText('Não foi possível verificar o cadastro')).toBeInTheDocument();
    expect(screen.queryByLabelText('Nome', { exact: true })).not.toBeInTheDocument();
    server.use(
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json({
          data: { enabled: false, label: 'SSO', saml: [], registrationEnabled: true },
        }),
      ),
    );
    await userEvent.setup().click(screen.getByRole('button', { name: 'Tentar novamente' }));
    expect(await screen.findByLabelText('Nome', { exact: true })).toBeInTheDocument();
  });

  it('sends who brought the person, also after a look at another page', async () => {
    const sent: unknown[] = [];
    server.use(
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json({
          data: { enabled: false, label: 'SSO', saml: [], registrationEnabled: true },
        }),
      ),
      http.post('*/api/v1/auth/register', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json(
          { error: { code: 'http.unexpected', message: 'x' } },
          { status: 500 },
        );
      }),
    );
    window.history.replaceState(null, '', '/register?ref=abc');
    renderWithProviders(<RegisterPage />).unmount();
    window.history.replaceState(null, '', '/register');
    renderWithProviders(<RegisterPage />);
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText('Nome', { exact: true }), 'Rui');
    await user.type(screen.getByLabelText(/organização/i), 'Padaria');
    await user.type(screen.getByLabelText('E-mail'), 'rui@example.com');
    await user.type(screen.getByLabelText('Senha', { exact: true }), 'uma senha boa');
    await user.type(screen.getByLabelText(/^(Confirm|Repita)/), 'uma senha boa');
    await user.click(screen.getByRole('button', { name: /Criar/ }));
    await waitFor(() => expect(sent).toEqual([expect.objectContaining({ referral: 'abc' })]));
    sessionStorage.clear();
    window.history.replaceState(null, '', '/');
  });
});
