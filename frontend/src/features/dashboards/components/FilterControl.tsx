// The control of one filter: a select with ≤3 options is a segmented control, and with several
// choices a list of boxes; both kinds of date use the one picker of the product. Text and
// numbers apply on Enter or with the button, or as they are typed when `live`. Options that
// come from the data depend on the values of other filters (shared/filters).
import { Search } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';
import { ChoiceSelect } from '@/shared/filters/ChoiceSelect';
import {
  type AskChoices,
  type FilterValues,
  isSourced,
  namedOptions,
  typedIn,
  valueIn,
} from '@/shared/filters/filters';
import { ManyChoice } from '@/shared/filters/ManyChoice';
import { Input } from '@/shared/ui/input';
import type { DashboardFilterDef, DashboardFilterOption } from '../types';

interface ControlProps {
  def: DashboardFilterDef;
  current: string;
  onApply: (value: string) => void;
}

function Segmented({
  def,
  current,
  onApply,
  options,
}: ControlProps & { options: DashboardFilterOption[] }) {
  return (
    <div
      role="group"
      aria-label={def.label}
      className="flex overflow-hidden rounded-md border text-xs"
    >
      {options.map((o) => (
        <button
          key={o.value === '' ? '__all' : o.value}
          type="button"
          aria-pressed={current === o.value}
          className={cn(
            'border-l px-2.5 py-1 font-medium transition-colors first:border-l-0',
            current === o.value
              ? 'bg-primary text-primary-foreground'
              : 'bg-card text-muted-foreground hover:bg-secondary hover:text-foreground',
          )}
          onClick={() => onApply(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

const SELECT =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** ≤3 options → segmented control, otherwise a native select (+ "All"). */
function SelectControl({
  def,
  current,
  onApply,
  options,
  none,
}: ControlProps & { options: DashboardFilterOption[]; none: string }) {
  if (options.length <= 3) {
    return (
      <Segmented
        def={def}
        current={current}
        onApply={onApply}
        options={[{ value: '', label: none }, ...options]}
      />
    );
  }
  return (
    <select
      aria-label={def.label}
      className={SELECT}
      value={current}
      onChange={(e) => onApply(e.target.value)}
    >
      <option value="">{none}</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

interface Props {
  def: DashboardFilterDef;
  values: FilterValues;
  ask: AskChoices;
  onChange: (value: string) => void;
  live?: boolean;
}

export function FilterControl({ def, values, ask, onChange, live = false }: Props) {
  const { t, i18n } = useTranslation('dash');
  /** What is typed and not applied. */
  const [draft, setDraft] = useState<string | null>(null);
  const current = valueIn(values, def);
  const apply = (value: string) => {
    setDraft(null);
    onChange(typedIn(def, value));
  };
  const type = live ? onChange : setDraft;

  if (isSourced(def)) {
    return (
      <ChoiceSelect
        def={def}
        values={values}
        ask={ask}
        onChange={apply}
        selectClass={SELECT}
        inputClass={cn(SELECT, 'w-40')}
      />
    );
  }
  const options = namedOptions(def, i18n);
  if (def.type === 'select' || def.type === 'period' || options.length > 0) {
    if (def.multiple) {
      return <ManyChoice def={def} value={current} options={options} onChange={apply} />;
    }
    return (
      <SelectControl
        def={def}
        current={current}
        onApply={apply}
        options={options}
        none={t(def.type === 'period' ? 'filters:asSaved' : 'filterbar.all')}
      />
    );
  }

  switch (def.type) {
    case 'boolean':
      return (
        <Segmented
          def={def}
          current={current}
          onApply={apply}
          options={[
            { value: '', label: t('filterbar.all') },
            { value: '1', label: t('filterbar.yes') },
            { value: '0', label: t('filterbar.no') },
          ]}
        />
      );
    case 'date':
    case 'date_range':
      return (
        <OrganizationPeriodPicker
          label={def.label}
          value={current}
          onChange={apply}
          single={def.type === 'date'}
        />
      );
    default: {
      // text | number | id | location
      const value = draft ?? current;
      return (
        <div className="flex items-center gap-1">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2 top-1/2 h-3 w-3 -translate-y-1/2 text-muted-foreground" />
            <Input
              type={def.type === 'number' ? 'number' : 'text'}
              aria-label={def.label}
              placeholder={
                def.type === 'id' && def.multiple
                  ? t('filters:manyIds')
                  : def.label || t('filterbar.searchPlaceholder')
              }
              className="h-8 w-40 pl-7 text-xs"
              value={value}
              onChange={(e) => type(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !live) apply(value);
              }}
            />
          </div>
          {!live && (
            <button
              type="button"
              className="grid h-8 w-8 place-items-center rounded-md border text-muted-foreground hover:bg-secondary hover:text-foreground"
              title={t('filterbar.apply')}
              aria-label={t('filterbar.applyIn', { label: def.label })}
              onClick={() => apply(value)}
            >
              <Search className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      );
    }
  }
}
