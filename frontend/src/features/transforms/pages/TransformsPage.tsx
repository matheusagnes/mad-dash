/** /transforms: the tables of the lake that are made of a query, and how each one is. */
import { Plus, Table2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useSay } from '@/features/lake/lib/say';
import { useLake } from '@/features/lake/queries';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { ErrorBox } from '../components/ErrorBox';
import { StateBadge } from '../components/StateBadge';
import { SchedulesSection } from '../components/SchedulesSection';
import { Tags } from '../components/TagsField';
import { WaitingTransformPlans } from '../components/WaitingTransformPlans';
import { stateOf } from '../lib/state';
import { useTransforms } from '../queries';

export function TransformsPage() {
  const { t } = useTranslation('transforms');
  const say = useSay();
  const lake = useLake();
  const all = useTransforms();
  const failed = all.isError ? all : lake.isError ? lake : null;
  const has = (all.data?.length ?? 0) > 0;
  // There is nothing to read before the first copy, which brings the data source.
  const ready = lake.data?.dataSourceUlid != null;

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-xl font-semibold text-foreground">{t('title')}</h1>
          <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {has && (
          <Button asChild>
            <Link to="/transforms/new">
              <Plus aria-hidden className="h-4 w-4" />
              {t('add')}
            </Link>
          </Button>
        )}
      </header>

      <WaitingTransformPlans />
      {failed && <ErrorBox error={failed.error} retry={failed.refetch} />}
      {!failed && (all.isPending || lake.isPending) && <Skeleton className="h-40" />}
      {all.isSuccess && lake.isSuccess && !has && (
        <EmptyState
          icon={Table2}
          title={t(ready ? 'empty.title' : 'empty.noLake')}
          description={t(ready ? 'empty.description' : 'empty.noLakeHint')}
          action={
            <Button asChild>
              <Link to={ready ? '/transforms/new' : '/lake'}>
                {t(ready ? 'add' : 'empty.openLake')}
              </Link>
            </Button>
          }
        />
      )}
      {has && (
        <ul className="flex flex-col gap-3">
          {all.data?.map((one) => (
            <li key={one.ulid} className="flex flex-col gap-3 rounded-lg border border-border p-4">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <Link
                  to={`/transforms/${one.ulid}`}
                  className="min-w-0 break-words rounded text-sm font-semibold hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {one.label}
                </Link>
                <StateBadge state={stateOf(one)} />
                <span className="min-w-0 break-all text-xs text-muted-foreground">
                  {one.reads.length > 0 ? t('madeOf', { tables: one.reads.join(', ') }) : one.name}
                </span>
                <Tags tags={one.tags} />
              </div>
              <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-3">
                <Fact name={t('last')} value={say.moment(one.publishedAt)} />
                <Fact name={t('rows')} value={one.rows === null ? '—' : say.count(one.rows)} />
                <Fact name={t('how.title')} value={t(`how.short.${one.mode}`)} />
              </dl>
            </li>
          ))}
        </ul>
      )}
      {has && <SchedulesSection tags={(all.data ?? []).flatMap((one) => one.tags)} />}
    </div>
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
