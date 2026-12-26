/** One row of a table with all of its columns, and the ones before and after it. */
import {
  type ReactNode,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { useTranslation } from 'react-i18next';
import { formatNumber } from '../blocks/format';
import type { TableColumn } from '../blocks/types';
import { type TableReader, turned } from './reading';

interface Props<R> {
  columns: TableColumn[];
  rows: R[];
  /** The place of the row in rows. */
  at: number;
  reader: TableReader | undefined;
  draw: (column: TableColumn, row: R) => ReactNode;
  onClose: () => void;
}

export function RecordSheet<R>({ columns, rows, at, reader, draw, onClose }: Props<R>) {
  const { t } = useTranslation('table');
  const dialog = useRef<HTMLDialogElement>(null);
  const [place, setPlace] = useState(at);
  const from = useRef<Element | null>(null);
  const meta = reader?.meta;
  // The page that comes next may be shorter than this one.
  const index = Math.min(place, rows.length - 1);
  const row = rows[index];
  const before = meta ? (meta.page - 1) * meta.size : 0;

  useLayoutEffect(() => {
    from.current = document.activeElement;
    dialog.current?.showModal?.();
    return () => {
      if (from.current instanceof HTMLElement) from.current.focus({ preventScroll: true });
    };
  }, []);
  useEffect(() => {
    if (row === undefined) onClose();
  }, [row, onClose]);
  const isFirst = index === 0 && before === 0;
  const isLast = index === rows.length - 1 && !meta?.more;
  const go = (by: -1 | 1) => {
    if (by < 0 ? isFirst : isLast) return;
    const next = index + by;
    if (rows[next] !== undefined) return setPlace(next);
    if (!reader || !meta || reader.busy) return;
    reader.onRead(turned(reader.reading, meta.page + by));
    setPlace(by > 0 ? 0 : meta.size - 1);
  };

  const press = useEffectEvent((event: KeyboardEvent) => {
    if (event.key === 'ArrowLeft') go(-1);
    else if (event.key === 'ArrowRight') go(1);
    else if (event.key === 'Escape') onClose();
    else return;
    event.preventDefault();
    event.stopPropagation();
  });
  useEffect(() => {
    // Before a dialog around it hears the key and closes too.
    const hear = (event: KeyboardEvent) => press(event);
    window.addEventListener('keydown', hear, true);
    return () => window.removeEventListener('keydown', hear, true);
  }, []);
  if (row === undefined) return null;

  return (
    <dialog
      ref={dialog}
      className="tbl-record"
      aria-label={t('record')}
      onClose={onClose}
      onClick={(event) => event.target === event.currentTarget && onClose()}
    >
      <div className="tbl-record-head">
        <span role="status">
          {meta?.rows != null
            ? t('recordOf', {
                at: formatNumber(before + index + 1),
                total: formatNumber(meta.rows),
              })
            : t('recordAt', { at: formatNumber(before + index + 1) })}
        </span>
        <span className="tbl-foot-end">
          <button
            type="button"
            className="tbl-foot-btn"
            aria-label={t('recordBefore')}
            disabled={isFirst || reader?.busy}
            onClick={() => go(-1)}
          >
            ‹
          </button>
          <button
            type="button"
            className="tbl-foot-btn"
            aria-label={t('recordAfter')}
            disabled={isLast || reader?.busy}
            onClick={() => go(1)}
          >
            ›
          </button>
          <button type="button" className="tbl-foot-btn" aria-label={t('close')} onClick={onClose}>
            ×
          </button>
        </span>
      </div>
      <dl aria-busy={reader?.busy}>
        {columns.map((column, i) => (
          <div key={i}>
            <dt>{column.label || column.key}</dt>
            <dd>{draw(column, row)}</dd>
          </div>
        ))}
      </dl>
    </dialog>
  );
}
