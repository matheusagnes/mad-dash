/**
 * Settings › Desempenho: the admin gate, the rollup rendered from a mocked
 * payload, the period toggle, and the slowest-query row opening the audited
 * run (the one place a statement is shown outside an editor).
 *
 * The role always comes from GET /auth/me (useCurrentRole), so every case
 * stubs that first — a viewer must not even fire the stats request, which is
 * asserted by counting what the server saw.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/usage/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { QueryPerformancePanel } from '../components/QueryPerformancePanel';
import type { QueryRunStats } from '../types';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const STATS = '*/api/v1/query-runs/stats';

function makeStats(overrides: Partial<QueryRunStats> = {}): QueryRunStats {
  return {
    totals: { runs: 120, failed: 12, failureRate: 0.1, avgMs: 240, maxMs: 5100 },
    byDay: [
      { date: '2026-08-15', runs: 40, failed: 2, avgMs: 200 },
      { date: '2026-08-16', runs: 0, failed: 0, avgMs: null },
      { date: '2026-08-17', runs: 80, failed: 10, avgMs: 260 },
    ],
    byDataSource: [
      {
        ulid: 'ds1',
        name: 'Sales DB',
        engine: 'pgsql',
        deleted: false,
        runs: 100,
        failed: 10,
        avgMs: 210,
        maxMs: 5100,
      },
      {
        ulid: 'ds2',
        name: 'Legado',
        engine: 'mysql',
        deleted: true,
        runs: 20,
        failed: 2,
        avgMs: 380,
        maxMs: 900,
      },
    ],
    slowest: [
      {
        id: 7,
        source: 'render',
        status: 'ok',
        rowCount: 1000,
        execMs: 5100,
        cacheHit: false,
        bindingsCount: 2,
        createdAt: '2026-08-17T12:00:00Z',
        errorCode: null,
        errorHint: null,
        dataSource: { ulid: 'ds1', name: 'Sales DB', engine: 'pgsql', deleted: false },
        user: { ulid: 'usr1', name: 'Ana' },
        widget: { ulid: 'wdg1', name: 'Receita por país', deleted: false },
      },
    ],
    days: 7,
    ...overrides,
  };
}

/** Stubs both endpoints; returns the spy that saw every `days` argument. */
function baseHandlers({ role = 'admin' as 'admin' | 'viewer' } = {}) {
  const seen = vi.fn();

  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(STATS, ({ request }) => {
      const days = new URL(request.url).searchParams.get('days');
      seen(days);
      return HttpResponse.json({ data: makeStats() });
    }),
  );

  return seen;
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('QueryPerformancePanel', () => {
  it('renders nothing for a non-admin and never fires the request', async () => {
    const seen = baseHandlers({ role: 'viewer' });
    const { container } = renderWithProviders(<QueryPerformancePanel />);

    await waitFor(() => expect(container).toBeEmptyDOMElement());
    expect(seen).not.toHaveBeenCalled();
  });

  it('shows the totals, the failure chart and the per-connection table', async () => {
    baseHandlers();
    renderWithProviders(<QueryPerformancePanel />);

    expect(await screen.findByText('120')).toBeInTheDocument();
    expect(screen.getByText('Taxa de falha')).toBeInTheDocument();
    expect(screen.getByText('10%')).toBeInTheDocument();
    expect(screen.getByText('240 ms')).toBeInTheDocument();

    // The chart is one labelled image whose data is also readable as text.
    expect(
      screen.getByRole('img', { name: 'Execuções por dia, com a parcela que falhou' }),
    ).toBeInTheDocument();
    expect(screen.getByText(/Execuções: 80. Falhas: 10/)).toBeInTheDocument();

    // Per-connection averages, with the removed connector still reported.
    expect(screen.getByText('Sales DB')).toBeInTheDocument();
    expect(screen.getByText('Legado')).toBeInTheDocument();
    expect(screen.getByText('excluída')).toBeInTheDocument();
  });

  it('opens the audited run — statement included — from a slow row', async () => {
    baseHandlers();
    const detail = vi.fn();

    server.use(
      // The id is spelled out rather than a `:id` pattern: `/query-runs/stats`
      // would match the pattern too, and `server.use` prepends handlers — the
      // rollup request would be answered with a run detail.
      http.get('*/api/v1/query-runs/7', () => {
        detail();
        return HttpResponse.json({
          data: {
            ...makeStats().slowest[0],
            statement: 'SELECT country, SUM(total) FROM orders GROUP BY country',
            error: null,
            dashboardId: null,
            datasetId: null,
            embedded: false,
          },
        });
      }),
    );

    renderWithProviders(<QueryPerformancePanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: /Receita por país/ }));

    await waitFor(() => expect(detail).toHaveBeenCalled());
    expect(
      await screen.findByText('SELECT country, SUM(total) FROM orders GROUP BY country'),
    ).toBeInTheDocument();
    expect(screen.getByText(/nunca são gravados/)).toBeInTheDocument();
  });

  it('says so plainly when the server withholds the statement', async () => {
    baseHandlers();

    server.use(
      http.get('*/api/v1/query-runs/7', () =>
        HttpResponse.json({
          data: {
            ...makeStats().slowest[0],
            statement: null,
            error: null,
            dashboardId: null,
            datasetId: null,
            embedded: false,
          },
        }),
      ),
    );

    renderWithProviders(<QueryPerformancePanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: /Receita por país/ }));

    expect(
      await screen.findByText('Você não tem permissão para ver o SQL desta execução.'),
    ).toBeInTheDocument();
  });

  it('refetches when the period changes', async () => {
    const seen = baseHandlers();
    renderWithProviders(<QueryPerformancePanel />);
    const user = userEvent.setup();

    await waitFor(() => expect(seen).toHaveBeenCalledWith('7'));

    await user.click(screen.getByRole('combobox', { name: 'Período' }));
    await user.click(await screen.findByRole('option', { name: 'Últimos 30 dias' }));

    await waitFor(() => expect(seen).toHaveBeenCalledWith('30'));
  });
});
