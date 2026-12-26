/**
 * What a person does with one column: its order, one condition, and a summary
 * of its values. All of it is about every row of the table, and not about the
 * page that is on the screen.
 */
import { type FormEvent, type RefObject, useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { formatNumber } from '../blocks/format';
import type { TableColumn } from '../blocks/types';
import { useAnchoredPopover, useDismiss } from '../layout/useAnchoredPopover';
import { PeriodPicker } from '../period/PeriodPicker';
import {
  type ColumnSummary,
  type ColumnType,
  type Condition,
  filtered,
  sorted,
  type TableReader,
} from './reading';

const NUMBERS = ['=', '!=', '>', '>=', '<', '<=', 'is_null', 'is_not_null'];
const OPERATORS: Record<Exclude<ColumnType, ''>, string[]> = {
  string: ['contains', '=', '!=', 'starts_with', 'is_null', 'is_not_null'],
  number: NUMBERS,
  date: NUMBERS,
  datetime: NUMBERS,
  boolean: ['=', 'is_null', 'is_not_null'],
};
const PLACES = { before: 'moveBefore', after: 'moveAfter', hide: 'hideColumn' } as const;
const ALONE = ['is_null', 'is_not_null'];

interface Props {
  column: TableColumn;
  type: Exclude<ColumnType, ''>;
  reader: TableReader;
  /** Puts it a place before or after, or hides it. Undefined where there is no such place. */
  onMove: Record<'before' | 'after' | 'hide', (() => void) | undefined>;
  trigger: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
}

export function ColumnMenu({ column, type, reader, onMove, trigger, onClose }: Props) {
  const { t } = useTranslation('table');
  const panel = useAnchoredPopover(trigger);
  const { reading, onRead } = reader;
  const sort = reading.sort?.column === column.key ? reading.sort.dir : null;
  const label = column.label || column.key;

  useDismiss(true, panel, trigger, onClose);

  const read = (next: typeof reading) => {
    onClose();
    trigger.current?.focus();
    onRead(next);
  };

  return (
    <div
      ref={panel}
      popover="manual"
      role="dialog"
      aria-label={t('options', { column: label })}
      className="tblm"
    >
      <div className="tblm-sort">
        {(['asc', 'desc'] as const).map((dir) => (
          <button
            key={dir}
            type="button"
            className="tblm-btn"
            aria-pressed={sort === dir}
            onClick={() =>
              read(sorted(reading, sort === dir ? undefined : { column: column.key, dir }))
            }
          >
            <span aria-hidden="true">{dir === 'asc' ? '↑' : '↓'}</span>
            {t(dir === 'asc' ? 'ascending' : 'descending')}
          </button>
        ))}
      </div>
      <ConditionForm
        type={type}
        zone={reader.zone}
        written={reading.where?.find((one) => one.column === column.key)}
        onApply={(next) =>
          read(filtered(reading, column.key, next && { column: column.key, ...next }))
        }
      />
      <div className="tblm-sort tblm-place">
        {(['before', 'after', 'hide'] as const).map((where) => (
          <button
            key={where}
            type="button"
            className="tblm-btn"
            aria-label={t(PLACES[where], { column: label })}
            title={t(PLACES[where], { column: label })}
            disabled={!onMove[where]}
            onClick={() => {
              onClose();
              trigger.current?.focus();
              onMove[where]?.();
            }}
          >
            {where === 'hide' ? (
              t('hide')
            ) : (
              <span aria-hidden="true">{where === 'before' ? '←' : '→'}</span>
            )}
          </button>
        ))}
      </div>
      <Summary column={column} reader={reader} />
    </div>
  );
}

function ConditionForm({
  type,
  zone,
  written,
  onApply,
}: {
  type: Exclude<ColumnType, ''>;
  zone: string | null | undefined;
  written: Condition | undefined;
  onApply: (next: Omit<Condition, 'column'> | undefined) => void;
}) {
  const { t } = useTranslation('table');
  const id = useId();
  const [op, setOp] = useState(written?.op ?? OPERATORS[type][0]);
  const [value, setValue] = useState(String(written?.value ?? (type === 'boolean' ? true : '')));
  const alone = ALONE.includes(op);
  const dated = type === 'date' || type === 'datetime';
  const number = value.trim() === '' ? NaN : Number(value.trim().replace(',', '.'));
  const ready = alone || (type === 'number' ? Number.isFinite(number) : value !== '');

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!ready) return;
    if (alone) return onApply({ op });
    if (type === 'number') return onApply({ op, value: number });
    onApply({ op, value: type === 'boolean' ? value === 'true' : value });
  };

  return (
    <form className="tblm-form" onSubmit={submit}>
      <label className="tblm-label" htmlFor={`${id}-op`}>
        {t('filter')}
      </label>
      <select
        id={`${id}-op`}
        className="tblm-input"
        value={op}
        onChange={(event) => setOp(event.target.value)}
      >
        {OPERATORS[type].map((one) => (
          <option key={one} value={one}>
            {t(`op.${one}`)}
          </option>
        ))}
      </select>
      {!alone && dated && (
        <PeriodPicker
          label={t('value')}
          value={value}
          onChange={setValue}
          zone={zone}
          single={op !== '=' && op !== '!='}
        />
      )}
      {!alone && type === 'boolean' && (
        <select
          aria-label={t('value')}
          className="tblm-input"
          value={value}
          onChange={(event) => setValue(event.target.value)}
        >
          <option value="true">{t('yes')}</option>
          <option value="false">{t('no')}</option>
        </select>
      )}
      {!alone && !dated && type !== 'boolean' && (
        <input
          aria-label={t('value')}
          className="tblm-input"
          inputMode={type === 'number' ? 'decimal' : undefined}
          value={value}
          onChange={(event) => setValue(event.target.value)}
        />
      )}
      <div className="tblm-actions">
        {written && (
          <button type="button" className="tblm-btn" onClick={() => onApply(undefined)}>
            {t('clear')}
          </button>
        )}
        <button type="submit" className="tblm-btn tblm-main" disabled={!ready}>
          {t('apply')}
        </button>
      </div>
    </form>
  );
}

function Summary({ column, reader }: { column: TableColumn; reader: TableReader }) {
  const { t } = useTranslation('table');
  const [found, setFound] = useState<ColumnSummary | 'failed' | null>(null);
  // Of when it was opened: the menu closes with any change to the table.
  const [summarize] = useState(() => reader.summarize);

  useEffect(() => {
    let gone = false;
    summarize(column.key).then(
      (summary) => !gone && setFound(summary),
      () => !gone && setFound('failed'),
    );
    return () => {
      gone = true;
    };
  }, [summarize, column.key]);

  const say = (value: string | number | null) =>
    typeof value === 'number' ? formatNumber(value, column.format) : (value ?? '');
  const lines: Array<[string, string | number | null]> =
    found === null || found === 'failed'
      ? []
      : [
          ['rows', formatNumber(found.rows)],
          ['empty', formatNumber(found.rows - found.filled)],
          ['distinct', formatNumber(found.distinct)],
          ['min', found.min],
          ['max', found.max],
          ['sum', found.sum],
          ['average', found.average],
        ];

  return (
    <div className="tblm-sum" aria-live="polite">
      <div className="tblm-label">{t('summary')}</div>
      {found === null && <p>{t('summing')}</p>}
      {found === 'failed' && <p role="alert">{t('summaryFailed')}</p>}
      {lines.length > 0 && (
        <dl>
          {lines
            .filter(([, value]) => value !== null)
            .map(([name, value]) => (
              <div key={name}>
                <dt>{t(name)}</dt>
                <dd>{say(value)}</dd>
              </div>
            ))}
        </dl>
      )}
    </div>
  );
}
