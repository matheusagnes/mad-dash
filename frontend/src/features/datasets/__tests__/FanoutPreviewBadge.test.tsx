/**
 * The preview's fan-out trust signal: a calm badge naming what the compiler
 * deduplicated, or an amber note when the model still lacks the key that
 * would let it. Driven purely by `meta.fanoutSafe` / `meta.dedupedAliases` —
 * the SQL never reaches the client.
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DatasetPreviewPane } from '../components/DatasetPreviewPane';
import { useModelStore } from '../model-store';
import { DATASET_ULID } from './fixtures';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useModelStore.getState().init({ dataSourceUlid: 'ds' });
  useModelStore.getState().commit({
    fields: [{ name: 'product', label: 'Produto', type: 'string', table: 'i', column: 'product' }],
    metrics: [{ name: 'revenue', label: 'Receita', agg: 'sum', field: 'total' }],
  });
});

function renderPane() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <DatasetPreviewPane datasetUlid={DATASET_ULID} />
    </QueryClientProvider>,
  );
}

function previewMeta(meta: Record<string, unknown>) {
  server.use(
    http.post(`*/api/v1/datasets/${DATASET_ULID}/preview`, () =>
      HttpResponse.json({
        data: { columns: ['Produto', 'Receita'], rows: [['Café', 120.5]] },
        meta: { rowCount: 1, truncated: false, execMs: 4, warnings: [], ...meta },
      }),
    ),
  );
}

async function runPreview() {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Receita' }));
  await user.click(screen.getByRole('button', { name: /Executar|Rodar|Executando/ }));
}

describe('DatasetPreviewPane fan-out badge', () => {
  it('celebrates a deduplicated aggregation, naming the aliases', async () => {
    previewMeta({ fanoutSafe: true, dedupedAliases: ['o'] });
    renderPane();
    await runPreview();

    const badge = await screen.findByText('Agregação segura contra duplicação');
    expect(badge.closest('span')).toHaveAttribute(
      'title',
      expect.stringContaining('o'),
    );
  });

  it('says so plainly when the model can still duplicate', async () => {
    previewMeta({ fanoutSafe: false, dedupedAliases: [], warnings: ['fanout'] });
    renderPane();
    await runPreview();

    expect(await screen.findByText(/Pode duplicar/i)).toBeInTheDocument();
    expect(screen.queryByText('Agregação segura contra duplicação')).not.toBeInTheDocument();
  });

  it('stays quiet when there is nothing to say (no join, nothing deduplicated)', async () => {
    previewMeta({ fanoutSafe: true, dedupedAliases: [] });
    renderPane();
    await runPreview();

    await screen.findByRole('table');
    expect(screen.queryByText('Agregação segura contra duplicação')).not.toBeInTheDocument();
    expect(screen.queryByText(/Pode duplicar/i)).not.toBeInTheDocument();
  });
});
