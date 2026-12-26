/** The numbers of one metric or of several, by the same thing and in the same period. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';
import { useCurrentOrganization } from '@/features/settings/queries';
import { errorText } from '@/lib/error-text';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { todayIn } from '@/shared/period/period';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { useMetricValues, type Metric } from './api';
import { readAddress } from './lib/address';
import { GRAINS, isSameKind, joined, sharedDimensions } from './lib/view';
import { idOf } from './MetricList';

type Values = ReturnType<typeof useMetricValues>[number];

function Chart({ values, name }: { values: Values; name: string }) {
  const { t } = useTranslation('metrics');
  if (values.isError)
    return (
      <p role="alert" className="text-sm text-destructive">
        {errorText(values.error)}
      </p>
    );
  if (values.isPending)
    return values.fetchStatus === 'idle' ? (
      <p className="text-sm text-muted-foreground">{t('noView')}</p>
    ) : (
      <Skeleton className="h-24 w-full" />
    );
  const { block } = values.data;
  return (
    <div className={`cell-block md-blocks min-w-0 ${block.type === 'kpis' ? '' : 'h-72'}`}>
      <BlockRenderer block={joined([block], [name]) ?? block} />
    </div>
  );
}

export function MetricExplorer({ metrics }: { metrics: Metric[] }) {
  const { t } = useTranslation('metrics');
  const { t: tWidgets } = useTranslation('builder');
  const [params, setParams] = useSearchParams();
  const { view, period } = readAddress(params);
  const today = todayIn(useCurrentOrganization().data?.timezone);
  const totals = useMetricValues(metrics, null, period, today);
  const values = useMetricValues(metrics, view, period, today);
  const [isTogether, setIsTogether] = useState(true);
  const dimensions = sharedDimensions(metrics);

  const change = (changes: Record<string, string | null>) =>
    setParams(
      (before) => {
        const next = new URLSearchParams(before);
        for (const [name, value] of Object.entries(changes)) {
          if (value === null) next.delete(name);
          else next.set(name, value);
        }
        return next;
      },
      { replace: true },
    );

  const canJoin = metrics.length > 1 && 'grain' in view && isSameKind(metrics);
  const blocks = values.flatMap(({ data }) => (data ? [data.block] : []));
  const one =
    canJoin && isTogether && blocks.length === metrics.length
      ? joined(
          blocks,
          metrics.map((metric) =>
            metrics.some((other) => other !== metric && other.label === metric.label)
              ? `${metric.label} (${metric.dataset.name})`
              : metric.label,
          ),
        )
      : null;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start gap-3">
        <label className="flex flex-col gap-1 text-xs font-medium">
          {t('view.by')}
          <NativeSelect
            value={'field' in view ? `field:${view.field}` : view.grain}
            onChange={({ target: { value } }) =>
              change(
                value.startsWith('field:')
                  ? { by: value.slice(6), grain: null }
                  : { by: null, grain: value },
              )
            }
          >
            <optgroup label={t('view.time')}>
              {GRAINS.map((grain) => (
                <option key={grain} value={grain}>
                  {tWidgets(`dimension.buckets.${grain}`)}
                </option>
              ))}
            </optgroup>
            {dimensions.length > 0 && (
              <optgroup label={t('view.groups')}>
                {dimensions.map(({ name, label }) => (
                  <option key={name} value={`field:${name}`}>
                    {label}
                  </option>
                ))}
              </optgroup>
            )}
          </NativeSelect>
        </label>
        <div className="flex flex-col gap-1 text-xs font-medium">
          <span>{t('view.period')}</span>
          <OrganizationPeriodPicker
            label={t('view.period')}
            value={period}
            onChange={(value) => change({ period: value })}
          />
        </div>
        {canJoin && (
          <label className="flex h-9 items-center gap-2 text-sm sm:mt-5">
            <Checkbox
              checked={isTogether}
              onCheckedChange={(checked) => setIsTogether(checked === true)}
            />
            {t('compare.together')}
          </label>
        )}
      </div>
      {metrics.length > 1 && dimensions.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('compare.noGroups')}</p>
      )}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {metrics.map((metric, index) => (
          <section key={idOf(metric)} aria-label={metric.label} className="min-w-0">
            <Chart values={totals[index]} name={metric.label} />
            {metrics.length > 1 && (
              <p className="break-words px-3 text-xs text-muted-foreground">
                {metric.dataset.name}
              </p>
            )}
          </section>
        ))}
      </div>

      {one ? (
        <section aria-label={t('compare.title')} className="rounded-lg border border-border p-4">
          <div className="cell-block md-blocks h-80 min-w-0">
            <BlockRenderer block={one} />
          </div>
        </section>
      ) : (
        <div className={metrics.length > 1 ? 'grid gap-4 lg:grid-cols-2' : 'grid gap-4'}>
          {metrics.map((metric, index) => (
            <section
              key={idOf(metric)}
              aria-labelledby={`chart-of-${idOf(metric)}`}
              className="min-w-0 rounded-lg border border-border p-4"
            >
              <h2
                id={`chart-of-${idOf(metric)}`}
                className="mb-3 break-words text-sm font-semibold"
              >
                {metric.label}
              </h2>
              <Chart values={values[index]} name={metric.label} />
            </section>
          ))}
        </div>
      )}
    </div>
  );
}
