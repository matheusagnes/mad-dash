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
        availableGroups: [],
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

    await waitFor(() =>
      expect(sent).toEqual({
        restricted: true,
        userIds: ['u-ana', 'u-bruno'],
        groupIds: [],
        userPermissions: { 'u-ana': 'edit', 'u-bruno': 'edit' },
        groupPermissions: {},
        userQueries: { 'u-ana': 'sql', 'u-bruno': 'sql' },
        groupQueries: {},
      }),
    );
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

it('saves group grants and retains the selection when making a resource open', async () => {
  let sent: unknown;
  server.use(
    membership('admin'),
    membersHandler,
    http.get('*/api/v1/datasources/:ulid/access', () =>
      HttpResponse.json({
        data: {
          restricted: true,
          members: [MEMBERS[0]],
          groups: [{ ulid: 'finance', name: 'Financeiro' }],
          availableGroups: [
            { ulid: 'finance', name: 'Financeiro', description: null, members: MEMBERS },
          ],
        },
      }),
    ),
    http.put('*/api/v1/datasources/:ulid/access', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json({
        data: {
          restricted: false,
          members: [MEMBERS[0]],
          groups: [{ ulid: 'finance', name: 'Financeiro' }],
          availableGroups: [
            { ulid: 'finance', name: 'Financeiro', description: null, members: MEMBERS },
          ],
        },
      });
    }),
  );
  renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);
  expect(await screen.findByRole('checkbox', { name: /Financeiro/ })).toBeChecked();
  await userEvent.click(screen.getByRole('switch'));
  await userEvent.click(screen.getByRole('button', { name: 'Salvar acesso' }));
  await waitFor(() =>
    expect(sent).toEqual({
      restricted: false,
      userIds: ['u-ana'],
      groupIds: ['finance'],
      userPermissions: { 'u-ana': 'edit' },
      groupPermissions: { finance: 'edit' },
      userQueries: { 'u-ana': 'sql' },
      groupQueries: { finance: 'sql' },
    }),
  );
  await userEvent.click(screen.getByRole('switch'));
  expect(screen.getByRole('checkbox', { name: /Financeiro/ })).toBeChecked();
});

it('lets a delegated manager change levels without loading group administration', async () => {
  let sent: unknown;
  server.use(
    membership('editor'),
    membersHandler,
    http.get('*/api/v1/datasources/:ulid/access', () =>
      HttpResponse.json({
        data: {
          restricted: true,
          members: [{ ...MEMBERS[0], permission: 'view' }],
          groups: [{ ulid: 'finance', name: 'Financeiro', permission: 'manage' }],
          availableGroups: [
            { ulid: 'finance', name: 'Financeiro', description: null, members: MEMBERS },
          ],
        },
      }),
    ),
    http.get('*/api/v1/organizations/current/groups', () => {
      throw new Error('A resource manager cannot administer groups');
    }),
    http.put('*/api/v1/datasources/:ulid/access', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json({
        data: { restricted: true, members: [], groups: [], availableGroups: [] },
      });
    }),
  );
  renderSection(<AccessSection subject="datasources" ulid={DS_ULID} canManageAccess />);
  const user = userEvent.setup();
  expect(await screen.findByRole('combobox', { name: 'Permissão de Ana' })).toHaveValue('view');
  expect(screen.getByRole('combobox', { name: 'Permissão de Financeiro' })).toHaveValue('manage');
  expect(screen.queryByRole('link', { name: 'Administrar grupos' })).not.toBeInTheDocument();
  await user.selectOptions(screen.getByRole('combobox', { name: 'Permissão de Ana' }), 'edit');
  await user.click(screen.getByRole('button', { name: 'Salvar acesso' }));
  await waitFor(() =>
    expect(sent).toMatchObject({
      userPermissions: { 'u-ana': 'edit' },
      groupPermissions: { finance: 'manage' },
    }),
  );
});

it('asks before the people of a customer read every row of a shared connection', async () => {
  const sent: Record<string, unknown>[] = [];
  const state = {
    restricted: true,
    members: [],
    groups: [],
    availableGroups: [
      { ulid: 'kilo', name: 'Kilo · people', part: 'people', description: null, members: [] },
    ],
  };
  server.use(
    membership('admin'),
    http.get('*/api/v1/organizations/members', () =>
      HttpResponse.json({
        data: [...MEMBERS, { ...MEMBERS[0], ulid: 'u-kim', name: 'Kim', external: true }],
      }),
    ),
    http.get('*/api/v1/datasources/:ulid/access', () => HttpResponse.json({ data: state })),
    http.put('*/api/v1/datasources/:ulid/access', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      sent.push(body);
      if (body.confirmShared) return HttpResponse.json({ data: state });
      return HttpResponse.json(
        {
          error: {
            code: 'validation.failed',
            message: 'Every row would be open.',
            details: {
              reason: 'shared_rows',
              opens: [
                {
                  dataSource: { ulid: DS_ULID, name: 'Loja' },
                  customer: { ulid: 'kilo', name: 'Kilo' },
                  tables: ['orders'],
                },
              ],
            },
          },
        },
        { status: 422 },
      );
    }),
  );
  renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);
  await userEvent.click(await screen.findByRole('checkbox', { name: /Kilo · pessoas do cliente/ }));
  // Who is of a customer gets in through its group, and never alone.
  expect(screen.queryByText('Kim')).not.toBeInTheDocument();

  await userEvent.click(screen.getByRole('button', { name: 'Salvar acesso' }));
  expect(await screen.findByText('Loja: orders')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Voltar e não abrir' }));
  expect(sent).toHaveLength(1);
  expect(sent[0]).not.toHaveProperty('confirmShared');

  await userEvent.click(screen.getByRole('button', { name: 'Salvar acesso' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Abrir mesmo assim' }));
  await waitFor(() => expect(sent).toHaveLength(3));
  expect(sent[2]).toMatchObject({ groupIds: ['kilo'], confirmShared: true });
});

it('says what each one may ask a connection, and not a collection', async () => {
  let sent: unknown;
  const state = {
    restricted: true,
    members: [{ ...MEMBERS[0], permission: 'edit', queries: 'builder' }],
    groups: [{ ulid: 'finance', name: 'Financeiro', permission: 'view', queries: 'sql' }],
    availableGroups: [{ ulid: 'finance', name: 'Financeiro', description: null, members: MEMBERS }],
  };
  server.use(
    membership('admin'),
    membersHandler,
    http.get('*/api/v1/:subject/:ulid/access', () => HttpResponse.json({ data: state })),
    http.put('*/api/v1/datasources/:ulid/access', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json({ data: state });
    }),
  );
  const user = userEvent.setup();
  const { unmount } = renderSection(<AccessSection subject="datasources" ulid={DS_ULID} />);
  expect(await screen.findByRole('combobox', { name: 'Consultas de Ana' })).toHaveValue('builder');
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Consultas de Financeiro' }),
    'Não cria consultas',
  );
  await user.click(screen.getByRole('button', { name: 'Salvar acesso' }));
  await waitFor(() =>
    expect(sent).toMatchObject({
      userQueries: { 'u-ana': 'builder' },
      groupQueries: { finance: 'none' },
    }),
  );
  unmount();

  renderSection(<AccessSection subject="collections" ulid="other" />);
  await screen.findByRole('combobox', { name: 'Permissão de Ana' });
  expect(screen.queryByRole('combobox', { name: 'Consultas de Ana' })).not.toBeInTheDocument();
});
