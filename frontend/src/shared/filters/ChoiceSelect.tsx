/** A filter whose options are read from the data. Its style comes from who shows it. */
import { useTranslation } from 'react-i18next';
import { type AskChoices, type FilterLike, type FilterValues, valueIn } from './filters';
import { ManyChoice } from './ManyChoice';
import { sayPlace } from './places';
import { useChoices } from './useFilterForm';

interface Props {
  def: FilterLike;
  values: FilterValues;
  ask: AskChoices;
  onChange: (value: string) => void;
  selectClass: string;
  inputClass: string;
}

export function ChoiceSelect({ def, values, ask, onChange, selectClass, inputClass }: Props) {
  const { t, i18n } = useTranslation('filters');
  const say = (value: string) => sayPlace(value, def.place, i18n.language);
  const { choices, loading, failed, search, setSearch, retry } = useChoices(def, values, ask);
  const current = valueIn(values, def);
  const options = choices?.values ?? [];

  return (
    <span className="mdf-choice">
      {(choices?.truncated || search !== '') && (
        <input
          type="search"
          className={inputClass}
          aria-label={t('search', { label: def.label })}
          placeholder={t('search', { label: def.label })}
          title={t('more')}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      )}
      {def.multiple ? (
        <ManyChoice
          def={def}
          value={current}
          options={options.map((value) => ({ value, label: say(value) }))}
          onChange={onChange}
          busy={loading}
        />
      ) : (
        <select
          className={selectClass}
          aria-label={def.label}
          aria-busy={loading}
          value={current}
          onChange={(e) => onChange(e.target.value)}
        >
          <option value="">{t('all')}</option>
          {current !== '' && !options.includes(current) && (
            <option value={current}>{say(current)}</option>
          )}
          {options.map((value) => (
            <option key={value} value={value}>
              {say(value)}
            </option>
          ))}
          {!loading && !failed && options.length === 0 && <option disabled>{t('none')}</option>}
        </select>
      )}
      {loading && (
        <span className="mdf-note" role="status">
          {t('loading')}
        </span>
      )}
      {failed && (
        <span className="mdf-note" role="alert">
          {t('failed')}{' '}
          <button type="button" className="mdf-link" onClick={retry}>
            {t('retry')}
          </button>
        </span>
      )}
    </span>
  );
}

interface ApplyProps {
  waiting: number;
  checking: boolean;
  onApply: () => void;
  onUndo: () => void;
}

/** Applies all the chosen filters together. */
export function ApplyFilters({ waiting, checking, onApply, onUndo }: ApplyProps) {
  const { t } = useTranslation('filters');

  return (
    <span className="mdf-apply">
      <span className="mdf-note" role="status">
        {checking ? t('checking') : waiting > 0 ? t('waiting', { count: waiting }) : ''}
      </span>
      {waiting > 0 && (
        <button type="button" className="mdf-link" onClick={onUndo}>
          {t('undo')}
        </button>
      )}
      <button
        type="button"
        className="mdf-button"
        disabled={checking || waiting === 0}
        onClick={onApply}
      >
        {t('apply')}
      </button>
    </span>
  );
}
