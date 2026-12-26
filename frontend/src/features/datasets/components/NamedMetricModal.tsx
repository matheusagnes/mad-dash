/**
 * Named-metric modal — a field put together (aggregation, field and the rows that
 * count), or a calculation with other metrics, with its value as it is typed. Field options depend on the aggregation:
 * numbers only for most; min/max also dates; count/countDistinct any
 * field, and count alone offers the '*' pseudo-field (client mirror of the
 * engine/model rule).
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogForm,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useModelStore } from '../model-store';
import { namedMetricSchema } from '../schemas';
import {
  METRIC_AGGS,
  isCalculatedMetric,
  type DatasetField,
  type FieldSemantics,
  type MetricAgg,
  type MetricCondition,
  type NamedMetric,
} from '../types';
import { ConditionRows } from './ConditionRows';
import { DescriptionField } from './DescriptionField';
import { MetricExpressionEditor } from './MetricExpressionEditor';
import { MetricFormatControls } from './MetricFormatControls';
import { MetricValuePreview } from './MetricValuePreview';
import { NativeSelect } from './NativeSelect';

const KINDS = ['aggregated', 'calculated'] as const;
type Kind = (typeof KINDS)[number];

interface NamedMetricModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** null → create; a metric → edit. */
  initial: NamedMetric | null;
}

interface FormErrors {
  name?: string;
  label?: string;
  field?: string;
  percentile?: string;
  filter?: string;
  expression?: string;
}

function fieldOptionsFor(agg: MetricAgg, fields: DatasetField[]): string[] {
  if (agg === 'count' || agg === 'countDistinct') return fields.map((field) => field.name);
  if (agg === 'min' || agg === 'max') {
    return fields
      .filter((field) => ['number', 'date', 'datetime'].includes(field.type))
      .map((field) => field.name);
  }
  return fields.filter((field) => field.type === 'number').map((field) => field.name);
}

export function NamedMetricModal({ open, onOpenChange, initial }: NamedMetricModalProps) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);
  const metrics = useModelStore((state) => state.definition.metrics);
  const segments = useModelStore((state) => state.definition.segments);
  const addMetric = useModelStore((state) => state.addMetric);
  const updateMetric = useModelStore((state) => state.updateMetric);

  const [name, setName] = useState('');
  const [label, setLabel] = useState('');
  const [description, setDescription] = useState('');
  const [kind, setKind] = useState<Kind>('aggregated');
  const [expression, setExpression] = useState('');
  const [semantics, setSemantics] = useState<FieldSemantics>({});
  const [agg, setAgg] = useState<MetricAgg>('sum');
  const [field, setField] = useState('');
  const [percentile, setPercentile] = useState('90');
  const [filter, setFilter] = useState<MetricCondition[]>([]);
  const [errors, setErrors] = useState<FormErrors>({});

  // Derived-state reset on open (render-time adjustment, not an effect).
  const [prevOpen, setPrevOpen] = useState(false);
  if (open !== prevOpen) {
    setPrevOpen(open);
    if (open) {
      setName(initial?.name ?? '');
      setLabel(initial?.label ?? '');
      setDescription(initial?.description ?? '');
      const calculated = initial !== null && isCalculatedMetric(initial);
      const aggregated = initial !== null && !isCalculatedMetric(initial) ? initial : null;
      setKind(calculated ? 'calculated' : 'aggregated');
      setExpression(calculated ? initial.expression : '');
      setSemantics({
        ...(initial?.semanticType ? { semanticType: initial.semanticType } : {}),
        ...(initial?.formatOptions ? { formatOptions: initial.formatOptions } : {}),
      });
      setAgg(aggregated?.agg ?? 'sum');
      setField(aggregated?.field ?? '');
      setPercentile(String(aggregated?.percentile ?? 90));
      setFilter(aggregated?.filter ?? []);
      setErrors({});
    }
  }

  const options = fieldOptionsFor(agg, fields);

  const selectAgg = (next: MetricAgg) => {
    setAgg(next);
    const valid = fieldOptionsFor(next, fields);
    if (field !== '' && !(field === '*' && next === 'count') && !valid.includes(field)) {
      setField('');
    }
    if (field === '*' && next !== 'count') setField('');
  };

  const candidate: NamedMetric = {
    name: name.trim(),
    label: label.trim(),
    ...(description.trim() ? { description: description.trim() } : {}),
    ...(kind === 'calculated'
      ? { expression: expression.trim() }
      : {
          agg,
          field,
          ...(agg === 'percentile' ? { percentile: Number(percentile) } : {}),
          ...(filter.length > 0 ? { filter } : {}),
        }),
    ...semantics,
  };
  // The value does not wait for a label, nor for a name when nobody can read it yet.
  const tried = { ...candidate, name: candidate.name || 'metric', label: candidate.label || '-' };
  const complete = open && namedMetricSchema(t).safeParse(tried).success;

  const submit = () => {
    const parsed = namedMetricSchema(t).safeParse(candidate);
    const next: FormErrors = {};
    if (!parsed.success) {
      for (const issue of parsed.error.issues) {
        const key = issue.path[0];
        if (
          key === 'name' ||
          key === 'label' ||
          key === 'field' ||
          key === 'expression' ||
          key === 'percentile'
        )
          next[key] ??= issue.message;
        if (key === 'filter') next.filter ??= t('metricsTab.filterInvalid');
      }
    }
    if (kind === 'aggregated' && !next.field && field === '*' && agg !== 'count') {
      next.field = t('validation.starOnlyCount');
    }
    const taken = metrics.some(
      (metric) => metric.name === candidate.name && metric.name !== initial?.name,
    );
    if (!next.name && taken) {
      next.name = t('validation.duplicateMetric', { name: candidate.name });
    }
    setErrors(next);
    if (Object.keys(next).length > 0) return;
    if (initial) updateMetric(initial.name, candidate);
    else addMetric(candidate);
    onOpenChange(false);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {initial ? t('metricsTab.editTitle') : t('metricsTab.createTitle')}
          </DialogTitle>
          <DialogDescription>{t('metricsTab.description')}</DialogDescription>
        </DialogHeader>

        <DialogForm onSubmit={submit}>
          <div className="flex flex-col gap-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="metric-name">{t('fields.name')}</Label>
                <Input
                  id="metric-name"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  className="font-mono"
                />
                {errors.name && (
                  <p role="alert" className="text-xs text-destructive">
                    {errors.name}
                  </p>
                )}
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="metric-label">{t('fields.label')}</Label>
                <Input
                  id="metric-label"
                  value={label}
                  onChange={(event) => setLabel(event.target.value)}
                />
                {errors.label && (
                  <p role="alert" className="text-xs text-destructive">
                    {errors.label}
                  </p>
                )}
              </div>
            </div>

            <DescriptionField
              id="metric-description"
              value={description}
              onChange={setDescription}
            />

            <fieldset className="flex flex-col gap-2">
              <legend className="mb-2 text-sm font-medium">{t('metricsTab.kind')}</legend>
              {KINDS.map((option) => (
                <label
                  key={option}
                  className="flex cursor-pointer items-start gap-2 rounded-md border border-border p-2.5 text-sm has-[:checked]:border-primary has-[:checked]:bg-primary/5"
                >
                  <input
                    type="radio"
                    name="metric-kind"
                    className="mt-0.5 accent-primary"
                    checked={kind === option}
                    onChange={() => setKind(option)}
                  />
                  <span className="flex flex-col">
                    {t(`metricsTab.kinds.${option}`)}
                    <span className="text-xs text-muted-foreground">
                      {t(`metricsTab.kindHelp.${option}`)}
                    </span>
                  </span>
                </label>
              ))}
            </fieldset>

            {kind === 'calculated' && (
              <MetricExpressionEditor
                value={expression}
                onChange={setExpression}
                metrics={metrics.filter((metric) => metric.name !== initial?.name)}
                error={errors.expression}
              />
            )}

            {kind === 'aggregated' && (
              <>
                <div className="grid gap-4 sm:grid-cols-2">
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="metric-agg">{t('metricsTab.aggLabel')}</Label>
                    <NativeSelect
                      id="metric-agg"
                      value={agg}
                      onChange={(event) => selectAgg(event.target.value as MetricAgg)}
                    >
                      {METRIC_AGGS.map((option) => (
                        <option key={option} value={option}>
                          {t(`metricsTab.aggs.${option}`)}
                        </option>
                      ))}
                    </NativeSelect>
                  </div>
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="metric-field">{t('metricsTab.fieldLabel')}</Label>
                    <NativeSelect
                      id="metric-field"
                      value={field}
                      onChange={(event) => setField(event.target.value)}
                    >
                      <option value="">{t('metricsTab.pickField')}</option>
                      {agg === 'count' && <option value="*">{t('metricsTab.star')}</option>}
                      {options.map((option) => (
                        <option key={option} value={option}>
                          {option}
                        </option>
                      ))}
                    </NativeSelect>
                    {errors.field && (
                      <p role="alert" className="text-xs text-destructive">
                        {errors.field}
                      </p>
                    )}
                  </div>
                </div>

                {agg === 'percentile' && (
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="metric-percentile">{t('metricsTab.percentile')}</Label>
                    <Input
                      id="metric-percentile"
                      type="number"
                      min={0}
                      max={100}
                      step="any"
                      className="w-32"
                      value={percentile}
                      aria-describedby="metric-percentile-help"
                      onChange={(event) => setPercentile(event.target.value)}
                    />
                    <p id="metric-percentile-help" className="text-xs text-muted-foreground">
                      {t('metricsTab.percentileHelp', { value: percentile })}
                    </p>
                    {errors.percentile && (
                      <p role="alert" className="text-xs text-destructive">
                        {errors.percentile}
                      </p>
                    )}
                  </div>
                )}

                <div className="flex flex-col gap-2">
                  <p className="text-sm font-medium text-foreground">
                    {t('metricsTab.filterTitle')}
                  </p>
                  <p className="text-xs text-muted-foreground">{t('metricsTab.filterHint')}</p>
                  <ConditionRows
                    rows={filter}
                    onChange={setFilter}
                    segments={segments}
                    error={errors.filter}
                  />
                </div>
              </>
            )}

            <MetricFormatControls value={semantics} onChange={setSemantics} />
            <MetricValuePreview metric={complete ? tried : null} replaced={initial?.name ?? null} />
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common:cancel')}
            </Button>
            <Button type="submit">
              {initial ? t('metricsTab.submitSave') : t('metricsTab.submitCreate')}
            </Button>
          </DialogFooter>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}
