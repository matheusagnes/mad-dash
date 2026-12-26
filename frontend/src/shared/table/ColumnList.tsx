/** Which columns of a table somebody sees, and in which order. Only they see it that way. */
import type { RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { useAnchoredPopover, useDismiss } from '../layout/useAnchoredPopover';
import { arranged, isArranged, moved, shownAs, type TableView, visible } from './view';

interface Column {
  key: string;
  label: string;
}

interface Props {
  columns: Column[];
  view: TableView;
  onView: (next: TableView | null) => void;
  trigger: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
}

export function ColumnList({ columns, view, onView, trigger, onClose }: Props) {
  const { t } = useTranslation('table');
  const panel = useAnchoredPopover(trigger);
  useDismiss(true, panel, trigger, onClose);

  return (
    <div ref={panel} popover="manual" role="dialog" aria-label={t('columns')} className="tblm">
      <div className="tblm-label">{t('columns')}</div>
      <ColumnRows columns={columns} view={view} onView={onView} />
      {isArranged(view) && (
        <div className="tblm-actions">
          <button
            type="button"
            className="tblm-btn"
            onClick={() => {
              onView(null);
              onClose();
              trigger.current?.focus();
            }}
          >
            {t('asItCame')}
          </button>
        </div>
      )}
    </div>
  );
}

/** The columns one by one, to hide them and to change their places. */
export function ColumnRows({ columns, view, onView }: Pick<Props, 'columns' | 'view' | 'onView'>) {
  const { t } = useTranslation('table');
  const shown = visible(columns, view).map(({ key }) => key);

  return (
    <ul className="tblm-cols">
      {arranged(columns, view).map((column) => {
        const label = column.label || column.key;
        const at = shown.indexOf(column.key);
        return (
          <li key={column.key}>
            <label>
              <input
                type="checkbox"
                checked={at >= 0}
                disabled={at >= 0 && shown.length === 1}
                onChange={(event) => onView(shownAs(view, column.key, event.target.checked))}
              />
              <span>{label}</span>
            </label>
            {([-1, 1] as const).map((by) => (
              <button
                key={by}
                type="button"
                className="tblm-btn"
                aria-label={t(by < 0 ? 'moveBefore' : 'moveAfter', { column: label })}
                disabled={at < 0 || shown[at + by] === undefined}
                onClick={() => onView(moved(columns, view, column.key, by))}
              >
                <span aria-hidden="true">{by < 0 ? '↑' : '↓'}</span>
              </button>
            ))}
          </li>
        );
      })}
    </ul>
  );
}
