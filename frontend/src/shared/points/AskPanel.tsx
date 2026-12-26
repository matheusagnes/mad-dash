/** Another question for the model of a card, with only what the server says may be asked. */
import { type RefObject, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useAnchoredPopover, useDismiss } from '../layout/useAnchoredPopover';
import type { Ask, ColumnType } from '../table/reading';
import './points.css';

/** `meta.ask` of a card. */
export interface Askable {
  metrics: Array<{ metric: string; label: string }>;
  fields: Array<{ field: string; label: string; type: ColumnType }>;
  /** What the card asks, to go on from there. */
  now: Pick<Ask, 'metrics' | 'by' | 'type'>;
}

interface Props {
  at: RefObject<HTMLButtonElement | null>;
  may: Askable;
  /** What the reader asked before, if they did. */
  ask?: Ask;
  /** Undefined goes back to the card. */
  onAsk: (ask: Ask | undefined) => void;
  onClose: () => void;
}

const TYPES = ['table', 'kpis', 'bar', 'bars', 'line', 'area', 'donut'];
const PERIODS = ['day', 'week', 'month', 'quarter', 'year'];
const MOST_METRICS = 4;
const MOST_GROUPS = 2;
const MOST_CONDITIONS = 5;
const WITHOUT_VALUE = ['is_null', 'is_not_null'];

interface Row {
  id: number;
  field: string;
  op: string;
  value: string;
}

function opsOf(type: ColumnType): string[] {
  if (type === 'boolean') return ['=', ...WITHOUT_VALUE];
  const order = ['=', '!=', '>', '>=', '<', '<='];
  if (type === 'string') return ['=', '!=', 'contains', ...WITHOUT_VALUE];
  return [...order, ...WITHOUT_VALUE];
}

const isTime = (type: ColumnType) => type === 'date' || type === 'datetime';

export function AskPanel({ at, may, ask, onAsk, onClose }: Props) {
  const { t } = useTranslation('points');
  const id = useId();
  const panel = useAnchoredPopover(at);
  useDismiss(true, panel, at, onClose);

  const typeOf = (field: string) => may.fields.find((one) => one.field === field)?.type ?? '';
  const start = ask ?? may.now;
  const [metrics, setMetrics] = useState(() =>
    start.metrics
      .filter((name) => may.metrics.some(({ metric }) => metric === name))
      .slice(0, MOST_METRICS),
  );
  const [by, setBy] = useState(() =>
    start.by.filter(({ field }) => typeOf(field) !== '').slice(0, MOST_GROUPS),
  );
  const [type, setType] = useState(TYPES.includes(start.type) ? start.type : 'table');
  const [rows, setRows] = useState<Row[]>(() =>
    (ask?.where ?? []).map(({ field, op, value }, index) => ({
      id: index,
      field,
      op,
      value: value === undefined ? '' : String(value),
    })),
  );

  const group = (place: number, next: { field: string; bucket?: string } | null) =>
    setBy((now) =>
      next ? [...now.slice(0, place), next, ...now.slice(place + 1)] : now.slice(0, place),
    );
  const change = (row: Row, next: Partial<Row>) =>
    setRows((all) => all.map((one) => (one === row ? { ...one, ...next } : one)));

  const finish = (next: Ask | undefined) => {
    onClose();
    at.current?.focus({ preventScroll: true });
    onAsk(next);
  };
  const submit = () => {
    const where = rows.map(({ field, op, value }) => {
      if (WITHOUT_VALUE.includes(op)) return { field, op };
      const kind = typeOf(field);
      if (kind === 'number') return { field, op, value: Number(value) };
      return { field, op, value: kind === 'boolean' ? value === 'true' : value };
    });
    finish({ metrics, by, type, ...(where.length > 0 ? { where } : {}) });
  };

  return (
    <div
      ref={panel}
      popover="manual"
      role="dialog"
      aria-labelledby={`${id}-title`}
      className="pt-menu pt-ask"
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <p className="pt-title" id={`${id}-title`}>
          <span>{t('askTitle')}</span>
        </p>

        <fieldset>
          <legend>{t('askMetrics', { count: MOST_METRICS })}</legend>
          <div className="pt-checks">
            {may.metrics.map(({ metric, label }) => {
              const isOn = metrics.includes(metric);
              return (
                <label key={metric}>
                  <input
                    type="checkbox"
                    checked={isOn}
                    disabled={!isOn && metrics.length >= MOST_METRICS}
                    onChange={() =>
                      setMetrics((now) =>
                        isOn ? now.filter((name) => name !== metric) : [...now, metric],
                      )
                    }
                  />
                  {label}
                </label>
              );
            })}
          </div>
        </fieldset>

        {Array.from({ length: Math.min(by.length + 1, MOST_GROUPS) }, (_, place) => {
          const chosen = by[place];
          const label = t(place === 0 ? 'askBy' : 'askThen');
          return (
            <div className="pt-line" key={place}>
              <label>
                {label}
                <select
                  value={chosen?.field ?? ''}
                  onChange={({ target: { value } }) =>
                    group(
                      place,
                      value
                        ? { field: value, ...(isTime(typeOf(value)) ? { bucket: 'month' } : {}) }
                        : null,
                    )
                  }
                >
                  <option value="">{t('askNothing')}</option>
                  {may.fields
                    .filter(
                      ({ field }) => !by.some((one, at) => at !== place && one.field === field),
                    )
                    .map(({ field, label: name }) => (
                      <option key={field} value={field}>
                        {name}
                      </option>
                    ))}
                </select>
              </label>
              {chosen && isTime(typeOf(chosen.field)) && (
                <label>
                  {t('askPeriod')}
                  <select
                    value={chosen.bucket ?? 'day'}
                    onChange={({ target: { value } }) =>
                      group(place, { field: chosen.field, bucket: value })
                    }
                  >
                    {PERIODS.map((period) => (
                      <option key={period} value={period}>
                        {t(`period.${period}`)}
                      </option>
                    ))}
                  </select>
                </label>
              )}
            </div>
          );
        })}

        <div className="pt-line">
          <label>
            {t('askType')}
            <select value={type} onChange={({ target }) => setType(target.value)}>
              {TYPES.map((name) => (
                <option key={name} value={name}>
                  {t(`type.${name}`)}
                </option>
              ))}
            </select>
          </label>
        </div>

        <fieldset>
          <legend>{t('askWhere')}</legend>
          {rows.map((row) => {
            const kind = typeOf(row.field);
            return (
              <div className="pt-line" key={row.id}>
                <select
                  aria-label={t('askField')}
                  value={row.field}
                  onChange={({ target }) =>
                    change(row, {
                      field: target.value,
                      op: '=',
                      value: typeOf(target.value) === 'boolean' ? 'true' : '',
                    })
                  }
                >
                  {may.fields.map(({ field, label }) => (
                    <option key={field} value={field}>
                      {label}
                    </option>
                  ))}
                </select>
                <select
                  aria-label={t('askOp')}
                  value={row.op}
                  onChange={({ target }) => change(row, { op: target.value })}
                >
                  {opsOf(kind).map((op) => (
                    <option key={op} value={op}>
                      {t(`op.${op}`)}
                    </option>
                  ))}
                </select>
                {!WITHOUT_VALUE.includes(row.op) &&
                  (kind === 'boolean' ? (
                    <select
                      aria-label={t('askValue')}
                      value={row.value}
                      onChange={({ target }) => change(row, { value: target.value })}
                    >
                      <option value="true">{t('askYes')}</option>
                      <option value="false">{t('askNo')}</option>
                    </select>
                  ) : (
                    <input
                      aria-label={t('askValue')}
                      required
                      type={kind === 'number' ? 'number' : isTime(kind) ? 'date' : 'text'}
                      step={kind === 'number' ? 'any' : undefined}
                      value={row.value}
                      onChange={({ target }) => change(row, { value: target.value })}
                    />
                  ))}
                <button
                  type="button"
                  className="pt-drop"
                  aria-label={t('askDrop')}
                  onClick={() => setRows((all) => all.filter((one) => one !== row))}
                >
                  ×
                </button>
              </div>
            );
          })}
          {rows.length < MOST_CONDITIONS && may.fields.length > 0 && (
            <button
              type="button"
              className="pt-item"
              onClick={() =>
                setRows((all) => [
                  ...all,
                  {
                    id: Math.max(-1, ...all.map((one) => one.id)) + 1,
                    field: may.fields[0].field,
                    op: '=',
                    value: may.fields[0].type === 'boolean' ? 'true' : '',
                  },
                ])
              }
            >
              {t('askAdd')}
            </button>
          )}
        </fieldset>

        <div className="pt-actions">
          {ask && (
            <button type="button" className="pt-item" onClick={() => finish(undefined)}>
              {t('askReset')}
            </button>
          )}
          <button type="submit" className="pt-run" disabled={metrics.length === 0}>
            {t('askRun')}
          </button>
        </div>
      </form>
    </div>
  );
}
