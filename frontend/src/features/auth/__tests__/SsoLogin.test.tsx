/**
 * The two SSO surfaces in the studio: the conditional button on the login
 * page, and the callback page that turns `#token=…` into a session.
 */
import { screen, waitFor } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { Route, Routes, useLocation } from 'react-router';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { LoginPage } from '../LoginPage';
import { keepDestination } from '../destination';
import { useSessionStore } from '../session-store';
import { SsoCallbackPage } from '../SsoCallbackPage';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

// One test swaps window.location for a stub to observe the navigation; the
// real object has to come back before the callback suite, which relies on
// history.replaceState actually mutating it.
const realLocation = window.location;

afterEach(() => {
  Object.defineProperty(window, 'location', { configurable: true, value: realLocation });
  useSessionStore.setState({ user: null, token: null, phase: 'unauthed' });
  window.location.hash = '';
});

describe('LoginPage SSO button', () => {
  it('is hidden when the instance has no identity provider', async () => {
    server.use(
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json({ data: { enabled: false, label: 'SSO' } }),
      ),
    );

    renderWithProviders(<LoginPage />);

    // The password form is up…
    expect(await screen.findByLabelText('Senha')).toBeInTheDocument();
    // …and nothing offers a federated route.
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: /Entrar com/ })).not.toBeInTheDocument();
    });
  });

  it('renders the provider label and navigates to the redirect endpoint', async () => {
    server.use(
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json({ data: { enabled: true, label: 'Acme ID' } }),
      ),
    );

    renderWithProviders(<LoginPage />);

    const button = await screen.findByRole('button', { name: 'Entrar com Acme ID' });

    // A real navigation — the identity provider takes the tab over, so this
    // can never be a fetch.
    const assign = vi.fn();
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        ...window.location,
        set href(value: string) {
          assign(value);
        },
      },
    });

    button.click();

    expect(assign).toHaveBeenCalledWith('/api/v1/auth/oidc/redirect');
  });

  it('stays hidden when the config endpoint fails', async () => {
    server.use(
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json({ error: { code: 'internal.error', message: 'boom' } }, { status: 500 }),
      ),
    );

    renderWithProviders(<LoginPage />);

    expect(await screen.findByLabelText('Senha')).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: /Entrar com/ })).not.toBeInTheDocument();
    });
  });
});

describe('SsoCallbackPage', () => {
  it('adopts the token from the fragment and resolves the profile', async () => {
    server.use(
      http.get('*/api/v1/auth/me', ({ request }) => {
        expect(request.headers.get('Authorization')).toBe('Bearer sso-issued-token');
        return HttpResponse.json({
          data: {
            user: { ulid: '01jd0000000000000000usr01', name: 'Ana', email: 'ana@example.com' },
            organizations: [],
          },
        });
      }),
    );

    window.location.hash = '#token=sso-issued-token';

    renderWithProviders(<SsoCallbackPage />, { route: '/sso/callback' });

    await waitFor(() => {
      expect(useSessionStore.getState().phase).toBe('authed');
    });
    expect(useSessionStore.getState().token).toBe('sso-issued-token');
    expect(useSessionStore.getState().user?.email).toBe('ana@example.com');

    // The credential is scrubbed from the address bar and the history entry.
    expect(window.location.hash).toBe('');
  });

  it('goes on to where the person was going, once', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () =>
        HttpResponse.json({
          data: { user: { ulid: 'u', name: 'Ana', email: 'ana@example.com' }, organizations: [] },
        }),
      ),
    );
    const Here = () => {
      const { pathname, search } = useLocation();
      return <p>{pathname + search}</p>;
    };
    keepDestination('/conectar?client_id=abc');
    for (const place of ['/conectar?client_id=abc', '/dashboards']) {
      window.location.hash = '#token=sso-issued-token';
      const { unmount } = renderWithProviders(
        <Routes>
          <Route path="/sso/callback" element={<SsoCallbackPage />} />
          <Route path="*" element={<Here />} />
        </Routes>,
        { route: '/sso/callback' },
      );
      expect(await screen.findByText(place)).toBeInTheDocument();
      unmount();
    }
  });

  it('shows the localized failure and a way back when the IdP refused', async () => {
    window.location.hash = '#error=sso.failed';

    renderWithProviders(<SsoCallbackPage />, { route: '/sso/callback' });

    expect(await screen.findByText('Falha no login')).toBeInTheDocument();
    expect(
      screen.getByText('Não foi possível concluir o login único. Tente novamente.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Voltar para o login' })).toBeInTheDocument();
    expect(useSessionStore.getState().phase).toBe('unauthed');
  });

  it('treats an empty fragment as a failed handshake', async () => {
    renderWithProviders(<SsoCallbackPage />, { route: '/sso/callback' });

    expect(await screen.findByText('Falha no login')).toBeInTheDocument();
    expect(useSessionStore.getState().token).toBeNull();
  });

  it('drops the session when the handed-over token is rejected', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () =>
        HttpResponse.json(
          { error: { code: 'auth.unauthenticated', message: 'nope' } },
          { status: 401 },
        ),
      ),
    );

    window.location.hash = '#token=stale-token';

    renderWithProviders(<SsoCallbackPage />, { route: '/sso/callback' });

    expect(await screen.findByText('Falha no login')).toBeInTheDocument();
    expect(useSessionStore.getState().token).toBeNull();
    expect(useSessionStore.getState().phase).toBe('unauthed');
  });
});
