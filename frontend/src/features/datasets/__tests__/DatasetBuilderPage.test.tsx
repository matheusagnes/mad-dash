/**
 * Create flows (MSW):
 * - tables: pick a connection, add both schema tables, accept the
 *   FK-suggested join with one click, save — and assert the POSTed
 *   definition JSON is exactly the canonical shape the backend persists.
 * - sql: /models/new?mode=sql → type SQL with :country → declare the
 *   detected param → probe scaffolds the fields from the returned columns →
 *   save posts the exact sql-mode definition. Monaco is mocked as a plain
 *   textarea (jsdom can neither load nor type into the real editor).
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { useModelStore } from '../model-store';
import { DatasetBuilderPage } from '../pages/DatasetBuilderPage';
import {
  DATASET_ULID,
  DS_ULID,
  makeDataset,
  makeDatasource,
  makeSchemaTables,
  makeSqlDataset,
  makeSqlDefinition,
} from './fixtures';

// ui-store (imported via SqlModelEditor) reads matchMedia at import time and
// jsdom has none — polyfill BEFORE modules load (vi.hoisted runs pre-import).
vi.hoisted(() => {
  if (typeof window !== 'undefined' && typeof window.matchMedia !== 'function') {
    window.matchMedia = ((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia;
  }
});

vi.mock('@/shared/ui/sql-editor', () => ({
  __esModule: true,
  default: ({
    value,
    onChange,
  }: {
    value?: string;
    onChange?: (value: string | undefined) => void;
  }) => (
    <textarea
      aria-label="sql-editor"
      value={value ?? ''}
      onChange={(event) => onChange?.(event.target.value)}
    />
  ),
}));

// jsdom has no ResizeObserver; Radix primitives expect one.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useModelStore.getState().init({});
});

function renderBuilder(initialEntry = '/models/new') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Routes>
          <Route path="/models/new" element={<DatasetBuilderPage />} />
          <Route path="/models/:ulid" element={<DatasetBuilderPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('DatasetBuilderPage', () => {
  it('creates a model: tables → FK-suggested join → save posts the definition JSON', async () => {
    const user = userEvent.setup();
    let createBody: Record<string, unknown> | null = null;

    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({
          data: { engine: 'mysql', tables: makeSchemaTables() },
          meta: { cached: true, introspectedAt: '2026-08-10T12:00:00Z', tablesCount: 2 },
        }),
      ),
      http.post('*/api/v1/datasets', async ({ request }) => {
        createBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: makeDataset() }, { status: 201 });
      }),
      http.get('*/api/v1/datasets/*', () => HttpResponse.json({ data: makeDataset() })),
    );

    renderBuilder();

    // Pick the connection — the schema loads and the Tables tab fills up.
    await screen.findByRole('option', { name: 'Produção' });
    await user.selectOptions(screen.getByLabelText('Conexão'), DS_ULID);
    await user.click(await screen.findByRole('button', { name: 'Adicionar orders' }));
    await user.click(screen.getByRole('button', { name: 'Adicionar customers' }));

    // Joins tab — the FK suggestion chip adds the join with one click.
    await user.click(screen.getByRole('tab', { name: 'Joins' }));
    await user.click(
      await screen.findByRole('button', { name: 'orders.customer_id → customers.id' }),
    );

    // Name it and save.
    await user.type(screen.getByLabelText('Nome do modelo'), 'Vendas');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(createBody).not.toBeNull());
    expect(createBody).toMatchObject({
      name: 'Vendas',
      description: null,
      dataSourceUlid: DS_ULID,
      definition: {
        primary: 'orders',
        tables: [
          { alias: 'orders', name: 'orders' },
          { alias: 'customers', name: 'customers' },
        ],
        joins: [
          {
            left: 'orders',
            right: 'customers',
            type: 'left',
            on: [{ left: 'customer_id', right: 'id' }],
          },
        ],
        metrics: [],
      },
    });

    // Auto-included column fields, with the duplicate `id` renamed.
    const definition = (createBody as unknown as { definition: { fields: Array<{ name: string }> } })
      .definition;
    expect(definition.fields.map((field) => field.name)).toEqual([
      'id',
      'customer_id',
      'total',
      'created_at',
      'customers_id',
      'name',
      'country',
    ]);
  });

  it('creates a SQL model: declare :country → probe scaffolds fields → save posts the sql definition', async () => {
    const user = userEvent.setup();
    const sql =
      'SELECT country, count(*) AS total FROM customers WHERE country = :country GROUP BY country';
    let probeBody: Record<string, unknown> | null = null;
    let createBody: Record<string, unknown> | null = null;

    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({
          data: { engine: 'mysql', tables: makeSchemaTables() },
          meta: { cached: true, introspectedAt: '2026-08-10T12:00:00Z', tablesCount: 2 },
        }),
      ),
      http.post('*/api/v1/datasets/probe', async ({ request }) => {
        probeBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({
          data: {
            columns: [
              { name: 'country', type: 'string' },
              { name: 'total', type: 'number' },
            ],
            rows: [['BR', 12]],
          },
          meta: { rowCount: 1, truncated: false, execMs: 5 },
        });
      }),
      http.post('*/api/v1/datasets', async ({ request }) => {
        createBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: makeSqlDataset() }, { status: 201 });
      }),
      http.get('*/api/v1/datasets/*', () => HttpResponse.json({ data: makeSqlDataset() })),
    );

    renderBuilder('/models/new?mode=sql');

    // The SQL tab is the default; its connection select replaces the header one.
    await screen.findByRole('option', { name: 'Produção' });
    await user.selectOptions(screen.getByLabelText('Conexão'), DS_ULID);

    // Type the base SQL (mocked Monaco = textarea) — the :country chip shows up.
    await user.click(screen.getByLabelText('sql-editor'));
    await user.paste(sql);
    await user.click(await screen.findByRole('button', { name: ':country' }));
    expect(screen.getByLabelText('Tipo de country')).toHaveValue('string');

    // Probe: sends the declared params, renders the sample grid.
    await user.click(screen.getByRole('button', { name: /Executar \/ Detectar campos/ }));
    await screen.findByText('BR');
    expect(probeBody).toEqual({
      dataSourceUlid: DS_ULID,
      sql,
      params: [{ name: 'country', type: 'string' }],
    });

    // The fields tab was scaffolded from the returned columns.
    await user.click(screen.getByRole('tab', { name: 'Campos' }));
    expect(screen.getByLabelText('Rótulo de country')).toHaveValue('Country');
    expect(screen.getByLabelText('Rótulo de total')).toHaveValue('Total');

    // Name it and save — the POSTed definition is exactly the sql-mode shape.
    await user.type(screen.getByLabelText('Nome do modelo'), 'Vendas SQL');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(createBody).not.toBeNull());
    expect(createBody).toEqual({
      name: 'Vendas SQL',
      description: null,
      dataSourceUlid: DS_ULID,
      definition: {
        base: 'sql',
        sql,
        params: [{ name: 'country', type: 'string' }],
        fields: [
          { name: 'country', label: 'Country', type: 'string', column: 'country' },
          { name: 'total', label: 'Total', type: 'number', column: 'total' },
        ],
        metrics: [],
      },
    });
  });

  it('opening a saved SQL model locks the sql mode and hydrates the draft', async () => {
    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({
          data: { engine: 'mysql', tables: makeSchemaTables() },
          meta: { cached: true, introspectedAt: '2026-08-10T12:00:00Z', tablesCount: 2 },
        }),
      ),
      http.get('*/api/v1/datasets/*', () => HttpResponse.json({ data: makeSqlDataset() })),
    );

    renderBuilder(`/models/${makeSqlDataset().ulid}`);

    // sql-mode tabs (no Tabelas/Joins), draft hydrated from the definition.
    expect(await screen.findByRole('tab', { name: 'SQL' })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Tabelas' })).not.toBeInTheDocument();
    expect(screen.getByLabelText('sql-editor')).toHaveValue(makeSqlDefinition().sql);
    expect(useModelStore.getState().mode).toBe('sql');
  });

  it('offers no copies of a model of the lake, which reads one already', async () => {
    const model = makeSqlDataset();
    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({ data: { engine: 'lake', tables: makeSchemaTables() }, meta: {} }),
      ),
      http.get('*/api/v1/datasets/*', () =>
        HttpResponse.json({
          data: { ...model, dataSource: { ...model.dataSource, engine: 'lake' } },
        }),
      ),
    );

    renderBuilder(`/models/${model.ulid}`);
    await screen.findByRole('tab', { name: 'SQL' });
    expect(screen.queryByRole('heading', { name: 'Materialização' })).not.toBeInTheDocument();
  });

  it('offers only the semantic types valid for the field type and stores the choice', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({
          data: { engine: 'mysql', tables: makeSchemaTables() },
          meta: { cached: true, introspectedAt: '2026-08-10T12:00:00Z', tablesCount: 2 },
        }),
      ),
    );

    const fieldNamed = (name: string) =>
      useModelStore.getState().definition.fields.find((field) => field.name === name);

    renderBuilder();

    await screen.findByRole('option', { name: 'Produção' });
    await user.selectOptions(screen.getByLabelText('Conexão'), DS_ULID);
    await user.click(await screen.findByRole('button', { name: 'Adicionar orders' }));
    await user.click(screen.getByRole('button', { name: 'Adicionar customers' }));
    await user.click(screen.getByRole('tab', { name: 'Campos' }));

    // number field → only the numeric semantics; string field → only the textual ones.
    const numberSelect = screen.getByLabelText('Tipo semântico de total');
    expect(within(numberSelect).getAllByRole('option').map((o) => o.textContent)).toEqual([
      'Sem tipo semântico',
      'moeda',
      'percentual',
      'quantidade',
      'duração',
    ]);
    const textSelect = screen.getByLabelText('Tipo semântico de country');
    expect(within(textSelect).getAllByRole('option').map((o) => o.textContent)).toEqual([
      'Sem tipo semântico',
      'país',
      'URL',
      'e-mail',
      'identificador',
    ]);
    // datetime carries no semantics in the contract — no picker at all.
    expect(screen.queryByLabelText('Tipo semântico de created_at')).not.toBeInTheDocument();

    // Choosing currency stores it and reveals the currency picker.
    await user.selectOptions(numberSelect, 'currency');
    expect(fieldNamed('total')).toMatchObject({
      semanticType: 'currency',
      formatOptions: { currency: 'BRL' },
    });
    await user.selectOptions(screen.getByLabelText('Moeda de total'), 'USD');
    expect(fieldNamed('total')).toMatchObject({ formatOptions: { currency: 'USD' } });

    // A textual semantic type never carries formatOptions.
    await user.selectOptions(textSelect, 'country');
    expect(fieldNamed('country')).toMatchObject({ semanticType: 'country' });
    expect(fieldNamed('country')).not.toHaveProperty('formatOptions');

    // Switching away from currency drops the currency; clearing deletes both
    // keys, so the wire definition omits them (never null / {}).
    await user.selectOptions(numberSelect, 'percent');
    expect(fieldNamed('total')).toMatchObject({ semanticType: 'percent' });
    expect(fieldNamed('total')).not.toHaveProperty('formatOptions');
    expect(screen.queryByLabelText('Moeda de total')).not.toBeInTheDocument();

    await user.selectOptions(numberSelect, '');
    expect(fieldNamed('total')).not.toHaveProperty('semanticType');
    expect(fieldNamed('total')).not.toHaveProperty('formatOptions');
  });

  it('carries the semantics of a sql-mode field into the POSTed definition', async () => {
    const user = userEvent.setup();
    let savedBody: Record<string, unknown> | null = null;

    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({
          data: { engine: 'mysql', tables: makeSchemaTables() },
          meta: { cached: true, introspectedAt: '2026-08-10T12:00:00Z', tablesCount: 2 },
        }),
      ),
      http.patch('*/api/v1/datasets/*', async ({ request }) => {
        savedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: makeSqlDataset() });
      }),
      http.get('*/api/v1/datasets/*', () => HttpResponse.json({ data: makeSqlDataset() })),
    );

    // Hydrate straight from a saved sql model so the fields tab has fields
    // without re-running the whole probe flow.
    renderBuilder(`/models/${makeSqlDataset().ulid}`);
    await user.click(await screen.findByRole('tab', { name: 'Campos' }));

    await user.selectOptions(screen.getByLabelText('Tipo semântico de total'), 'currency');
    await user.selectOptions(screen.getByLabelText('Moeda de total'), 'EUR');
    await user.selectOptions(screen.getByLabelText('Tipo semântico de country'), 'country');

    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() => expect(savedBody).not.toBeNull());

    // toWireDefinition strips only the `table: ''` sentinel — the new keys ride through.
    expect(
      (savedBody as unknown as { definition: { fields: unknown[] } }).definition.fields,
    ).toEqual([
      {
        name: 'country',
        label: 'Country',
        type: 'string',
        column: 'country',
        semanticType: 'country',
      },
      {
        name: 'total',
        label: 'Total',
        type: 'number',
        column: 'total',
        semanticType: 'currency',
        formatOptions: { currency: 'EUR' },
      },
    ]);
  });

  it('offers "Explorar este modelo" on a saved model, deep-linked by ulid', async () => {
    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({
          data: { engine: 'mysql', tables: makeSchemaTables() },
          meta: { cached: true, introspectedAt: '2026-08-10T12:00:00Z', tablesCount: 2 },
        }),
      ),
      http.get('*/api/v1/datasets/*', () => HttpResponse.json({ data: makeDataset() })),
    );

    renderBuilder(`/models/${DATASET_ULID}`);

    expect(await screen.findByRole('link', { name: 'Explorar este modelo' })).toHaveAttribute(
      'href',
      `/explore?model=${DATASET_ULID}`,
    );
  });

  it('has nothing to explore before the model exists', async () => {
    // The explorer seeds from a ulid it must be able to read back; /models/new
    // has none, so the action stays off the screen rather than dead-linking.
    server.use(
      http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [makeDatasource()] })),
      http.get(`*/api/v1/datasources/${DS_ULID}/schema`, () =>
        HttpResponse.json({
          data: { engine: 'mysql', tables: makeSchemaTables() },
          meta: { cached: true, introspectedAt: '2026-08-10T12:00:00Z', tablesCount: 2 },
        }),
      ),
    );

    renderBuilder('/models/new');

    expect(await screen.findByRole('button', { name: 'Salvar' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Explorar este modelo' })).toBeNull();
  });
});
