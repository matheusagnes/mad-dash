/** /metrics — every metric of the models, the ones of the library first. */
import { Sigma } from 'lucide-react';
import { useDeferredValue, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { useMetrics } from './api';
import { compareHref, MOST_COMPARED } from './lib/address';
import { MetricList } from './MetricList';

export function MetricsPage() {
  const { t } = useTranslation('metrics');
  const [search, setSearch] = useState('');
  const term = useDeferredValue(search.trim());
  const [chosen, setChosen] = useState<string[]>([]);
  const query = useMetrics({ search: term });
  const metrics = query.data?.metrics ?? [];
  const total = query.data?.total ?? 0;

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h1 className="text-xl font-semibold">{t('nav')}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('description')}</p>
        </div>
        {chosen.length > 1 && (
          <Button asChild>
            <Link to={compareHref(chosen)}>{t('compare.go', { count: chosen.length })}</Link>
          </Button>
        )}
      </header>
      <Input
        type="search"
        value={search}
        onChange={(event) => setSearch(event.target.value)}
        aria-label={t('search')}
        placeholder={t('search')}
      />
      {query.isPending && <Skeleton className="h-40 w-full" />}
      {query.isError && (
        <div role="alert" className="flex flex-col items-start gap-3 text-sm">
          <p className="text-destructive">{errorText(query.error)}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.isSuccess && metrics.length === 0 && (
        <EmptyState
          icon={Sigma}
          title={t(term ? 'noMatches' : 'empty')}
          description={term ? undefined : t('emptyHint')}
          action={
            term ? undefined : (
              <Button asChild variant="outline">
                <Link to="/models">{t('common:nav.models')}</Link>
              </Button>
            )
          }
        />
      )}
      {metrics.length > 0 && (
        <MetricList
          metrics={metrics}
          chosen={chosen}
          onChoose={(id, isChosen) =>
            setChosen((before) =>
              isChosen ? [...before, id].slice(-MOST_COMPARED) : before.filter((one) => one !== id),
            )
          }
        />
      )}
      {total > metrics.length && (
        <p className="text-sm text-muted-foreground">
          {t('more', { shown: metrics.length, total })}
        </p>
      )}
    </div>
  );
}
