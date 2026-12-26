/** What to calculate over the answer: the fields of one calculation. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import {
  CALCULATION_KINDS,
  calculationLabel,
  calculationName,
  calculationProblem,
  comparesPeriods,
  unitsFor,
  wholesFor,
  type Calculation,
  type CalculationContext,
  type CalculationKind,
} from '../../lib/calculations';
import type { CalendarUnit } from '../../lib/grouping';

const BEFORE = 'period';
const MANY = 'many';
const NEVER = 'never';
const FILTERED = '__filtered__';

type Draft = Omit<Calculation, 'name' | 'label'>;

function Choice({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: Array<{ value: string; label: string; disabled?: boolean }>;
  onChange: (value: string) => void;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label>{label}</Label>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger aria-label={label}>
          <SelectValue placeholder={label} />
        </SelectTrigger>
        <SelectContent>
          {options.map((option) => (
            <SelectItem key={option.value} value={option.value} disabled={option.disabled}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

/** The options of one kind do not go along to another. */
const startOf = (metric: string, kind: CalculationKind): Draft => ({
  metric,
  kind,
  ...(kind === 'moving_average' ? { periods: 3 } : {}),
});

export function CalculationForm({
  value,
  context,
  onSubmit,
}: {
  /** Absent for a new one. */
  value?: Calculation;
  context: CalculationContext;
  onSubmit: (calculation: Calculation) => void;
}) {
  const { t } = useTranslation('builder');
  const id = useId();
  const [draft, setDraft] = useState<Draft>(
    value ?? startOf(context.metrics[0]?.name ?? '', 'previous'),
  );
  const automatic = calculationLabel(draft, context, t);
  // Empty while the name is the automatic one, which follows the choices.
  const [label, setLabel] = useState(
    value?.label !== undefined && value.label !== automatic ? value.label : '',
  );
  const patch = (change: Partial<Draft>) => setDraft((current) => ({ ...current, ...change }));

  const { kind, metric } = draft;
  const units = unitsFor(context);
  const hasTime = context.groups.some((group) => group.temporal);
  const many = draft.back !== undefined && draft.back !== 1;
  const [custom, setCustom] = useState(many);
  const before = custom ? MANY : draft.unit === undefined ? BEFORE : draft.unit;
  const wholes = wholesFor(context);
  const problem = calculationProblem(kind, metric, context);
  const unitOptions = units.map((unit) => ({
    value: unit,
    label: t(`calculations.units.${unit}`, { count: draft.back ?? 1 }),
  }));

  return (
    <div className="flex flex-col gap-3">
      {context.metrics.length > 1 && (
        <Choice
          label={t('calculations.metric')}
          value={metric}
          options={context.metrics.map((item) => ({ value: item.name, label: item.label }))}
          onChange={(next) => patch({ metric: next })}
        />
      )}
      <Choice
        label={t('calculations.kind')}
        value={kind}
        options={CALCULATION_KINDS.map((option) => ({
          value: option,
          label: t(`calculations.kinds.${option}`),
        }))}
        onChange={(next) => {
          setDraft(startOf(metric, next as CalculationKind));
          setCustom(false);
        }}
      />

      {comparesPeriods(kind) && (
        <>
          <Choice
            label={t('calculations.compareWith')}
            value={before}
            options={[
              { value: BEFORE, label: t('calculations.beforeOptions.period') },
              ...units
                .filter((unit) => unit === 'month' || unit === 'quarter' || unit === 'year')
                .map((unit) => ({ value: unit, label: t(`calculations.beforeOptions.${unit}`) })),
              { value: MANY, label: t('calculations.beforeOptions.many') },
            ]}
            onChange={(next) => {
              setCustom(next === MANY);
              if (next === BEFORE) patch({ back: undefined, unit: undefined });
              else if (next === MANY) patch({ back: 2, unit: units[0] });
              else patch({ back: 1, unit: next as CalendarUnit });
            }}
          />
          {custom && (
            <div className="grid grid-cols-2 items-end gap-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`${id}-back`}>{t('calculations.howMany')}</Label>
                <Input
                  id={`${id}-back`}
                  type="number"
                  min={1}
                  max={1000}
                  value={draft.back ?? 1}
                  onChange={(event) =>
                    patch({
                      back: Math.min(
                        1000,
                        Math.max(1, Math.trunc(Number(event.target.value)) || 1),
                      ),
                    })
                  }
                />
              </div>
              <Choice
                label={t('calculations.unit')}
                value={draft.unit ?? ''}
                options={unitOptions}
                onChange={(next) => patch({ unit: next as CalendarUnit })}
              />
            </div>
          )}
          {!hasTime && context.dates.length > 1 && (
            <Choice
              label={t('calculations.date')}
              value={draft.date ?? FILTERED}
              options={[
                { value: FILTERED, label: t('calculations.dateFiltered') },
                ...context.dates.map((date) => ({ value: date.name, label: date.label })),
              ]}
              onChange={(next) => patch({ date: next === FILTERED ? undefined : next })}
            />
          )}
          {!hasTime && (
            <p className="text-xs text-muted-foreground">{t('calculations.numberHint')}</p>
          )}
        </>
      )}

      {kind === 'running_total' && problem === null && (
        <Choice
          label={t('calculations.restart')}
          value={draft.restart ?? NEVER}
          options={[
            { value: NEVER, label: t('calculations.restartOptions.never') },
            ...units
              .filter((unit) => unit !== 'day')
              .map((unit) => ({ value: unit, label: t(`calculations.restartOptions.${unit}`) })),
          ]}
          onChange={(next) =>
            patch({ restart: next === NEVER ? undefined : (next as CalendarUnit) })
          }
        />
      )}

      {kind === 'moving_average' && problem === null && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-periods`}>{t('calculations.periods')}</Label>
          <Input
            id={`${id}-periods`}
            type="number"
            min={2}
            max={1000}
            value={draft.periods ?? 3}
            onChange={(event) =>
              patch({
                periods: Math.min(1000, Math.max(2, Math.trunc(Number(event.target.value)) || 2)),
              })
            }
          />
          <p className="text-xs text-muted-foreground">{t('calculations.periodsHint')}</p>
        </div>
      )}

      {(kind === 'share' || kind === 'rank') && wholes.length > 1 && (
        <Choice
          label={t(kind === 'share' ? 'calculations.shareOf' : 'calculations.rankAmong')}
          value={JSON.stringify(draft.within ?? [])}
          options={wholes.map((whole) => ({
            value: JSON.stringify(whole.within),
            label: t(`calculations.wholes.${whole.key}`, { group: whole.label }),
          }))}
          onChange={(next) => {
            const within = JSON.parse(next) as string[];
            patch({ within: within.length > 0 ? within : undefined });
          }}
        />
      )}

      {kind === 'rank' && (
        <Choice
          label={t('calculations.first')}
          value={draft.ascending === true ? 'lowest' : 'highest'}
          options={['highest', 'lowest'].map((option) => ({
            value: option,
            label: t(`calculations.firstOptions.${option}`),
          }))}
          onChange={(next) => patch({ ascending: next === 'lowest' ? true : undefined })}
        />
      )}

      {problem !== null ? (
        <p role="alert" className="text-xs text-destructive">
          {t(`calculations.problems.${problem}`)}
        </p>
      ) : (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-label`}>{t('calculations.label')}</Label>
          <Input
            id={`${id}-label`}
            value={label}
            placeholder={automatic}
            onChange={(event) => setLabel(event.target.value)}
          />
        </div>
      )}

      <Button
        type="button"
        size="sm"
        disabled={problem !== null}
        onClick={() =>
          onSubmit({
            ...draft,
            name: value?.name ?? calculationName(draft, context.taken),
            label: label.trim() === '' ? automatic : label.trim(),
          })
        }
      >
        {t(value === undefined ? 'calculations.add' : 'calculations.save')}
      </Button>
    </div>
  );
}
