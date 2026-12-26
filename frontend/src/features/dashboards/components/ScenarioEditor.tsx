/** The scenarios of a dashboard: a name for some values of its filters. */
import { Plus, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { Scenario } from '@/shared/layout/sources';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { newItemId } from '../lib/layout';
import type { DashboardFilterDef } from '../types';

/** As in the server. */
const MOST = 10;
const MAX_NAME = 60;

/** Without the ones that say nothing, and without the values of filters that are gone. */
export function keptScenarios(scenarios: Scenario[], defs: DashboardFilterDef[]): Scenario[] {
  const known = new Set(defs.map(({ key }) => key));
  return scenarios.flatMap((one) => {
    const values = Object.fromEntries(Object.entries(one.values).filter(([key]) => known.has(key)));
    const name = one.name.trim();
    return name === '' || Object.keys(values).length === 0 ? [] : [{ ...one, name, values }];
  });
}

interface Props {
  value: Scenario[];
  defs: DashboardFilterDef[];
  onChange: (value: Scenario[]) => void;
}

export function ScenarioEditor({ value, defs, onChange }: Props) {
  const { t } = useTranslation('dash');
  const change = (id: string, patch: Partial<Scenario>) =>
    onChange(value.map((one) => (one.id === id ? { ...one, ...patch } : one)));

  return (
    <fieldset className="mt-3 flex flex-col gap-3 rounded-lg border p-3">
      <legend className="px-1 text-xs font-medium">{t('scenarios.title')}</legend>
      <p className="text-[10px] text-muted-foreground">{t('scenarios.hint')}</p>
      {value.map((one, i) => (
        <div
          key={one.id}
          role="group"
          aria-label={one.name || t('scenarios.unnamed', { at: i + 1 })}
          className="flex flex-col gap-2 rounded-md border p-2"
        >
          <div className="flex items-center gap-2">
            <Input
              className="h-8 text-xs"
              value={one.name}
              maxLength={MAX_NAME}
              aria-label={t('scenarios.name')}
              placeholder={t('scenarios.name')}
              aria-invalid={one.name.trim() === ''}
              onChange={(event) => change(one.id, { name: event.target.value })}
            />
            <Button
              variant="ghost"
              size="icon"
              aria-label={t('scenarios.remove', { name: one.name })}
              onClick={() => onChange(value.filter(({ id }) => id !== one.id))}
            >
              <Trash2 aria-hidden className="h-4 w-4" />
            </Button>
          </div>
          <div className="grid gap-2 sm:grid-cols-2">
            {defs.map((def) => (
              <label key={def.key} className="flex items-center gap-2 text-xs">
                <span className="w-28 shrink-0 truncate">{def.label}</span>
                <Input
                  className="h-8 text-xs"
                  list={def.options?.length ? `scenario-${def.key}` : undefined}
                  value={one.values[def.key] ?? ''}
                  placeholder={t(def.type === 'date_range' ? 'scenarios.range' : 'scenarios.asIs')}
                  onChange={(event) => {
                    const values = { ...one.values, [def.key]: event.target.value };
                    if (values[def.key] === '') delete values[def.key];
                    change(one.id, { values });
                  }}
                />
              </label>
            ))}
          </div>
        </div>
      ))}
      {defs.map(
        (def) =>
          def.options?.length && (
            <datalist key={def.key} id={`scenario-${def.key}`}>
              {def.options.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </datalist>
          ),
      )}
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        disabled={value.length >= MOST}
        onClick={() => onChange([...value, { id: newItemId('sc'), name: '', values: {} }])}
      >
        <Plus aria-hidden className="h-3.5 w-3.5" /> {t('scenarios.add')}
      </Button>
    </fieldset>
  );
}
