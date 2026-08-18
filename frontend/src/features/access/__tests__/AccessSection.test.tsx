/**
 * The admin-only access panel: it must render for admin/owner ONLY, must not
 * even ask the server for anything below that, and must PUT the full grant
 * list (a replacement, never a delta).
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { AccessSection } from '../components/AccessSection';

// jsdom has no ResizeObserver; Radix (Switch thumb sizing) needs one.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const DS_ULID = '01j00000000000000000000001';

const MEMBERS = [
  { ulid: 'u-ana', name: 'Ana', email: 'ana@acme.com', role: 'viewer' },
  { ulid: 'u-bruno', name: 'Bruno', email: 'bruno@acme.com', role: 'editor' },
];

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

/** Answers /auth/me with the caller's role in the CURRENT organization. */
function membership(role: string) {
  return http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        user: { ulid: 'u-me', name: 'Eu', email: 'eu@acme.com' },
        organizations: [
          { ulid: 'org-1', name: 'Acme', slug: 'acme', role, current: true },
          { ulid: 'org-2', name: 'Other', slug: 'other', role: 'owner', current: false },
        ],
      },
    }),
  );
}

function accessState(restricted: boolean, members: typeof MEMBERS = []) {
  return http.get('*/api/v1/datasources/:ulid/access', () =>
    HttpResponse.json({
      data: {
        restricted,
        members: members.map(({ ulid, name, email }) => ({ ulid, name, email })),
      },
    }),
  );
}

const membersHandler = http.get('*/api/v1/organizations/members', () =>
  HttpResponse.json({ data: MEMBERS }),
);

function renderSection(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(<QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>);
}

describe('AccessSection', () => {
  it('renders for an admin', async () => {
    server.use(membership('admin'), accessState(false), membersHandler);

    renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);

    expect(await screen.findByText('Acesso')).toBeInTheDocument();
    expect(await screen.findByRole('switch')).toBeInTheDocument();
  });

  it('renders for an owner', async () => {
    server.use(membership('owner'), accessState(false), membersHandler);

    renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);

    expect(await screen.findByText('Acesso')).toBeInTheDocument();
  });

  it.each(['viewer', 'editor'])('renders nothing for a %s, and asks for nothing', async (role) => {
    // No access/members handlers on purpose: the MSW server is configured to
    // ERROR on an unhandled request, so a stray fetch fails this test.
    server.use(membership(role));

    renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);

    await waitFor(() => expect(screen.queryByText('Acesso')).not.toBeInTheDocument());
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
  });

  it('hides the member picker until access is restricted', async () => {
    server.use(membership('admin'), accessState(false), membersHandler);

    renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);

    const toggle = await screen.findByRole('switch');
    expect(screen.queryByRole('checkbox', { name: /Ana/ })).not.toBeInTheDocument();

    await userEvent.click(toggle);

    expect(await screen.findByRole('checkbox', { name: /Ana/ })).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: /Bruno/ })).toBeInTheDocument();
  });

  it('sends the complete grant list on save', async () => {
    let sent: Record<string, unknown> | null = null;

    server.use(
      membership('admin'),
      accessState(true, [MEMBERS[0]]),
      membersHandler,
      http.put('*/api/v1/datasources/:ulid/access', async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: { restricted: true, members: MEMBERS } });
      }),
    );

    renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);

    // Ana arrives already granted; adding Bruno must send BOTH.
    const ana = await screen.findByRole('checkbox', { name: /Ana/ });
    expect(ana).toBeChecked();

    await userEvent.click(screen.getByRole('checkbox', { name: /Bruno/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Salvar acesso' }));

    await waitFor(() => expect(sent).toEqual({ restricted: true, userIds: ['u-ana', 'u-bruno'] }));
  });

  it('keeps save disabled until something actually changed', async () => {
    server.use(membership('admin'), accessState(true, [MEMBERS[0]]), membersHandler);

    renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);

    const save = await screen.findByRole('button', { name: 'Salvar acesso' });
    expect(save).toBeDisabled();

    await userEvent.click(screen.getByRole('checkbox', { name: /Bruno/ }));
    expect(save).toBeEnabled();
  });
});
