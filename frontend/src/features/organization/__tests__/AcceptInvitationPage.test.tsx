/**
 * /invitations/:token — one suite per state the page can land in. The session
 * store is real (it is what decides between the one-click and the sign-up
 * path), so each test sets it explicitly and resets it afterwards.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterEach, beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { useSessionStore } from '@/features/auth/session-store';
import { setupTestServer } from '@/test/msw';
import { AcceptInvitationPage } from '../pages/AcceptInvitationPage';
import { INVITE_TOKEN, makePreview, renderWithProviders } from './test-utils';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

afterEach(() => {
  useSessionStore.setState({ user: null, token: null, phase: 'unauthed' });
});

function renderPage() {
  return renderWithProviders(<AcceptInvitationPage />, {
    route: `/invitations/${INVITE_TOKEN}`,
    path: '/invitations/:token',
  });
}

describe('AcceptInvitationPage', () => {
  it('offers the sign-up form to a visitor with no account', async () => {
    server.use(
      http.get(`*/api/v1/invitations/${INVITE_TOKEN}`, () =>
        HttpResponse.json({ data: makePreview() }),
      ),
    );

    renderPage();

    expect(await screen.findByText('Entrar em Acme BI')).toBeInTheDocument();
    expect(
      screen.getByText('Crie sua conta para ana@example.com e entre como editor.'),
    ).toBeInTheDocument();

    // The address is fixed: the token only vouches for that mailbox.
    expect(screen.getByLabelText('E-mail')).toBeDisabled();
    expect(screen.getByLabelText('E-mail')).toHaveValue('ana@example.com');
  });

  it('creates the account and stores the returned session', async () => {
    server.use(
      http.get(`*/api/v1/invitations/${INVITE_TOKEN}`, () =>
        HttpResponse.json({ data: makePreview() }),
      ),
      http.post(`*/api/v1/invitations/${INVITE_TOKEN}/accept`, () =>
        HttpResponse.json(
          {
            data: {
              token: 'fresh-session-token',
              tokenType: 'Bearer',
              user: { ulid: '01jd0000000000000000usr01', name: 'Ana', email: 'ana@example.com' },
              organization: { ulid: '01jd0000000000000000org01', name: 'Acme BI', slug: 'acme-bi' },
              role: 'editor',
            },
          },
          { status: 201 },
        ),
      ),
    );

    renderPage();
    const user = userEvent.setup();

    await user.type(await screen.findByLabelText('Nome'), 'Ana');
    await user.type(screen.getByLabelText('Senha'), 'secret-password');
    await user.click(screen.getByRole('button', { name: 'Criar conta e entrar' }));

    await waitFor(() => {
      expect(useSessionStore.getState().token).toBe('fresh-session-token');
    });
    expect(useSessionStore.getState().user?.email).toBe('ana@example.com');
    expect(useSessionStore.getState().phase).toBe('authed');
  });

  it('offers one-click join when the signed-in address matches', async () => {
    useSessionStore.setState({
      user: { ulid: '01jd0000000000000000usr01', name: 'Ana', email: 'ANA@example.com' },
      token: 'existing-token',
      phase: 'authed',
    });

    server.use(
      http.get(`*/api/v1/invitations/${INVITE_TOKEN}`, () =>
        HttpResponse.json({ data: makePreview() }),
      ),
    );

    renderPage();

    // Case-insensitive: mailboxes are not case sensitive in practice.
    expect(
      await screen.findByRole('button', { name: 'Entrar na organização' }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText('Senha')).not.toBeInTheDocument();
  });

  it('refuses locally when signed in as a different address', async () => {
    useSessionStore.setState({
      user: { ulid: '01jd0000000000000000usr02', name: 'Bruno', email: 'bruno@example.com' },
      token: 'existing-token',
      phase: 'authed',
    });

    server.use(
      http.get(`*/api/v1/invitations/${INVITE_TOKEN}`, () =>
        HttpResponse.json({ data: makePreview() }),
      ),
    );

    renderPage();

    expect(
      await screen.findByText(
        'Este convite foi enviado para ana@example.com, mas você está conectado como bruno@example.com.',
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Trocar de conta' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Entrar na organização' })).not.toBeInTheDocument();
  });

  it('points an existing account at the login page instead of a sign-up form', async () => {
    server.use(
      http.get(`*/api/v1/invitations/${INVITE_TOKEN}`, () =>
        HttpResponse.json({ data: makePreview({ hasAccount: true }) }),
      ),
    );

    renderPage();

    expect(
      await screen.findByText('ana@example.com já tem uma conta. Entre para aceitar o convite.'),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText('Senha')).not.toBeInTheDocument();
  });

  it('shows one dead end for an expired link', async () => {
    server.use(
      http.get(`*/api/v1/invitations/${INVITE_TOKEN}`, () =>
        HttpResponse.json({ data: makePreview({ expired: true }) }),
      ),
    );

    renderPage();

    expect(await screen.findByText('Convite indisponível')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Voltar para o login' })).toBeInTheDocument();
  });

  it('shows the same dead end for a revoked or unknown token', async () => {
    server.use(
      http.get(`*/api/v1/invitations/${INVITE_TOKEN}`, () =>
        HttpResponse.json(
          { error: { code: 'invitation.invalid', message: 'no' } },
          { status: 404 },
        ),
      ),
    );

    renderPage();

    expect(await screen.findByText('Convite indisponível')).toBeInTheDocument();
  });
});
