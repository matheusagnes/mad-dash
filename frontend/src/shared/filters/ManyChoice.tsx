/** A filter where several options may be chosen. */
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useAnchoredPopover, useDismiss } from '../layout/useAnchoredPopover';
import { chosenIn, type FilterLike } from './filters';
import { sayPlace } from './places';

interface Props {
  def: FilterLike;
  value: string;
  options: Array<{ value: string; label: string }>;
  onChange: (value: string) => void;
  busy?: boolean;
}

export function ManyChoice({ def, value, options, onChange, busy }: Props) {
  const { t, i18n } = useTranslation('filters');
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLSpanElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  useDismiss(open, root, trigger, () => setOpen(false));

  const chosen = chosenIn(def, value);
  // What is chosen can always be taken out, even when it is no longer an option.
  const listed = [
    ...chosen
      .filter((one) => !options.some((option) => option.value === one))
      .map((one) => ({ value: one, label: sayPlace(one, def.place, i18n.language) })),
    ...options,
  ];
  const shown =
    listed
      .filter((option) => chosen.includes(option.value))
      .map((option) => option.label)
      .join(', ') || t('all');

  return (
    <span ref={root} className="mdf-many">
      <button
        ref={trigger}
        type="button"
        className="mdf-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`${def.label}: ${shown}`}
        aria-busy={busy}
        onClick={() => setOpen((was) => !was)}
      >
        <span>{shown}</span>
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="m6 9 6 6 6-6" />
        </svg>
      </button>
      {open && (
        <Panel
          label={def.label}
          chosen={chosen}
          options={listed}
          trigger={trigger}
          onChange={(next) => onChange(next.join(','))}
        />
      )}
    </span>
  );
}

function Panel({
  label,
  chosen,
  options,
  trigger,
  onChange,
}: {
  label: string;
  chosen: string[];
  options: Props['options'];
  trigger: React.RefObject<HTMLButtonElement | null>;
  onChange: (chosen: string[]) => void;
}) {
  const { t } = useTranslation('filters');
  const panel = useAnchoredPopover(trigger);

  return (
    <div ref={panel} popover="manual" role="dialog" aria-label={label} className="mdf-panel">
      <button
        type="button"
        className="mdf-option"
        aria-pressed={chosen.length === 0}
        onClick={() => onChange([])}
      >
        {t('all')}
      </button>
      {options.map((option) => (
        <label key={option.value} className="mdf-option">
          <input
            type="checkbox"
            checked={chosen.includes(option.value)}
            onChange={(event) =>
              onChange(
                event.target.checked
                  ? [...chosen, option.value]
                  : chosen.filter((one) => one !== option.value),
              )
            }
          />
          {option.label}
        </label>
      ))}
      {options.length === 0 && <span className="mdf-note">{t('none')}</span>}
    </div>
  );
}
