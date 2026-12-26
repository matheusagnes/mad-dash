/**
 * "Uso e dependências": the panel a dataset, connection or dashboard screen
 * mounts. One request answers both directions, so the assertions here are
 * about what the panel DERIVES from that one payload — and about the two
 * honesty signals it must never swallow (inferred edges, truncated graphs).
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { LineagePanel } from '../components/LineagePanel';
import { DATASET_ULID, makeGraph, renderWithProviders, WIDGET_ULID } from './test-utils';

const server = setupTestServer();
const GRAPH = '*/api/v1/lineage/graph';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function serve(payload: unknown, status = 200) {
  server.use(
    http.get(GRAPH, () =>
      status === 200 ? HttpResponse.json({ data: payload }) : new HttpResponse(null, { status }),
    ),
  );
}

describe('LineagePanel', () => {
  it('lists what is downstream, grouped by type and linked', async () => {
    serve(makeGraph());

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} />);

    expect(await screen.findByText('Receita por país')).toBeInTheDocument();
    expect(screen.getByText('Visão executiva')).toBeInTheDocument();

    // Group headers carry the type label, agreeing in number with the group.
    expect(screen.getByText('Análise')).toBeInTheDocument();
    expect(screen.getByText('Dashboard')).toBeInTheDocument();
    expect(screen.getByText('Assinatura')).toBeInTheDocument();

    expect(screen.getByRole('link', { name: 'Receita por país' })).toHaveAttribute(
      'href',
      `/widgets/${WIDGET_ULID}/edit`,
    );
  });

  it('never lists fields, metrics or tables as impact', async () => {
    serve(makeGraph());

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} />);

    await screen.findByText('Receita por país');
    expect(screen.queryByText('País')).not.toBeInTheDocument();
  });

  it('shows the upstream section collapsed, and opens it on click', async () => {
    serve(makeGraph());

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} />);

    expect(await screen.findByText('Depende de')).toBeInTheDocument();
    expect(screen.queryByText('Warehouse')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: /Conexões|Conexão/ }));
    expect(await screen.findByText('Warehouse')).toBeInTheDocument();
  });

  it('labels inferred links instead of presenting them as fact', async () => {
    serve(makeGraph());

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} />);

    expect(await screen.findByText(/inferid/i)).toBeInTheDocument();
  });

  it('says the graph was truncated when the server says so', async () => {
    serve(makeGraph({ truncated: true }));

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} />);

    expect(await screen.findByText(/Grafo truncado/i)).toBeInTheDocument();
  });

  it('is explicit that nothing depends on an unused object', async () => {
    serve(
      makeGraph({
        nodes: [],
        edges: [],
        counts: { upstream: 0, downstream: 0 },
      }),
    );

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} />);

    expect(await screen.findByText('Nada depende disto')).toBeInTheDocument();
  });

  it('reports an error rather than showing an empty panel', async () => {
    serve(null, 500);

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} />);

    expect(await screen.findByRole('alert')).toHaveTextContent(/dependências/i);
  });

  it('does not fetch at all while it is disabled', async () => {
    let calls = 0;
    server.use(
      http.get(GRAPH, () => {
        calls += 1;
        return HttpResponse.json({ data: makeGraph() });
      }),
    );

    renderWithProviders(<LineagePanel node={`dataset:${DATASET_ULID}`} enabled={false} />);

    await waitFor(() => expect(screen.getByTestId('lineage-panel')).toBeInTheDocument());
    expect(calls).toBe(0);
  });
});
