/**
 * Model-kind Tier A preview over MSW: mounting the shared preview hook with a
 * runnable model draft POSTs /widgets/preview with the EXACT body contract —
 * {datasetUlid, kind:'model', spec:{query, params?, display}} — and renders
 * the returned block.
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
  useBuilderStore.getState().init({ kind: 'model', datasetUlid: DATASET_ULID });
});

function Harness() {
  const preview = useTierAPreview();
  return <PreviewStage preview={preview} emptyDescriptionKey="preview.modelEmptyDescription" />;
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

describe('model-kind Tier A preview', () => {
  it('POSTs the canonical model preview body and renders the block', async () => {
    let body: unknown = null;
    server.use(
      http.post('*/api/v1/widgets/preview', async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({
          data: {
            block: {
              type: 'table',
              columns: [
                { key: 'd0', label: 'País' },
                { key: 'm0', label: 'Receita' },
              ],
              rows: [{ d0: 'BR', m0: 1234 }],
            },
            columns: [
              { name: 'd0', type: 'string', ref: 'country', label: 'País' },
              { name: 'm0', type: 'number', ref: 'revenue', label: 'Receita' },
            ],
          },
          meta: {
            rowCount: 1,
            truncated: false,
            execMs: 5,
            cache: 'miss',
            generatedAt: '2026-08-16T12:00:00Z',
            warnings: [],
          },
        });
      }),
    );

    // A full model draft BEFORE mount: dims + metric + filters + sort + top-N.
    const store = useBuilderStore.getState();
    store.addDimension('country');
    store.addModelMetric('revenue');
    store.addModelFilter('total', 'number');
    const gt = useBuilderStore.getState().draft.model.filters[0].id;
    store.updateModelFilter(gt, { op: '>', value: '100' });
    store.addModelFilter('order_date', 'date');
    const ranged = useBuilderStore.getState().draft.model.filters[1].id;
    store.updateModelFilter(ranged, { op: 'between', useParam: true, param: 'date_range' });
    store.setModelOrderBy([{ ref: 'revenue', dir: 'desc' }]);
    store.setLimit(12);

    renderHarness();

    await waitFor(() => expect(body).not.toBeNull());
    expect(body).toEqual({
      datasetUlid: DATASET_ULID,
      kind: 'model',
      spec: {
        query: {
          dimensions: [{ field: 'country' }],
          metrics: ['revenue'],
          filters: [
            { field: 'total', op: '>', value: 100 },
            { field: 'order_date', op: 'between', param: 'date_range' },
          ],
          orderBy: [{ ref: 'revenue', dir: 'desc' }],
          limit: 12,
        },
        params: [{ name: 'date_range' }],
        display: { type: 'table', style: {} },
      },
    });

    // The block landed on screen (Tier B pass-through for the same type).
    expect(await screen.findByText('BR')).toBeInTheDocument();
    expect(screen.getByText('País')).toBeInTheDocument();
  });

  it('does not fire while the draft is not runnable (no dims, no metrics)', async () => {
    let called = false;
    server.use(
      http.post('*/api/v1/widgets/preview', () => {
        called = true;
        return HttpResponse.json({ data: { block: null, columns: [] }, meta: {} });
      }),
    );

    renderHarness();

    // The model empty state shows instead of a request.
    expect(
      await screen.findByText(ptBR.builder.preview.modelEmptyDescription),
    ).toBeInTheDocument();
    expect(called).toBe(false);
  });
});
