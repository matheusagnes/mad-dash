/**
 * Named-metric modal — a field put together (aggregation, field and the rows that
 * count), or a calculation with other metrics, with its value as it is typed. Field options depend on the aggregation:
 * numbers only for most; min/max also dates; count/countDistinct any
 * field, and count alone offers the '*' pseudo-field (client mirror of the
 * engine/model rule).
 */
import { Plus, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { DateFilterValue } from '@/features/widgets/components/DateFilterValue';
import { Button } from '@/shared/ui/button';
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
import { useModelStore } from '../model-store';
import { namedMetricSchema } from '../schemas';
import {
  FILTER_OPS,
  FILTER_OP_LABELS,
  METRIC_AGGS,
  isCalculatedMetric,
  type DatasetField,
  type FieldSemantics,
  type FilterOp,
  type MetricAgg,
  type MetricFilter,
  type NamedMetric,
} from '../types';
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

const VALUELESS_OPS: readonly FilterOp[] = ['is_null', 'is_not_null'];
const LIST_OPS: readonly FilterOp[] = ['in', 'not_in', 'between'];

function valueForOperator(op: FilterOp, value: unknown): unknown {
  if (VALUELESS_OPS.includes(op)) return undefined;
  const values = Array.isArray(value) ? value : [value ?? ''];
  if (op === 'between') return [values[0] ?? '', values[1] ?? ''];
  if (LIST_OPS.includes(op)) return values.length > 0 ? values : [''];
  return values[0] ?? '';
}

export function NamedMetricModal({ open, onOpenChange, initial }: NamedMetricModalProps) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);
  const metrics = useModelStore((state) => state.definition.metrics);
  const addMetric = useModelStore((state) => state.addMetric);
  const updateMetric = useModelStore((state) => state.updateMetric);

  const [name, setName] = useState('');
  const [label, setLabel] = useState('');
  const [kind, setKind] = useState<Kind>('aggregated');
  const [expression, setExpression] = useState('');
  const [semantics, setSemantics] = useState<FieldSemantics>({});
  const [agg, setAgg] = useState<MetricAgg>('sum');
  const [field, setField] = useState('');
  const [percentile, setPercentile] = useState('90');
  const [filter, setFilter] = useState<MetricFilter[]>([]);
  const [errors, setErrors] = useState<FormErrors>({});

  // Derived-state reset on open (render-time adjustment, not an effect).
  const [prevOpen, setPrevOpen] = useState(false);
  if (open !== prevOpen) {
    setPrevOpen(open);
    if (open) {
      setName(initial?.name ?? '');
      setLabel(initial?.label ?? '');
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

  /** A list of days is written one by one; every other value of a date is in the picker. */
  const picksDates = (row: MetricFilter) => {
    const type = fields.find((option) => option.name === row.field)?.type;
    return (type === 'date' || type === 'datetime') && row.op !== 'in' && row.op !== 'not_in';
  };
  const setFilterRow = (index: number, patch: Partial<MetricFilter>) =>
    setFilter((rows) => rows.map((row, i) => (i === index ? { ...row, ...patch } : row)));

  const candidate: NamedMetric = {
    name: name.trim(),
    label: label.trim(),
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
                <p className="text-sm font-medium text-foreground">{t('metricsTab.filterTitle')}</p>
                <p className="text-xs text-muted-foreground">{t('metricsTab.filterHint')}</p>
                {filter.map((row, index) => (
                  <div key={index} className="flex flex-wrap items-center gap-2">
                    <NativeSelect
                      aria-label={t('metricsTab.filterField')}
                      value={row.field}
                      onChange={(event) => setFilterRow(index, { field: event.target.value })}
                    >
                      <option value="">{t('metricsTab.pickField')}</option>
                      {fields.map((option) => (
                        <option key={option.name} value={option.name}>
                          {option.name}
                        </option>
                      ))}
                    </NativeSelect>
                    <NativeSelect
                      aria-label={t('metricsTab.filterOp')}
                      value={row.op}
                      onChange={(event) => {
                        const op = event.target.value as FilterOp;
                        setFilterRow(index, { op, value: valueForOperator(op, row.value) });
                      }}
                    >
                      {FILTER_OPS.map((op) => (
                        <option key={op} value={op}>
                          {t(`metricsTab.ops.${FILTER_OP_LABELS[op]}`)}
                        </option>
                      ))}
                    </NativeSelect>
                    {picksDates(row) && !VALUELESS_OPS.includes(row.op) && (
                      <DateFilterValue
                        op={row.op}
                        value={String([row.value].flat()[0] ?? '')}
                        value2={String([row.value].flat()[1] ?? '')}
                        label={t('metricsTab.filterValue')}
                        onChange={({ op, value, value2 }) =>
                          setFilterRow(index, {
                            op,
                            value: op === 'between' ? [value, value2] : value,
                          })
                        }
                      />
                    )}
                    {!picksDates(row) && LIST_OPS.includes(row.op) && (
                      <div className="flex w-full flex-col gap-2">
                        {(Array.isArray(row.value) ? row.value : [row.value ?? '']).map(
                          (value, valueIndex, values) => (
                            <div key={valueIndex} className="flex items-center gap-2">
                              <Input
                                aria-label={t('metricsTab.listValue', {
                                  condition: index + 1,
                                  index: valueIndex + 1,
                                })}
                                value={String(value ?? '')}
                                onChange={(event) =>
                                  setFilterRow(index, {
                                    value: values.map((entry, i) =>
                                      i === valueIndex ? event.target.value : entry,
                                    ),
                                  })
                                }
                              />
                              {row.op !== 'between' && (
                                <Button
                                  variant="ghost"
                                  size="icon"
                                  aria-label={t('metricsTab.removeValue', {
                                    index: valueIndex + 1,
                                  })}
                                  onClick={() =>
                                    setFilterRow(index, {
                                      value: values.filter((_, i) => i !== valueIndex),
                                    })
                                  }
                                >
                                  <X aria-hidden className="h-4 w-4" />
                                </Button>
                              )}
                            </div>
                          ),
                        )}
                        {row.op !== 'between' && (
                          <Button
                            variant="outline"
                            size="sm"
                            className="self-start"
                            disabled={Array.isArray(row.value) && row.value.length >= 200}
                            onClick={() =>
                              setFilterRow(index, {
                                value: [...(Array.isArray(row.value) ? row.value : []), ''],
                              })
                            }
                          >
                            {t('metricsTab.addValue')}
                          </Button>
                        )}
                      </div>
                    )}
                    {!picksDates(row) &&
                      !VALUELESS_OPS.includes(row.op) &&
                      !LIST_OPS.includes(row.op) && (
                        <Input
                          aria-label={t('metricsTab.filterValue')}
                          value={
                            typeof row.value === 'string' ? row.value : String(row.value ?? '')
                          }
                          onChange={(event) => setFilterRow(index, { value: event.target.value })}
                          placeholder={t('metricsTab.valuePlaceholder')}
                          className="w-40"
                        />
                      )}
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={t('metricsTab.removeCondition')}
                      onClick={() => setFilter((rows) => rows.filter((_, i) => i !== index))}
                    >
                      <X aria-hidden className="h-4 w-4" />
                    </Button>
                  </div>
                ))}
                {errors.filter && (
                  <p role="alert" className="text-xs text-destructive">
                    {errors.filter}
                  </p>
                )}
                <Button
                  variant="ghost"
                  size="sm"
                  className="self-start"
                  onClick={() => setFilter((rows) => [...rows, { field: '', op: '=', value: '' }])}
                >
                  <Plus aria-hidden className="h-4 w-4" />
                  {t('metricsTab.addCondition')}
                </Button>
              </div>
            </>
          )}

          <MetricFormatControls value={semantics} onChange={setSemantics} />
          <MetricValuePreview metric={complete ? tried : null} replaced={initial?.name ?? null} />
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common:cancel')}
          </Button>
          <Button onClick={submit}>
            {initial ? t('metricsTab.submitSave') : t('metricsTab.submitCreate')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
