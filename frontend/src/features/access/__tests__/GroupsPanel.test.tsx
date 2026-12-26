import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { membership as makeMembership } from '@/test/membership';
import { setupTestServer } from '@/test/msw';
import { GroupsPanel } from '../components/GroupsPanel';

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const members = [
  { ulid: 'ana', name: 'Ana', email: 'ana@example.test', role: 'viewer' },
  { ulid: 'bruno', name: 'Bruno', email: 'bruno@example.test', role: 'editor' },
];
const group = { ulid: 'finance', name: 'Financeiro', description: null, members: [members[0]] };
const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('admin') })),
  http.get('*/api/v1/organizations/current/groups', () => HttpResponse.json({ data: [group] })),
  http.get('*/api/v1/organizations/members', () => HttpResponse.json({ data: members })),
  http.get('*/api/v1/mcp/tool-catalog', () =>
    HttpResponse.json({ data: { tools: [{ name: 'whoami', scope: 'read' }], defaultAllowed: [] } }),
  ),
);
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
function mount() {
  render(
    <QueryClientProvider
      client={
        new QueryClient({
          defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
        })
      }
    >
      <GroupsPanel />
    </QueryClientProvider>,
  );
}

it('creates a group with selections preserved while searching and clears the dialog after saving', async () => {
  let sent: unknown;
  server.use(
    http.post('*/api/v1/organizations/current/groups', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json({ data: group }, { status: 201 });
    }),
  );
  mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Criar grupo' }));
  const dialog = screen.getByRole('dialog');
  await user.type(within(dialog).getByLabelText('Nome do grupo'), 'Operações');
  await user.click(await within(dialog).findByRole('checkbox', { name: /Ana/ }));
  await user.type(within(dialog).getByRole('textbox', { name: /Buscar participantes/ }), 'Bruno');
  await user.click(within(dialog).getByRole('checkbox', { name: /Bruno/ }));
  expect(within(dialog).getByText('Participantes selecionados: 2')).toBeInTheDocument();
  await user.type(
    within(dialog).getByLabelText('Perguntas pagas pela organização por mês'),
    '40',
  );
  await user.click(
    within(dialog).getByRole('switch', { name: 'Escolher o que programas de IA podem fazer' }),
  );
  await user.click(await within(dialog).findByRole('checkbox', { name: /whoami/ }));
  await user.click(within(dialog).getByRole('button', { name: 'Salvar grupo' }));
  await waitFor(() =>
    expect(sent).toEqual({
      name: 'Operações',
      description: null,
      downloads: true,
      abilities: [],
      managerIds: [],
      userIds: ['ana', 'bruno'],
      assistantMonthly: 40,
      agentTools: ['whoami'],
    }),
  );
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
});

it('preserves edits after a rejected save and supports removing all participants', async () => {
  let sent: unknown;
  server.use(
    http.put('*/api/v1/organizations/current/groups/:ulid', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json(
        { error: { code: 'validation.failed', message: 'Invalid name' } },
        { status: 422 },
      );
    }),
  );
  mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Editar grupo Financeiro' }));
  const dialog = within(screen.getByRole('dialog'));
  await user.click(await dialog.findByRole('checkbox', { name: /Ana/ }));
  await user.click(dialog.getByRole('switch', { name: 'Pode baixar resultados' }));
  await user.click(dialog.getByRole('button', { name: 'Salvar grupo' }));
  expect(await dialog.findByRole('alert')).toHaveTextContent('Confira se o nome é único');
  expect(sent).toEqual({
    name: 'Financeiro',
    description: null,
    downloads: false,
    abilities: [],
    managerIds: [],
    userIds: [],
    assistantMonthly: null,
    agentTools: null,
  });
  expect(dialog.getByLabelText('Nome do grupo')).toHaveValue('Financeiro');
  expect(dialog.getByRole('checkbox', { name: /Ana/ })).not.toBeChecked();
});

it('requires a readable participant list before saving', async () => {
  server.use(
    http.get('*/api/v1/organizations/members', () => new HttpResponse(null, { status: 500 })),
  );
  mount();
  await userEvent.click(await screen.findByRole('button', { name: 'Editar grupo Financeiro' }));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Salvar grupo' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Tentar novamente' })).toBeInTheDocument();
});

it('describes revocation before deleting and does not delete when cancelled', async () => {
  let deleted = 0;
  server.use(
    http.delete('*/api/v1/organizations/current/groups/:ulid', () => {
      deleted++;
      return new HttpResponse(null, { status: 204 });
    }),
  );
  mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Excluir grupo Financeiro' }));
  expect(screen.getByRole('dialog')).toHaveTextContent(
    'perdem os acessos concedidos por este grupo',
  );
  await user.click(screen.getByRole('button', { name: 'Cancelar' }));
  expect(deleted).toBe(0);
  await user.click(screen.getByRole('button', { name: 'Excluir grupo Financeiro' }));
  await user.click(
    within(screen.getByRole('dialog')).getByRole('button', { name: 'Excluir grupo' }),
  );
  await waitFor(() => expect(deleted).toBe(1));
});

it.each(['viewer', 'editor'] as const)('does not load or render groups for %s', async (role) => {
  let loaded = false;
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership(role) })),
    http.get('*/api/v1/organizations/current/groups', () => {
      loaded = true;
      return HttpResponse.json({ data: [] });
    }),
  );
  mount();
  await waitFor(() =>
    expect(screen.queryByRole('button', { name: 'Criar grupo' })).not.toBeInTheDocument(),
  );
  expect(loaded).toBe(false);
});

it('starts a group of analysts and says who takes care of it', async () => {
  let sent: Record<string, unknown> = {};
  server.use(
    http.post('*/api/v1/organizations/current/groups', async ({ request }) => {
      sent = (await request.json()) as typeof sent;
      return HttpResponse.json({ data: group }, { status: 201 });
    }),
  );
  mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Criar grupo' }));
  const dialog = within(screen.getByRole('dialog'));
  await user.click(dialog.getByRole('button', { name: /analistas de dados/ }));
  expect(dialog.getByRole('checkbox', { name: /Dados bem descritos/ })).toBeChecked();
  await user.click(await dialog.findByRole('checkbox', { name: /Ana/ }));
  await user.click(dialog.getByRole('checkbox', { name: /Bruno/ }));
  // Ana only reads, so she takes care of nothing.
  expect(dialog.queryByRole('checkbox', { name: 'Ana cuida do grupo' })).not.toBeInTheDocument();
  await user.click(dialog.getByRole('checkbox', { name: 'Bruno cuida do grupo' }));
  await user.click(dialog.getByRole('button', { name: 'Salvar grupo' }));
  await waitFor(() =>
    expect(sent).toMatchObject({
      name: 'Analistas de dados',
      abilities: ['data'],
      managerIds: ['bruno'],
    }),
  );
});

it('lets whoever takes care of a group choose only its people', async () => {
  let sent: unknown;
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('editor') })),
    http.get('*/api/v1/organizations/current/groups', () =>
      HttpResponse.json({
        data: [{ ...group, members: [members[0], { ...members[1], manages: true }] }],
      }),
    ),
    http.put('*/api/v1/organizations/current/groups/finance/members', async ({ request }) => {
      sent = await request.json();
      return HttpResponse.json(
        {
          error: {
            code: 'validation.failed',
            message: 'x',
            details: { reason: 'group_restricts' },
          },
        },
        { status: 422 },
      );
    }),
  );
  mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Editar grupo Financeiro' }));
  expect(screen.queryByRole('button', { name: 'Criar grupo' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Excluir/ })).not.toBeInTheDocument();
  const dialog = within(screen.getByRole('dialog'));
  expect(dialog.queryByLabelText('Nome do grupo')).not.toBeInTheDocument();
  expect(await dialog.findByRole('checkbox', { name: /Bruno/ })).toBeDisabled();
  await user.click(dialog.getByRole('checkbox', { name: /Ana/ }));
  await user.click(dialog.getByRole('button', { name: 'Salvar grupo' }));
  await waitFor(() => expect(sent).toEqual({ userIds: ['bruno'] }));
  expect(await dialog.findByRole('alert')).toHaveTextContent('só um administrador');
});
