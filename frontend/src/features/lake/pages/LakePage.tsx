/**
 * /lake: the copies of the organization and how each one is. Without any, how to begin. What is
 * missing in the server comes first, because nothing else works without it.
 */
import { Plus, Upload, Waves } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useDatasources } from '@/features/datasources/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { WaitingTransformPlans } from '@/features/transforms/components/WaitingTransformPlans';
import { CsvUploadDialog } from '@/features/uploads/components/CsvUploadDialog';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { ErrorBox } from '../components/ErrorBox';
import { RunProgress } from '../components/RunProgress';
import { StateBadge } from '../components/StateBadge';
import { WhatIsMissing } from '../components/WhatIsMissing';
import { useSay } from '../lib/say';
import { canCopyFrom } from '../lib/sources';
import { useLake, useLakeTables, usePlans } from '../queries';
import type { LakePlan, LakeState, LakeTable } from '../types';

export function LakePage() {
  const { t } = useTranslation('lake');
  const { isAdmin } = useCurrentRole();
  const lake = useLake();
  const tables = useLakeTables(lake.data?.enabled === true);
  const failed = lake.isError ? lake : tables.isError ? tables : null;
  const has = (tables.data?.length ?? 0) > 0;
  const plans = usePlans(lake.data?.enabled === true);
  const waiting = (plans.data ?? []).filter((plan) => plan.status === 'waiting');

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-foreground">{t('title')}</h1>
          <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {has && (
          <div className="flex flex-wrap gap-2">
            {lake.data?.dataSourceUlid && tables.data?.some((table) => table.publishedAt) && (
              <Button asChild variant="outline">
                <Link to={`/browse?datasource=${lake.data.dataSourceUlid}`}>{t('explore')}</Link>
              </Button>
            )}
            <Button asChild>
              <Link to="/lake/new">
                <Plus aria-hidden className="h-4 w-4" />
                {t('add')}
              </Link>
            </Button>
          </div>
        )}
      </header>

      {failed && <ErrorBox error={failed.error} retry={failed.refetch} />}
      {!failed && (lake.isPending || (lake.data?.enabled && tables.isPending)) && (
        <div className="flex flex-col gap-3" aria-hidden>
          <Skeleton className="h-12" />
          <Skeleton className="h-40" />
        </div>
      )}
      {lake.isSuccess && <WhatIsMissing state={lake.data} isAdmin={isAdmin} />}
      {waiting.length > 0 && <Waiting plans={waiting} />}
      <WaitingTransformPlans />
      {lake.isSuccess && has && tables.data && (
        <Tables tables={tables.data} source={lake.data.dataSourceUlid} />
      )}
      {lake.isSuccess && lake.data.bytes !== null && has && <Space state={lake.data} />}
      {isAdmin && has && (
        <Link to="/lake/people" className="w-fit text-sm underline underline-offset-4">
          {t('person.link')}
        </Link>
      )}
      {lake.data?.working && tables.isSuccess && !has && <Begin />}
    </div>
  );
}

function Waiting({ plans }: { plans: LakePlan[] }) {
  const { t } = useTranslation('lake');
  return (
    <section
      aria-labelledby="lake-plans"
      className="flex flex-col gap-2 rounded-lg border border-border bg-muted/40 p-4 text-sm"
    >
      <h2 id="lake-plans" className="font-semibold">
        {t('plan.waiting', { count: plans.length })}
      </h2>
      <ul className="flex flex-col gap-1">
        {plans.map((plan) => (
          <li key={plan.ulid}>
            <Link
              to={`/lake/plans/${plan.ulid}`}
              className="break-all underline underline-offset-4"
            >
              {t(plan.changes ? 'plan.change' : 'plan.new', { table: plan.sourceTable })}
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Begin() {
  const { t } = useTranslation('lake');
  const sources = useDatasources();
  const [uploading, setUploading] = useState(false);
  const connected = (sources.data ?? []).filter(canCopyFrom);
  const some = connected.length > 0;

  return (
    <>
      <EmptyState
        icon={Waves}
        title={t('empty.title')}
        description={t('empty.description')}
        action={
          <Button asChild>
            <Link to={some ? '/lake/new' : '/connections/new'}>
              {t(some ? 'empty.create' : 'empty.connect')}
            </Link>
          </Button>
        }
        secondaryAction={
          !some && (
            <Button variant="ghost" onClick={() => setUploading(true)}>
              <Upload aria-hidden className="h-4 w-4" />
              {t('empty.upload')}
            </Button>
          )
        }
        hint={
          some
            ? t('empty.connected', { names: connected.map((source) => source.name).join(' · ') })
            : t('empty.nothing')
        }
      />
      {uploading && <CsvUploadDialog open onOpenChange={setUploading} />}
    </>
  );
}

function Tables({ tables, source }: { tables: LakeTable[]; source: string | null }) {
  const { t } = useTranslation('lake');
  const sources = useDatasources();
  const say = useSay();
  const nameOf = (ulid: string) =>
    sources.data?.find((source) => source.ulid === ulid)?.name ?? '—';

  return (
    <ul className="flex flex-col gap-3">
      {tables.map((table) => (
        <li key={table.ulid} className="flex flex-col gap-3 rounded-lg border border-border p-4">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <Link
              to={`/lake/${table.ulid}`}
              className="min-w-0 break-words rounded text-sm font-semibold hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {table.label}
            </Link>
            <StateBadge state={table.state} />
            {table.changes.length > 0 && (
              <Badge variant="outline" className="text-amber-700 dark:text-amber-400">
                {t('changes.waiting', { count: table.changes.length })}
              </Badge>
            )}
            <span className="min-w-0 break-all text-xs text-muted-foreground">
              {t('from', { source: nameOf(table.dataSourceUlid), table: table.sourceTable })}
            </span>
            {source && table.publishedAt && (
              <Button asChild size="sm" variant="ghost" className="ml-auto">
                <Link
                  to={`/browse?datasource=${source}&table=${encodeURIComponent(table.name)}`}
                  aria-label={t('useNamed', { table: table.label })}
                >
                  {t('use')}
                </Link>
              </Button>
            )}
          </div>
          <RunProgress table={table} expected={table.rows} />
          <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
            <Fact name={t('last')} value={say.moment(table.publishedAt)} />
            <Fact
              name={t('next')}
              value={table.schedule ? say.moment(table.nextAt) : t('rhythm.manual')}
            />
            <Fact name={t('rowsLabel')} value={table.rows === null ? '—' : say.count(table.rows)} />
            <Fact name={t('space')} value={say.size(table.bytes)} />
          </dl>
        </li>
      ))}
    </ul>
  );
}

export function Fact({ name, value }: { name: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{name}</dt>
      <dd className="break-words tabular-nums">{value}</dd>
    </div>
  );
}

function Space({ state }: { state: LakeState }) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const part = Math.min(1, (state.bytes ?? 0) / state.maxBytes);
  const said = t('spaceUsed', { used: say.size(state.bytes), all: say.size(state.maxBytes) });

  return (
    <section className="flex flex-col gap-1.5">
      <p className="text-xs text-muted-foreground">{said}</p>
      <div
        role="meter"
        aria-label={t('spaceOf')}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(part * 100)}
        aria-valuetext={said}
        className="h-1.5 w-full max-w-sm overflow-hidden rounded-full bg-secondary"
      >
        <div
          className={part >= 0.8 ? 'h-full bg-amber-500' : 'h-full bg-primary'}
          style={{ width: `${part * 100}%` }}
        />
      </div>
      {part >= 0.8 && (
        <p className="text-xs text-amber-700 dark:text-amber-400">
          {t(part >= 1 ? 'spaceFull' : 'spaceNear')}
        </p>
      )}
    </section>
  );
}
