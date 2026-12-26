import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import type { Dataset } from '@/features/datasets/types';
import { GOAL_UNITS, type Goal, type GoalUnit, useGoals } from '@/features/goals/api';
import { isCalendarDate } from '@/shared/blocks/period-goal';
import { GOAL_KINDS, type GoalKind } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useBuilderStore } from '../../builder-store';
import type { PeriodGoal } from '../../types';

export function PeriodGoalPanel({ dataset }: { dataset: Dataset | null }) {
  const model = useBuilderStore((s) => s.draft.model);
  const [editing, setEditing] = useState(false);
  const { t } = useTranslation('builder');
  const { data: goals = [] } = useGoals(editing || Boolean(model.goal));
  const sets = goals.filter(
    (goal) => goal.dataset.ulid === model.datasetUlid && goal.metric === model.metrics[0]?.ref,
  );
  const fields = (dataset?.definition.fields ?? []).filter((field) =>
    ['date', 'datetime'].includes(field.type),
  );
  const eligible =
    model.metrics.length === 1 &&
    model.dimensions.length === 0 &&
    model.calculations.length === 0 &&
    fields.length > 0;
  return (
    <section aria-label={t('goal.title')} className="space-y-2 rounded-md border p-3">
      <p className="text-sm font-semibold">{t('goal.title')}</p>
      <p className="text-xs text-muted-foreground">
        {t(eligible ? 'goal.hint' : 'goal.requirements')}
      </p>
      {model.goal && 'from' in model.goal && (
        <p className="text-xs">
          {model.goal.from} → {model.goal.to}
        </p>
      )}
      {editing || model.goal ? (
        <GoalForm
          key={JSON.stringify(model.goal ?? null)}
          goal={model.goal}
          fields={fields}
          eligible={eligible}
          sets={sets}
          onDone={() => setEditing(false)}
        />
      ) : (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!eligible}
          onClick={() => setEditing(true)}
        >
          {t('goal.configure')}
        </Button>
      )}
    </section>
  );
}

function GoalForm({
  goal,
  fields,
  eligible,
  sets,
  onDone,
}: {
  goal?: PeriodGoal;
  fields: Dataset['definition']['fields'];
  eligible: boolean;
  /** The goals of the organization for this number. */
  sets: Goal[];
  onDone: () => void;
}) {
  const { t } = useTranslation('builder');
  const setGoal = useBuilderStore((s) => s.setPeriodGoal);
  const fixed = goal && 'field' in goal ? goal : undefined;
  const moving = goal && 'set' in goal ? goal : undefined;
  const [set, setSet] = useState(moving?.set ?? '');
  const [unit, setUnit] = useState<GoalUnit>(moving?.unit ?? 'month');
  const [kind, setKind] = useState<GoalKind>(fixed?.kind ?? 'reach');
  const [field, setField] = useState(fixed?.field ?? fields[0]?.name ?? '');
  const [from, setFrom] = useState(fixed?.from ?? '');
  const [to, setTo] = useState(fixed?.to ?? '');
  const [target, setTarget] = useState(fixed ? String(fixed.target) : '');
  const isKnown = sets.some(({ ulid }) => ulid === set);
  const isTyped =
    fields.some((f) => f.name === field) &&
    isCalendarDate(from) &&
    isCalendarDate(to) &&
    from <= to &&
    to < '9999-12-31' &&
    target.trim() !== '' &&
    Number.isFinite(Number(target)) &&
    Number(target) > 0;
  const valid = eligible && (set ? isKnown : isTyped);
  const month = () => {
    const now = new Date();
    const year = now.getFullYear();
    const month = now.getMonth();
    const prefix = `${year}-${String(month + 1).padStart(2, '0')}`;
    setFrom(`${prefix}-01`);
    setTo(`${prefix}-${new Date(year, month + 1, 0).getDate()}`);
  };
  return (
    <div className="space-y-3">
      {(sets.length > 0 || set) && (
        <div className="space-y-1">
          <Label htmlFor="goal-set">{t('goal.source')}</Label>
          <NativeSelect
            id="goal-set"
            className="w-full"
            value={set}
            onChange={(event) => setSet(event.target.value)}
          >
            <option value="">{t('goal.typed')}</option>
            {set && !isKnown && <option value={set}>{t('goal.unknown')}</option>}
            {sets.map(({ ulid, name }) => (
              <option key={ulid} value={ulid}>
                {name}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
      {set ? (
        <div className="space-y-1">
          <Label htmlFor="goal-unit">{t('goal.unit')}</Label>
          <NativeSelect
            id="goal-unit"
            className="w-full"
            value={unit}
            onChange={(event) => setUnit(event.target.value as GoalUnit)}
          >
            {GOAL_UNITS.map((one) => (
              <option key={one} value={one}>
                {t(`goal.units.${one}`)}
              </option>
            ))}
          </NativeSelect>
          <p className="text-xs text-muted-foreground">{t('goal.movingHint')}</p>
        </div>
      ) : (
        <>
          <div className="space-y-1">
            <Label htmlFor="goal-field">{t('goal.field')}</Label>
            <NativeSelect
              id="goal-field"
              className="w-full"
              value={field}
              onChange={(event) => setField(event.target.value)}
            >
              {!fields.some((f) => f.name === field) && (
                <option value={field}>{field || t('goal.pickField')}</option>
              )}
              {fields.map((f) => (
                <option key={f.name} value={f.name}>
                  {f.label || f.name}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="goal-from">{t('goal.from')}</Label>
              <Input
                id="goal-from"
                type="date"
                value={from}
                onChange={(e) => setFrom(e.target.value)}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="goal-to">{t('goal.to')}</Label>
              <Input
                id="goal-to"
                type="date"
                min={from || undefined}
                value={to}
                onChange={(e) => setTo(e.target.value)}
              />
            </div>
          </div>
          <Button type="button" size="sm" variant="outline" onClick={month}>
            {t('goal.thisMonth')}
          </Button>
          <div className="space-y-1">
            <Label htmlFor="goal-target">{t('goal.target')}</Label>
            <Input
              id="goal-target"
              type="number"
              min={0}
              step="any"
              value={target}
              onChange={(e) => setTarget(e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="goal-kind">{t('goal.kind')}</Label>
            <NativeSelect
              id="goal-kind"
              className="w-full"
              value={kind}
              onChange={(event) => setKind(event.target.value as GoalKind)}
            >
              {GOAL_KINDS.map((one) => (
                <option key={one} value={one}>
                  {t(`goal.kinds.${one}`)}
                </option>
              ))}
            </NativeSelect>
          </div>
          <p className="text-xs text-muted-foreground">{t('goal.datesHint')}</p>
        </>
      )}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          disabled={!valid}
          onClick={() => {
            setGoal(
              set
                ? { set, unit }
                : {
                    field,
                    from,
                    to,
                    target: Number(target),
                    ...(kind === 'reach' ? {} : { kind }),
                  },
            );
            onDone();
          }}
        >
          {t('goal.apply')}
        </Button>
        {goal ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setGoal(undefined);
              onDone();
            }}
          >
            {t('goal.remove')}
          </Button>
        ) : (
          <Button type="button" size="sm" variant="outline" onClick={onDone}>
            {t('common:cancel')}
          </Button>
        )}
      </div>
    </div>
  );
}
