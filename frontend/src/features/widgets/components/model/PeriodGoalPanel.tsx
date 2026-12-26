import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Dataset } from '@/features/datasets/types';
import { isCalendarDate } from '@/shared/blocks/period-goal';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useBuilderStore } from '../../builder-store';
import type { PeriodGoal } from '../../types';

export function PeriodGoalPanel({ dataset }: { dataset: Dataset | null }) {
  const model = useBuilderStore((s) => s.draft.model);
  const [editing, setEditing] = useState(false);
  const { t } = useTranslation('builder');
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
      {model.goal && (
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
  onDone,
}: {
  goal?: PeriodGoal;
  fields: Dataset['definition']['fields'];
  eligible: boolean;
  onDone: () => void;
}) {
  const { t } = useTranslation('builder');
  const setGoal = useBuilderStore((s) => s.setPeriodGoal);
  const [field, setField] = useState(goal?.field ?? fields[0]?.name ?? '');
  const [from, setFrom] = useState(goal?.from ?? '');
  const [to, setTo] = useState(goal?.to ?? '');
  const [target, setTarget] = useState(goal ? String(goal.target) : '');
  const valid =
    eligible &&
    fields.some((f) => f.name === field) &&
    isCalendarDate(from) &&
    isCalendarDate(to) &&
    from <= to &&
    to < '9999-12-31' &&
    target.trim() !== '' &&
    Number.isFinite(Number(target)) &&
    Number(target) > 0;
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
      <div className="space-y-1">
        <Label htmlFor="goal-field">{t('goal.field')}</Label>
        <select
          id="goal-field"
          className="h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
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
        </select>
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
      <p className="text-xs text-muted-foreground">{t('goal.datesHint')}</p>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          disabled={!valid}
          onClick={() => {
            setGoal({ field, from, to, target: Number(target) });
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
