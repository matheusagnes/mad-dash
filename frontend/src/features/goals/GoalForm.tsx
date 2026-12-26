/** What a goal is of. Its numbers are in the grid. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useReadableDatasets } from '@/features/datasets/queries';
import type { Dataset } from '@/features/datasets/types';
import { errorText } from '@/lib/error-text';
import { GOAL_KINDS, type GoalKind } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { DialogFooter } from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useDatasources } from '@/features/datasources/queries';
import { useTimelines } from '@/features/timelines/queries';
import { EACH_CUSTOMER, type Goal, type OpenGoal, useChangeGoal, useCreateGoal } from './api';

const datesOf = (dataset?: Dataset) =>
  (dataset?.definition.fields ?? []).filter(({ type }) => type === 'date' || type === 'datetime');

export function GoalForm({
  goal,
  onDone,
  onCancel,
}: {
  goal?: Goal;
  onDone: (goal: OpenGoal) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation('goals');
  const id = useId();
  const datasets = useReadableDatasets();
  const create = useCreateGoal();
  const change = useChangeGoal();
  const save = goal ? change : create;

  const [name, setName] = useState(goal?.name ?? '');
  const [model, setModel] = useState(goal?.dataset.ulid ?? '');
  const [metric, setMetric] = useState(goal?.metric ?? '');
  const [field, setField] = useState(goal?.field ?? '');
  const [kind, setKind] = useState<GoalKind>(goal?.kind ?? 'reach');
  const [by, setBy] = useState(goal?.by ?? '');
  const [timeline, setTimeline] = useState(goal?.timeline?.ulid ?? '');
  const sources = useDatasources();
  const timelines = useTimelines({});
  const places = timelines.data?.items ?? [];

  // A model without a date or a number has nothing to compare.
  const usable = (datasets.data ?? []).filter(
    (dataset) => datesOf(dataset).length > 0 && dataset.definition.metrics.length > 0,
  );
  const dataset = usable.find(({ ulid }) => ulid === model);
  const dates = datesOf(dataset);
  const chosenField = field || (dates[0]?.name ?? '');
  const groups = (dataset?.definition.fields ?? []).filter(
    ({ type }) => type === 'string' || type === 'number',
  );
  const ofCustomers = sources.data?.find(
    ({ ulid }) => ulid === dataset?.dataSource.ulid,
  )?.perCustomer;

  if (datasets.isSuccess && !goal && usable.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('noModels')}</p>;
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        const sent = {
          name: name.trim(),
          metric,
          field: chosenField,
          kind,
          by: by || null,
          // Whoever saves it is who reads the number later, so it only goes when it changes.
          ...(timeline === (goal?.timeline?.ulid ?? '') ? {} : { timeline: timeline || null }),
        };
        if (goal) change.mutate({ ulid: goal.ulid, ...sent }, { onSuccess: onDone });
        else create.mutate({ ...sent, dataset: model }, { onSuccess: onDone });
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-name`}>{t('name')}</Label>
        <Input
          id={`${id}-name`}
          autoFocus
          maxLength={120}
          value={name}
          placeholder={t('namePlaceholder')}
          onChange={(event) => setName(event.target.value)}
        />
      </div>
      {!goal && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-model`}>{t('model')}</Label>
          <NativeSelect
            id={`${id}-model`}
            value={model}
            disabled={datasets.isPending}
            onChange={(event) => {
              setModel(event.target.value);
              setMetric('');
              setField('');
              setBy('');
            }}
          >
            <option value="">{t('choose')}</option>
            {usable.map((one) => (
              <option key={one.ulid} value={one.ulid}>
                {one.name}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-1.5">
          <Label htmlFor={`${id}-metric`}>{t('metric')}</Label>
          <NativeSelect
            id={`${id}-metric`}
            value={metric}
            disabled={!dataset}
            onChange={(event) => setMetric(event.target.value)}
          >
            <option value="">{t('choose')}</option>
            {dataset?.definition.metrics.map((one) => (
              <option key={one.name} value={one.name}>
                {one.label || one.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        <div className="flex min-w-0 flex-col gap-1.5">
          <Label htmlFor={`${id}-field`}>{t('field')}</Label>
          <NativeSelect
            id={`${id}-field`}
            value={chosenField}
            disabled={!dataset}
            onChange={(event) => setField(event.target.value)}
          >
            {dates.map((one) => (
              <option key={one.name} value={one.name}>
                {one.label || one.name}
              </option>
            ))}
          </NativeSelect>
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-by`}>{t('by')}</Label>
        <NativeSelect
          id={`${id}-by`}
          aria-describedby={`${id}-by-hint`}
          value={by}
          disabled={!dataset}
          onChange={(event) => setBy(event.target.value)}
        >
          <option value="">{t('byNothing')}</option>
          {(ofCustomers || by === EACH_CUSTOMER) && (
            <option value={EACH_CUSTOMER}>{t('byCustomer')}</option>
          )}
          {groups.map((one) => (
            <option key={one.name} value={one.name}>
              {one.label || one.name}
            </option>
          ))}
        </NativeSelect>
        <p id={`${id}-by-hint`} className="text-xs text-muted-foreground">
          {t(goal?.by && by !== goal.by ? 'byChanges' : 'byHint')}
        </p>
      </div>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 text-sm font-medium">{t('kind')}</legend>
        {GOAL_KINDS.map((one) => (
          <label key={one} className="flex items-start gap-2 text-sm">
            <input
              type="radio"
              name={`${id}-kind`}
              className="mt-1 accent-primary"
              checked={kind === one}
              onChange={() => setKind(one)}
            />
            <span>
              {t(`kinds.${one}`)}
              <span className="block text-xs text-muted-foreground">{t(`kindHints.${one}`)}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {!ofCustomers && (places.length > 0 || timeline !== '') && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-timeline`}>{t('timeline')}</Label>
          <NativeSelect
            id={`${id}-timeline`}
            aria-describedby={`${id}-timeline-hint`}
            value={timeline}
            onChange={(event) => setTimeline(event.target.value)}
          >
            <option value="">{t('timelineNone')}</option>
            {goal?.timeline && !places.some(({ ulid }) => ulid === goal.timeline?.ulid) && (
              <option value={goal.timeline.ulid}>{goal.timeline.name}</option>
            )}
            {places.map((one) => (
              <option key={one.ulid} value={one.ulid}>
                {one.name}
              </option>
            ))}
          </NativeSelect>
          <p id={`${id}-timeline-hint`} className="text-xs text-muted-foreground">
            {t('timelineHint')}
          </p>
        </div>
      )}
      {(save.isError || datasets.isError) && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(save.error ?? datasets.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button
          type="submit"
          disabled={!name.trim() || !dataset || !metric || !chosenField || save.isPending}
        >
          {t('common:save')}
        </Button>
      </DialogFooter>
    </form>
  );
}
