/**
 * Empty states that teach.
 *
 * The contract every list page owes a first-time self-hoster: say WHAT the
 * missing object is, WHY anyone would want one, and give the primary action —
 * plus "ver exemplo" wherever a demo object genuinely exists. A screen that
 * only says "nada aqui" is where a new user quits.
 *
 * The pages are rendered for real (not their copy checked in isolation), so a
 * refactor that drops the hint or the CTA fails here rather than shipping.
 */
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { DashboardListPage } from '@/features/dashboards/pages/DashboardListPage';
import { DatasetListPage } from '@/features/datasets/pages/DatasetListPage';
import { TrashPage } from '@/features/trash/pages/TrashPage';
import { WidgetListPage } from '@/features/widgets/pages/WidgetListPage';
import { useShortcutStore } from '@/features/shortcuts/registry';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { makeSnapshot, renderWithProviders } from '@/features/onboarding/__tests__/test-utils';

const SAMPLE_DASH = '01J0SAMPLE000000000000DASH';
const SAMPLE_MODEL = '01J0SAMPLE0000000000MODEL1';

/** Everything empty, and a catch-all so a sibling feature's new query cannot
 *  turn this suite red for a reason that has nothing to do with empty states. */
const server = setupTestServer(
  http.get('*/api/v1/onboarding', () => HttpResponse.json({ data: makeSnapshot() })),
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('owner') })),
  http.get('*/api/v1/organizations', () => HttpResponse.json({ data: { organizations: [] } })),
  http.get('*/api/v1/dashboards', () =>
    HttpResponse.json({ data: [], meta: { page: 1, perPage: 25, total: 0 } }),
  ),
  http.get('*/api/v1/widgets', () =>
    HttpResponse.json({ data: [], meta: { page: 1, perPage: 25, total: 0 } }),
  ),
  http.get('*/api/v1/trash', () =>
    HttpResponse.json({
      data: [],
      meta: { page: 1, perPage: 25, total: 0, retentionDays: 30, types: [] },
    }),
  ),
  // Sibling features that answer with an OBJECT, not a list — the catch-all
  // below would hand them an array and crash their render.
  http.get('*/api/v1/governance/home', () =>
    HttpResponse.json({ data: { pinned: [], favorites: [], recents: [] } }),
  ),
  http.get('*/api/v1/*', () => HttpResponse.json({ data: [] })),
  http.post('*/api/v1/*', () => HttpResponse.json({ data: [] })),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('reader empty states', () => {
  it.each([
    ['dashboards', DashboardListPage],
    ['widgets', WidgetListPage],
  ] as const)(
    'explains the next step for a viewer on %s without registering creation shortcuts',
    async (path, Component) => {
      server.use(
        http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('viewer') })),
      );
      renderWithProviders(<Component />, { route: `/${path}` });
      expect(await screen.findByText('Nenhum conteúdo disponível')).toBeVisible();
      expect(
        screen.queryByRole('button', {
          name: /Nova coleção|Novo dashboard|Criar dashboard|Criar análise/,
        }),
      ).not.toBeInTheDocument();
      expect(useShortcutStore.getState().handlers.create).toBeUndefined();
    },
  );
});

describe('dashboards', () => {
  it('says what a dashboard is and gives the primary action', async () => {
    renderWithProviders(<DashboardListPage />, { route: '/dashboards' });

    expect(await screen.findByText(/Um dashboard reúne várias análises/)).toBeInTheDocument();
    expect(
      screen.getAllByRole('button', { name: /Novo dashboard|Criar dashboard/ }).length,
    ).toBeGreaterThan(0);
  });

  it('points a workspace with no example at the setup flow instead of a dead link', async () => {
    renderWithProviders(<DashboardListPage />, { route: '/dashboards' });

    const link = await screen.findByRole('link', { name: /Primeiros passos/ });
    expect(link).toHaveAttribute('href', '/primeiros-passos');
  });

  it('offers "ver exemplo" once the sample dashboard exists', async () => {
    server.use(
      http.get('*/api/v1/onboarding', () =>
        HttpResponse.json({
          data: makeSnapshot({
            facts: { ...makeSnapshot().facts, sampleData: true, sampleDashboard: SAMPLE_DASH },
          }),
        }),
      ),
    );
    renderWithProviders(<DashboardListPage />, { route: '/dashboards' });

    expect(await screen.findByRole('link', { name: 'Ver exemplo' })).toHaveAttribute(
      'href',
      `/dashboards/${SAMPLE_DASH}`,
    );
  });

  it('explains what a collection is, since the chip row alone never does', async () => {
    renderWithProviders(<DashboardListPage />, { route: '/dashboards' });

    expect(await screen.findByText(/Coleções são pastas para organizar/)).toBeInTheDocument();
  });

  it('tells a fruitless SEARCH apart from an empty workspace, and offers the way back', async () => {
    const user = userEvent.setup();
    renderWithProviders(<DashboardListPage />, { route: '/dashboards' });

    await screen.findByText(/Um dashboard reúne várias análises/);
    await user.type(screen.getByPlaceholderText(/Buscar/i), 'zzz');

    expect(await screen.findByText(/Nada encontrado para "zzz"/)).toBeInTheDocument();
    const clear = screen.getByRole('button', { name: 'Limpar busca' });
    await user.click(clear);
    expect(await screen.findByText(/Um dashboard reúne várias análises/)).toBeInTheDocument();
  });
});

describe('widgets', () => {
  it('says what a widget is and offers both ways to make one', async () => {
    renderWithProviders(<WidgetListPage />, { route: '/widgets' });

    expect(await screen.findByText(/Uma análise é uma pergunta/)).toBeInTheDocument();
    // The deterministic shortcut out of an empty workspace.
    expect(screen.getByRole('link', { name: /Explorar dados/ })).toHaveAttribute('href', '/browse');
  });

  it('answers a fruitless search with a way out rather than a bare line', async () => {
    const user = userEvent.setup();
    renderWithProviders(<WidgetListPage />, { route: '/widgets' });

    await screen.findByText(/Uma análise é uma pergunta/);
    await user.type(screen.getByPlaceholderText(/Buscar/i), 'zzz');

    expect(await screen.findByRole('button', { name: 'Limpar busca' })).toBeInTheDocument();
  });
});

describe('models', () => {
  it('says what a model is, and offers the one-click path from a table', async () => {
    renderWithProviders(<DatasetListPage />, { route: '/models' });

    expect(await screen.findByText(/Um modelo descreve seus dados uma vez/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Criar a partir de uma tabela/ })).toHaveAttribute(
      'href',
      '/browse',
    );
  });

  it('offers "ver exemplo" once the sample model exists', async () => {
    server.use(
      http.get('*/api/v1/onboarding', () =>
        HttpResponse.json({
          data: makeSnapshot({
            facts: { ...makeSnapshot().facts, sampleData: true, sampleModel: SAMPLE_MODEL },
          }),
        }),
      ),
    );
    renderWithProviders(<DatasetListPage />, { route: '/models' });

    expect(await screen.findByRole('link', { name: 'Ver exemplo' })).toHaveAttribute(
      'href',
      `/models/${SAMPLE_MODEL}`,
    );
  });

  it('explains the model/widget split right where it is first met', async () => {
    const user = userEvent.setup();
    renderWithProviders(<DatasetListPage />, { route: '/models' });

    await user.click(await screen.findByRole('button', { name: /Modelo ou análise/ }));
    expect(await screen.findByText(/Um modelo descreve os dados uma vez/)).toBeInTheDocument();
  });
});

describe('trash', () => {
  it('separates "a lixeira está vazia" from "esse filtro não achou nada"', async () => {
    const user = userEvent.setup();
    renderWithProviders(<TrashPage />, { route: '/lixeira' });

    // Empty trash: the reassuring copy, no "clear filters" button.
    expect(await screen.findByText('A lixeira está vazia')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Limpar filtros' })).not.toBeInTheDocument();

    await user.type(screen.getByPlaceholderText(/Buscar/i), 'zzz');

    expect(
      await screen.findByText(/Nenhum item excluído bate com esse filtro/),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Limpar filtros' })).toBeInTheDocument();
  });
});
