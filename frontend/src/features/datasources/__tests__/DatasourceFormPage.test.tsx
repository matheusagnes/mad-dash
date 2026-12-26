import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useCurrentRole } from '@/features/organizations/queries';
import { setupTestServer } from '@/test/msw';
import { DatasourceFormPage } from '../pages/DatasourceFormPage';
import { ConnectionForm } from '../components/ConnectionForm';
import { TestConnectionPanel } from '../components/TestConnectionPanel';
import { makeDatasource } from './fixtures';

vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: vi.fn() }));
vi.mock('../components/ConnectionForm', () => ({
  ConnectionForm: vi.fn(() => <input aria-label="connection editor" />),
}));
vi.mock('../components/TestConnectionPanel', () => ({
  TestConnectionPanel: vi.fn(() => <button>test connection</button>),
}));
vi.mock('../components/SchemaTree', () => ({ SchemaTree: () => <div>readable tables</div> }));
vi.mock('@/features/lineage/components/LineagePanel', () => ({
  LineagePanel: () => <div>readable dependencies</div>,
}));
vi.mock('@/features/settings/components/DataSourceCacheSection', () => ({
  DataSourceCacheSection: () => null,
}));
vi.mock('@/features/access/components/AccessSection', () => ({ AccessSection: () => null }));

const connection = makeDatasource();
const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(useCurrentRole).mockReturnValue({
    role: 'viewer',
    isAdmin: false,
    can: () => false,
    isPending: false,
  });
  server.use(
    http.get(`*/api/v1/datasources/${connection.ulid}`, () =>
      HttpResponse.json({ data: connection }),
    ),
  );
});

function renderPage(route = `/connections/${connection.ulid}`) {
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path="/connections" element={<div>connection library</div>} />
          <Route path="/connections/new" element={<DatasourceFormPage />} />
          <Route path="/connections/:ulid" element={<DatasourceFormPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('Connection routes by role', () => {
  it('uses a readable fallback for legacy or unrecognized connection status values', async () => {
    server.use(
      http.get(`*/api/v1/datasources/${connection.ulid}`, () =>
        HttpResponse.json({ data: { ...connection, status: 'ok' } }),
      ),
    );
    renderPage();
    expect(await screen.findByText('Não verificada')).toBeVisible();
    expect(screen.queryByText('status.ok')).not.toBeInTheDocument();
  });
  it('opens saved connections as readable tables and dependencies without mounting authoring panels', async () => {
    renderPage();
    expect(await screen.findByRole('heading', { name: connection.name })).toBeVisible();
    expect(screen.getByText('readable tables')).toBeVisible();
    expect(screen.getByText('readable dependencies')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Excluir' })).not.toBeInTheDocument();
    expect(ConnectionForm).not.toHaveBeenCalled();
    expect(TestConnectionPanel).not.toHaveBeenCalled();
  });

  it('redirects a viewer creation bookmark before the form mounts', async () => {
    renderPage('/connections/new');
    expect(await screen.findByText('connection library')).toBeVisible();
    expect(ConnectionForm).not.toHaveBeenCalled();
  });

  it('waits for membership before showing the creation form', () => {
    vi.mocked(useCurrentRole).mockReturnValue({
      role: null,
      isAdmin: false,
      can: () => false,
      isPending: true,
    });
    renderPage('/connections/new');
    expect(ConnectionForm).not.toHaveBeenCalled();
    expect(screen.queryByText('connection library')).not.toBeInTheDocument();
  });

  it('lets editors configure and test connections without offering deletion', async () => {
    vi.mocked(useCurrentRole).mockReturnValue({
      role: 'editor',
      isAdmin: false,
      can: () => false,
      isPending: false,
    });
    renderPage();
    expect(await screen.findByRole('textbox', { name: 'connection editor' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'test connection' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Excluir' })).not.toBeInTheDocument();
  });

  it.each(['admin', 'owner'] as const)('allows %s to reach deletion', async (role) => {
    vi.mocked(useCurrentRole).mockReturnValue({
      role,
      isAdmin: true,
      can: () => true,
      isPending: false,
    });
    renderPage();
    expect(await screen.findByRole('button', { name: 'Excluir' })).toBeVisible();
  });
});
