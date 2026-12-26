import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactNode } from 'react';
import { MemoryRouter, Route, Routes } from 'react-router';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { queryClient } from '@/app/query-client';
import type { OrganizationRole } from '@/features/organizations/types';
import { api, setTokenGetter } from '@/lib/http';
import { setupTestServer } from '@/test/msw';
import type { CustomerDetail } from '../api';
import { CustomerField } from '../CustomerField';
import { CustomerPage } from '../CustomerPage';
import { CustomersPage } from '../CustomersPage';
import { CustomerSwitcher } from '../CustomerSwitcher';
import { chooseCustomer, isOpenToCustomers } from '../open-customer';

const kilo: CustomerDetail = {
  ulid: 'kilo',
  name: 'Kilo',
  code: null,
  archivedAt: null,
  brand: { name: 'Kilo' },
  counts: { dashboards: 2, collections: 1, dataSources: 1 },
  team: [{ ulid: 'u-ana', name: 'Ana', email: 'ana@example.test' }],
  people: [{ ulid: 'u-kim', name: 'Kim', email: 'kim@example.test' }],
  waiting: 0,
  createdAt: null,
  own: { accent: '', logo: '', logoDark: '' },
  downloads: false,
  collections: [{ ulid: 'c-1', name: 'Kilo reports' }],
  dataSources: [],
  paused: [],
};
const zulu = { ...kilo, ulid: 'zulu', name: 'Zulu', archivedAt: '2026-12-01T00:00:00Z' };

const server = setupTestServer(
  http.get('*/api/v1/customers', () => HttpResponse.json({ data: [kilo, zulu] })),
  http.get('*/api/v1/organizations/invitations', () => HttpResponse.json({ data: [] })),
);

const me = (role: OrganizationRole, more: object = {}) =>
  http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        user: { ulid: 'u-me', name: 'Me', email: 'me@example.test' },
        organizations: [
          { ulid: 'org', name: 'Agency', slug: 'agency', role, current: true, ...more },
        ],
      },
    }),
  );

const show = (customer: CustomerDetail) =>
  http.get('*/api/v1/customers/:ulid', () => HttpResponse.json({ data: customer }));

function open(at: string, more?: ReactNode) {
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[at]}>
        {more}
        <Routes>
          <Route path="/customers" element={<CustomersPage />} />
          <Route path="/customers/:ulid" element={<CustomerPage />} />
          <Route path="*" element={<p>somewhere</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
});
afterEach(() => {
  queryClient.clear();
  sessionStorage.clear();
});

describe('the list', () => {
  it('leaves the archived ones for who asks, and finds by name', async () => {
    server.use(me('admin'));
    open('/customers');
    expect(await screen.findByRole('link', { name: /Kilo/ })).toHaveAttribute(
      'href',
      '/customers/kilo',
    );
    expect(screen.queryByText('Zulu')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('switch', { name: 'Show archived' }));
    await userEvent.type(screen.getByRole('searchbox'), 'zu');
    expect(screen.getByText('Zulu')).toBeInTheDocument();
    expect(screen.queryByText('Kilo')).not.toBeInTheDocument();
  });

  it('is for reading when the person is not an administrator', async () => {
    server.use(me('editor'));
    open('/customers');
    await screen.findByText('Kilo');
    expect(screen.queryByRole('button', { name: 'New customer' })).not.toBeInTheDocument();
  });

  it('says that the name of a new one is taken', async () => {
    server.use(
      me('admin'),
      http.post('*/api/v1/customers', () =>
        HttpResponse.json(
          { error: { code: 'validation.failed', message: 'x', details: { name: ['unique'] } } },
          { status: 422 },
        ),
      ),
    );
    open('/customers');
    await userEvent.click(await screen.findByRole('button', { name: 'New customer' }));
    await userEvent.type(screen.getByLabelText('Name'), 'Kilo{Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent('already has this name');
  });
});

describe('the page of one', () => {
  it('gives who works for it no way to change it', async () => {
    server.use(me('editor'), show({ ...kilo, paused: [{ kind: 'alert', ulid: 'a', name: 'A' }] }));
    open('/customers/kilo');
    expect(await screen.findByRole('link', { name: 'Kilo reports' })).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'New collection' })).toBeInTheDocument();
    for (const name of ['Archive', 'Choose the team', 'Invite', 'Remove Kim', 'Save']) {
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
    }
    expect(screen.queryByText('Deliveries that stopped when it was archived')).toBeNull();
  });

  it('archives only after the question', async () => {
    let archived = 0;
    server.use(
      me('admin'),
      show(kilo),
      http.post('*/api/v1/customers/kilo/archive', () => {
        archived++;
        return HttpResponse.json({ data: { ...kilo, archivedAt: '2026-12-26T00:00:00Z' } });
      }),
    );
    open('/customers/kilo');
    await userEvent.click(await screen.findByRole('button', { name: 'Archive' }));
    expect(archived).toBe(0);
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Archive' }),
    );
    await waitFor(() => expect(archived).toBe(1));
  });

  it('turns on only the deliveries that somebody chose', async () => {
    let chosen: unknown;
    server.use(
      me('admin'),
      show({
        ...kilo,
        paused: [
          { kind: 'subscription', ulid: 's-1', name: 'Monday' },
          { kind: 'alert', ulid: 'a-1', name: 'Low stock' },
        ],
      }),
      http.post('*/api/v1/customers/kilo/resume', async ({ request }) => {
        chosen = await request.json();
        return HttpResponse.json({ data: kilo });
      }),
    );
    open('/customers/kilo');
    const monday = await screen.findByRole('checkbox', { name: /Monday/ });
    expect(monday).not.toBeChecked();
    await userEvent.click(monday);
    await userEvent.click(screen.getByRole('button', { name: 'Turn the chosen ones on' }));
    await waitFor(() => expect(chosen).toEqual({ chosen: ['s-1'] }));
  });

  it('offers only staff for the team', async () => {
    let team: unknown;
    server.use(
      me('admin'),
      show(kilo),
      http.get('*/api/v1/organizations/members', () =>
        HttpResponse.json({
          data: [
            { ulid: 'u-ana', name: 'Ana', email: 'ana@example.test', role: 'editor' },
            { ulid: 'u-bia', name: 'Bia', email: 'bia@example.test', role: 'viewer' },
            {
              ulid: 'u-kim',
              name: 'Kim',
              email: 'kim@example.test',
              role: 'viewer',
              external: true,
            },
          ],
        }),
      ),
      http.put('*/api/v1/customers/kilo/team', async ({ request }) => {
        team = await request.json();
        return HttpResponse.json({ data: kilo });
      }),
    );
    open('/customers/kilo');
    await userEvent.click(await screen.findByRole('button', { name: 'Choose the team' }));
    await userEvent.click(await screen.findByRole('checkbox', { name: /Bia/ }));
    expect(screen.queryByRole('checkbox', { name: /Kim/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(team).toEqual({ userIds: ['u-ana', 'u-bia'] }));
  });

  it('says why somebody of the organization cannot be invited', async () => {
    server.use(
      me('admin'),
      show(kilo),
      http.post('*/api/v1/customers/kilo/people', () =>
        HttpResponse.json(
          { error: { code: 'validation.failed', message: 'x', details: { email: ['staff'] } } },
          { status: 422 },
        ),
      ),
    );
    open('/customers/kilo');
    await userEvent.type(
      await screen.findByLabelText('Email of who to invite'),
      'ana@example.test',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Invite' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Put them on the team');
  });
});

describe('the customer on the screen', () => {
  const both = {
    external: true,
    customers: [
      { ulid: 'kilo', name: 'Kilo', brand: null },
      { ulid: 'zulu', name: 'Zulu', brand: null },
    ],
  };

  it('goes in every request, and is forgotten when it is not theirs anymore', async () => {
    setTokenGetter(() => 'token');
    const asked: (string | null)[] = [];
    server.use(
      me('viewer', both),
      http.get('*/api/v1/dashboards', ({ request }) => {
        asked.push(request.headers.get('X-Customer'));
        return HttpResponse.json({ data: [] });
      }),
    );
    open('/home', <CustomerSwitcher />);
    await userEvent.click(await screen.findByRole('button', { name: /Open: Kilo/ }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Zulu' }));
    expect(await screen.findByRole('button', { name: /Open: Zulu/ })).toBeInTheDocument();
    await api.get('/api/v1/dashboards');

    chooseCustomer('of-somebody-else');
    await api.get('/api/v1/dashboards');
    expect(asked).toEqual(['zulu', 'kilo']);
  });

  it('has only what the server opens to them', () => {
    for (const path of ['/home', '/dashboards', '/dashboards/abc', '/settings/account']) {
      expect(isOpenToCustomers(path)).toBe(true);
    }
    for (const path of [
      '/dashboards/abc/edit',
      '/customers',
      '/connections',
      '/settings/team',
      '/explore',
    ]) {
      expect(isOpenToCustomers(path)).toBe(false);
    }
  });
});

describe('whose a thing is', () => {
  const field = (props: Partial<Parameters<typeof CustomerField>[0]>) =>
    open('/x', <CustomerField value="" isNew onChange={() => {}} {...props} />);

  it('offers no archived customer, but keeps the one that it has', async () => {
    server.use(me('admin'));
    field({ isNew: false, now: { ulid: 'zulu', name: 'Zulu' }, value: 'zulu' });
    await screen.findByRole('option', { name: 'Kilo' });
    const options = screen.getAllByRole('option');
    expect(options.map((option) => option.textContent)).toEqual(['None', 'Zulu', 'Kilo']);
  });

  it('only tells it to who cannot change it', async () => {
    server.use(me('editor'));
    field({ isNew: false, now: { ulid: 'kilo', name: 'Kilo' }, value: 'kilo' });
    expect(await screen.findByText('Customer: Kilo')).toBeInTheDocument();
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
  });
});
