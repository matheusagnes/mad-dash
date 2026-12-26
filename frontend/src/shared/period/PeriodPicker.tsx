/**
 * The one control for dates: shortcuts, "last N", and fixed dates, always with
 * the days that they are today. It writes a period (`last-30-days`), two ends
 * (`2026-01-01..2026-01-31`) or, with `single`, one day.
 *
 * It is drawn by the studio, the iframe and the public page, so it has classes
 * of its own (period.css) and no Tailwind. The panel uses the top layer of the
 * browser: a dialog or a scrolling bar around it would cut it otherwise.
 */
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { sayDates, sayingIn, sayValue } from './describe';
import {
  MOST,
  type Period,
  PERIOD_UNITS,
  type PeriodUnit,
  parsePeriod,
  rangeOf,
  todayIn,
  writePeriod,
} from './period';

const SHORTCUTS = [
  'today',
  'yesterday',
  'last-7-days',
  'last-30-days',
  'this-week',
  'last-1-week',
  'this-month',
  'last-1-month',
  'this-quarter',
  'last-1-quarter',
  'this-year',
  'year-to-date',
];
const DAY_SHORTCUTS = ['today', 'yesterday', 'tomorrow'];

interface Props {
  label: string;
  value: string;
  onChange: (value: string) => void;
  /** Where the days of the organization begin; UTC when it chose none. */
  zone: string | null | undefined;
  /** Only one day fits: a period counts by its first one. */
  single?: boolean;
  disabled?: boolean;
  className?: string;
}

const MOVING: Period = { name: 'last', unit: 'day', count: 30, withCurrent: false, ago: 0 };
const DAYS_AGO: Period = { name: 'today', count: 0, withCurrent: false, ago: 7, agoUnit: 'day' };

export function PeriodPicker({
  label,
  value,
  onChange,
  zone,
  single = false,
  disabled,
  className,
}: Props) {
  const { i18n } = useTranslation('period');
  const say = sayingIn(i18n);
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLSpanElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const today = todayIn(zone);

  const close = (refocus: boolean) => {
    setOpen(false);
    if (refocus) trigger.current?.focus();
  };

  useEffect(() => {
    if (!open) return;
    const outside = (event: Event) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    // On window, before a dialog around it hears the key and closes too.
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      event.stopPropagation();
      setOpen(false);
      trigger.current?.focus();
    };
    window.addEventListener('pointerdown', outside, true);
    window.addEventListener('focusin', outside);
    window.addEventListener('keydown', escape, true);
    return () => {
      window.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('focusin', outside);
      window.removeEventListener('keydown', escape, true);
    };
  }, [open]);

  const shown = single
    ? sayValue(value, today, i18n.language, say)
    : sayValue(value === '..' ? '' : value, today, i18n.language, say);
  const days = rangeOf(value, today);

  return (
    <span ref={root} className={className ? `pp ${className}` : 'pp'}>
      <button
        ref={trigger}
        type="button"
        className="pp-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`${label}: ${shown}`}
        title={days ? sayDates(days[0], single ? days[0] : days[1], i18n.language, say) : undefined}
        disabled={disabled}
        onClick={() => setOpen((was) => !was)}
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M8 2v4M16 2v4M3 10h18M5 4h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z" />
        </svg>
        <span className="pp-shown">{shown}</span>
      </button>
      {open && (
        <Panel
          label={label}
          value={value}
          single={single}
          today={today}
          trigger={trigger}
          onPick={(next) => {
            close(true);
            if (next !== value) onChange(next);
          }}
        />
      )}
    </span>
  );
}

function Panel({
  label,
  value,
  single,
  today,
  trigger,
  onPick,
}: {
  label: string;
  value: string;
  single: boolean;
  today: string;
  trigger: React.RefObject<HTMLButtonElement | null>;
  onPick: (value: string) => void;
}) {
  const { i18n } = useTranslation('period');
  const say = sayingIn(i18n);
  const id = useId();
  const panel = useRef<HTMLDivElement>(null);
  const [draft, setDraft] = useState(value);
  const written = parsePeriod(value);
  const [moving, setMoving] = useState<Period>(() => {
    if (single) return written?.name === 'today' && written.ago > 0 ? written : DAYS_AGO;
    return written && (written.name === 'last' || written.name === 'next') ? written : MOVING;
  });

  useLayoutEffect(() => {
    const element = panel.current;
    if (!element) return;
    element.showPopover?.();
    const place = () => {
      const at = trigger.current?.getBoundingClientRect();
      if (!at) return;
      const below = window.innerHeight - at.bottom - 12;
      const above = at.top - 12;
      const under = below >= Math.min(element.scrollHeight, above);
      element.style.maxHeight = `${Math.max(under ? below : above, 120)}px`;
      element.style.top = under ? `${at.bottom + 4}px` : 'auto';
      element.style.bottom = under ? 'auto' : `${window.innerHeight - at.top + 4}px`;
      const most = window.innerWidth - element.offsetWidth - 8;
      element.style.left = `${Math.max(8, Math.min(at.left, most))}px`;
    };
    place();
    element.querySelector('button')?.focus();
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [trigger]);

  const move = (change: Partial<Period>) => {
    const next = { ...moving, ...change };
    setMoving(next);
    setDraft(writePeriod(next));
  };
  const number = (text: string) => Math.max(0, Math.trunc(Number(text)) || 0);

  const range = rangeOf(draft, today) ?? [draft, draft];
  const [from, to] = single ? [range[0], range[0]] : range;
  const typing = parsePeriod(draft) === null && /^(last|next|today)-/.test(draft);
  const problem = typing
    ? say('incomplete')
    : from !== '' && to !== '' && from > to
      ? say('wrongOrder')
      : null;

  const units = (value: PeriodUnit, onUnit: (unit: PeriodUnit) => void, name: string) => (
    <select
      className="pp-input"
      aria-label={name}
      value={value}
      onChange={(event) => onUnit(event.target.value as PeriodUnit)}
    >
      {PERIOD_UNITS.map((unit) => (
        <option key={unit} value={unit}>
          {say(`unit_${unit}`)}
        </option>
      ))}
    </select>
  );
  const ago = (
    <>
      <input
        type="number"
        className="pp-input pp-number"
        aria-label={say('backCount')}
        min={single ? 1 : 0}
        max={MOST[moving.agoUnit ?? 'day']}
        value={moving.ago || ''}
        placeholder="0"
        onChange={(event) => {
          const back = number(event.target.value);
          // Without the number, "7 days ago" would be read as today.
          if (single && back === 0) {
            setMoving({ ...moving, ago: 0 });
            setDraft('today-from-');
          } else move({ ago: back, agoUnit: moving.agoUnit ?? 'day' });
        }}
      />
      {units(moving.agoUnit ?? 'day', (agoUnit) => move({ agoUnit }), say('backUnit'))}
      <span>{say('back')}</span>
    </>
  );

  return (
    <div
      ref={panel}
      popover="manual"
      role="dialog"
      aria-label={label}
      className="pp-panel"
      onKeyDown={(event) => {
        if (event.key === 'Enter' && event.target instanceof HTMLInputElement && !problem) {
          event.preventDefault();
          onPick(draft);
        }
      }}
    >
      <div role="group" aria-label={say('shortcuts')} className="pp-shortcuts">
        {(single ? DAY_SHORTCUTS : SHORTCUTS).map((shortcut) => (
          <button
            key={shortcut}
            type="button"
            className="pp-shortcut"
            aria-pressed={value === shortcut}
            onClick={() => onPick(shortcut)}
          >
            {sayValue(shortcut, today, i18n.language, say)}
          </button>
        ))}
      </div>

      <fieldset className="pp-group">
        <legend>{say('moving')}</legend>
        {single ? (
          <div className="pp-row">{ago}</div>
        ) : (
          <>
            <div className="pp-row">
              <select
                className="pp-input"
                aria-label={say('direction')}
                value={moving.name}
                onChange={(event) => move({ name: event.target.value as Period['name'] })}
              >
                <option value="last">{say('last')}</option>
                <option value="next">{say('next')}</option>
              </select>
              <input
                type="number"
                className="pp-input pp-number"
                aria-label={say('count')}
                min={1}
                max={MOST[moving.unit ?? 'day']}
                value={moving.count || ''}
                onChange={(event) => move({ count: number(event.target.value) })}
              />
              {units(moving.unit ?? 'day', (unit) => move({ unit }), say('unit'))}
            </div>
            <label className="pp-row">
              <input
                type="checkbox"
                checked={moving.withCurrent}
                onChange={(event) => move({ withCurrent: event.target.checked })}
              />
              {say(moving.unit === 'day' ? 'includeToday' : 'includeCurrent')}
            </label>
            <div className="pp-row">
              <span>{say('countFrom')}</span>
              {ago}
            </div>
          </>
        )}
      </fieldset>

      <fieldset className="pp-group">
        <legend>{say('dates')}</legend>
        <div className="pp-row">
          {single ? (
            <input
              type="date"
              className="pp-input"
              aria-label={say('day')}
              value={problem ? '' : from.slice(0, 10)}
              onChange={(event) => setDraft(event.target.value)}
            />
          ) : (
            <>
              <label htmlFor={`${id}-from`}>{say('from')}</label>
              <input
                id={`${id}-from`}
                type="date"
                className="pp-input"
                value={typing ? '' : from.slice(0, 10)}
                onChange={(event) => setDraft(`${event.target.value}..${typing ? '' : to}`)}
              />
              <label htmlFor={`${id}-to`}>{say('to')}</label>
              <input
                id={`${id}-to`}
                type="date"
                className="pp-input"
                value={typing ? '' : to.slice(0, 10)}
                onChange={(event) => setDraft(`${typing ? '' : from}..${event.target.value}`)}
              />
            </>
          )}
        </div>
      </fieldset>

      <p className={problem ? 'pp-result pp-problem' : 'pp-result'} role="status">
        {problem ?? say('result', { dates: sayDates(from, to, i18n.language, say) })}
      </p>
      <div className="pp-actions">
        <button type="button" className="pp-clear" onClick={() => onPick('')}>
          {say('clear')}
        </button>
        <button
          type="button"
          className="pp-apply"
          disabled={problem !== null}
          onClick={() => onPick(draft === '..' ? '' : draft)}
        >
          {say('apply')}
        </button>
      </div>
    </div>
  );
}
