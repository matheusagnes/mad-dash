import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { queryClient } from '@/app/query-client';
import { CustomerDatabasesSection } from '@/features/datasources/components/CustomerDatabasesSection';
import type { CustomerDatabases } from '@/features/datasources/types';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { PublicLinkSection } from '@/features/dashboards/components/PublicLinkSection';
import { api, setTokenGetter } from '@/lib/http';
import { setupTestServer } from '@/test/msw';
import '../open-customer';
import { ReaderChoice } from '../ReaderChoice';
import { useSeenAs } from '../seen-as';

const named = (ulid: string, name: string) => ({ ulid, name });
const databases: CustomerDatabases = {
  perCustomer: true,
  databases: [
    {
      customer: named('kilo', 'Kilo'),
      dataSource: named('db-kilo', 'Kilo shop'),
      choices: [named('db-kilo', 'Kilo shop'), named('db-kilo-2', 'Kilo old')],
    },
    { customer: named('zulu', 'Zulu'), dataSource: null, choices: [named('db-zulu', 'Zulu shop')] },
    { customer: named('echo', 'Echo'), dataSource: null, choices: [] },
  ],
};

const server = setupTestServer(
  http.get('*/api/v1/datasources/base/databases', () => HttpResponse.json({ data: databases })),
  http.get('*/api/v1/customers', () =>
    HttpResponse.json({
      data: [
        { ...named('kilo', 'Kilo'), archivedAt: null },
        { ...named('zulu', 'Zulu'), archivedAt: null },
        { ...named('gone', 'Gone'), archivedAt: '2026-12-01T00:00:00Z' },
      ],
    }),
  ),
  http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({ data: { user: null, organizations: [] } }),
  ),
);

beforeEach(async () => {
  await i18n.changeLanguage('en');
  setTokenGetter(() => 'token');
});
afterEach(() => {
  setTokenGetter(() => null);
  queryClient.clear();
});

describe('one database for each customer', () => {
  it('says who has none, and sends only the ones that were chosen', async () => {
    const sent: unknown[] = [];
    server.use(
      http.put('*/api/v1/datasources/base/databases', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({ data: databases });
      }),
    );
    renderWithProviders(<CustomerDatabasesSection ulid="base" />);
    expect(await screen.findByText(/^2 customers without a database/)).toBeVisible();
    expect(screen.getByText(/Create a connection of this customer/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
    await userEvent.selectOptions(screen.getByLabelText('Database of Zulu'), 'Zulu shop');
    expect(screen.getByText(/^1 customer without a database/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(sent).toEqual([
        {
          perCustomer: true,
          databases: [
            { customerUlid: 'kilo', dataSourceUlid: 'db-kilo' },
            { customerUlid: 'zulu', dataSourceUlid: 'db-zulu' },
          ],
        },
      ]),
    );
  });

  it('shows who would read everything before it goes back to one database', async () => {
    const sent: { confirmShared?: boolean }[] = [];
    server.use(
      http.put('*/api/v1/datasources/base/databases', async ({ request }) => {
        const body = (await request.json()) as { confirmShared?: boolean };
        sent.push(body);
        return body.confirmShared
          ? HttpResponse.json({ data: { ...databases, perCustomer: false } })
          : HttpResponse.json(
              {
                error: {
                  code: 'validation.failed',
                  message: 'x',
                  details: {
                    reason: 'shared_rows',
                    opens: [{ dataSource: named('base', 'Base'), customer: named('kilo', 'Kilo') }],
                  },
                },
              },
              { status: 422 },
            );
      }),
    );
    renderWithProviders(<CustomerDatabasesSection ulid="base" />);
    await userEvent.click(await screen.findByRole('switch'));
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText('Kilo')).toBeVisible();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Open anyway' }));
    await waitFor(() => expect(sent.map((one) => one.confirmShared)).toEqual([undefined, true]));
  });

  it('asks for the numbers of the chosen customer while the dashboard is open', async () => {
    const asked: (string | null)[] = [];
    server.use(
      http.get('*/api/v1/any', ({ request }) => {
        asked.push(request.headers.get('X-Customer'));
        return HttpResponse.json({ data: [] });
      }),
    );
    function Page() {
      const [ulid, see] = useSeenAs();
      return <ReaderChoice id="as" bare label="See as" none="Base" value={ulid} onChange={see} />;
    }
    const page = renderWithProviders(<Page />);
    await screen.findByRole('option', { name: 'Zulu' });
    expect(screen.queryByRole('option', { name: 'Gone' })).toBeNull();
    await api.get('/api/v1/any');
    await userEvent.selectOptions(screen.getByLabelText('See as'), 'Zulu');
    await api.get('/api/v1/any');
    page.unmount();
    await api.get('/api/v1/any');
    expect(asked).toEqual([null, 'zulu', null]);
  });

  it('makes and ends the link of one customer without touching the others', async () => {
    const link = (customer: string, name: string) => ({
      widget: null,
      customer: named(customer, name),
      hasPassword: false,
      lastDay: null,
      over: false,
      visits: 0,
      lastVisitedAt: null,
      token: customer,
      url: `https://studio.example/public/${customer}`,
      enabled: true,
      ai: false,
      createdAt: null,
      revokedAt: null,
    });
    const sent: unknown[] = [];
    let ended = '';
    server.use(
      http.get('*/api/v1/dashboards/dash/public-links', () =>
        HttpResponse.json({ data: [link('kilo', 'Kilo')] }),
      ),
      http.post('*/api/v1/dashboards/dash/public-link', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({ data: link('zulu', 'Zulu') }, { status: 201 });
      }),
      http.delete('*/api/v1/dashboards/dash/public-link', ({ request }) => {
        ended = new URL(request.url).search;
        return new HttpResponse(null, { status: 204 });
      }),
      http.get('*/api/v1/dashboards/dash/versions/*', () =>
        HttpResponse.json({ data: { layout: [], widgets: [] } }),
      ),
    );
    function Page() {
      const [version] = useState(1);
      return <PublicLinkSection dashboardUlid="dash" version={version} perCustomer />;
    }
    renderWithProviders(<Page />);
    const choice = await screen.findByLabelText('For which customer');
    expect(screen.queryByDisplayValue(/studio\.example/)).toBeNull();
    await screen.findByRole('option', { name: 'Zulu' });
    await userEvent.selectOptions(choice, 'Zulu');
    await userEvent.click(screen.getByRole('button', { name: /create/i }));
    expect(await screen.findByDisplayValue('https://studio.example/public/zulu')).toBeVisible();
    expect(sent).toEqual([{ customerUlid: 'zulu', ai: false, downloads: true, goals: false }]);
    await userEvent.selectOptions(choice, 'Kilo');
    expect(screen.getByDisplayValue('https://studio.example/public/kilo')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: /revoke|end/i }));
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: /revoke|end/i }));
    await waitFor(() => expect(ended).toBe('?customerUlid=kilo'));
    await userEvent.selectOptions(choice, 'Zulu');
    expect(await screen.findByDisplayValue('https://studio.example/public/zulu')).toBeVisible();
  });
});
