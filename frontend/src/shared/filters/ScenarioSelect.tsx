/** Values of the filters that the author keeps under a name, to compare one with another. */
import { useTranslation } from 'react-i18next';
import type { Scenario } from '../layout/sources';
import { defaultValueOf, type FilterLike, type FilterValues, scenarioIn } from './filters';

interface Props {
  scenarios: Scenario[] | undefined;
  defs: FilterLike[];
  values: FilterValues;
  onApply: (changes: FilterValues) => void;
  className?: string;
}

export function ScenarioSelect({ scenarios = [], defs, values, onApply, className }: Props) {
  const { t } = useTranslation('filters');
  if (scenarios.length === 0) return null;
  const chosen = scenarioIn(scenarios, defs, values);
  const choose = (id: string) => {
    const next = scenarios.find((one) => one.id === id);
    // Leaving a scenario takes away what only it had chosen.
    const before = Object.keys(chosen?.values ?? {}).flatMap((key) => {
      const def = defs.find((one) => one.key === key);
      return def ? [[key, defaultValueOf(def)]] : [];
    });
    onApply({ ...Object.fromEntries(before), ...next?.values });
  };
  return (
    <label className="mdf-scenario">
      <span>{t('scenario')}</span>
      <select
        className={className}
        value={chosen?.id ?? ''}
        onChange={(event) => choose(event.target.value)}
      >
        <option value="">{t('noScenario')}</option>
        {scenarios.map(({ id, name }) => (
          <option key={id} value={id}>
            {name}
          </option>
        ))}
      </select>
    </label>
  );
}
