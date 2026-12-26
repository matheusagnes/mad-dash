import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/usage/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { BackgroundWorkPage } from './BackgroundWorkPage';
import { ContentHealthPage } from './ContentHealthPage';
import { SecurityCenterPanel } from './SecurityCenterPanel';

const server = setupTestServer();
const root = '*/api/v1/operations';
const subject = (kind: string, name: string, more = {}) => ({
  kind,
  ulid: name.toUpperCase(),
  name,
  deleted: false,
  ...more,
});
const meta = { total: 2, days: 7, countedSince: '2026-09-01T10:00:00Z' };

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  server.use(http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership() })));
});

describe('ContentHealthPage', () => {
  it('says why each one fails, in words', async () => {
    server.use(
      http.get(`${root}/content`, () =>
        HttpResponse.json({
          data: [
            subject('widget', 'Vendas', {
              reason: 'query.timeout',
              failures: 3,
              people: 1,
              at: '2026-09-09T12:00:00Z',
            }),
          ],
          meta,
        }),
      ),
    );
    renderWithProviders(<ContentHealthPage />, { route: '/operations/content' });

    expect(await screen.findByRole('link', { name: 'Vendas' })).toHaveAttribute(
      'href',
      '/widgets/VENDAS',
    );
    expect(screen.getByText(/3 falhas · 1 pessoa afetada/)).toBeInTheDocument();
    expect(screen.queryByText(/query\.timeout/)).not.toBeInTheDocument();
  });

  it('says which ones are the same', async () => {
    server.use(
      http.get(`${root}/content`, () =>
        HttpResponse.json({
          data: ['Um', 'Dois', 'Outro', 'Igual ao outro'].map((name, at) =>
            subject('widget', name, { group: at < 2 ? 'a' : 'b', at: null, createdAt: null }),
          ),
          meta,
        }),
      ),
    );
    renderWithProviders(<ContentHealthPage />, { route: '/operations/content?view=duplicated' });

    expect(await screen.findByText('Igual a Dois')).toBeInTheDocument();
    expect(screen.getByText('Igual a Outro')).toBeInTheDocument();
  });

  it('moves only what was chosen to the trash, after asking', async () => {
    const removed = vi.fn();
    server.use(
      http.get(`${root}/content`, () =>
        HttpResponse.json({
          data: [
            subject('widget', 'Um', { at: null, createdAt: null }),
            subject('dashboard', 'Dois', { at: null, createdAt: null }),
          ],
          meta,
        }),
      ),
      http.delete('*/api/v1/:kind/:ulid', ({ params }) => {
        removed(params.kind, params.ulid);
        return new HttpResponse(null, { status: 204 });
      }),
    );
    renderWithProviders(<ContentHealthPage />, { route: '/operations/content?view=duplicated' });

    await userEvent.click(await screen.findByRole('checkbox', { name: 'Escolher Dois' }));
    await userEvent.click(screen.getByRole('button', { name: 'Mandar para a lixeira' }));
    expect(removed).not.toHaveBeenCalled();
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mandar para a lixeira' }));
    await waitFor(() => expect(removed).toHaveBeenCalledWith('dashboards', 'DOIS'));
    expect(removed).toHaveBeenCalledTimes(1);
  });

  it('takes over an alert without an owner by saving it as it is', async () => {
    const saved = vi.fn();
    server.use(
      http.get(`${root}/deliveries`, () =>
        HttpResponse.json({
          data: [
            {
              kind: 'alert',
              ulid: 'A1',
              resource: subject('widget', 'Vendas'),
              enabled: true,
              owner: null,
              recipients: 2,
              lastSentAt: null,
              signal: { state: 'attention', code: 'delivery_ownerless', checkedAt: null },
            },
          ],
          meta: { total: 1 },
        }),
      ),
      http.patch('*/api/v1/widgets/VENDAS/alerts/A1', async ({ request }) => {
        saved(await request.json());
        return HttpResponse.json({ data: {} });
      }),
    );
    renderWithProviders(<ContentHealthPage />, { route: '/operations/content?view=deliveries' });

    await userEvent.click(await screen.findByRole('button', { name: 'Assumir o de Vendas' }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent('enviado com o seu acesso');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Assumir' }));
    await waitFor(() => expect(saved).toHaveBeenCalledWith({}));
  });

  it('asks nothing for who is not an administrator', async () => {
    const asked = vi.fn();
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('viewer') })),
      http.get(`${root}/content`, () => {
        asked();
        return HttpResponse.json({ data: [], meta });
      }),
    );
    renderWithProviders(<ContentHealthPage />, { route: '/operations/content' });
    expect(await screen.findByText('Só administradores veem isto.')).toBeInTheDocument();
    expect(asked).not.toHaveBeenCalled();
  });
});

it('shows what comes next and what was done', async () => {
  server.use(
    http.get(`${root}/scheduled`, () =>
      HttpResponse.json({
        data: [
          {
            task: 'rollups',
            ulid: 'R1',
            subject: subject('dataset', 'Pedidos'),
            detail: 'Diário',
            lastAt: null,
            nextAt: '2026-09-10T05:00:00Z',
          },
        ],
      }),
    ),
    http.get(`${root}/runs`, () =>
      HttpResponse.json({
        data: [
          {
            id: 1,
            task: 'files',
            subject: null,
            status: 'failed',
            reason: 'query.failed',
            tookMs: 1200,
            endedAt: '2026-09-09T12:00:00Z',
          },
        ],
        meta: { total: 1 },
      }),
    ),
  );
  renderWithProviders(<BackgroundWorkPage />);
  expect(await screen.findByRole('link', { name: 'Pedidos' })).toHaveAttribute(
    'href',
    '/models/PEDIDOS',
  );
  expect(await screen.findByText('Um arquivo que alguém pediu')).toBeInTheDocument();
  expect(screen.queryByText(/query\.failed/)).not.toBeInTheDocument();
});

it('begins the security center with what is open', async () => {
  server.use(
    http.get(`${root}/security`, () =>
      HttpResponse.json({
        data: [
          { code: 'second_owner', risk: 'guarded', count: 0, subjects: [] },
          { code: 'allowed_networks', risk: 'off', count: 0, subjects: [] },
          {
            code: 'links_without_password',
            risk: 'open',
            count: 12,
            subjects: [subject('dashboard', 'Vendas')],
          },
        ],
      }),
    ),
  );
  renderWithProviders(<SecurityCenterPanel />);
  await screen.findByRole('link', { name: 'Vendas' });
  const [first, ...rest] = screen.getAllByText(/Links públicos com senha|Só de redes|Mais de um/);
  expect(first).toHaveTextContent('Links públicos com senha');
  expect(rest).toHaveLength(2);
  expect(screen.getByText('e mais 11')).toBeInTheDocument();
});
