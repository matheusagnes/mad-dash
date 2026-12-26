/** Where the fields of a pivot go, and which of its numbers are there, for who reads it. */
import { type RefObject, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { PivotBlock } from '../blocks/types';
import { useAnchoredPopover, useDismiss } from '../layout/useAnchoredPopover';
import { ColumnRows } from './ColumnList';
import {
  fieldsOf,
  isPossible,
  MOST,
  nudged,
  orderOf,
  type PivotFields,
  swapped,
  toOtherSide,
} from './pivot-view';
import type { TableReader } from './reading';
import { isArranged, type TableView } from './view';

interface Props {
  block: PivotBlock;
  reader: TableReader;
  view: TableView;
  onView: (next: TableView | null) => void;
  trigger: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
}

export function PivotArranger({ block, reader, view, onView, trigger, onClose }: Props) {
  const { t } = useTranslation('table');
  const panel = useAnchoredPopover(trigger);
  useDismiss(true, panel, trigger, onClose);
  const { reading, onRead } = reader;
  const [fields, setFields] = useState(() => fieldsOf(block, reading.pivot));
  const isSame =
    JSON.stringify(orderOf(fields)) === JSON.stringify(orderOf(fieldsOf(block, reading.pivot)));

  const leave = () => {
    onClose();
    trigger.current?.focus();
  };
  const side = (name: keyof PivotFields) => (
    <section aria-label={t(name === 'rows' ? 'rowFields' : 'colFields')}>
      <div className="tblm-label">{t(name === 'rows' ? 'rowFields' : 'colFields')}</div>
      {fields[name].length === 0 && <p className="tblm-none">{t('noFields')}</p>}
      <ul className="tblm-cols">
        {fields[name].map(({ place, label }, at) => (
          <li key={place}>
            <span className="tblm-name">{label}</span>
            {([-1, 1] as const).map((by) => (
              <button
                key={by}
                type="button"
                className="tblm-btn"
                aria-label={t(by < 0 ? 'moveBefore' : 'moveAfter', { column: label })}
                disabled={fields[name][at + by] === undefined}
                onClick={() => setFields(nudged(fields, name, at, by))}
              >
                <span aria-hidden="true">{by < 0 ? '↑' : '↓'}</span>
              </button>
            ))}
            <button
              type="button"
              className="tblm-btn"
              aria-label={t(name === 'rows' ? 'toCols' : 'toRows', { column: label })}
              title={t(name === 'rows' ? 'toCols' : 'toRows', { column: label })}
              onClick={() => setFields(toOtherSide(fields, name, at))}
            >
              <span aria-hidden="true">⇄</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );

  return (
    <div ref={panel} popover="manual" role="dialog" aria-label={t('arrange')} className="tblm">
      {fields.rows.length + fields.cols.length > 1 && (
        <>
          {side('rows')}
          {side('cols')}
          {!isPossible(fields) && (
            <p role="alert" className="tblm-none">
              {t('arrangeLimit', MOST)}
            </p>
          )}
          <div className="tblm-actions">
            <button type="button" className="tblm-btn" onClick={() => setFields(swapped(fields))}>
              {t('swap')}
            </button>
            <button
              type="button"
              className="tblm-btn tblm-main"
              disabled={isSame || !isPossible(fields)}
              onClick={() => {
                onRead({ ...reading, pivot: orderOf(fields) });
                leave();
              }}
            >
              {t('apply')}
            </button>
          </div>
        </>
      )}
      {block.measures.length > 1 && (
        <section className="tblm-form" aria-label={t('numbers')}>
          <div className="tblm-label">{t('numbers')}</div>
          <ColumnRows columns={block.measures} view={view} onView={onView} />
        </section>
      )}
      {(reading.pivot || isArranged(view)) && (
        <div className="tblm-actions">
          <button
            type="button"
            className="tblm-btn"
            onClick={() => {
              onView(null);
              if (reading.pivot) onRead({ ...reading, pivot: undefined });
              leave();
            }}
          >
            {t('asItCame')}
          </button>
        </div>
      )}
    </div>
  );
}
