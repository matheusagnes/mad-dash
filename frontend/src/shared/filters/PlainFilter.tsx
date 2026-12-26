/** The control of one filter in an embed and in a public link. The studio has its own look. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PeriodPicker } from '@/shared/period/PeriodPicker';
import { todayIn } from '@/shared/period/period';
import { ChoiceSelect } from './ChoiceSelect';
import {
  type AskChoices,
  type FilterLike,
  type FilterValues,
  isSourced,
  namedOptions,
  sayFilter,
  typedIn,
  valueIn,
} from './filters';
import { ManyChoice } from './ManyChoice';

interface Props {
  def: FilterLike & { locked?: boolean };
  values: FilterValues;
  ask: AskChoices;
  onChange: (value: string) => void;
  zone?: string | null;
}

export function PlainFilter({ def, values, ask, onChange, zone }: Props) {
  const { t, i18n } = useTranslation('filters');
  /** What is typed and not applied. */
  const [draft, setDraft] = useState<string | null>(null);
  const current = valueIn(values, def);

  if (def.locked) {
    return (
      <span className="efb-chip" title={t('locked')}>
        <svg viewBox="0 0 24 24" className="mdf-lock" aria-hidden="true">
          <path d="M6 11h12v9H6zM9 11V8a3 3 0 0 1 6 0v3" />
        </svg>
        <span className="efb-chip-k">{def.label}</span>
        <span className="efb-chip-v">{sayFilter(def, current, i18n, todayIn(zone))}</span>
      </span>
    );
  }

  const segmented = (options: Array<{ value: string; label: string }>) => (
    <span role="group" aria-label={def.label} className="efb-seg">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={current === option.value}
          className={current === option.value ? 'efb-seg-btn on' : 'efb-seg-btn'}
          onClick={() => onChange(option.value)}
        >
          {option.label}
        </button>
      ))}
    </span>
  );

  const control = () => {
    if (isSourced(def)) {
      return (
        <ChoiceSelect
          def={def}
          values={values}
          ask={ask}
          onChange={onChange}
          selectClass="efb-select"
          inputClass="efb-input efb-text"
        />
      );
    }
    const options = namedOptions(def, i18n);
    if (def.type === 'select' || def.type === 'period' || options.length > 0) {
      if (def.multiple) {
        return <ManyChoice def={def} value={current} options={options} onChange={onChange} />;
      }
      const none = t(def.type === 'period' ? 'asSaved' : 'all');
      if (options.length <= 3) return segmented([{ value: '', label: none }, ...options]);
      return (
        <select
          aria-label={def.label}
          className="efb-select"
          value={current}
          onChange={(e) => onChange(e.target.value)}
        >
          <option value="">{none}</option>
          {options.map((option) => (
            <option key={option.value} value={option.value}>
              {option.label}
            </option>
          ))}
        </select>
      );
    }
    switch (def.type) {
      case 'boolean':
        return segmented([
          { value: '', label: t('all') },
          { value: '1', label: t('yes') },
          { value: '0', label: t('no') },
        ]);
      case 'date':
      case 'date_range':
        return (
          <PeriodPicker
            label={def.label}
            value={current}
            onChange={onChange}
            zone={zone}
            single={def.type === 'date'}
          />
        );
    }
    const apply = () => {
      if (draft !== null) onChange(typedIn(def, draft));
      setDraft(null);
    };
    return (
      <span className="efb-search">
        <input
          type={def.type === 'number' ? 'number' : 'text'}
          aria-label={def.label}
          placeholder={def.type === 'id' && def.multiple ? t('manyIds') : def.label}
          className="efb-input efb-text"
          value={draft ?? current}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') apply();
          }}
        />
        <button
          type="button"
          className="efb-apply"
          title={t('applyOne')}
          aria-label={`${t('applyOne')} — ${def.label}`}
          onClick={apply}
        >
          <svg viewBox="0 0 24 24" className="mdf-glass" aria-hidden="true">
            <path d="M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM16 16l5 5" />
          </svg>
        </button>
      </span>
    );
  };

  return (
    <span className="efb-item">
      <span className="efb-lbl">{def.label}</span>
      {control()}
    </span>
  );
}
