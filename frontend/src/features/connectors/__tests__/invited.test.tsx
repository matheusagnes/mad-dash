import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { InvitedPage } from '../InvitedPage';
import { goTo } from '../login';
import { WithLinkOrMember } from '../WithLinkOrMember';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
afterEach(() => {
  sessionStorage.clear();
  window.history.replaceState(null, '', '/');
});

const base = '*/api/public/v1/connect/t1';
const service = {
  name: 'meta_ads',
  title: 'Meta Ads',
  category: 'ads',
  docs: '',
  app: 'facebook',
  ready: true,
  fields: [],
  options: [],
  writesToo: false,
};
const invited = (connected: object[] = []) => ({
  organization: 'Agência Sol',
  name: 'Padaria',
  services: [service],
  connected,
  returnUrl: 'https://crm.example/7',
});

function show(at: string) {
  const router = createMemoryRouter(
    [
      { path: '/connect-account/:token', element: <InvitedPage /> },
      {
        path: '/connectors/callback',
        element: <WithLinkOrMember />,
        children: [{ index: true, element: <p>a member</p> }],
      },
    ],
    { initialEntries: [at] },
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

/** Leaves for the service, as the page does, without leaving the test. */
function leave(link?: string) {
  const { location } = window;
  vi.stubGlobal('location', { ...location, search: '?state=s1&code=c1', assign: () => {} });
  goTo('https://service.example/login?state=s1', { link });
}
afterEach(() => vi.unstubAllGlobals());

it('comes back from the service to the link, and chooses the accounts', async () => {
  const sent: unknown[] = [];
  server.use(
    http.get(base, () => HttpResponse.json({ data: invited() })),
    http.post(`${base}/logins/finish`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: { ulid: 'C1', connector: 'meta_ads', identity: 'Rui' } });
    }),
    http.get(`${base}/connections/C1/accounts`, () =>
      HttpResponse.json({
        data: [{ id: '9', name: 'Padaria Ads', currency: 'BRL', timezone: '' }],
      }),
    ),
    http.post(`${base}/accounts`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({
        data: invited([{ connector: 'meta_ads', name: 'Padaria Ads' }]),
      });
    }),
  );
  leave('t1');
  const router = show('/connectors/callback');
  await userEvent.click(await screen.findByRole('checkbox', { name: /Padaria Ads/ }));
  expect(router.state.location).toMatchObject({ pathname: '/connect-account/t1', state: null });
  await userEvent.click(screen.getByRole('button', { name: 'Continuar' }));
  expect(await screen.findByRole('link', { name: 'Voltar' })).toHaveAttribute(
    'href',
    'https://crm.example/7',
  );
  expect(sent).toEqual([
    { state: 's1', code: 'c1' },
    { connection: 'C1', accounts: [{ reference: '9', options: {} }] },
  ]);
});

it('says who will read the accounts before anything is connected', async () => {
  server.use(http.get(base, () => HttpResponse.json({ data: invited() })));
  show('/connect-account/t1');
  expect(await screen.findByText(/Agência Sol vai ler os dados/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Entrar em Meta Ads' })).toBeEnabled();
});

it('says that a link is over', async () => {
  server.use(
    http.get(base, () =>
      HttpResponse.json({ error: { code: 'connector.link_over', message: 'x' } }, { status: 404 }),
    ),
  );
  show('/connect-account/t1');
  expect(await screen.findByRole('heading')).toHaveTextContent('Este link não funciona mais');
});

it('leaves members where they were, also after a link in the same tab', async () => {
  leave('t1');
  leave();
  const router = show('/connectors/callback');
  expect(await screen.findByText('a member')).toBeInTheDocument();
  await waitFor(() => expect(router.state.location.pathname).toBe('/connectors/callback'));
});
