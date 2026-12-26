import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { resolveLayoutDoc } from './responsive';
import { StaticGrid } from './StaticGrid';

it('keeps the cards, and the focus in them, when a phone is turned', () => {
  const grid = (columns?: number) => (
    <StaticGrid
      cells={[{ item: { x: 0, y: 0, w: 6, h: 4 }, x: 0, y: 0, w: 2, h: 4 }]}
      keyOf={() => 'w1'}
      columns={columns}
    >
      {() => <button>Expand</button>}
    </StaticGrid>
  );
  const { rerender } = render(grid(12));
  const expand = screen.getByRole('button', { name: 'Expand' });
  expand.focus();
  rerender(grid());
  expect(screen.getByRole('button', { name: 'Expand' })).toBe(expand);
  expect(expand).toHaveFocus();
});

it('is one column in a document, where only what is not a text has a height', () => {
  const doc = {
    form: 'document' as const,
    items: [
      { id: 'a', kind: 'text', x: 0, y: 0, w: 12, h: 2 },
      { id: 'b', x: 0, y: 2, w: 12, h: 4 },
    ],
  };
  for (const width of [390, 800, 1400]) {
    const layout = resolveLayoutDoc(doc, width);
    const { container, unmount } = render(
      <StaticGrid
        cells={layout.tabs[0].items}
        keyOf={(item) => item.id}
        columns={layout.columns}
        isDocument={layout.isDocument}
      >
        {(item) => item.id}
      </StaticGrid>,
    );
    const cells = [...container.querySelectorAll('[data-layout-key]')];
    expect(cells.map((cell) => cell.className)).toEqual(['phone-cell phone-fitted', 'phone-cell']);
    expect((cells[1] as HTMLElement).style.gridColumn).toBe('1 / -1');
    unmount();
  }
});
