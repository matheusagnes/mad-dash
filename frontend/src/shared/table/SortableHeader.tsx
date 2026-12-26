import { type CSSProperties, type ReactNode, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import type { TableColumn } from '../blocks/types';
import { type Reading, sortedNext } from './reading';

/** A header that sorts with a click, and has a button for the rest. */
export function SortableHeader({
  column,
  reading,
  onRead,
  menuOpen,
  onMenu,
  className,
  style,
  children,
}: {
  column: TableColumn;
  reading: Reading;
  onRead: (next: Reading) => void;
  menuOpen: boolean;
  onMenu: (button: HTMLButtonElement | null) => void;
  className: string;
  style?: CSSProperties;
  children?: ReactNode;
}) {
  const { t } = useTranslation('table');
  const menu = useRef<HTMLButtonElement>(null);
  const label = column.label || column.key;
  const sort = reading.sort?.column === column.key ? reading.sort.dir : null;
  const isFiltered = reading.where?.some((one) => one.column === column.key) ?? false;

  return (
    <th
      className={className}
      style={style}
      data-label={label}
      aria-sort={sort === null ? undefined : sort === 'asc' ? 'ascending' : 'descending'}
    >
      <span className="tblh">
        <button
          type="button"
          className="tblh-sort"
          title={t('sortBy', { column: label })}
          onClick={() => onRead(sortedNext(reading, column.key))}
        >
          {column.label}
          {sort !== null && <span aria-hidden="true">{sort === 'asc' ? ' ↑' : ' ↓'}</span>}
        </button>
        <button
          ref={menu}
          type="button"
          className={isFiltered ? 'tblh-menu tblh-on' : 'tblh-menu'}
          aria-label={t('options', { column: label })}
          aria-haspopup="dialog"
          aria-expanded={menuOpen}
          onClick={() => onMenu(menu.current)}
        >
          <svg viewBox="0 0 24 24" aria-hidden="true">
            {isFiltered ? <path d="M3 5h18l-7 8v6l-4 2v-8z" /> : <path d="m6 9 6 6 6-6" />}
          </svg>
        </button>
      </span>
      {children}
    </th>
  );
}
