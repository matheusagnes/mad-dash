/** What a metric is worth now over the whole model, before anything is saved. */
import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError, errorKey } from '@/lib/http';
import { formatNumber } from '@/shared/blocks/format';
import { Skeleton } from '@/shared/ui/skeleton';
import { datasetsApi } from '../api';
import { putMetric } from '../lib/metrics';
import { toWireDefinition, useModelStore } from '../model-store';
import { datasetKeys } from '../queries';
import type { NamedMetric } from '../types';

const TYPING_MS = 600;

export function MetricValuePreview({
  metric,
  replaced,
}: {
  /** null while there is not enough to ask. */
  metric: NamedMetric | null;
  replaced: string | null;
}) {
  const { t } = useTranslation('models');
  const { t: tErrors } = useTranslation('errors');
  const ulid = useModelStore((state) => state.datasetUlid);
  const mode = useModelStore((state) => state.mode);
  const draft = useModelStore((state) => state.definition);

  const wanted = JSON.stringify(metric);
  const [asked, setAsked] = useState(wanted);
  useEffect(() => {
    const timer = setTimeout(() => setAsked(wanted), TYPING_MS);
    return () => clearTimeout(timer);
  }, [wanted]);

  const settled = JSON.parse(asked) as NamedMetric | null;
  const preview = useQuery({
    queryKey: [...datasetKeys.all, 'metric-value', ulid, mode, draft, replaced, asked],
    queryFn: () => {
      const tried = settled as NamedMetric;
      const metrics = putMetric(draft.metrics, replaced, tried);
      return datasetsApi.preview(
        ulid as string,
        { dimensions: [], metrics: [tried.name] },
        toWireDefinition({ ...draft, metrics }, mode),
      );
    },
    enabled: ulid !== null && settled !== null,
    retry: false,
    gcTime: 0,
  });

  let shown;
  if (ulid === null) {
    shown = <span className="text-muted-foreground">{t('metricsTab.valueSaveFirst')}</span>;
  } else if (metric === null) {
    shown = <span className="text-muted-foreground">{t('metricsTab.valueIncomplete')}</span>;
  } else if (asked !== wanted || preview.isFetching) {
    shown = (
      <>
        <Skeleton className="h-6 w-28" />
        <span className="sr-only">{t('metricsTab.valueLoading')}</span>
      </>
    );
  } else if (preview.error) {
    shown = <span className="text-destructive">{explain(preview.error)}</span>;
  } else {
    const value = preview.data?.data.rows[0]?.[0] ?? null;
    const format = preview.data?.meta.columns?.[0]?.format ?? undefined;
    const number = typeof value === 'string' && value.trim() !== '' ? Number(value) : value;
    shown =
      value === null ? (
        <span className="text-muted-foreground">{t('metricsTab.valueEmpty')}</span>
      ) : (
        <strong className="text-lg font-semibold tabular-nums">
          {typeof number === 'number' && Number.isFinite(number)
            ? formatNumber(number, format)
            : String(value)}
        </strong>
      );
  }

  function explain(error: Error): string {
    if (!(error instanceof ApiError)) return t('metricsTab.valueFailed');
    const { path, line, col, ref, suggestion } = error.details ?? {};
    if (typeof path === 'string') return t('metricsTab.circular', { path });
    if (typeof ref === 'string') {
      const unknown = t('metricsTab.unknownMetric', { name: ref });
      return typeof suggestion === 'string'
        ? `${unknown} ${t('metricsTab.didYouMean', { name: suggestion })}`
        : unknown;
    }
    if (typeof col === 'number') {
      return t('metricsTab.expressionWrong', { line, col, message: error.message });
    }
    return tErrors(errorKey(error), { defaultValue: error.message });
  }

  return (
    <div className="flex min-h-14 flex-col gap-1 rounded-md bg-muted/50 px-3 py-2 text-sm">
      <span className="text-xs font-medium text-muted-foreground">{t('metricsTab.valueNow')}</span>
      <div role="status" className="break-words">
        {shown}
      </div>
    </div>
  );
}
