/**
 * Settings › Uso: the admin gate, the rollup rendered from a mocked payload,
 * and the period toggle actually refetching the new window.
 *
 * The role always comes from GET /auth/me (useCurrentRole), so every case
 * here stubs that endpoint first — a viewer must not even reach the summary
 * request, which is asserted by counting the calls the server saw.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { UsagePanel } from '../components/UsagePanel';
import type { UsageSummary } from '../types';
import { makeMembership, renderWithProviders } from './test-utils';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const SUMMARY = '*/api/v1/usage/summary';

function makeSummary(overrides: Partial<UsageSummary> = {}): UsageSummary {
  return {
    totals: { dashboardViews: 412, widgetRenders: 3180, activeUsers: 9 },
    byDay: [
      { date: '2026-08-14', views: 10, renders: 40 },
      { date: '2026-08-15', views: 0, renders: 0 },
      { date: '2026-08-16', views: 25, renders: 90 },
    ],
    topDashboards: [
      {
        ulid: '01J0000000000000000000DSH1',
        name: 'Receita mensal',
        views: 210,
        lastViewedAt: '2026-08-16T12:00:00Z',
        deleted: false,
      },
      {
        ulid: '01J0000000000000000000DSH2',
        name: 'Piloto antigo',
        views: 12,
        lastViewedAt: '2026-08-10T09:00:00Z',
        deleted: true,
      },
    ],
    topUsers: [
      { ulid: '01J0000000000000000000USR1', name: 'Ana', views: 120 },
      { ulid: '01J0000000000000000000USR2', name: 'Bruno', views: 44 },
    ],
    channels: { studio: 3000, embed: 500, public: 92 },
    topWidgets: [
      {
        ulid: '01J0000000000000000000WDG1',
        name: 'Vendas por região',
        renders: 88,
        people: 4,
        deleted: false,
      },
    ],
    quietMembers: { total: 1, items: [{ ulid: '01J0000000000000000000USR7', name: 'Caio' }] },
    cacheHealth: [
      {
        // A different dashboard from the top-views list on purpose: the two
        // rollups answer different questions and must not be conflated.
        ulid: '01J0000000000000000000DSH3',
        name: 'Operações diárias',
        hits: 300,
        misses: 100,
        hitRate: 0.75,
        avgRenderMs: 42,
        deleted: false,
      },
    ],
    ...overrides,
  };
}

/** Stubs both endpoints; returns the spy that saw every `days` argument. */
function baseHandlers({ role = 'admin' as 'admin' | 'viewer' } = {}) {
  const seen = vi.fn();

  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(SUMMARY, ({ request }) => {
      const days = new URL(request.url).searchParams.get('days');
      seen(days);
      return HttpResponse.json({
        data: makeSummary(
          days === '7' ? { totals: { dashboardViews: 7, widgetRenders: 70, activeUsers: 2 } } : {},
        ),
      });
    }),
  );

  return seen;
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('UsagePanel', () => {
  it('renders the tiles, the day chart and the channel chips', async () => {
    baseHandlers();
    renderWithProviders(<UsagePanel />);

    expect(await screen.findByText('412')).toBeInTheDocument();
    expect(screen.getByText('Visualizações de painéis')).toBeInTheDocument();
    expect(screen.getByText('3180')).toBeInTheDocument();
    expect(screen.getByText('Renderizações de análises')).toBeInTheDocument();
    expect(screen.getByText('9')).toBeInTheDocument();
    expect(screen.getByText('Usuários ativos')).toBeInTheDocument();

    // The chart is one labelled image, with its data also readable as text.
    expect(
      screen.getByRole('img', { name: 'Visualizações e renderizações por dia' }),
    ).toBeInTheDocument();
    expect(screen.getByText(/Visualizações: 25. Renderizações: 90/)).toBeInTheDocument();

    // Channel chips: all three, including the zero-ish ones.
    expect(screen.getByText('Studio', { selector: 'span' })).toBeInTheDocument();
    expect(screen.getByText('Incorporado', { selector: 'span' })).toBeInTheDocument();
    expect(screen.getByText('Link público', { selector: 'span' })).toBeInTheDocument();
    expect(screen.getByText('92')).toBeInTheDocument();
  });

  it('lists the top dashboards, links the live ones and marks the deleted one', async () => {
    baseHandlers();
    renderWithProviders(<UsagePanel />);

    const link = await screen.findByRole('link', { name: 'Receita mensal' });
    expect(link).toHaveAttribute('href', '/dashboards/01J0000000000000000000DSH1');
    expect(screen.getByText('210 visualizações')).toBeInTheDocument();
    // One line per row, each carrying its own last-viewed date.
    expect(screen.getAllByText(/Última visualização:/)).toHaveLength(2);

    // A deleted dashboard keeps its history and its name, gains the marker,
    // and loses the link — there is nowhere to navigate to.
    expect(screen.getByText('Piloto antigo (excluído)')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Piloto antigo/ })).not.toBeInTheDocument();
  });

  it('reports cache health per dashboard', async () => {
    baseHandlers();
    renderWithProviders(<UsagePanel />);

    // The number that turns "we have a cache policy" into "and it is working".
    expect(await screen.findByText('75% do cache')).toBeInTheDocument();
    expect(screen.getByText('42 ms/célula')).toBeInTheDocument();
    expect(screen.getByText('Do cache: 300 · executadas: 100')).toBeInTheDocument();
  });

  it('lists the top users', async () => {
    baseHandlers();
    renderWithProviders(<UsagePanel />);

    expect(await screen.findByText('Ana')).toBeInTheDocument();
    expect(screen.getByText('120 visualizações')).toBeInTheDocument();
    expect(screen.getByText('Bruno')).toBeInTheDocument();
  });

  it('refetches when the period changes', async () => {
    const seen = baseHandlers();
    renderWithProviders(<UsagePanel />);
    const user = userEvent.setup();

    // Default window is 30 days.
    await waitFor(() => expect(seen).toHaveBeenCalledWith('30'));
    expect(await screen.findByText('412')).toBeInTheDocument();

    await user.click(screen.getByRole('combobox', { name: 'Período' }));
    await user.click(await screen.findByRole('option', { name: 'Últimos 7 dias' }));

    await waitFor(() => expect(seen).toHaveBeenCalledWith('7'));
    expect(await screen.findByText('7')).toBeInTheDocument();
  });

  it('renders nothing at all for a non-admin and never asks the server', async () => {
    const seen = baseHandlers({ role: 'viewer' });
    const { container } = renderWithProviders(<UsagePanel />);

    // Wait for the role to have resolved before concluding "absent".
    await waitFor(() => expect(container).toBeEmptyDOMElement());
    expect(screen.queryByText('Uso')).not.toBeInTheDocument();
    expect(seen).not.toHaveBeenCalled();
  });

  it('surfaces a refused summary instead of rendering an empty panel', async () => {
    baseHandlers();
    server.use(
      http.get(SUMMARY, () =>
        HttpResponse.json(
          { error: { code: 'auth.forbidden', message: 'Forbidden' } },
          { status: 403 },
        ),
      ),
    );

    renderWithProviders(<UsagePanel />);

    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });

  it('reports an empty period without collapsing the section', async () => {
    baseHandlers();
    server.use(
      http.get(SUMMARY, () =>
        HttpResponse.json({
          data: makeSummary({
            totals: { dashboardViews: 0, widgetRenders: 0, activeUsers: 0 },
            byDay: [],
            topDashboards: [],
            topUsers: [],
            channels: { studio: 0, embed: 0, public: 0 },
          }),
        }),
      ),
    );

    renderWithProviders(<UsagePanel />);

    expect(
      await screen.findByText('Nenhuma visualização registrada neste período.'),
    ).toBeInTheDocument();
    expect(
      screen.getByText('Nenhuma visualização identificada neste período.'),
    ).toBeInTheDocument();
  });

  it('asks about one person, and saves the same thing as a file', async () => {
    baseHandlers();
    const asked = vi.fn();
    server.use(
      http.get('*/api/v1/dashboards', () => HttpResponse.json({ data: [], meta: {} })),
      http.get('*/api/v1/organizations/members', () =>
        HttpResponse.json({
          data: [{ ulid: 'EVA', name: 'Eva', email: 'eva@example.com', role: 'viewer' }],
        }),
      ),
      http.get(SUMMARY, ({ request }) => {
        asked(new URL(request.url).search);
        return HttpResponse.json({ data: makeSummary() });
      }),
      http.get('*/api/v1/usage/file', ({ request }) => {
        asked(new URL(request.url).pathname + new URL(request.url).search);
        return new HttpResponse('at,kind');
      }),
    );
    URL.createObjectURL = vi.fn(() => 'blob:x');
    URL.revokeObjectURL = vi.fn();
    renderWithProviders(<UsagePanel />);

    expect(await screen.findByRole('link', { name: 'Vendas por região' })).toBeInTheDocument();
    expect(screen.getByText('Caio')).toBeInTheDocument();
    await screen.findByRole('option', { name: 'Eva' });
    await userEvent.selectOptions(screen.getByLabelText('Pessoa'), 'EVA');
    await waitFor(() => expect(asked).toHaveBeenCalledWith('?days=30&user=EVA'));
    await userEvent.click(screen.getByRole('button', { name: 'Salvar em CSV' }));
    await waitFor(() => expect(asked).toHaveBeenCalledWith('/api/v1/usage/file?days=30&user=EVA'));
  });
});
