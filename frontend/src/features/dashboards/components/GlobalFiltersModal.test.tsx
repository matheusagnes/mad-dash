import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID, filterDef, layoutItem, makeDashboard } from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import { useEditorStore } from '../editor-store';
import { isWidgetItem, normalizeDoc } from '../lib/layout';
import type { DashboardUpdatePayload } from '../api';
import type { LayoutItem } from '../types';
import { GlobalFiltersModal } from './GlobalFiltersModal';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useEditorStore.setState({ dashboardUlid: null, draftLayout: null, editBackup: null });
});

const dashboard = makeDashboard({
  layout: [layoutItem('wsql'), layoutItem('wmodel', { y: 4 })],
  filters: [
    filterDef('country', {
      label: 'País',
      type: 'select',
      options: [{ value: 'BR', label: 'BR' }],
    }),
  ],
});

// Library summaries carry params (sql) and the dataset ref (model).
const library = [
  {
    ulid: 'wsql',
    name: 'SQL Sales',
    kind: 'sql',
    description: null,
    params: [
      { name: 'country', label: 'Country' },
      { name: 'status', label: 'Status', kind: 'select', multiple: true },
    ],
  },
  {
    ulid: 'wmodel',
    name: 'Model Rev',
    kind: 'model',
    description: null,
    dataset: { ulid: '01J0DS000000000000000000DS', name: 'Orders' },
    params: [],
  },
];

const orders = {
  ulid: '01J0DS000000000000000000DS',
  name: 'Orders',
  slug: 'orders',
  description: null,
  dataSource: { ulid: '01J0SRC0000000000000000001', name: 'main', engine: 'sqlite' },
  definition: {
    primary: 'o',
    tables: [{ alias: 'o', name: 'orders' }],
    joins: [],
    fields: [
      { name: 'country', label: 'Country', type: 'string', table: 'o', column: 'country' },
      { name: 'order_date', label: 'Order date', type: 'date', table: 'o', column: 'created_at' },
    ],
    metrics: [],
  },
  version: 1,
  status: 'active',
  updatedAt: null,
};

function useDefaultHandlers(onPatch?: (body: DashboardUpdatePayload) => void) {
  server.use(
    http.get('*/api/v1/widgets', () => HttpResponse.json({ data: library })),
    http.get('*/api/v1/widgets/:ulid', () =>
      HttpResponse.json({
        data: {
          ...library[0],
          spec: { params: [{ name: 'status', options: ['open', 'closed'], default: ['open'] }] },
        },
      }),
    ),
    http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [orders] })),
    http.get('*/api/v1/datasets/:ulid', () => HttpResponse.json({ data: orders })),
    http.patch('*/api/v1/dashboards/:ulid', async ({ request, params }) => {
      const body = (await request.json()) as DashboardUpdatePayload;
      expect(params.ulid).toBe(DASH_ULID);
      onPatch?.(body);
      return HttpResponse.json({ data: { ...dashboard, ...body } });
    }),
  );
}

function renderModal() {
  return renderWithProviders(
    <GlobalFiltersModal
      open
      onOpenChange={vi.fn()}
      dashboard={dashboard}
      doc={normalizeDoc(dashboard.layout)}
    />,
  );
}

describe('GlobalFiltersModal', () => {
  it('writes bindings through the matrix (param for sql, field for model) and saves them', async () => {
    let patchBody: DashboardUpdatePayload | null = null;
    useDefaultHandlers((body) => {
      patchBody = body;
    });
    const user = userEvent.setup();
    renderModal();

    // sql row: bind filter "country" to the declared param "status"
    const sqlCell = await screen.findByLabelText('country · SQL Sales');
    expect(within(sqlCell).getByRole('option', { name: 'status' })).toBeInTheDocument();
    await user.selectOptions(sqlCell, 'param:status');

    // model row: bind to a dataset field (options come from the dataset def)
    const modelCell = await screen.findByLabelText('country · Model Rev');
    await waitFor(() =>
      expect(within(modelCell).getByRole('option', { name: 'Country' })).toBeInTheDocument(),
    );
    await user.selectOptions(modelCell, 'field:country');

    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(patchBody).not.toBeNull());
    const body = patchBody as unknown as DashboardUpdatePayload;
    // The whole document goes back: tabs (none here) + every item.
    const saved = normalizeDoc(body.layout).items.filter(isWidgetItem);
    expect(saved[0].bindings).toEqual({ country: { target: 'param', param: 'status' } });
    expect(saved[1].bindings).toEqual({ country: { target: 'field', field: 'country' } });
    expect(body.filters?.map((f) => f.key)).toEqual(['country']);
  });

  it('offers "Ignorar" and clears a binding back to Auto', async () => {
    let patchBody: DashboardUpdatePayload | null = null;
    useDefaultHandlers((body) => {
      patchBody = body;
    });
    const user = userEvent.setup();
    renderModal();

    const sqlCell = await screen.findByLabelText('country · SQL Sales');
    await user.selectOptions(sqlCell, 'ignore');
    await user.selectOptions(sqlCell, 'auto');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(patchBody).not.toBeNull());
    const saved = normalizeDoc((patchBody as unknown as DashboardUpdatePayload).layout).items;
    expect((saved[0] as LayoutItem).bindings).toBeUndefined();
  });

  it('imports a detected param as a new filter via the footer chip', async () => {
    let patchBody: DashboardUpdatePayload | null = null;
    useDefaultHandlers((body) => {
      patchBody = body;
    });
    const user = userEvent.setup();
    renderModal();

    // "status" is declared by the sql widget but has no matching filter key;
    // "country" matches an existing filter, so it must NOT be offered.
    const chip = await screen.findByRole('button', { name: 'status' });
    expect(screen.queryByRole('button', { name: 'country' })).not.toBeInTheDocument();
    await user.click(chip);

    // imported: shows in the filter list and as a matrix column
    expect(await screen.findByText('status · Seleção')).toBeInTheDocument();
    expect(await screen.findByLabelText('status · SQL Sales')).toBeInTheDocument();
    // chip disappears once the key exists
    expect(screen.queryByRole('button', { name: 'status' })).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(patchBody).not.toBeNull());
    const filters = (patchBody as unknown as DashboardUpdatePayload).filters ?? [];
    expect(filters.map((f) => f.key)).toEqual(['country', 'status']);
    const status = filters[1];
    expect(status).toMatchObject({ type: 'select', multiple: true, default: 'open' });
    expect(status.options).toEqual([
      { value: 'open', label: 'open' },
      { value: 'closed', label: 'closed' },
    ]);
  });

  it('links a filter to another, and follows it when its key changes', async () => {
    let body: DashboardUpdatePayload | undefined;
    useDefaultHandlers((sent) => {
      body = sent;
    });
    const user = userEvent.setup();
    renderModal();
    await user.click(screen.getByRole('button', { name: 'Adicionar filtro' }));
    await user.selectOptions(screen.getByLabelText('Tipo'), 'select');
    await user.click(screen.getByRole('radio', { name: 'De um modelo' }));
    await screen.findByRole('option', { name: 'Orders' });
    await user.selectOptions(screen.getByLabelText('Modelo'), orders.ulid);
    await waitFor(() =>
      expect(within(screen.getByLabelText('Campo')).getAllByRole('option')).toHaveLength(3),
    );
    await user.selectOptions(screen.getByLabelText('Campo'), 'order_date');
    await user.selectOptions(screen.getByLabelText('País'), 'country');

    await user.click(screen.getByRole('button', { name: /^País/ }));
    await user.clear(await screen.findByDisplayValue('country'));
    await user.type(screen.getByLabelText('Chave'), 'pais');
    await user.click(screen.getByRole('switch', { name: 'Aplicar os filtros com um botão' }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(body).toBeDefined());
    expect(body?.filters?.[1].optionsSource).toEqual({
      dataset: orders.ulid,
      field: 'order_date',
      limit: 100,
      by: { pais: 'country' },
    });
    expect(normalizeDoc(body?.layout ?? []).manualFilters).toBe(true);
  });

  it('chooses which periods the charts may be grouped by', async () => {
    let body: DashboardUpdatePayload | undefined;
    useDefaultHandlers((sent) => {
      body = sent;
    });
    const user = userEvent.setup();
    renderModal();
    await user.click(screen.getByRole('button', { name: 'Adicionar filtro' }));
    await user.selectOptions(screen.getByLabelText('Tipo'), 'period');
    await user.click(screen.getByRole('checkbox', { name: 'Dia' }));
    await user.click(screen.getByRole('checkbox', { name: 'Ano' }));
    await user.selectOptions(screen.getByLabelText('Valor padrão'), 'Mês');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(body).toBeDefined());
    expect(body?.filters?.[1]).toMatchObject({ type: 'period', default: 'month' });
    expect(body?.filters?.[1].options?.map(({ value }) => value)).toEqual([
      'week',
      'month',
      'year',
    ]);
  });

  it('says where a filter is, what place it is and that it goes along', async () => {
    let body: DashboardUpdatePayload | undefined;
    useDefaultHandlers((sent) => {
      body = sent;
    });
    useEditorStore.getState().enterEdit(DASH_ULID, dashboard.layout);
    const user = userEvent.setup();
    renderModal();
    await screen.findByRole('option', { name: 'SQL Sales' });
    await user.selectOptions(screen.getByLabelText('Tipo'), 'location');
    await user.selectOptions(screen.getByLabelText('O que o lugar é'), 'state');
    await user.click(screen.getByRole('checkbox', { name: 'Múltiplo' }));
    await user.click(
      screen.getByRole('checkbox', { name: 'Levar a escolha para os outros painéis' }),
    );
    await user.selectOptions(screen.getByLabelText('Onde aparece'), 'wsql');
    await user.type(screen.getByLabelText('Grupo'), ' Onde ');
    await user.selectOptions(screen.getByLabelText('Onde ficam os filtros'), 'side');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(body).toBeDefined());
    expect(body?.filters?.[0]).toMatchObject({
      type: 'location',
      place: 'state',
      multiple: true,
      session: true,
      in: 'wsql',
      group: 'Onde',
    });
    expect(normalizeDoc(body?.layout).filterBar).toBe('side');
    // What the editor saves next has it too.
    await waitFor(() => expect(useEditorStore.getState().draftDoc().filterBar).toBe('side'));
  });
});
