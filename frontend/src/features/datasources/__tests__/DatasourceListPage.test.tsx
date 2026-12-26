import { screen } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DatasourceListPage } from '../pages/DatasourceListPage';
import { makeDatasource } from './fixtures';
import { renderWithProviders } from './test-utils';
import { useCurrentRole } from '@/features/organizations/queries';

vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: vi.fn() }));

beforeEach(() => {
  vi.mocked(useCurrentRole).mockReturnValue({
    role: 'editor',
    isAdmin: false,
    can: () => false,
    isPending: false,
  });
});

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('DatasourceListPage', () => {
  it('keeps the viewer empty state free of actions that require an editor', async () => {
    vi.mocked(useCurrentRole).mockReturnValue({
      role: 'viewer',
      isAdmin: false,
      can: () => false,
      isPending: false,
    });
    server.use(http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [] })));
    renderWithProviders(<DatasourceListPage />);
    expect(await screen.findByText('Nenhuma conexão')).toBeInTheDocument();
    expect(screen.getByText(/Peça a um administrador/)).toBeVisible();
    expect(
      screen.queryByRole('link', { name: /Conectar banco|Nova conexão/ }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Enviar planilha/ })).not.toBeInTheDocument();
  });

  it('keeps allowed connections reachable for readers', async () => {
    vi.mocked(useCurrentRole).mockReturnValue({
      role: 'viewer',
      isAdmin: false,
      can: () => false,
      isPending: false,
    });
    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
    );
    renderWithProviders(<DatasourceListPage />);
    expect(await screen.findByRole('link', { name: /Produção/ })).toHaveAttribute(
      'href',
      '/connections/01J00000000000000000000001',
    );
    expect(screen.queryByRole('button', { name: /Enviar planilha/ })).not.toBeInTheDocument();
  });
  it('renders a card per datasource from the API', async () => {
    server.use(
      http.get('*/api/v1/datasources', () =>
        HttpResponse.json({
          data: [
            makeDatasource(),
            makeDatasource({
              ulid: '01J00000000000000000000002',
              name: 'Analytics',
              engine: 'pgsql',
              host: 'pg.internal',
              port: 5432,
              database: 'analytics',
              status: 'offline',
              serverVersion: null,
              lastCheckedAt: null,
            }),
          ],
        }),
      ),
    );

    renderWithProviders(<DatasourceListPage />);

    expect(await screen.findByText('Produção')).toBeInTheDocument();
    expect(screen.getByText('Analytics')).toBeInTheDocument();

    // Per-engine badges and the host/database line
    expect(screen.getByText('MySQL')).toBeInTheDocument();
    expect(screen.getByText('PostgreSQL')).toBeInTheDocument();
    expect(screen.getByText('db.acme.com:3306/shop')).toBeInTheDocument();
    expect(screen.getByText('pg.internal:5432/analytics')).toBeInTheDocument();

    // Last-checked stamps (one tested, one never)
    expect(screen.getByText('Nunca testada')).toBeInTheDocument();

    // Cards link to the edit page
    expect(screen.getByRole('link', { name: /Produção/ })).toHaveAttribute(
      'href',
      '/connections/01J00000000000000000000001',
    );
  });

  it('marks a restricted connector with a lock', async () => {
    server.use(
      http.get('*/api/v1/datasources', () =>
        HttpResponse.json({
          data: [
            makeDatasource({ restricted: true }),
            makeDatasource({
              ulid: '01J00000000000000000000002',
              name: 'Analytics',
              restricted: false,
            }),
          ],
        }),
      ),
    );

    renderWithProviders(<DatasourceListPage />);

    // Exactly one lock — everything the list carries is already visible to the
    // caller, so the lock means "not everyone here sees this".
    expect(await screen.findByText('Produção')).toBeInTheDocument();
    expect(screen.getAllByLabelText('Acesso restrito')).toHaveLength(1);
  });

  it('renders the empty state with CTA when there are no datasources', async () => {
    server.use(http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [] })));

    renderWithProviders(<DatasourceListPage />);

    expect(await screen.findByText('Nenhuma conexão')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Conecte o seu banco de dados, ou envie uma planilha, para começar a consultar.',
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Conectar banco' })).toBeInTheDocument();
    // …plus the "why would I want one" sentence and the cheaper way in: a
    // spreadsheet needs no host, no port and no credentials.
    expect(screen.getByText(/Uma conexão é o acesso de leitura ao seu banco/)).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /Enviar planilha/ }).length).toBeGreaterThan(1);
  });
});
