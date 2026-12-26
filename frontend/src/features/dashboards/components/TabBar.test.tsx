import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '../__tests__/test-utils';
import { TabBar } from './TabBar';
import type { DashboardTab } from '../types';

const tabs: DashboardTab[] = [
  { id: 't1', title: 'Visão geral' },
  { id: 't2', title: 'Detalhe' },
];

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('TabBar — read-only (view page / embed parity)', () => {
  it('renders nothing for a tab-less document', () => {
    const { container } = renderWithProviders(
      <TabBar tabs={[]} activeTabId={null} onSelect={vi.fn()} />,
    );
    expect(container).toBeEmptyDOMElement();
  });

  it('marks the active tab and reports selection', async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TabBar tabs={tabs} activeTabId="t1" onSelect={onSelect} />);

    const [first, second] = screen.getAllByRole('tab');
    expect(first).toHaveAttribute('aria-selected', 'true');
    expect(second).toHaveAttribute('aria-selected', 'false');

    await user.click(second);
    expect(onSelect).toHaveBeenCalledWith('t2');
  });

  it('offers no editing affordance without the edit handlers', () => {
    renderWithProviders(<TabBar tabs={tabs} activeTabId="t1" onSelect={vi.fn()} />);
    expect(screen.queryByLabelText('Renomear aba')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Nova aba' })).not.toBeInTheDocument();
  });

  it('falls back to a positional label for an untitled tab', () => {
    renderWithProviders(
      <TabBar tabs={[{ id: 't1', title: '' }]} activeTabId="t1" onSelect={vi.fn()} />,
    );
    expect(screen.getByRole('tab', { name: 'Aba 1' })).toBeInTheDocument();
  });
});

describe('TabBar — editor', () => {
  const editable = (activeTabId: string, handlers: Partial<Record<string, unknown>> = {}) =>
    renderWithProviders(
      <TabBar
        tabs={tabs}
        activeTabId={activeTabId}
        onSelect={vi.fn()}
        onAdd={vi.fn()}
        onRename={vi.fn()}
        onRemove={vi.fn()}
        onMove={vi.fn()}
        {...handlers}
      />,
    );

  it('is no list of tabs, which may hold nothing but tabs', () => {
    editable('t1');
    expect(screen.queryByRole('tablist')).not.toBeInTheDocument();
    const [first, second] = tabs.map((tab) => screen.getByRole('button', { name: tab.title }));
    expect(first).toHaveAttribute('aria-pressed', 'true');
    expect(second).toHaveAttribute('aria-pressed', 'false');
  });

  it('shows controls only for the ACTIVE tab', () => {
    editable('t1');
    // One pencil / ✕ pair, not one per tab.
    expect(screen.getAllByLabelText('Renomear aba')).toHaveLength(1);
    expect(screen.getAllByLabelText('Excluir aba')).toHaveLength(1);
  });

  it('renames in place, committing on Enter', async () => {
    const onRename = vi.fn();
    const user = userEvent.setup();
    editable('t1', { onRename });

    await user.click(screen.getByLabelText('Renomear aba'));
    const input = screen.getByLabelText('Título da aba');
    await user.clear(input);
    await user.type(input, 'Resumo{Enter}');

    expect(onRename).toHaveBeenCalledWith('t1', 'Resumo');
  });

  it('refuses an empty title (an unclickable tab is worse than the old name)', async () => {
    const onRename = vi.fn();
    const user = userEvent.setup();
    editable('t1', { onRename });

    await user.click(screen.getByLabelText('Renomear aba'));
    const input = screen.getByLabelText('Título da aba');
    await user.clear(input);
    await user.type(input, '   {Enter}');

    expect(onRename).not.toHaveBeenCalled();
  });

  it('Escape abandons a rename', async () => {
    const onRename = vi.fn();
    const user = userEvent.setup();
    editable('t1', { onRename });

    await user.click(screen.getByLabelText('Renomear aba'));
    await user.type(screen.getByLabelText('Título da aba'), 'lixo{Escape}');
    expect(onRename).not.toHaveBeenCalled();
    expect(screen.queryByLabelText('Título da aba')).not.toBeInTheDocument();
  });

  it('disables the move that would run off the end', () => {
    editable('t1');
    expect(screen.getByLabelText('Mover aba para a esquerda')).toBeDisabled();
    expect(screen.getByLabelText('Mover aba para a direita')).toBeEnabled();
  });

  it('reorders through the arrows', async () => {
    const onMove = vi.fn();
    const user = userEvent.setup();
    editable('t2', { onMove });

    await user.click(screen.getByLabelText('Mover aba para a esquerda'));
    expect(onMove).toHaveBeenCalledWith('t2', -1);
  });

  it('cannot delete the only remaining tab', () => {
    renderWithProviders(
      <TabBar
        tabs={[tabs[0]]}
        activeTabId="t1"
        onSelect={vi.fn()}
        onRename={vi.fn()}
        onRemove={vi.fn()}
        onMove={vi.fn()}
      />,
    );
    expect(screen.getByLabelText('Excluir aba')).toBeDisabled();
  });

  it('hides "new tab" once the cap is reached', () => {
    const many = Array.from({ length: 10 }, (_, i) => ({ id: `t${i}`, title: `Aba ${i}` }));
    renderWithProviders(<TabBar tabs={many} activeTabId="t0" onSelect={vi.fn()} onAdd={vi.fn()} />);
    expect(screen.queryByRole('button', { name: /Nova aba/ })).not.toBeInTheDocument();
  });
});

describe('TabBar — icons and the active pill', () => {
  it('draws the glyph of a tab that carries an allowed icon, and nothing otherwise', () => {
    const { container } = renderWithProviders(
      <TabBar
        tabs={[
          { id: 't1', title: 'Vendas', icon: 'shopping-cart' },
          { id: 't2', title: 'Geral' },
        ]}
        activeTabId="t1"
        onSelect={vi.fn()}
      />,
    );

    const tabs = container.querySelectorAll('[role="tab"]');
    expect(tabs[0].querySelector('svg')).not.toBeNull();
    expect(tabs[1].querySelector('svg')).toBeNull();
  });

  it('keeps the edit controls OUTSIDE the active pill (they are unreadable inside it)', () => {
    renderWithProviders(
      <TabBar
        tabs={[{ id: 't1', title: 'Vendas' }]}
        activeTabId="t1"
        onSelect={vi.fn()}
        onRename={vi.fn()}
        onRemove={vi.fn()}
        onMove={vi.fn()}
        onIcon={vi.fn()}
      />,
    );

    const pill = screen.getByRole('button', { name: 'Vendas' });
    expect(pill.className).toContain('bg-foreground');
    expect(pill.querySelector('button')).toBeNull();
    expect(screen.getByLabelText('Renomear aba')).toBeInTheDocument();
  });

  it('picks and clears an icon through the picker', async () => {
    const onIcon = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <TabBar
        tabs={[{ id: 't1', title: 'Vendas' }]}
        activeTabId="t1"
        onSelect={vi.fn()}
        onRename={vi.fn()}
        onIcon={onIcon}
      />,
    );

    await user.click(screen.getByLabelText('Ícone da aba'));
    await user.click(screen.getByLabelText('store'));
    expect(onIcon).toHaveBeenCalledWith('t1', 'store');

    await user.click(screen.getByLabelText('Sem ícone'));
    expect(onIcon).toHaveBeenCalledWith('t1', undefined);
  });

  it('offers no icon picker on the read-only bar', () => {
    renderWithProviders(
      <TabBar tabs={[{ id: 't1', title: 'Vendas' }]} activeTabId="t1" onSelect={vi.fn()} />,
    );
    expect(screen.queryByLabelText('Ícone da aba')).not.toBeInTheDocument();
  });
});
