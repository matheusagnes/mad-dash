import type { CSSProperties, ReactNode } from 'react';
import { rowsToPx, type LayoutGeometry, type ResolvedItem } from './responsive';
import './static-grid.css';

const isFitted = ({ kind, variant }: LayoutGeometry) =>
  kind === 'text' && !['image', 'link', 'records', 'sheet', 'live'].includes(variant ?? '');

interface Props<I extends LayoutGeometry> {
  cells: ResolvedItem<I>[];
  keyOf: (item: I) => string;
  /** Of the layout. Absent on a phone, which has two. */
  columns?: number;
  /** One column of text, where only a chart or a table has a height of its own. */
  isDocument?: boolean;
  children: (item: I) => ReactNode;
}

/**
 * The cards of a dashboard that nobody is arranging, for the studio on a phone, the embed and the
 * public page. On a phone a chart or a table keeps the height of the layout, and a text or a
 * number is as tall as what it says: the rest of the height was there to fill a row of the desktop.
 *
 * It is one component for every width, so that a phone that is turned keeps its cards: what was
 * open over them, and where the focus goes back to.
 */
export function StaticGrid<I extends LayoutGeometry>({
  cells,
  keyOf,
  columns,
  isDocument = false,
  children,
}: Props<I>) {
  const isPhone = columns === undefined || isDocument;
  const rows = [...new Set(cells.map(({ y }) => y))];
  const place = ({ item, x, y, w, h }: ResolvedItem<I>) =>
    isPhone
      ? {
          className: isFitted(item) ? 'phone-cell phone-fitted' : 'phone-cell',
          style: {
            gridColumn: isDocument ? '1 / -1' : `${x + 1} / span ${w}`,
            gridRow: rows.indexOf(y) + 1,
            '--phone-tall': `${rowsToPx(h)}px`,
          } as CSSProperties,
        }
      : { style: { gridColumn: `${x + 1} / span ${w}`, gridRow: `${y + 1} / span ${h}` } };
  return (
    <div
      className={isDocument ? 'phone-grid document' : isPhone ? 'phone-grid' : 'embed-grid'}
      style={isPhone ? undefined : ({ '--embed-cols': columns } as CSSProperties)}
    >
      {cells.map((cell) => (
        <div
          key={keyOf(cell.item)}
          data-layout-key={keyOf(cell.item)}
          tabIndex={-1}
          {...place(cell)}
        >
          {children(cell.item)}
        </div>
      ))}
    </div>
  );
}
