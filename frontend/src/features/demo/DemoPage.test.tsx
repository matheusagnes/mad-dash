import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import { useSessionStore } from '@/features/auth/session-store';
import { renderWithProviders } from '@/features/onboarding/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { DemoPage } from './DemoPage';
import { DemoBanner } from './DemoBanner';

const demo = { expiresAt: '2099-09-09T10:00:00Z', dashboardUlid: 'sample-dashboard' };
const user = { ulid: 'visitor', name: 'Visitante', email: 'visitor@demo.invalid', demo };
const requests = vi.fn();
const server = setupTestServer(
  http.get('*/api/v1/demo/config', () =>
    HttpResponse.json({ data: { enabled: true, runtimeSupported: true, minutes: 30 } }),
  ),
  http.post('*/api/v1/demo/sessions', async ({ request }) => {
    requests(await request.json());
    return HttpResponse.json({ data: { token: 'demo-token', user, demo } }, { status: 201 });
  }),
);

beforeEach(async () => {
  useUiStore.getState().setLocale('pt-BR');
  await i18n.changeLanguage('pt-BR');
  useSessionStore.getState().clearSession();
  sessionStorage.clear();
  requests.mockClear();
});

it('lets a visitor choose English before creating the example in that language', async () => {
  renderWithProviders(<DemoPage />, { route: '/demo' });
  await userEvent.setup().click(screen.getByRole('button', { name: 'English' }));
  expect(
    await screen.findByRole('heading', { name: 'Understand your business through data' }),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'English' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  expect(requests).not.toHaveBeenCalled();
  await userEvent
    .setup()
    .click(await screen.findByRole('button', { name: 'Try sample data' }));
  await waitFor(() => expect(requests).toHaveBeenCalledWith({ locale: 'en' }));
});

it('explains the temporary example before creating a session, then opens the real dashboard', async () => {
  renderWithProviders(<DemoPage />, { route: '/demo' });
  expect(await screen.findByText(/A sessão dura 30 minutos/)).toBeInTheDocument();
  expect(requests).not.toHaveBeenCalled();
  await userEvent
    .setup()
    .click(await screen.findByRole('button', { name: 'Experimentar com dados de exemplo' }));
  await waitFor(() =>
    expect(screen.getByTestId('path')).toHaveTextContent('/dashboards/sample-dashboard'),
  );
  expect(requests).toHaveBeenCalledWith({ locale: 'pt-BR' });
  expect(useSessionStore.getState().user?.demo).toEqual(demo);
  expect(sessionStorage.getItem('md.demo.entry')).toBe('1');
});

it('does not offer a broken start action when the server has no supported demo runtime', async () => {
  server.use(
    http.get('*/api/v1/demo/config', () =>
      HttpResponse.json({ data: { enabled: true, runtimeSupported: false, minutes: 30 } }),
    ),
  );
  renderWithProviders(<DemoPage />);
  expect(await screen.findByText(/não está habilitada nesta instalação/)).toBeInTheDocument();
  expect(
    screen.queryByRole('button', { name: 'Experimentar com dados de exemplo' }),
  ).not.toBeInTheDocument();
  expect(requests).not.toHaveBeenCalled();
});

it('explains capacity failures and lets the visitor retry', async () => {
  server.use(
    http.post('*/api/v1/demo/sessions', () =>
      HttpResponse.json(
        { error: { code: 'rate_limit.exceeded', message: 'At capacity' } },
        { status: 429 },
      ),
    ),
  );
  renderWithProviders(<DemoPage />);
  await userEvent
    .setup()
    .click(await screen.findByRole('button', { name: 'Experimentar com dados de exemplo' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('A demonstração está ocupada');
  expect(screen.getByRole('button', { name: 'Experimentar com dados de exemplo' })).toBeEnabled();
  expect(useSessionStore.getState().phase).toBe('unauthed');
});

it('preserves an active session and offers its dashboard without provisioning another one', async () => {
  useSessionStore.getState().setSession(user, 'existing');
  renderWithProviders(<DemoPage />);
  expect(await screen.findByRole('link', { name: 'Voltar ao meu painel' })).toHaveAttribute(
    'href',
    '/dashboards/sample-dashboard',
  );
  expect(requests).not.toHaveBeenCalled();
});

it('requires the in-product discard action to restart and keeps the current session when cancelled', async () => {
  useSessionStore.getState().setSession(user, 'existing');
  renderWithProviders(<DemoBanner />);
  const visitor = userEvent.setup();
  await visitor.click(screen.getByRole('button', { name: 'Recomeçar' }));
  expect(screen.getByRole('alertdialog')).toHaveTextContent(
    'As alterações desta sessão serão descartadas',
  );
  await visitor.click(screen.getByRole('button', { name: 'Continuar nesta sessão' }));
  expect(useSessionStore.getState().token).toBe('existing');
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
});

it('ends an expired session without waiting for another API request', async () => {
  useSessionStore
    .getState()
    .setSession({ ...user, demo: { ...demo, expiresAt: '2000-01-01T00:00:00Z' } }, 'expired');
  renderWithProviders(<DemoBanner />);
  await waitFor(() => expect(useSessionStore.getState().phase).toBe('unauthed'));
  expect(useSessionStore.getState().token).toBeNull();
  expect(sessionStorage.getItem('md.demo.entry')).toBe('1');
});
