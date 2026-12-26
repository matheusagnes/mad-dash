/** /metrics/:dataset/:metric — what one number means, who answers for it, and how it goes. */
import { ArrowLeft, BadgeCheck, Compass, Scale, Settings2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams } from 'react-router';
import { toast } from '@/shared/ui/sonner';
import { Conditions } from '@/features/datasets/pages/DatasetReaderPage';
import { isCalculatedMetric } from '@/features/datasets/types';
import { questionHref } from '@/features/explore/lib/links';
import { verificationSummary } from '@/features/governance/components/VerifiedBadge';
import { OwnerMenu } from '@/features/history/SavedContentMenu';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { refOf, useChangeMetric, useMetric, type OpenMetric } from './api';
import { compareHref } from './lib/address';
import { MetricBadges } from './MetricBadges';
import { MetricExplorer } from './MetricExplorer';
import { idOf } from './MetricList';
import { MetricSettings } from './MetricSettings';

function Calculated({ metric: { metric, fields } }: { metric: OpenMetric }) {
  const { t } = useTranslation('metrics');
  const { t: tModels } = useTranslation('models');
  const labelFor = (name: string) =>
    name === '*'
      ? tModels('reader.allRows')
      : (fields.find((field) => field.name === name)?.label ?? name);
  return (
    <section aria-labelledby="metric-calculated" className="flex flex-col gap-2">
      <h2 id="metric-calculated" className="text-base font-semibold">
        {t('calculated')}
      </h2>
      {isCalculatedMetric(metric) ? (
        <code className="break-words text-sm">{metric.expression}</code>
      ) : (
        <>
          <p className="break-words text-sm">
            {`${tModels(`metricsTab.aggs.${metric.agg}`)} · ${labelFor(metric.field)}`}
          </p>
          {(metric.filter?.length ?? 0) > 0 && (
            <>
              <p className="text-xs font-medium">{tModels('reader.conditions')}</p>
              <Conditions rows={metric.filter ?? []} labelFor={labelFor} />
            </>
          )}
        </>
      )}
    </section>
  );
}

function Opened({ metric }: { metric: OpenMetric }) {
  const { t, i18n } = useTranslation('metrics');
  const { t: tGovernance } = useTranslation('governance');
  const { can } = useCurrentRole();
  const isAnalyst = can('data');
  const change = useChangeMetric(refOf(metric));
  const [isSetting, setIsSetting] = useState(false);
  const said = {
    onSuccess: () => void toast.success(t('settings.saved')),
    onError: (error: Error) => void toast.error(errorText(error)),
  };
  const { verification } = metric;

  return (
    <>
      <header className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="break-words text-xl font-semibold">{metric.label}</h1>
          <MetricBadges metric={metric} />
        </div>
        {metric.description && (
          <p className="whitespace-pre-line break-words text-sm">{metric.description}</p>
        )}
        <p className="break-words text-sm text-muted-foreground">
          <Link
            to={`/models/${metric.dataset.ulid}`}
            className="text-primary underline underline-offset-2"
          >
            {metric.dataset.name}
          </Link>
          {metric.dataSource && ` · ${metric.dataSource.name}`}
          {!metric.permissions.canEdit &&
            metric.owner &&
            ` · ${t('owner', { name: metric.owner.name })}`}
        </p>
        {verification && (
          <p className="text-sm text-muted-foreground">
            {verificationSummary(verification, tGovernance, (value) =>
              value ? new Date(value).toLocaleDateString(i18n.language) : '',
            )}
            {verification.note && ` · ${verification.note}`}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" asChild>
            <Link
              to={questionHref({ kind: 'dataset', datasetUlid: metric.dataset.ulid }, [
                { kind: 'aggregate', metric: metric.name },
              ])}
            >
              <Compass aria-hidden className="h-4 w-4" />
              {t('explore')}
            </Link>
          </Button>
          <Button variant="outline" size="sm" asChild>
            <Link to={compareHref([idOf(metric)])}>
              <Scale aria-hidden className="h-4 w-4" />
              {t('compare.nav')}
            </Link>
          </Button>
          {metric.permissions.canEdit && (
            <>
              <Button variant="outline" size="sm" onClick={() => setIsSetting(true)}>
                <Settings2 aria-hidden className="h-4 w-4" />
                {t('settings.title')}
              </Button>
              <OwnerMenu
                owner={metric.owner}
                onChange={(ownerUlid) => change.mutate({ changes: { ownerUlid } }, said)}
              />
            </>
          )}
          {isAnalyst && verification?.state !== 'verified' && (
            <Button
              variant="outline"
              size="sm"
              disabled={change.isPending}
              onClick={() => change.mutate({ verify: true, note: null }, said)}
            >
              <BadgeCheck aria-hidden className="h-4 w-4" />
              {tGovernance(verification ? 'verified.renew' : 'verified.add')}
            </Button>
          )}
          {isAnalyst && verification && (
            <Button
              variant="ghost"
              size="sm"
              disabled={change.isPending}
              onClick={() => change.mutate({ verify: false }, said)}
            >
              {tGovernance('verified.remove')}
            </Button>
          )}
        </div>
      </header>
      <MetricExplorer metrics={[metric]} />
      <Calculated metric={metric} />
      <MetricSettings metric={metric} isOpen={isSetting} onOpenChange={setIsSetting} />
    </>
  );
}

export function MetricPage() {
  const { t } = useTranslation('metrics');
  const { dataset = '', metric: name = '' } = useParams();
  const query = useMetric({ dataset, name });
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      <Button variant="ghost" size="sm" asChild className="self-start">
        <Link to="/metrics">
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('back')}
        </Link>
      </Button>
      {query.isPending && <Skeleton className="h-64 w-full" />}
      {query.isError && (
        <div role="alert" className="flex flex-col items-start gap-3 text-sm">
          <p className="text-destructive">{errorText(query.error)}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.data && <Opened metric={query.data} />}
    </div>
  );
}
