import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ChartNoAxesCombined, ChartColumn, Sigma } from 'lucide-react';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { isTemporal } from '@/features/widgets/lib/model-fields';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { guidedPlan, type GuidedIntent, type GuidedSelection } from '../lib/guided-question';
import { useExploreStore } from '../store';
import type { ExploreQuestion } from '../types';

const intents = ['total', 'trend', 'ranking'] as const;
const icons = { total: Sigma, trend: ChartNoAxesCombined, ranking: ChartColumn };

export function GuidedQuestions({
  question,
  catalog,
  compact = false,
}: {
  question: ExploreQuestion;
  catalog: CatalogItem[];
  compact?: boolean;
}) {
  const { t } = useTranslation('explore');
  const [open, setOpen] = useState(false);
  const opener = useRef<HTMLButtonElement | null>(null);
  const [selection, setSelection] = useState<GuidedSelection>({
    intent: 'total',
    metric: '',
    field: '',
    bucket: 'month',
  });
  const metrics = catalog.filter((item) => item.kind === 'metric');
  const fields = catalog.filter((item) => item.kind === 'field');
  const availableFields =
    selection.intent === 'trend' ? fields.filter((item) => isTemporal(item.type)) : fields;
  const label = (item: CatalogItem) =>
    question.source.kind === 'table' && item.metric
      ? item.metric.field === '*'
        ? t('guided.rows')
        : t(`guided.aggregations.${item.metric.agg}`, {
            field:
              catalog.find((field) => field.kind === 'field' && field.name === item.metric?.field)
                ?.label ?? item.metric.field,
          })
      : item.label;
  const selectedMetric = metrics.find((item) => item.name === selection.metric);
  const selectedField = availableFields.find((item) => item.name === selection.field);
  const plan = guidedPlan(selection, catalog);
  const filters = question.steps.filter((step) => step.kind === 'filter').length;
  const choose = (intent: GuidedIntent, button: HTMLButtonElement) => {
    opener.current = button;
    setSelection({ intent, metric: '', field: '', bucket: 'month' });
    setOpen(true);
  };
  if (metrics.length === 0) return null;
  return (
    <>
      {compact ? (
        <Button
          variant="outline"
          size="sm"
          onClick={(event) => choose('total', event.currentTarget)}
        >
          {t('guided.open')}
        </Button>
      ) : (
        <section
          aria-label={t('guided.title')}
          className="rounded-xl border border-border bg-card p-4"
        >
          <h2 className="font-semibold">{t('guided.title')}</h2>
          <p className="mt-1 text-sm text-muted-foreground">{t('guided.intro')}</p>
          <div className="mt-3 grid gap-2 sm:grid-cols-3">
            {intents.map((intent) => {
              const Icon = icons[intent];
              const available =
                intent === 'total' ||
                (intent === 'trend'
                  ? fields.some((item) => isTemporal(item.type))
                  : fields.length > 0);
              return (
                <div key={intent}>
                  <Button
                    variant="outline"
                    className="h-auto min-h-11 w-full justify-start whitespace-normal py-3 text-left"
                    disabled={!available}
                    onClick={(event) => choose(intent, event.currentTarget)}
                  >
                    <Icon aria-hidden className="mr-2 h-4 w-4 shrink-0" />
                    {t(`guided.intents.${intent}`)}
                  </Button>
                  {!available && (
                    <p className="mt-1 text-xs text-muted-foreground">
                      {t(intent === 'trend' ? 'guided.noDates' : 'guided.noFields')}
                    </p>
                  )}
                </div>
              );
            })}
          </div>
        </section>
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent
          className="max-h-[90dvh] overflow-y-auto"
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            // The three question buttons are outside Radix's DialogTrigger.
            // Applying a first question replaces them, so keep focus in main then.
            const target = opener.current?.isConnected
              ? opener.current
              : document.getElementById('main-content');
            target?.focus();
          }}
        >
          <DialogHeader>
            <DialogTitle>{t('guided.title')}</DialogTitle>
            <DialogDescription>{t('guided.confirm')}</DialogDescription>
          </DialogHeader>
          <div className="grid gap-4">
            <label className="flex flex-col gap-2 text-sm font-medium">
              {t('guided.intent')}
              <select
                className="h-11 rounded-md border border-input bg-background px-3"
                value={selection.intent}
                onChange={(event) =>
                  setSelection((current) => ({
                    ...current,
                    intent: event.target.value as GuidedIntent,
                    field: '',
                  }))
                }
              >
                {intents.map((intent) => (
                  <option value={intent} key={intent}>
                    {t(`guided.intents.${intent}`)}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex flex-col gap-2 text-sm font-medium">
              {t('guided.metric')}
              <select
                className="h-11 rounded-md border border-input bg-background px-3"
                value={selection.metric}
                onChange={(event) =>
                  setSelection((current) => ({ ...current, metric: event.target.value }))
                }
              >
                <option value="">{t('guided.pickMetric')}</option>
                {metrics.map((item) => (
                  <option value={item.name} key={item.name}>
                    {label(item)}
                  </option>
                ))}
              </select>
            </label>
            {selection.intent !== 'total' && (
              <label className="flex flex-col gap-2 text-sm font-medium">
                {t(selection.intent === 'trend' ? 'guided.date' : 'guided.group')}
                <select
                  className="h-11 rounded-md border border-input bg-background px-3"
                  value={selection.field}
                  onChange={(event) =>
                    setSelection((current) => ({ ...current, field: event.target.value }))
                  }
                >
                  <option value="">{t('guided.pickField')}</option>
                  {availableFields.map((item) => (
                    <option value={item.name} key={item.name}>
                      {item.label}
                    </option>
                  ))}
                </select>
                {availableFields.length === 0 && (
                  <span className="text-xs text-muted-foreground">
                    {t(selection.intent === 'trend' ? 'guided.noDates' : 'guided.noFields')}
                  </span>
                )}
              </label>
            )}
            {selection.intent === 'trend' && (
              <label className="flex flex-col gap-2 text-sm font-medium">
                {t('guided.bucket')}
                <select
                  className="h-11 rounded-md border border-input bg-background px-3"
                  value={selection.bucket}
                  onChange={(event) =>
                    setSelection((current) => ({
                      ...current,
                      bucket: event.target.value as GuidedSelection['bucket'],
                    }))
                  }
                >
                  {(['day', 'week', 'month', 'year'] as const).map((bucket) => (
                    <option value={bucket} key={bucket}>
                      {t(`guided.buckets.${bucket}`)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {plan && selectedMetric && (
              <div className="rounded-lg border border-border bg-muted/40 p-3" role="status">
                <p className="text-sm font-semibold">{t('guided.preview')}</p>
                <p className="mt-1 text-sm">
                  {t(`guided.summary.${selection.intent}`, {
                    metric: label(selectedMetric),
                    field: selectedField?.label ?? '',
                    bucket: t(`guided.buckets.${selection.bucket}`),
                  })}
                </p>
              </div>
            )}
            <p className="text-sm text-foreground">
              {filters > 0 ? t('guided.keepFilters', { count: filters }) : t('guided.allRows')}
            </p>
            {question.steps.some((step) => step.kind !== 'filter') && (
              <p className="text-sm text-foreground">{t('guided.replace')}</p>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>
              {t('guided.cancel')}
            </Button>
            <Button
              disabled={!plan}
              onClick={() => {
                if (plan) {
                  useExploreStore.getState().applyGuidedQuestion(plan.steps, plan.viz);
                  setOpen(false);
                }
              }}
            >
              {t('guided.apply')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
