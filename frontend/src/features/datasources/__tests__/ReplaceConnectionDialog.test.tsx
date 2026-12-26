import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { ReplaceConnectionDialog } from '../components/ReplaceConnectionDialog';
import type { ReplacementPlan } from '../types';
import { makeDatasource } from './fixtures';

const server = setupTestServer();
const path = '*/api/v1/datasources';
const before = makeDatasource();
const after = makeDatasource({ ulid: '01J00000000000000000000002', name: 'Servidor novo' });

const plan = (more: Partial<ReplacementPlan> = {}): ReplacementPlan => ({
  models: 2,
  cards: 5,
  dashboards: 1,
  problems: [],
  warnings: [],
  review: 'r1',
  ...more,
});

function open(found: ReplacementPlan) {
  const sent: unknown[] = [];
  server.use(
    http.get(path, () => HttpResponse.json({ data: [before, after] })),
    http.post(`${path}/${before.ulid}/replacement/plan`, () => HttpResponse.json({ data: found })),
    http.post(`${path}/${before.ulid}/replacement`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: found });
    }),
  );
  const onClose = vi.fn();
  renderWithProviders(<ReplaceConnectionDialog source={before} onClose={onClose} />);
  return { user: userEvent.setup(), sent, onClose };
}

async function check(user: ReturnType<typeof userEvent.setup>) {
  await screen.findByRole('option', { name: /Servidor novo/ });
  expect(screen.queryByRole('option', { name: /Produção/ })).not.toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText('Passar a ler de'), after.ulid);
  await user.click(screen.getByRole('button', { name: 'Conferir' }));
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('moves everything after it was checked', async () => {
  const { user, sent, onClose } = open(plan());
  await check(user);
  expect(await screen.findByText(/2 modelos, 5 cartões/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Trocar' }));
  expect(await screen.findByText('Conexão trocada')).toBeInTheDocument();
  expect(sent).toEqual([{ to: after.ulid, review: 'r1', allowBroken: false }]);
  await user.click(screen.getAllByRole('button', { name: 'Fechar' })[0]!);
  expect(onClose).toHaveBeenCalled();
});

it('lists what would break, and goes on only when the person knows it', async () => {
  const { user, sent } = open(
    plan({
      warnings: ['opens_content'],
      problems: [
        {
          kind: 'dataset',
          ulid: 'M1',
          name: 'Pedidos',
          reason: 'missing_tables',
          missing: ['orders'],
        },
      ],
    }),
  );
  await check(user);
  expect(await screen.findByRole('link', { name: 'Pedidos' })).toHaveAttribute(
    'href',
    '/models/M1',
  );
  expect(screen.getByText(/orders/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Trocar' })).toBeDisabled();
  await user.click(screen.getByRole('checkbox'));
  await user.click(screen.getByRole('button', { name: 'Trocar' }));
  await waitFor(() => expect(sent).toMatchObject([{ allowBroken: true }]));
});

it('says why it cannot be done', async () => {
  const { user } = open(plan());
  server.use(
    http.post(`${path}/${before.ulid}/replacement/plan`, () =>
      HttpResponse.json(
        {
          error: { code: 'validation.failed', message: 'No.', details: { reason: 'unprotected' } },
        },
        { status: 422 },
      ),
    ),
  );
  await check(user);
  expect(await screen.findByRole('alert')).toHaveTextContent(/regras de linhas/);
});
