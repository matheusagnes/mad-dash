import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { membership } from '@/test/membership';
import { DatasetBuilderPage } from '../pages/DatasetBuilderPage';
import { DatasetPage } from '../pages/DatasetPage';
import { DATASET_ULID, makeDataset, makeDefinition, makeSqlDataset } from './fixtures';

vi.mock('../pages/DatasetBuilderPage', () => ({
  DatasetBuilderPage: vi.fn(() => <div>model editor</div>),
}));
const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('viewer') })),
  http.get('*/api/v1/lineage/graph', () =>
    HttpResponse.json({
      data: { nodes: [], edges: [], truncated: false, counts: { downstream: {}, upstream: {} } },
    }),
  ),
  http.get(`*/api/v1/datasets/${DATASET_ULID}`, () => HttpResponse.json({ data: makeDataset() })),
);
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  vi.clearAllMocks();
});

function renderPage(route = `/models/${DATASET_ULID}`) {
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path="/models" element={<div>model library</div>} />
          <Route path="/models/new" element={<DatasetPage />} />
          <Route path="/models/:ulid" element={<DatasetPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('Model reading', () => {
  it('explains metric filters and lets a reader search fields without mounting the editor', async () => {
    const definition = makeDefinition({
      metrics: [
        {
          name: 'revenue',
          label: 'Receita Brasil',
          agg: 'sum',
          field: 'total',
          filter: [{ field: 'country', op: '=', value: 'BR' }],
        },
      ],
    });
    server.use(
      http.get(`*/api/v1/datasets/${DATASET_ULID}`, () =>
        HttpResponse.json({ data: makeDataset({ definition }) }),
      ),
    );
    renderPage();
    expect(await screen.findByRole('heading', { name: 'Receita Brasil' })).toBeVisible();
    expect(screen.getByText('Soma · Total')).toBeVisible();
    expect(screen.getByText('Country = "BR"')).toBeVisible();
    expect(DatasetBuilderPage).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Salvar' })).not.toBeInTheDocument();
    await userEvent
      .setup()
      .type(screen.getByRole('textbox', { name: 'Buscar campos, métricas e segmentos' }), 'country');
    expect(screen.getByText('Country', { exact: true })).toBeVisible();
    expect(screen.queryByText('Total', { exact: true })).not.toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Receita Brasil' })).not.toBeInTheDocument();
  });

  it('describes SQL-based models without displaying a SQL editor or base query', async () => {
    const dataset = makeSqlDataset();
    server.use(
      http.get(`*/api/v1/datasets/${DATASET_ULID}`, () => HttpResponse.json({ data: dataset })),
    );
    renderPage();
    expect(await screen.findByRole('heading', { name: dataset.name })).toBeVisible();
    expect(screen.getByRole('heading', { name: 'Orders' })).toBeVisible();
    expect(screen.queryByText(/SELECT country/)).not.toBeInTheDocument();
    expect(DatasetBuilderPage).not.toHaveBeenCalled();
  });

  it('redirects reader creation bookmarks to the model library', async () => {
    renderPage('/models/new?mode=sql');
    expect(await screen.findByText('model library')).toBeVisible();
    expect(DatasetBuilderPage).not.toHaveBeenCalled();
  });

  it('shows an actionable missing-model state without starting authoring', async () => {
    server.use(
      http.get(`*/api/v1/datasets/${DATASET_ULID}`, () =>
        HttpResponse.json(
          { error: { code: 'http.not_found', message: 'Not found' } },
          { status: 404 },
        ),
      ),
    );
    renderPage();
    expect(await screen.findByRole('alert')).toHaveTextContent('Modelo não encontrado.');
    expect(screen.getByRole('link', { name: 'Voltar aos modelos' })).toHaveAttribute(
      'href',
      '/models',
    );
    expect(DatasetBuilderPage).not.toHaveBeenCalled();
  });

  it.each(['editor', 'admin', 'owner'] as const)('preserves editing for %s', async (role) => {
    server.use(http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership(role) })));
    renderPage();
    expect(await screen.findByText('model editor')).toBeVisible();
  });
});

it('opens the dictionary for an editor with only view access to the collection', async () => {
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('editor') })),
    http.get(`*/api/v1/datasets/${DATASET_ULID}`, () =>
      HttpResponse.json({
        data: makeDataset({ permissions: { canEdit: false, canManageAccess: false } }),
      }),
    ),
  );
  renderPage();
  expect(await screen.findByRole('textbox', { name: 'Buscar campos, métricas e segmentos' })).toBeVisible();
  expect(DatasetBuilderPage).not.toHaveBeenCalled();
});
