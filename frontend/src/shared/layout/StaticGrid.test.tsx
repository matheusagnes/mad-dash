import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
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
