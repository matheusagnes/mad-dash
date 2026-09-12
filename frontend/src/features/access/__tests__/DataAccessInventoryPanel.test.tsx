import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { DataAccessInventoryPanel } from '../components/DataAccessInventoryPanel';
import type { DataAccessInventory } from '../inventory';
const server = setupTestServer();
const path = '*/api/v1/organizations/current/data-access-inventory';
const fixture: DataAccessInventory = {
  enforced: false,
  activationAvailable: false,
  generatedAt: '2026-09-09T12:00:00Z',
  unavailableDestinations: 0,
  publicationIssues: [],
  connections: [
    {
      ulid: 'source',
      name: 'Sales database',
      engine: 'sqlite',
      resourceRestricted: true,
      review: 'unreviewed',
      managedStorage: false,
      models: [
        { ulid: 'model', name: 'Customer orders', sqlBased: false, tables: ['sales.orders'] },
      ],
      analyses: [{ ulid: 'analysis', name: 'Revenue query', kind: 'sql' }],
      publications: [
        {
          dashboardUlid: 'dashboard',
          name: 'Quarterly sales',
          version: 2,
          current: false,
          incomplete: false,
          analyses: 1,
          sqlAnalyses: 1,
          tables: ['history.orders'],
          publicLinks: 0,
          embedTokens: 2,
          subscriptions: 0,
        },
      ],
    },
    {
      ulid: 'other',
      name: 'Support database',
      engine: 'pgsql',
      resourceRestricted: false,
      review: 'stale',
      managedStorage: false,
      models: [],
      analyses: [],
      publications: [],
    },
  ],
};
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('data access planning inventory', () => {
  it('searches tables and shows frozen dependencies with resource links', async () => {
    server.use(http.get(path, () => HttpResponse.json({ data: fixture })));
    const user = userEvent.setup();
    renderWithProviders(<DataAccessInventoryPanel />);
    await screen.findByRole('link', { name: 'Sales database' });
    await user.type(screen.getByRole('textbox', { name: /Buscar conexão/ }), 'sales.orders');
    expect(screen.queryByRole('link', { name: 'Support database' })).not.toBeInTheDocument();
    await user.click(screen.getByText('Ver dependências e impacto'));
    expect(screen.getByRole('link', { name: 'Customer orders' })).toHaveAttribute(
      'href',
      '/models/model',
    );
    expect(screen.getByRole('link', { name: 'Revenue query' })).toHaveAttribute(
      'href',
      '/widgets/analysis',
    );
    expect(screen.getByRole('link', { name: 'Quarterly sales' })).toHaveAttribute(
      'href',
      '/dashboards/dashboard/versions',
    );
    expect(screen.getByText(/Versão fixada em incorporação/)).toBeInTheDocument();
    expect(
      screen.getByText(/0 links públicos · 2 incorporações · 0 assinaturas/),
    ).toBeInTheDocument();
    expect(screen.getByText(/SQL: indisponível/)).toBeInTheDocument();
    await user.clear(screen.getByRole('textbox', { name: /Buscar conexão/ }));
    await user.type(screen.getByRole('textbox', { name: /Buscar conexão/ }), 'history.orders');
    expect(screen.getByRole('link', { name: 'Sales database' })).toBeInTheDocument();
    expect(screen.getByText('Tabelas nesta versão: history.orders')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Ativar/ })).not.toBeInTheDocument();
  });
  it('shows incomplete publications when every source has disappeared', async () => {
    server.use(
      http.get(path, () =>
        HttpResponse.json({
          data: {
            ...fixture,
            connections: [],
            unavailableDestinations: 2,
            publicationIssues: [
              {
                dashboardUlid: 'broken',
                name: 'Broken report',
                version: 3,
                reason: 'missing_dependency',
                publicLinks: 1,
                embedTokens: 0,
                subscriptions: 0,
              },
            ],
          },
        }),
      ),
    );
    renderWithProviders(<DataAccessInventoryPanel />);
    const issues = await screen.findByRole('region', {
      name: 'Publicações que precisam de atenção',
    });
    expect(within(issues).getByRole('link', { name: 'Broken report' })).toHaveAttribute(
      'href',
      '/dashboards/broken/versions',
    );
    expect(within(issues).getByText(/2 destinos ativos/)).toBeInTheDocument();
    expect(screen.getByText(/Nenhuma conexão cadastrada/)).toBeInTheDocument();
  });
  it('recovers from a failed request with a fresh inventory', async () => {
    let fail = true;
    server.use(
      http.get(path, () =>
        fail
          ? HttpResponse.json({ message: 'Unavailable' }, { status: 503 })
          : HttpResponse.json({ data: fixture }),
      ),
    );
    renderWithProviders(<DataAccessInventoryPanel />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível atualizar');
    fail = false;
    await userEvent.setup().click(screen.getByRole('button', { name: 'Atualizar inventário' }));
    expect(await screen.findByRole('link', { name: 'Sales database' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });
});
