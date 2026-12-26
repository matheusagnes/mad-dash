import { ArrowLeft, Compass, Search } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { FavoriteStar } from '@/features/governance/components/FavoriteStar';
import { VerifiedBadge } from '@/features/governance/components/VerifiedBadge';
import { LineagePanel } from '@/features/lineage/components/LineagePanel';
import { ApiError, errorKey } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { useDataset } from '../queries';
import { definitionOf, FILTER_OP_LABELS, isCalculatedMetric, type MetricCondition } from '../types';

export function Conditions({
  rows,
  labelFor,
}: {
  rows: MetricCondition[];
  labelFor: (name: string, segment?: boolean) => string;
}) {
  const { t } = useTranslation('models');
  return (
    <ul className="mt-1 flex flex-col gap-1 text-sm text-muted-foreground">
      {rows.map((row, index) => (
        <li key={index} className="break-words">
          {'segment' in row
            ? t('reader.segment', { name: labelFor(row.segment, true) })
            : `${labelFor(row.field)} ${t(`metricsTab.ops.${FILTER_OP_LABELS[row.op]}`)} ${
                ['is_null', 'is_not_null'].includes(row.op) ? '' : JSON.stringify(row.value)
              }`}
        </li>
      ))}
    </ul>
  );
}

function Meaning({ of }: { of: { description?: string } }) {
  if (!of.description) return null;
  return <p className="mt-1 whitespace-pre-line break-words text-sm">{of.description}</p>;
}

/** A model is also a dictionary: readers can understand the saved indicators. */
export function DatasetReaderPage({ ulid }: { ulid: string }) {
  const { t } = useTranslation('models');
  const { t: tCommon } = useTranslation('common');
  const { t: tExplore } = useTranslation('explore');
  const { t: tErrors } = useTranslation('errors');
  const query = useDataset(ulid);
  const [search, setSearch] = useState('');
  const dataset = query.data;
  const definition = dataset ? definitionOf(dataset) : null;
  const term = search.trim().toLocaleLowerCase();
  const matches = (of: { name: string; label: string; description?: string }) =>
    `${of.name} ${of.label} ${of.description ?? ''}`.toLocaleLowerCase().includes(term);
  const fields = definition?.fields.filter(matches) ?? [];
  const metrics = definition?.metrics.filter(matches) ?? [];
  const segments = definition?.segments?.filter(matches) ?? [];
  const labelFor = (name: string, segment = false) =>
    name === '*'
      ? t('reader.allRows')
      : ((segment ? definition?.segments : definition?.fields)?.find((of) => of.name === name)
          ?.label ?? name);

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      <Button variant="ghost" size="sm" asChild className="self-start">
        <Link to="/models">
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('builder.back')}
        </Link>
      </Button>
      {query.isPending && <Skeleton className="h-40 w-full" />}
      {query.isError && (
        <div className="flex flex-col items-start gap-3">
          <p role="alert" className="text-sm text-destructive">
            {query.error instanceof ApiError && query.error.status === 404
              ? t('builder.notFound')
              : tErrors(
                  query.error instanceof ApiError ? errorKey(query.error) : 'http.unexpected',
                  {
                    defaultValue: tErrors('http.unexpected'),
                  },
                )}
          </p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {tCommon('retry')}
          </Button>
        </div>
      )}
      {!query.isError && dataset && definition && (
        <>
          <header className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="min-w-0 break-words text-xl font-semibold">{dataset.name}</h1>
              <VerifiedBadge type="dataset" ulid={ulid} verification={dataset.verification} />
              <FavoriteStar
                type="dataset"
                ulid={ulid}
                name={dataset.name}
                favorite={Boolean(dataset.favorite)}
                always
              />
            </div>
            {dataset.description && (
              <p className="break-words text-sm text-muted-foreground">{dataset.description}</p>
            )}
            <Link
              to={`/connections/${dataset.dataSource.ulid}`}
              className="self-start text-sm text-primary hover:underline"
            >
              {dataset.dataSource.name}
            </Link>
            {dataset.owner && (
              <p className="text-sm text-muted-foreground">
                {t('reader.owner', { name: dataset.owner.name })}
              </p>
            )}
            <p className="text-sm text-muted-foreground">{t('reader.description')}</p>
            <Button variant="outline" size="sm" asChild className="self-start">
              <Link to={`/explore?model=${ulid}`}>
                <Compass aria-hidden className="h-4 w-4" />
                {tExplore('fromModel.action')}
              </Link>
            </Button>
          </header>
          <label className="flex items-center gap-2">
            <Search aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span className="sr-only">{t('reader.search')}</span>
            <Input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder={t('reader.search')}
            />
          </label>
          <section aria-labelledby="model-reader-metrics" className="flex flex-col gap-3">
            <h2 id="model-reader-metrics" className="text-base font-semibold">
              {t('tabs.metrics')}
            </h2>
            {metrics.length === 0 && (
              <p className="text-sm text-muted-foreground">
                {t(term ? 'reader.noMatches' : 'reader.noMetrics')}
              </p>
            )}
            <ul className="grid gap-3 sm:grid-cols-2">
              {metrics.map((metric) => (
                <li key={metric.name} className="min-w-0 rounded-lg border border-border p-4">
                  <h3 className="break-words font-medium">{metric.label}</h3>
                  <Meaning of={metric} />
                  <p className="mt-1 break-words text-sm text-muted-foreground">
                    {isCalculatedMetric(metric)
                      ? metric.expression
                      : `${t(`metricsTab.aggs.${metric.agg}`)} · ${labelFor(metric.field)}`}
                  </p>
                  {!isCalculatedMetric(metric) && (metric.filter?.length ?? 0) > 0 && (
                    <>
                      <p className="mt-3 text-xs font-medium">{t('reader.conditions')}</p>
                      <Conditions rows={metric.filter ?? []} labelFor={labelFor} />
                    </>
                  )}
                </li>
              ))}
            </ul>
          </section>
          {definition.segments && (
            <section aria-labelledby="model-reader-segments" className="flex flex-col gap-3">
              <h2 id="model-reader-segments" className="text-base font-semibold">
                {t('tabs.segments')}
              </h2>
              {segments.length === 0 && (
                <p className="text-sm text-muted-foreground">{t('reader.noMatches')}</p>
              )}
              <ul className="grid gap-3 sm:grid-cols-2">
                {segments.map((segment) => (
                  <li key={segment.name} className="min-w-0 rounded-lg border border-border p-4">
                    <h3 className="break-words font-medium">{segment.label}</h3>
                    <Meaning of={segment} />
                    <Conditions rows={segment.filter} labelFor={labelFor} />
                  </li>
                ))}
              </ul>
            </section>
          )}
          <section aria-labelledby="model-reader-fields" className="flex flex-col gap-3">
            <h2 id="model-reader-fields" className="text-base font-semibold">
              {t('tabs.fields')}
            </h2>
            {fields.length === 0 && (
              <p className="text-sm text-muted-foreground">{t('reader.noMatches')}</p>
            )}
            <ul className="divide-y divide-border rounded-lg border border-border">
              {fields.map((field) => (
                <li key={field.name} className="flex flex-wrap items-center gap-2 px-4 py-3">
                  <div className="min-w-0 flex-1 break-words text-sm">
                    <span className="font-medium">{field.label}</span>
                    <Meaning of={field} />
                  </div>
                  <Badge variant="secondary">{t(`types.${field.type}`)}</Badge>
                </li>
              ))}
            </ul>
          </section>
          <LineagePanel node={`dataset:${ulid}`} />
        </>
      )}
    </div>
  );
}
