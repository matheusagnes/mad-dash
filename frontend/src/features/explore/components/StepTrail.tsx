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
import { isCalculatedMetric } from '@/features/datasets/types';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { isTemporal, MODEL_FILTER_OP_KEYS } from '@/features/widgets/lib/model-fields';
import { DateFilterValue } from '@/features/widgets/components/DateFilterValue';
import { CalculationForm } from '@/features/widgets/components/calculations/CalculationForm';
import { sayDates, sayValue } from '@/shared/period/describe';
import { todayIn } from '@/shared/period/period';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { GroupingField } from '@/features/widgets/components/GroupingField';
import { fieldTypeOf, labelOf, segmentLabel } from '../lib/catalog';
import { useExploreStore } from '../store';
import { canGoOn, questionContext } from '../lib/question-spec';
import { isCalculateStep, stagesOf, type ExploreQuestion, type ExploreStep } from '../types';
import { ColumnForm } from './ColumnForm';
import { JoinForm } from './JoinForm';
import { MeasureForm } from './MeasureForm';
import { SummaryForm } from './SummaryForm';
import { StagePreview } from './StagePreview';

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
      if (step.param)
        return `${labelOf(catalog, step.field)}: ${step.param.label ?? step.param.name}`;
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
    case 'column':
      return `ƒ ${step.column.label}`;
    case 'measure':
      return step.measure.label;
    case 'join':
      return `⋈ ${step.join.label || step.join.name}`;
    case 'next':
      return '';
  }
}

function StepEditor({
  step,
  question,
  catalog,
  joining,
}: {
  step: ExploreStep;
  question: ExploreQuestion;
  catalog: CatalogItem[];
  joining: Joining;
}) {
  const { t } = useTranslation('explore');
  const { t: tb } = useTranslation('builder');
  const store = useExploreStore();

  return (
    <div className="flex flex-col gap-3">
      {step.kind === 'filter' && step.param && (
        <p className="text-sm text-muted-foreground">{t('trail.param')}</p>
      )}
      {step.kind === 'filter' && !step.param && isTemporal(step.fieldType) && (
        <DateFilterValue
          op={step.op}
          value={step.value}
          value2={step.value2}
          label={tb('modelFilters.value')}
          onChange={(condition) => store.updateStep(step.id, condition)}
        />
      )}
      {step.kind === 'filter' && !step.param && !isTemporal(step.fieldType) && (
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
        <GroupingField
          type={fieldTypeOf(catalog, step.field)}
          value={step}
          onChange={(grouping) =>
            store.updateStep(step.id, { bucket: undefined, step: undefined, ...grouping })
          }
        />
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

      {step.kind === 'column' && (
        <ColumnForm
          value={step.column}
          catalog={catalog}
          onSubmit={(column) => store.updateStep(step.id, { column })}
        />
      )}

      {step.kind === 'join' && (
        <JoinForm
          value={step.join}
          {...joining}
          catalog={catalog}
          onSubmit={(join) => store.updateStep(step.id, { join })}
        />
      )}

      {step.kind === 'measure' && isCalculatedMetric(step.measure) && (
        <SummaryForm
          value={step.measure}
          catalog={catalog}
          onSubmit={(measure) => store.updateStep(step.id, { measure })}
        />
      )}
      {step.kind === 'measure' && !isCalculatedMetric(step.measure) && (
        <MeasureForm
          value={step.measure}
          catalog={catalog}
          onSubmit={(measure) => store.updateStep(step.id, { measure })}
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

/** What only the form of a join has to know. */
interface Joining {
  /** With all of its steps. */
  question: ExploreQuestion;
  stage: number;
  dataSourceUlid: string | null;
}

function Chips({
  question,
  catalog,
  joining,
}: {
  question: ExploreQuestion;
  catalog: CatalogItem[];
  joining: Joining;
}) {
  const { t, i18n } = useTranslation('explore');
  const removeStep = useExploreStore((s) => s.removeStep);

  return question.steps.map((step) => (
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
        <PopoverContent
          aria-label={t('trail.edit')}
          className={
            step.kind === 'join'
              ? 'max-h-[min(70vh,36rem)] w-[min(92vw,26rem)] overflow-y-auto'
              : 'w-64'
          }
          align="start"
        >
          <StepEditor step={step} question={question} catalog={catalog} joining={joining} />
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
  ));
}

export function StepTrail({
  question,
  catalogs,
  dataSourceUlid,
  sourceName,
}: {
  question: ExploreQuestion;
  /** What each question of the chain can name. */
  catalogs: CatalogItem[][];
  dataSourceUlid: string | null;
  sourceName: string | null;
}) {
  const { t } = useTranslation('explore');
  const chosen = useExploreStore((s) => s.stage);
  const setStage = useExploreStore((s) => s.setStage);
  const dropStage = useExploreStore((s) => s.dropStage);
  const stages = stagesOf(question.steps);
  const last = stages.length - 1;
  const source = (
    <li className="rounded-full border border-border bg-muted px-2.5 py-1 font-medium">
      {sourceName ?? t('trail.source')}
    </li>
  );

  if (last === 0) {
    return (
      <ol aria-label={t('trail.label')} className="flex flex-wrap items-center gap-1.5 text-xs">
        {source}
        <Chips
          question={question}
          catalog={catalogs[0]}
          joining={{ question, stage: 0, dataSourceUlid }}
        />
        {question.steps.length === 0 && (
          <li className="text-muted-foreground">{t('trail.empty')}</li>
        )}
      </ol>
    );
  }

  return (
    <div className="flex flex-col gap-1.5">
      {stages.map((steps, at) => {
        const active = at === Math.min(chosen ?? last, last);
        return (
          <div
            // The questions of a chain have no identity but their place.
            key={at}
            className={cn(
              'flex flex-wrap items-center gap-1.5 rounded-md border px-2 py-1.5 text-xs',
              active ? 'border-primary/50 bg-primary/5' : 'border-transparent',
            )}
          >
            <button
              type="button"
              aria-pressed={active}
              title={t('stage.choose')}
              onClick={() => setStage(at === last ? null : at)}
              className="rounded px-1 py-0.5 font-medium hover:bg-muted"
            >
              {t('stage.name', { n: at + 1 })}
            </button>
            <ol
              aria-label={t('stage.steps', { n: at + 1 })}
              className="flex flex-wrap items-center gap-1.5"
            >
              {at === 0 && source}
              <Chips
                question={{ ...question, steps }}
                catalog={catalogs[at]}
                joining={{ question, stage: at, dataSourceUlid }}
              />
              {steps.length === 0 && <li className="text-muted-foreground">{t('stage.empty')}</li>}
            </ol>
            <span className="ml-auto flex items-center">
              <StagePreview question={question} stage={at} disabled={!canGoOn(question)} />
              {at > 0 && (
                <button
                  type="button"
                  aria-label={t('stage.remove', { n: at + 1 })}
                  title={t('stage.removeHint')}
                  onClick={() => dropStage(at)}
                  className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
                >
                  <X aria-hidden className="h-3.5 w-3.5" />
                </button>
              )}
            </span>
          </div>
        );
      })}
    </div>
  );
}
