// The dashboard view toolbar has one action list and two renderings of it.
// What is pinned here is the invariant that makes the phone toolbar safe to
// collapse: nothing disappears — every action reachable as a button from `sm`
// up is reachable inside the overflow menu below it.
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '../__tests__/test-utils';
import { ViewActions } from './ViewActions';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const noop = () => {};

function renderActions(overrides: Partial<Parameters<typeof ViewActions>[0]> = {}) {
  const props = {
    dashboardUlid: '01hzzzzzzzzzzzzzzzzzzzzzzz',
    published: true,
    onShare: noop,
    onSubscribe: noop,
    onEmbed: noop,
    onExportXlsx: noop,
    onExportPdf: noop,
    pdfProgress: null,
    onCancelPdf: noop,
    ...overrides,
  };
  return renderWithProviders(<ViewActions {...props} />);
}

/** Labels of the wide row, in order. */
function rowLabels(container: HTMLElement): string[] {
  const row = container.querySelector<HTMLElement>('[data-testid="view-actions-row"]')!;
  return [...row.querySelectorAll('a,button')].map((el) => el.getAttribute('aria-label') ?? '');
}

describe('ViewActions', () => {
  it('renders every secondary action as a labelled button on a wide toolbar', () => {
    const { container } = renderActions();
    expect(rowLabels(container)).toEqual([
      'Versões',
      'Compartilhar',
      'Assinaturas',
      'Incorporar',
      'Exportar',
      'Exportar PDF',
    ]);
  });

  it('collapses the SAME actions into one overflow trigger below sm', async () => {
    const user = userEvent.setup();
    const { container } = renderActions();

    // One trigger stands for the whole row.
    const menu = container.querySelector<HTMLElement>('[data-testid="view-actions-menu"]')!;
    const trigger = within(menu).getByRole('button', { name: 'Mais ações' });
    await user.click(trigger);

    const items = await screen.findAllByRole('menuitem');
    expect(items.map((item) => item.textContent?.trim())).toEqual(rowLabels(container));
  });

  it('keeps "Editar" outside the menu — the one visible primary on a phone', () => {
    const { container } = renderActions();
    const edit = screen.getByRole('link', { name: /Editar/ });
    expect(edit).toHaveAttribute('href', '/dashboards/01hzzzzzzzzzzzzzzzzzzzzzzz/edit');
    // It is in neither collapsible container, so it survives both widths.
    expect(container.querySelector('[data-testid="view-actions-row"]')).not.toContainElement(edit);
    expect(container.querySelector('[data-testid="view-actions-menu"]')).not.toContainElement(edit);
  });

  it('hides the embed action for a dashboard that was never published', async () => {
    const user = userEvent.setup();
    const { container } = renderActions({ published: false });
    expect(rowLabels(container)).not.toContain('Incorporar');

    await user.click(screen.getByRole('button', { name: 'Mais ações' }));
    expect(screen.queryByRole('menuitem', { name: 'Incorporar' })).toBeNull();
  });

  it('fires the same handler from the menu as from the row', async () => {
    const user = userEvent.setup();
    const onShare = vi.fn();
    renderActions({ onShare });

    await user.click(screen.getByRole('button', { name: 'Mais ações' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Compartilhar' }));
    expect(onShare).toHaveBeenCalledTimes(1);
  });

  it('replaces the PDF action with a cancellable progress row while exporting', async () => {
    const user = userEvent.setup();
    const onCancelPdf = vi.fn();
    const { container } = renderActions({ pdfProgress: { done: 2, total: 5 }, onCancelPdf });

    expect(rowLabels(container)).not.toContain('Exportar PDF');
    const status = screen.getByRole('status');
    expect(status).toHaveTextContent('2 de 5');

    await user.click(within(status).getByRole('button'));
    expect(onCancelPdf).toHaveBeenCalledTimes(1);
  });

  it('links versions instead of firing a handler, in both renderings', async () => {
    const user = userEvent.setup();
    const { container } = renderActions();
    const row = container.querySelector<HTMLElement>('[data-testid="view-actions-row"]')!;
    expect(within(row).getByRole('link', { name: 'Versões' })).toHaveAttribute(
      'href',
      '/dashboards/01hzzzzzzzzzzzzzzzzzzzzzzz/versions',
    );

    await user.click(screen.getByRole('button', { name: 'Mais ações' }));
    expect(await screen.findByRole('menuitem', { name: 'Versões' })).toHaveAttribute(
      'href',
      '/dashboards/01hzzzzzzzzzzzzzzzzzzzzzzz/versions',
    );
  });
});
