import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { LineageGraphView } from '../components/LineageGraphView';
import { makeGraph, renderWithProviders } from './test-utils';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

function Page({ term }: { term: string }) {
  const { nodes, edges } = makeGraph();
  const [chosen, setChosen] = useState<string | null>(null);
  return (
    <LineageGraphView
      nodes={nodes}
      edges={edges}
      term={term}
      chosen={chosen}
      onChoose={setChosen}
    />
  );
}
const show = (term = '') => renderWithProviders(<Page term={term} />);
const object = (name: string) => screen.queryByRole('button', { name });
const choose = (name: string) => userEvent.click(screen.getByRole('button', { name }));

describe('LineageGraphView', () => {
  it('opens closed, and shows the fields of a model that is opened', async () => {
    const { container } = show();
    expect(object('Vendas')).toBeInTheDocument();
    expect(object('Visão executiva')).toBeInTheDocument();
    expect(object('País')).not.toBeInTheDocument();

    const inside = screen.getByRole('button', { name: /^O que há em Vendas/ });
    expect(inside).toHaveAttribute('aria-expanded', 'false');
    inside.focus();
    await userEvent.keyboard('{Enter}');
    expect(object('País')).toBeInTheDocument();
    expect(container.querySelectorAll('path').length).toBeGreaterThan(0);

    await choose('Fechar tudo');
    expect(object('País')).not.toBeInTheDocument();
  });

  it('keeps bright only the path of the chosen object, until Escape', async () => {
    const { container } = show();
    await choose('Visão executiva');
    expect(object('Visão executiva')).toHaveAttribute('aria-pressed', 'true');
    expect(container.querySelector('.stroke-primary')).not.toBeNull();
    await userEvent.keyboard('{Escape}');
    expect(object('Visão executiva')).toHaveAttribute('aria-pressed', 'false');
    expect(container.querySelector('.stroke-primary')).toBeNull();
  });

  it('has the same as lists, which leave out what is not on the path', async () => {
    const { container } = show();
    await choose('Lista');
    expect(container.querySelector('svg path[stroke-width="1"]')).toBeNull();
    const models = screen.getByRole('region', { name: 'Modelos' });
    expect(within(models).getByRole('button', { name: /^Vendas/ })).toBeInTheDocument();
    await userEvent.click(within(models).getByRole('button', { name: /^Vendas/ }));
    expect(screen.getByRole('region', { name: 'Visualizações' })).toHaveTextContent(
      'Visão executiva',
    );
  });

  it('finds what is closed, accent-insensitively, and says when there is nothing', () => {
    const { unmount } = show('pais');
    expect(object('País')).toBeInTheDocument();
    // It holds an analysis that was found. The connection holds none.
    expect(object('Visão executiva')).toBeInTheDocument();
    expect(object('Warehouse')).not.toBeInTheDocument();
    unmount();
    show('zzzz');
    expect(screen.getByText(/Nenhum objeto corresponde/)).toBeInTheDocument();
  });
});
