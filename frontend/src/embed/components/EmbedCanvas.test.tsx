// The embed canvas must draw whatever shape a snapshot froze. Versions are
// immutable, so a dashboard published before tabs/text cards existed keeps
// serving a bare item list forever — normalizeDoc + itemsForTab are the only
// thing standing between that and a blank iframe.
import { act, render, screen, within } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { embedI18n } from '../i18n';
import { normalizeDoc } from '../lib/layout';
import { bindApi, useEmbedStore } from '../store';
import { EmbedCanvas } from './EmbedCanvas';
import type { EmbedLayoutSource } from '../types';

const legacy: EmbedLayoutSource = [
  { widget: 'w1', x: 0, y: 0, w: 6, h: 4 },
  { widget: 'w2', x: 6, y: 0, w: 6, h: 4 },
];

const tabbed: EmbedLayoutSource = {
  tabs: [
    { id: 'ov', title: 'Visão geral' },
    { id: 'det', title: 'Detalhe' },
  ],
  items: [
    { widget: 'w1', x: 0, y: 0, w: 6, h: 4, tabId: 'ov' },
    {
      kind: 'text',
      id: 'n1',
      x: 0,
      y: 4,
      w: 12,
      h: 2,
      text: '## Receita\n\nTotal **por país**',
      variant: 'heading',
      tabId: 'ov',
    },
    { widget: 'w2', x: 0, y: 0, w: 6, h: 4, tabId: 'det' },
  ],
};

/** Renders one tab, exactly as EmbedApp does. */
function renderTab(layout: EmbedLayoutSource, tabId: string | null) {
  return render(
    <I18nextProvider i18n={embedI18n}>
      <EmbedCanvas doc={normalizeDoc(layout)} tabId={tabId} />
    </I18nextProvider>,
  );
}

/** jsdom reports 0px for every element, so the resolver falls back to
 *  window.innerWidth — which is what these tests drive. */
function setViewport(width: number) {
  Object.defineProperty(window, 'innerWidth', { value: width, configurable: true });
}

// The embed instance guesses from navigator.language; pin it so the
// assertions below read the pt-BR strings the product ships.
beforeAll(async () => {
  await embedI18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  setViewport(1440);
  bindApi(null);
  useEmbedStore.setState({
    dashboard: { name: 'Vendas', layout: legacy, filters: [], widgets: [] },
    cells: {},
    filterValues: {},
    fullscreenId: null,
  });
});

describe('EmbedCanvas — layout shapes', () => {
  it('draws a LEGACY bare item list as one implicit tab', () => {
    renderTab(legacy, null);
    // Two widget cells (each carries a refresh action), no text card.
    expect(screen.getAllByLabelText('Atualizar')).toHaveLength(2);
  });

  it('draws the tabbed document: only the active tab, widgets AND text', () => {
    const { container } = renderTab(tabbed, 'ov');

    expect(screen.getAllByLabelText('Atualizar')).toHaveLength(1);
    const card = container.querySelector('.etext');
    expect(card).not.toBeNull();
    expect(within(card as HTMLElement).getByRole('heading', { level: 2 })).toHaveTextContent(
      'Receita',
    );
    expect(within(card as HTMLElement).getByText('por país')).toBeInTheDocument();
  });

  it('switching tab swaps the drawn items', () => {
    const { container } = renderTab(tabbed, 'det');
    expect(screen.getAllByLabelText('Atualizar')).toHaveLength(1);
    expect(container.querySelector('.etext')).toBeNull();
  });

  it('places cells on the same grid lines the studio uses', () => {
    const { container } = renderTab(tabbed, 'ov');
    const cells = [...container.querySelectorAll<HTMLElement>('.embed-grid > div')];
    // x → column x+1 spanning w; y → row y+1 spanning h.
    expect(cells[0].style.gridColumn).toBe('1 / span 6');
    expect(cells[0].style.gridRow).toBe('1 / span 4');
    expect(cells[1].style.gridColumn).toBe('1 / span 12');
    expect(cells[1].style.gridRow).toBe('5 / span 2');
  });

  it('stacks every cell into one full-width column on a phone', () => {
    setViewport(390);
    const { container } = renderTab(tabbed, 'ov');
    expect(container.querySelector('.embed-canvas')).toHaveAttribute('data-breakpoint', 'sm');

    const cells = [...container.querySelectorAll<HTMLElement>('.phone-grid > div')];
    expect(cells).toHaveLength(2);
    // Of two HALF-columns: only tiles (a quarter of the authored grid or less) take one.
    for (const cell of cells) expect(cell.style.gridColumn).toBe('1 / span 2');
    // Widget first (y=0), heading card below it — the document's reading order.
    expect(cells.map((cell) => cell.style.gridRow)).toEqual(['1', '2']);
    // The chart has the height of the layout, and the text the one of what it says.
    expect(cells[0].style.getPropertyValue('--phone-tall')).toBe('324px');
    expect(cells.map((cell) => cell.className)).toEqual(['phone-cell', 'phone-cell phone-fitted']);
  });

  it('keeps its cards, and the focus in them, when a phone is turned', () => {
    const { container } = renderTab(tabbed, 'ov');
    const expand = screen.getByRole('button', { name: 'Expandir' });
    expand.focus();
    setViewport(390);
    act(() => void window.dispatchEvent(new Event('resize')));
    expect(container.querySelector('.phone-grid')).toBeInTheDocument();
    expect(expand).toHaveFocus();
  });

  it('keeps two half-width cards side by side on a tablet', () => {
    setViewport(768);
    const { container } = renderTab(legacy, null);
    const grid = container.querySelector<HTMLElement>('.embed-grid')!;
    expect(grid.style.getPropertyValue('--embed-cols')).toBe('2');

    const cells = [...container.querySelectorAll<HTMLElement>('.embed-grid > div')];
    expect(cells[0].style.gridColumn).toBe('1 / span 1');
    expect(cells[1].style.gridColumn).toBe('2 / span 1');
    expect(cells[0].style.gridRow).toBe('1 / span 4');
    expect(cells[1].style.gridRow).toBe('1 / span 4');
  });

  it('shows the empty state for an empty tab', () => {
    renderTab({ tabs: [{ id: 'a', title: 'A' }], items: [] }, 'a');
    expect(screen.getByText('Este dashboard ainda não tem análises.')).toBeInTheDocument();
  });

  it('never interprets raw HTML inside a text card', () => {
    const { container } = renderTab(
      {
        tabs: [],
        items: [
          {
            kind: 'text',
            id: 'n1',
            x: 0,
            y: 0,
            w: 12,
            h: 2,
            text: '<img src=x onerror=alert(1)>',
            variant: 'text',
          },
        ],
      },
      null,
    );
    expect(container.querySelector('img')).toBeNull();
    expect(container.textContent).toContain('<img src=x onerror=alert(1)>');
  });
});
