/**
 * Pivot-kind Tier A preview over MSW: mounting the shared preview hook with a
 * runnable pivot draft POSTs /widgets/preview with the EXACT body contract —
 * {datasetUlid, kind:'pivot', spec:{pivot:{rows,cols,values,options,filters},
 * params?}} — and renders the returned PivotBlock through BlockRenderer
 * (PivotTable with its sticky axes).
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import ptBR from '@/app/i18n/pt-BR.json';
import { setupTestServer } from '@/test/msw';
import { DATASET_ULID } from '../../__tests__/model-fixtures';
import { useBuilderStore } from '../../builder-store';
import { PreviewStage, useTierAPreview } from '../PreviewStage';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'pivot', datasetUlid: DATASET_ULID });
});

function Harness() {
  const preview = useTierAPreview();
  return <PreviewStage preview={preview} emptyDescriptionKey="preview.pivotEmptyDescription" />;
}

function renderHarness() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <Harness />
    </QueryClientProvider>,
  );
}

describe('pivot-kind Tier A preview', () => {
  it('POSTs the canonical pivot preview body and renders the PivotTable', async () => {
    let body: unknown = null;
    server.use(
      http.post('*/api/v1/widgets/preview', async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({
          data: {
            block: {
              type: 'pivot',
              rowFields: ['País'],
              colFields: ['Trimestre'],
              rowHeaders: [['BR'], ['AR']],
              colHeaders: [['T1/2026'], ['T2/2026']],
              measures: [{ key: 'revenue', label: 'Receita' }],
              cells: [
                [1234, 567],
                [89, null],
              ],
              grandTotal: [1890],
            },
            columns: [],
          },
          meta: {
            rowCount: 2,
            truncated: false,
            execMs: 7,
            cache: 'miss',
            generatedAt: '2026-08-16T12:00:00Z',
            warnings: [],
          },
        });
      }),
    );

    // A full pivot draft BEFORE mount: rows + bucketed col + value + option +
    // filter — every piece of the wire contract in one body.
    const store = useBuilderStore.getState();
    store.addPivotAxisField('rows', 'country');
    store.addPivotAxisField('cols', 'order_date', { bucket: 'quarter' });
    store.addPivotValue('revenue');
    store.setPivotOption('rowSubtotals', true);
    store.addPivotFilter('total', 'number');
    const filterId = useBuilderStore.getState().draft.pivot.filters[0].id;
    store.updatePivotFilter(filterId, { op: '>', value: '100' });

    renderHarness();

    await waitFor(() => expect(body).not.toBeNull());
    expect(body).toEqual({
      datasetUlid: DATASET_ULID,
      kind: 'pivot',
      spec: {
        pivot: {
          rows: [{ field: 'country' }],
          cols: [{ field: 'order_date', bucket: 'quarter' }],
          values: [{ metric: 'revenue' }],
          options: {
            rowTotals: true,
            colTotals: true,
            grandTotal: true,
            rowSubtotals: true,
          },
          filters: [{ field: 'total', op: '>', value: 100 }],
        },
      },
    });

    // The PivotBlock landed on screen through BlockRenderer → PivotTable.
    expect(await screen.findByText('BR')).toBeInTheDocument();
    expect(screen.getByText('T1/2026')).toBeInTheDocument();
    expect(screen.getByText('1.234')).toBeInTheDocument(); // pt-BR formatted cell
  });

  it('does not fire below the gate (needs ≥1 row AND ≥1 value)', async () => {
    let called = false;
    server.use(
      http.post('*/api/v1/widgets/preview', () => {
        called = true;
        return HttpResponse.json({ data: { block: null, columns: [] }, meta: {} });
      }),
    );

    // A value alone is not runnable — the pivot empty state shows instead.
    useBuilderStore.getState().addPivotValue('revenue');
    renderHarness();

    expect(
      await screen.findByText(ptBR.builder.preview.pivotEmptyDescription),
    ).toBeInTheDocument();
    expect(called).toBe(false);
  });
});
