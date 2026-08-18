/**
 * The hand-rolled SVG map. What is worth pinning is the behaviour that makes
 * it readable at scale — layer collapsing, search, and never drawing an edge
 * to a node that is not on screen.
 */
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { LineageGraphView } from '../components/LineageGraphView';
import { makeGraph, renderWithProviders } from './test-utils';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function renderGraph(term = '') {
  const graph = makeGraph();
  return renderWithProviders(
    <LineageGraphView nodes={graph.nodes} edges={graph.edges} term={term} />,
  );
}

describe('LineageGraphView', () => {
  it('draws one labelled box per node and one path per edge', () => {
    const { container } = renderGraph();

    expect(container.querySelectorAll('svg > g rect')).toHaveLength(7);
    expect(container.querySelectorAll('path[d^="M "]')).toHaveLength(8);
    expect(screen.getByText('Vendas')).toBeInTheDocument();
  });

  it('marks inferred edges with a dashed stroke', () => {
    const { container } = renderGraph();

    expect(container.querySelectorAll('path[stroke-dasharray]')).toHaveLength(1);
  });

  it('collapses a whole layer, and its edges with it', async () => {
    const { container } = renderGraph();

    await userEvent.click(screen.getByRole('button', { name: /Origem/ }));

    expect(screen.queryByText('Warehouse')).not.toBeInTheDocument();
    // Every edge that touched the source layer is gone, not left dangling.
    expect(container.querySelectorAll('path[d^="M "]')).toHaveLength(5);
  });

  it('filters by name, accent-insensitively', () => {
    renderGraph('visao');

    expect(screen.getByText('Visão executiva')).toBeInTheDocument();
    expect(screen.queryByText('Vendas')).not.toBeInTheDocument();
  });

  it('says so when the search matches nothing', () => {
    renderGraph('zzzz');

    expect(screen.getByText(/Nenhum objeto corresponde/)).toBeInTheDocument();
  });
});
