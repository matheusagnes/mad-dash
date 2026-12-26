/** Which numbers the overview has, each from a sum of metrics or from a formula over the others. */
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useReadableDatasets } from '@/features/datasets/queries';
import type { Dataset } from '@/features/datasets/types';
import { ApiError } from '@/lib/http';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { type Indicator, type Reading, useIndicators, useSaveIndicators } from './overview';

/** handlers/customers: how many columns there may be. */
const MOST = 12;

const datesOf = (dataset?: Dataset) =>
  (dataset?.definition.fields ?? []).filter(({ type }) => type === 'date' || type === 'datetime');

/** The name of an indicator in the formulas. It never changes, or they would lose it. */
export function keyFor(name: string, taken: string[]): string {
  const plain =
    name
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '_')
      .replace(/^[_0-9]+|_+$/g, '')
      .slice(0, 34) || 'indicator';
  let key = plain;
  for (let n = 2; taken.includes(key); n++) key = `${plain}_${n}`;
  return key;
}

interface Row extends Omit<Indicator, 'key'> {
  /** Empty until it is saved for the first time or used in a formula. */
  key: string;
  id: number;
}

const emptyReading: Reading = { dataset: '', metric: '', field: '' };

const isWhole = (row: Row) =>
  row.name.trim() !== '' &&
  (row.formula !== undefined
    ? row.formula.trim() !== ''
    : row.readings.every(({ dataset, metric, field }) => dataset && metric && field));

/** The words for what the server refused, by the rule. */
function useProblem() {
  const { t } = useTranslation('customers');
  return (error: unknown) => {
    if (!(error instanceof ApiError) || error.code !== 'validation.failed') return errorText(error);
    const rules = Object.values(error.details ?? {}).flatMap((rule) => rule);
    const known = [
      'customers_mixed',
      'adds',
      'readings_or_formula',
      'unknown_indicator',
      'formula',
    ].find((rule) => rules.includes(rule));
    return t(`indicators.problems.${known ?? 'other'}`);
  };
}

export function IndicatorsDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('customers');
  const saved = useIndicators(true);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t('indicators.title')}</DialogTitle>
          <DialogDescription>{t('indicators.hint')}</DialogDescription>
        </DialogHeader>
        {saved.isPending && <Skeleton className="h-40" />}
        {saved.isError && (
          <p role="alert" className="text-sm text-destructive">
            {errorText(saved.error)}
          </p>
        )}
        {saved.isSuccess && <Editor saved={saved.data} onClose={onClose} />}
      </DialogContent>
    </Dialog>
  );
}

function Editor({ saved, onClose }: { saved: Indicator[]; onClose: () => void }) {
  const { t } = useTranslation('customers');
  const save = useSaveIndicators();
  const problemOf = useProblem();
  const [next, setNext] = useState(saved.length + 1);
  const [rows, setRows] = useState<Row[]>(() =>
    saved.length
      ? saved.map((one, id) => ({ ...one, formula: one.formula || undefined, id }))
      : [{ id: 0, key: '', name: '', readings: [emptyReading] }],
  );
  const withKeys = (list: Row[]) => {
    const taken = list.map(({ key }) => key).filter(Boolean);
    return list.map((row) => {
      if (row.key || !row.name.trim()) return row;
      const key = keyFor(row.name, taken);
      taken.push(key);
      return { ...row, key };
    });
  };
  const change = (id: number, change: Partial<Row>) =>
    setRows((all) => all.map((row) => (row.id === id ? { ...row, ...change } : row)));
  const move = (at: number, by: number) =>
    setRows((all) => {
      const list = [...all];
      const [row] = list.splice(at, 1);
      list.splice(at + by, 0, row);
      return list;
    });

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        const list = withKeys(rows);
        setRows(list);
        save.mutate(
          list.map(({ key, name, readings, formula, percent }) => ({
            key,
            name: name.trim(),
            readings:
              formula === undefined
                ? readings.map(({ dataset, metric, field, by }) => ({ dataset, metric, field, by }))
                : [],
            ...(formula !== undefined ? { formula, percent: percent ?? false } : {}),
          })),
          { onSuccess: onClose },
        );
      }}
    >
      <ol className="flex flex-col gap-3">
        {rows.map((row, at) => (
          <li key={row.id}>
            <Fields
              row={row}
              names={withKeys(rows)
                .filter((one) => one.id !== row.id && one.formula === undefined && one.key)
                .map(({ key }) => key)}
              isFirst={at === 0}
              isLast={at === rows.length - 1}
              onChange={(next) => change(row.id, next)}
              onNamed={() => setRows(withKeys)}
              onMove={(by) => move(at, by)}
              onRemove={() => setRows((all) => all.filter(({ id }) => id !== row.id))}
            />
          </li>
        ))}
      </ol>
      {rows.length < MOST && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="self-start"
          onClick={() => {
            setRows([...rows, { id: next, key: '', name: '', readings: [emptyReading] }]);
            setNext(next + 1);
          }}
        >
          <Plus aria-hidden className="h-4 w-4" /> {t('indicators.add')}
        </Button>
      )}
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(save.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={save.isPending} onClick={onClose}>
          {t('common:cancel')}
        </Button>
        <Button type="submit" disabled={!rows.every(isWhole) || save.isPending}>
          {t('common:save')}
        </Button>
      </DialogFooter>
    </form>
  );
}

function Fields({
  row,
  names,
  isFirst,
  isLast,
  onChange,
  onNamed,
  onMove,
  onRemove,
}: {
  row: Row;
  names: string[];
  isFirst: boolean;
  isLast: boolean;
  onChange: (change: Partial<Row>) => void;
  onNamed: () => void;
  onMove: (by: number) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation('customers');
  const id = useId();
  const called = row.name.trim() || t('indicators.name');
  const icon = 'h-8 w-8 shrink-0';
  return (
    <fieldset className="flex flex-col gap-3 rounded-lg border border-border p-3">
      <legend className="sr-only">{called}</legend>
      <div className="flex flex-wrap items-end gap-2">
        <div className="flex min-w-0 flex-1 basis-48 flex-col gap-1.5">
          <Label htmlFor={`${id}-name`}>{t('indicators.name')}</Label>
          <Input
            id={`${id}-name`}
            maxLength={100}
            value={row.name}
            onChange={(event) => onChange({ name: event.target.value })}
            onBlur={onNamed}
          />
        </div>
        <div className="flex">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className={icon}
            disabled={isFirst}
            aria-label={t('indicators.up', { name: called })}
            title={t('indicators.up', { name: called })}
            onClick={() => onMove(-1)}
          >
            <ArrowUp aria-hidden className="h-4 w-4" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className={icon}
            disabled={isLast}
            aria-label={t('indicators.down', { name: called })}
            title={t('indicators.down', { name: called })}
            onClick={() => onMove(1)}
          >
            <ArrowDown aria-hidden className="h-4 w-4" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className={icon}
            aria-label={t('indicators.remove', { name: called })}
            title={t('indicators.remove', { name: called })}
            onClick={onRemove}
          >
            <Trash2 aria-hidden className="h-4 w-4" />
          </Button>
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-kind`}>{t('indicators.kind')}</Label>
        <NativeSelect
          id={`${id}-kind`}
          value={row.formula === undefined ? 'sum' : 'formula'}
          onChange={(event) =>
            onChange(
              event.target.value === 'formula'
                ? { formula: '' }
                : {
                    formula: undefined,
                    readings: row.readings.length ? row.readings : [emptyReading],
                  },
            )
          }
        >
          <option value="sum">{t('indicators.sum')}</option>
          <option value="formula">{t('indicators.formula')}</option>
        </NativeSelect>
      </div>
      {row.formula !== undefined ? (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-formula`}>{t('indicators.expression')}</Label>
          <Input
            id={`${id}-formula`}
            className="font-mono"
            maxLength={500}
            aria-describedby={`${id}-names`}
            value={row.formula}
            onChange={(event) => onChange({ formula: event.target.value })}
          />
          <p id={`${id}-names`} className="text-xs text-muted-foreground">
            {t('indicators.names', { names: names.join(', ') || '—' })}
          </p>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={row.percent ?? false}
              onCheckedChange={(checked) => onChange({ percent: checked === true })}
            />
            {t('indicators.percent')}
          </label>
        </div>
      ) : (
        <>
          {row.readings.map((reading, at) => (
            <ReadingFields
              key={at}
              reading={reading}
              onChange={(next) => onChange({ readings: row.readings.with(at, next) })}
              onRemove={
                row.readings.length > 1
                  ? () => onChange({ readings: row.readings.toSpliced(at, 1) })
                  : undefined
              }
            />
          ))}
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="self-start"
            onClick={() => onChange({ readings: [...row.readings, emptyReading] })}
          >
            <Plus aria-hidden className="h-4 w-4" /> {t('indicators.addReading')}
          </Button>
        </>
      )}
    </fieldset>
  );
}

function ReadingFields({
  reading,
  onChange,
  onRemove,
}: {
  reading: Reading;
  onChange: (reading: Reading) => void;
  onRemove?: () => void;
}) {
  const { t } = useTranslation('customers');
  const datasets = useReadableDatasets();
  const usable = (datasets.data ?? []).filter(
    (dataset) => datesOf(dataset).length > 0 && dataset.definition.metrics.length > 0,
  );
  const dataset = usable.find(({ ulid }) => ulid === reading.dataset);
  const codes = (dataset?.definition.fields ?? []).filter(
    ({ type }) => type === 'string' || type === 'number',
  );
  const named = (list: { name: string; label?: string }[]) =>
    list.map(({ name, label }) => ({ value: name, label: label || name }));
  return (
    <div className="flex items-end gap-2">
      <div className="grid min-w-0 flex-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Choice
          label={t('indicators.model')}
          value={reading.dataset}
          disabled={datasets.isPending}
          onChange={(ulid) => {
            const chosen = usable.find((one) => one.ulid === ulid);
            onChange({ dataset: ulid, metric: '', field: datesOf(chosen)[0]?.name ?? '' });
          }}
          options={[
            ...usable.map(({ ulid, name }) => ({ value: ulid, label: name })),
            ...(reading.dataset && datasets.isSuccess && !dataset
              ? [{ value: reading.dataset, label: t('indicators.gone') }]
              : []),
          ]}
        />
        <Choice
          label={t('indicators.metric')}
          value={reading.metric}
          disabled={!dataset}
          onChange={(metric) => onChange({ ...reading, metric })}
          options={named(dataset?.definition.metrics ?? [])}
        />
        <Choice
          label={t('indicators.field')}
          value={reading.field}
          disabled={!dataset}
          onChange={(field) => onChange({ ...reading, field })}
          options={named(datesOf(dataset))}
        />
        <Choice
          label={t('indicators.by')}
          value={reading.by ?? ''}
          disabled={!dataset}
          none={t('indicators.byNone')}
          onChange={(by) => onChange({ ...reading, by })}
          options={named(codes)}
        />
      </div>
      {onRemove && (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="h-8 w-8 shrink-0"
          aria-label={t('indicators.removeReading')}
          title={t('indicators.removeReading')}
          onClick={onRemove}
        >
          <Trash2 aria-hidden className="h-4 w-4" />
        </Button>
      )}
    </div>
  );
}

function Choice({
  label,
  value,
  onChange,
  options,
  disabled,
  none,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: { value: string; label: string }[];
  disabled?: boolean;
  none?: string;
}) {
  const { t } = useTranslation('customers');
  const id = useId();
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <NativeSelect
        id={id}
        value={value}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value="">{none ?? t('indicators.choose')}</option>
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </NativeSelect>
    </div>
  );
}
