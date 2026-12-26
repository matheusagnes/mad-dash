import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { Comparison, ContentPlan, Space } from '../api';
import { SpacesBlock } from '../SpacesBlock';

const server = setupTestServer();
const path = '*/api/v1/spaces';

const hostile = '<img src=x onerror=alert(1)>';
const space: Space = {
  ulid: 's1',
  name: hostile,
  organization: 'o2',
  leftOut: ['Planilhas', 'cards/of-a-sheet.yaml'],
  createdBy: 'Ana',
  createdAt: '2026-12-26T12:00:00Z',
};

const plan = (updated: number, review: string): ContentPlan => ({
  entries: [
    { kind: 'cards', key: 'revenue', name: 'Receita', status: 'updated', changes: ['spec'] },
  ],
  warnings: null,
  counts: { created: 0, updated, unchanged: 0, removed: 0, unmanaged: 0, conflict: 0 },
  canApply: true,
  published: 0,
  review,
});

function open(spaces: Space[], spaceOf?: string) {
  const membership = makeMembership('admin');
  if (spaceOf !== undefined) membership.organizations[0]!.spaceOf = spaceOf;
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership })),
    http.get(path, () => HttpResponse.json({ data: spaces })),
  );
  const { container } = renderWithProviders(<SpacesBlock />);
  return { user: userEvent.setup(), container };
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('brings what was compared, with the conflicts that somebody chose', async () => {
  const compared: unknown[] = [];
  const brought: unknown[] = [];
  server.use(
    http.post(`${path}/s1/plan`, async ({ request }) => {
      const body = (await request.json()) as { take: string[] };
      compared.push(body);
      const taken = body.take.length > 0;
      const answer: Comparison = {
        conflicts: [{ file: 'cards/both.yaml', taken }],
        plan: plan(taken ? 2 : 1, taken ? 'r2' : 'r1'),
      };
      return HttpResponse.json({ data: answer });
    }),
    http.post(`${path}/s1/bring`, async ({ request }) => {
      brought.push(await request.json());
      return HttpResponse.json({ data: { conflicts: [], plan: plan(2, 'r2') } });
    }),
  );
  const { user, container } = open([space]);

  expect(await screen.findByText(hostile)).toBeInTheDocument();
  expect(container.querySelector('img')).toBeNull();
  expect(screen.getByText('2 itens não foram copiados')).toBeInTheDocument();

  await user.click(screen.getByRole('button', { name: 'Trazer mudanças' }));
  expect(screen.queryByRole('button', { name: 'Aplicar' })).toBeNull();
  await user.click(screen.getByRole('button', { name: 'Ver o que muda' }));
  await user.click(await screen.findByRole('checkbox', { name: 'cards/both.yaml' }));
  await waitFor(() => expect(compared).toHaveLength(2));
  expect(await screen.findByText('2 alterados')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Aplicar' }));

  await waitFor(() =>
    expect(brought).toEqual([
      { to: 'home', take: ['cards/both.yaml'], review: 'r2', publish: false },
    ]),
  );
  expect(compared).toEqual([
    { to: 'home', take: [] },
    { to: 'home', take: ['cards/both.yaml'] },
  ]);
});

it('asks before it erases a space', async () => {
  let erased = 0;
  server.use(
    http.delete(`${path}/s1`, () => {
      erased++;
      return new HttpResponse(null, { status: 204 });
    }),
  );
  const { user } = open([{ ...space, name: 'Teste', leftOut: [] }]);

  await user.click(await screen.findByRole('button', { name: 'Apagar' }));
  expect(erased).toBe(0);
  await user.click(await screen.findByRole('button', { name: 'Cancelar' }));
  await user.click(screen.getByRole('button', { name: 'Apagar' }));
  await user.click(await screen.findByRole('button', { name: 'Apagar' }));
  await waitFor(() => expect(erased).toBe(1));
});

it('says why a space cannot be made', async () => {
  server.use(
    http.post(path, () =>
      HttpResponse.json(
        {
          error: {
            code: 'validation.failed',
            message: 'No.',
            details: { reason: 'too_many_spaces' },
          },
        },
        { status: 422 },
      ),
    ),
  );
  const { user } = open([]);

  expect(await screen.findByText('Nenhum espaço ainda.')).toBeInTheDocument();
  await user.type(screen.getByLabelText('Nome do novo espaço'), 'Teste');
  await user.click(screen.getByRole('button', { name: 'Criar espaço' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Já existem 10 espaços');
});

it('offers no space inside a space', async () => {
  open([], 'home');

  expect(await screen.findByText(/Isto já é um espaço/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Criar espaço' })).toBeNull();
});
