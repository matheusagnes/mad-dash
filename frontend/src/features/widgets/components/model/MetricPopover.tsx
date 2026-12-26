/**
 * MetricPopover — the ⚙ popover of a metric row. Named metrics are defined in
 * the model, so here they are READ-ONLY: the resolved expression note
 * ("Soma de Total", conditional-filter note when present) plus the
 * "Editar no modelo →" escape hatch. Numeric fields dropped into the well get
 * the default-aggregation note and the same link (promote it to a named
 * metric there).
 */
import { Settings2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Dataset } from '@/features/datasets/types';
import { Button } from '@/shared/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { useBuilderStore } from '../../builder-store';
import { metricInfo } from './metric-info';

export function MetricPopover({
  metricId,
  dataset,
  defaultOpen,
}: {
  metricId: string;
  dataset: Dataset | null;
  defaultOpen?: boolean;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const model = useBuilderStore((s) => s.draft.model);

  const metric = model.metrics.find((m) => m.id === metricId);
  if (!metric) return null;

  const info = metricInfo(metric.ref, dataset);

  return (
    <Popover defaultOpen={defaultOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={t('wells.settings', { name: info.label })}
          className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <Settings2 aria-hidden className="h-3.5 w-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="flex w-64 flex-col gap-2" align="end">
        <p className="text-sm font-medium">{info.label}</p>
        {info.named ? (
          <>
            <p className="text-xs text-muted-foreground">
              {info.agg === 'calculated'
                ? info.fieldLabel
                : t('metric.expression', {
                    agg: t(`metric.aggs.${info.agg}`),
                    field: info.fieldLabel,
                  })}
            </p>
            {info.hasFilter && (
              <p className="text-xs text-muted-foreground">{t('metric.conditional')}</p>
            )}
            <p className="text-[11px] leading-snug text-muted-foreground">
              {t('metric.namedNote')}
            </p>
          </>
        ) : (
          <p className="text-xs text-muted-foreground">{t('metric.fieldNote')}</p>
        )}
        {dataset !== null && (
          <Link
            to={`/models/${dataset.ulid}`}
            className="text-xs font-medium text-primary hover:underline"
          >
            {t('metric.editInModel')}
          </Link>
        )}
        <div className="flex justify-end">
          <Button
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs text-destructive hover:text-destructive"
            onClick={() => store.removeModelMetric(metricId)}
          >
            {t('wells.remove', { name: info.label })}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
