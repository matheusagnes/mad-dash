import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { AuditPanel } from '../AuditPanel';

const saved = vi.hoisted(() => vi.fn());
vi.mock('@/lib/download', () => ({ downloadBlob: saved }));

const PATH = '*/api/v1/organizations/current/audit';
const server = setupTestServer();
let asked: string[] = [];

const line = (id: number, more: object) => ({
  id,
  at: '2026-12-26T10:00:00+00:00',
  action: 'viewed',
  channel: 'studio',
  actor: 'Ana',
  person: { ulid: 'ana', name: 'Ana', email: 'ana@example.com' },
  subject: { kind: 'dashboard', ref: 'd1', name: 'Vendas' },
  details: {},
  ipAddress: '203.0.113.7',
  ...more,
});

const answer = (items: object[], total = items.length) =>
  http.get(PATH, ({ request }) => {
    asked.push(new URL(request.url).search);
    return HttpResponse.json({
      data: items,
      meta: {
        page: 1,
        perPage: 50,
        total,
        actions: ['viewed', 'group_changed'],
        retentionDays: 30,
      },
    });
  });

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  asked = [];
  saved.mockReset();
  server.use(
    http.get('*/api/v1/organizations/members', () =>
      HttpResponse.json({ data: [{ ulid: 'ana', name: 'Ana', email: 'a@b.c', role: 'admin' }] }),
    ),
  );
});

it('says in words who did what, and names a visitor without an account', async () => {
  server.use(
    answer([
      line(3, {
        action: 'group_changed',
        subject: { kind: 'group', ref: 'g1', name: '<b>Financeiro</b>' },
        details: { members: 2, downloads: false, unheard: 'x' },
      }),
      line(2, { channel: 'public', actor: null, person: null }),
      line(1, { action: 'from_the_future' }),
    ]),
  );
  renderWithProviders(<AuditPanel />);
  const lines = within(
    await screen.findByRole('list', { name: 'Trilha de auditoria' }),
  ).getAllByRole('listitem');
  // What somebody wrote is text.
  expect(lines[0]).toHaveTextContent('AnaMudou o grupo: <b>Financeiro</b>');
  expect(lines[0]).toHaveTextContent('no estúdio · 203.0.113.7 · pessoas: 2 · pode baixar: não');
  expect(lines[0]).not.toHaveTextContent('unheard');
  expect(lines[1]).toHaveTextContent('VisitanteViu: dashboard Vendas');
  expect(lines[2]).toHaveTextContent('from_the_future');
  expect(screen.getByText('As linhas ficam guardadas por 30 dias.')).toBeVisible();
});

it('filters by person, action and period, from the first page, and gives the same in a file', async () => {
  let file = '';
  server.use(
    answer([line(1, {})], 120),
    http.get(`${PATH}/file`, ({ request }) => {
      file = new URL(request.url).search;
      return new HttpResponse('at,action\n');
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AuditPanel />);
  await user.click(await screen.findByRole('button', { name: 'Mais antigas' }));
  await waitFor(() => expect(asked.at(-1)).toBe('?page=2'));
  await screen.findByRole('option', { name: 'Ana' });
  await user.selectOptions(screen.getByLabelText('Pessoa'), 'ana');
  await user.selectOptions(screen.getByLabelText('Ação'), 'viewed');
  await user.type(screen.getByLabelText('De'), '2026-12-01');
  await user.type(screen.getByLabelText('Até'), '2026-12-31');
  const chosen = 'person=ana&action=viewed&from=2026-12-01&to=2026-12-31';
  await waitFor(() => expect(asked.at(-1)).toBe(`?${chosen}&page=1`));
  await user.click(screen.getByRole('button', { name: 'Baixar CSV' }));
  await waitFor(() => expect(saved).toHaveBeenCalledOnce());
  expect(file).toBe(`?${chosen}&format=csv`);
});

it('tells an empty trail from filters that match nothing, and lets one try again', async () => {
  server.use(http.get(PATH, () => new HttpResponse(null, { status: 500 })));
  const user = userEvent.setup();
  renderWithProviders(<AuditPanel />);
  const failed = await screen.findByRole('alert');
  server.use(answer([]));
  await user.click(within(failed).getByRole('button'));
  expect(await screen.findByText('Nada aconteceu ainda.')).toBeVisible();
  await user.selectOptions(screen.getByLabelText('Ação'), 'viewed');
  await user.click(await screen.findByRole('button', { name: 'Limpar filtros' }));
  expect(await screen.findByText('Nada aconteceu ainda.')).toBeVisible();
  expect(screen.getByLabelText('Ação')).toHaveValue('');
});
