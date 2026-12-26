/**
 * The step trail: the whole question, read left to right.
 *
 * It is the feature's memory — without it a chained question becomes a black
 * box after the third click. Every chip can be edited in place, removed, or
 * rewound to (which drops everything after it), and each of those is one
 * undo away.
 */
import { Pencil, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { isTemporal, MODEL_FILTER_OP_KEYS } from '@/features/widgets/lib/model-fields';
import { DateFilterValue } from '@/features/widgets/components/DateFilterValue';
import { CalculationForm } from '@/features/widgets/components/calculations/CalculationForm';
import { sayDates, sayValue } from '@/shared/period/describe';
import { todayIn } from '@/shared/period/period';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { DATE_BUCKETS, type DateBucket } from '@/features/widgets/types';
import { labelOf, segmentLabel } from '../lib/catalog';
import { useExploreStore } from '../store';
import { questionContext } from '../lib/question-spec';
import { isCalculateStep, type ExploreQuestion, type ExploreStep } from '../types';

/** What a sort is by, which may be a calculation of the question. */
export function sortedBy(ref: string, steps: ExploreStep[], catalog: CatalogItem[]): string {
  const calculation = steps.filter(isCalculateStep).find((s) => s.calculation.name === ref);
  return calculation?.calculation.label ?? labelOf(catalog, ref);
}

/** One-line summary of a step — what the chip says. */
export function stepSummary(
  step: ExploreStep,
  catalog: CatalogItem[],
  t: (key: string, options?: Record<string, unknown>) => string,
  locale: string,
  steps: ExploreStep[] = [],
): string {
  switch (step.kind) {
    case 'filter':
      if (isTemporal(step.fieldType) && step.op !== 'is_null') {
        const say = (key: string, options?: Record<string, unknown>) => t(`period:${key}`, options);
        const days =
          step.op === 'between'
            ? sayDates(step.value, step.value2, locale, say)
            : sayValue(step.value, todayIn(null), locale, say);
        const op =
          step.op === '=' || step.op === 'between'
            ? ':'
            : ` ${t(`builder:modelFilters.ops.${MODEL_FILTER_OP_KEYS[step.op]}`)}`;
        return `${labelOf(catalog, step.field)}${op} ${days}`;
      }
      return `${labelOf(catalog, step.field)} ${t(`builder:modelFilters.ops.${MODEL_FILTER_OP_KEYS[step.op]}`)} ${
        step.op === 'is_null'
          ? ''
          : step.op === 'between'
            ? `${step.value} – ${step.value2}`
            : step.value
      }`.trim();
    case 'segment':
      return segmentLabel(catalog, step.segment);
    case 'group':
      return step.bucket === undefined
        ? t('trail.groupBy', { field: labelOf(catalog, step.field) })
        : t('trail.groupByBucket', {
            field: labelOf(catalog, step.field),
            bucket: t(`builder:dimension.buckets.${step.bucket}`),
          });
    case 'aggregate':
      return labelOf(catalog, step.metric);
    case 'calculate':
      return step.calculation.label ?? step.calculation.name;
    case 'sort':
      return `${sortedBy(step.ref, steps, catalog)} ${step.dir === 'asc' ? '↑' : '↓'}`;
    case 'limit':
      return t('trail.limit', { n: step.n });
  }
}

function StepEditor({
  step,
  question,
  catalog,
}: {
  step: ExploreStep;
  question: ExploreQuestion;
  catalog: CatalogItem[];
}) {
  const { t } = useTranslation('explore');
  const { t: tb } = useTranslation('builder');
  const store = useExploreStore();

  return (
    <div className="flex flex-col gap-3">
      {step.kind === 'filter' && isTemporal(step.fieldType) && (
        <DateFilterValue
          op={step.op}
          value={step.value}
          value2={step.value2}
          label={tb('modelFilters.value')}
          onChange={(condition) => store.updateStep(step.id, condition)}
        />
      )}
      {step.kind === 'filter' && !isTemporal(step.fieldType) && (
        <>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`v-${step.id}`}>{tb('modelFilters.value')}</Label>
            <Input
              id={`v-${step.id}`}
              value={step.value}
              onChange={(e) =>
                store.updateStep(step.id, { value: e.target.value }, { coalesce: `f${step.id}` })
              }
              onBlur={() => store.endCoalesce()}
            />
          </div>
          {step.op === 'between' && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`v2-${step.id}`}>{tb('modelFilters.valueTo')}</Label>
              <Input
                id={`v2-${step.id}`}
                value={step.value2}
                onChange={(e) =>
                  store.updateStep(
                    step.id,
                    { value2: e.target.value },
                    { coalesce: `f2${step.id}` },
                  )
                }
                onBlur={() => store.endCoalesce()}
              />
            </div>
          )}
        </>
      )}

      {step.kind === 'segment' && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('steps.segment')}</Label>
          <Select
            value={step.segment}
            onValueChange={(segment) => store.updateStep(step.id, { segment })}
          >
            <SelectTrigger aria-label={t('steps.segment')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {catalog
                .filter((item) => item.kind === 'segment')
                .map((item) => (
                  <SelectItem key={item.name} value={item.name}>
                    {item.label}
                  </SelectItem>
                ))}
            </SelectContent>
          </Select>
        </div>
      )}

      {step.kind === 'group' && (
        <div className="flex flex-col gap-1.5">
          <Label>{tb('dimension.bucket')}</Label>
          <Select
            value={step.bucket ?? '__raw__'}
            onValueChange={(next) =>
              store.updateStep(step.id, {
                bucket: next === '__raw__' ? undefined : (next as DateBucket),
              })
            }
          >
            <SelectTrigger aria-label={tb('dimension.bucket')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__raw__">{t('steps.rawValues')}</SelectItem>
              {DATE_BUCKETS.map((bucket: DateBucket) => (
                <SelectItem key={bucket} value={bucket}>
                  {tb(`dimension.buckets.${bucket}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}

      {step.kind === 'sort' && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('steps.sortDir')}</Label>
          <Select
            value={step.dir}
            onValueChange={(next) => store.updateStep(step.id, { dir: next as 'asc' | 'desc' })}
          >
            <SelectTrigger aria-label={t('steps.sortDir')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="desc">{t('steps.desc')}</SelectItem>
              <SelectItem value="asc">{t('steps.asc')}</SelectItem>
            </SelectContent>
          </Select>
        </div>
      )}

      {step.kind === 'aggregate' && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('steps.metric')}</Label>
          <Select
            value={step.metric}
            onValueChange={(next) => store.updateStep(step.id, { metric: next })}
          >
            <SelectTrigger aria-label={t('steps.metric')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {catalog
                .filter((item) => item.kind === 'metric')
                .map((item) => (
                  <SelectItem key={item.name} value={item.name}>
                    {item.label}
                  </SelectItem>
                ))}
            </SelectContent>
          </Select>
        </div>
      )}

      {step.kind === 'calculate' && (
        <CalculationForm
          value={step.calculation}
          context={questionContext(question, catalog)}
          onSubmit={(calculation) => store.updateStep(step.id, { calculation })}
        />
      )}

      {step.kind === 'limit' && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`n-${step.id}`}>{t('steps.limitRows', { cap: 100 })}</Label>
          <Input
            id={`n-${step.id}`}
            inputMode="numeric"
            value={String(step.n)}
            onChange={(e) => {
              const n = Number(e.target.value);
              if (Number.isFinite(n) && n >= 1) {
                store.updateStep(step.id, { n: Math.trunc(n) }, { coalesce: `n${step.id}` });
              }
            }}
            onBlur={() => store.endCoalesce()}
          />
        </div>
      )}

      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => store.truncateAfter(step.id)}
      >
        {t('trail.keepUntilHere')}
      </Button>
    </div>
  );
}

export function StepTrail({
  question,
  catalog,
  sourceName,
}: {
  question: ExploreQuestion;
  catalog: CatalogItem[];
  sourceName: string | null;
}) {
  const { t, i18n } = useTranslation('explore');
  const removeStep = useExploreStore((s) => s.removeStep);

  return (
    <ol aria-label={t('trail.label')} className="flex flex-wrap items-center gap-1.5 text-xs">
      <li className="rounded-full border border-border bg-muted px-2.5 py-1 font-medium">
        {sourceName ?? t('trail.source')}
      </li>
      {question.steps.map((step) => (
        <li
          key={step.id}
          className="flex items-center gap-1 rounded-full border border-border px-2 py-0.5"
        >
          <span className="max-w-[18rem] truncate">
            {stepSummary(step, catalog, t, i18n.language, question.steps)}
          </span>
          <Popover>
            <PopoverTrigger asChild>
              <button
                type="button"
                aria-label={t('trail.edit')}
                className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
              >
                <Pencil aria-hidden className="h-3 w-3" />
              </button>
            </PopoverTrigger>
            <PopoverContent className="w-64" align="start">
              <StepEditor step={step} question={question} catalog={catalog} />
            </PopoverContent>
          </Popover>
          <button
            type="button"
            aria-label={t('trail.remove')}
            onClick={() => removeStep(step.id)}
            className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
          >
            <X aria-hidden className="h-3 w-3" />
          </button>
        </li>
      ))}
      {question.steps.length === 0 && <li className="text-muted-foreground">{t('trail.empty')}</li>}
    </ol>
  );
}
