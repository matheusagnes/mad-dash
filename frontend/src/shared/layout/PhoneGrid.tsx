import type { CSSProperties, ReactNode } from 'react';
import { rowsToPx, type LayoutGeometry, type ResolvedItem } from './responsive';
import './phone-grid.css';

const isFitted = ({ kind, variant }: LayoutGeometry) =>
  kind === 'text' && variant !== 'image' && variant !== 'link' && variant !== 'records';

/**
 * The cards of a phone, for the studio, the embed and the public page. A chart or a table keeps
 * the height of the layout. A text and a number are as tall as what they say: the rest of the
 * height was there to fill a row of the desktop.
 */
export function PhoneGrid<I extends LayoutGeometry>({
  cells,
  keyOf,
  children,
}: {
  cells: ResolvedItem<I>[];
  keyOf: (item: I) => string;
  children: (item: I) => ReactNode;
}) {
  const rows = [...new Set(cells.map(({ y }) => y))];
  return (
    <div className="phone-grid">
      {cells.map(({ item, x, y, w, h }) => (
        <div
          key={keyOf(item)}
          data-layout-key={keyOf(item)}
          tabIndex={-1}
          className={isFitted(item) ? 'phone-cell phone-fitted' : 'phone-cell'}
          style={
            {
              gridColumn: `${x + 1} / span ${w}`,
              gridRow: rows.indexOf(y) + 1,
              '--phone-tall': `${rowsToPx(h)}px`,
            } as CSSProperties
          }
        >
          {children(item)}
        </div>
      ))}
    </div>
  );
}
