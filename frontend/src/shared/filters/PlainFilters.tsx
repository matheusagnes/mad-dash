/** The filters of an embed and of a public link: the ones over the cards, and the ones of a card. */
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApplyFilters } from './ChoiceSelect';
import { FilterFrame } from './FilterFrame';
import { type AskChoices, type FilterLike, type FilterValues, groupsOf, isActive } from './filters';
import type { Scenario } from '../layout/sources';
import { PlainFilter } from './PlainFilter';
import { ScenarioSelect } from './ScenarioSelect';
import { useFilterForm } from './useFilterForm';

type Def = FilterLike & { locked?: boolean };

interface Props {
  /** All the ones of the dashboard: some depend on others. */
  defs: Def[];
  /** The ones to show here. */
  shown: Def[];
  values: FilterValues;
  ask: AskChoices;
  onApply: (changes: FilterValues) => void;
  zone?: string | null;
}

/** The filters that the author put inside of a card or of a title. They apply at once. */
export function CardFilters({ defs, shown, values, ask, onApply, zone }: Props) {
  const form = useFilterForm({ defs, values, manual: false, ask, onApply });
  if (shown.length === 0) return null;
  return (
    <div className="mdf-in">
      {shown.map((def) => (
        <PlainFilter
          key={def.key}
          def={def}
          values={form.values}
          ask={ask}
          onChange={(value) => form.change(def.key, value)}
          zone={zone}
        />
      ))}
    </div>
  );
}

export function PlainFilterBar({
  defs,
  shown,
  values,
  ask,
  onApply,
  onClear,
  zone,
  manual = false,
  place,
  scenarios,
}: Props & {
  onClear: () => void;
  manual?: boolean;
  place?: 'side' | 'floating';
  scenarios?: Scenario[];
}) {
  const { t } = useTranslation('filters');
  const form = useFilterForm({ defs, values, manual, ask, onApply });
  /** Changes when everything is cleared, so that what was typed and not applied goes too. */
  const [round, setRound] = useState(0);
  const [open, setOpen] = useState(false);
  if (shown.length === 0 && !scenarios?.length) return null;

  const active = shown.filter((def) => isActive(def, values)).length;
  const clear = () => {
    setRound(round + 1);
    form.undo();
    onClear();
  };

  const controls = (
    <>
      <ScenarioSelect
        scenarios={scenarios}
        defs={defs}
        values={values}
        onApply={onApply}
        className="efb-select"
      />
      {groupsOf(shown).map((group, i) => (
        <Fragment key={group.name}>
          {i > 0 && <span className="efb-sep" aria-hidden="true" />}
          <span
            className="mdf-group"
            {...(group.name ? { role: 'group', 'aria-label': group.name } : {})}
          >
            {group.name && <span className="mdf-group-name">{group.name}</span>}
            {group.defs.map((def) => (
              <PlainFilter
                key={`${def.key}${round}`}
                def={def}
                values={form.values}
                ask={ask}
                onChange={(value) => form.change(def.key, value)}
                zone={zone}
              />
            ))}
          </span>
        </Fragment>
      ))}
      <span className="efb-spring" />
      {manual && (
        <ApplyFilters
          waiting={form.waiting}
          checking={form.checking}
          onApply={form.apply}
          onUndo={form.undo}
        />
      )}
      {Object.keys(form.values).length > 0 && (
        <button type="button" className="efb-clear" onClick={clear}>
          {t('clear')}
        </button>
      )}
    </>
  );

  if (place) {
    return (
      <FilterFrame place={place} active={active}>
        <div className="mdf-stack">{controls}</div>
      </FilterFrame>
    );
  }

  // On a phone the bar is behind a button, or it would push the first card out of sight.
  return (
    <div className={open ? 'efb-wrap efb-wrap-open' : 'efb-wrap'}>
      <button
        type="button"
        className="efb-toggle"
        aria-expanded={open}
        aria-controls="md-filters"
        onClick={() => setOpen((was) => !was)}
      >
        <span className="efb-toggle-lbl">{t('filters')}</span>
        {active > 0 && <span className="efb-count">{t('active', { count: active })}</span>}
        <span className="efb-toggle-chev" aria-hidden="true">
          <svg viewBox="0 0 24 24" className="mdf-glass">
            <path d="m6 9 6 6 6-6" />
          </svg>
        </span>
      </button>
      <div className="efb" id="md-filters">
        {controls}
      </div>
    </div>
  );
}
