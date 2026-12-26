/** /library — the metrics and the tables that an administrator chose for everybody. */
import { LibraryBig, Table2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { dictionaryHref } from '@/features/browse/DictionaryPage';
import { useBrowseTables } from '@/features/browse/queries';
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { useMetrics } from './api';
import { MetricList } from './MetricList';

export function LibraryPage() {
  const { t } = useTranslation('metrics');
  const { t: tMetadata } = useTranslation('metadata');
  const metrics = useMetrics({ library: true });
  const tables = useBrowseTables({ library: true, perPage: 100 });
  const chosen = metrics.data?.metrics ?? [];
  const published = tables.data?.tables ?? [];
  const error = metrics.error ?? tables.error;

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <header>
        <h1 className="text-xl font-semibold">{t('library.nav')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t('library.description')}</p>
      </header>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(error)}
        </p>
      )}
      {(metrics.isPending || tables.isPending) && <Skeleton className="h-40 w-full" />}
      {metrics.isSuccess && tables.isSuccess && chosen.length + published.length === 0 && (
        <EmptyState
          icon={LibraryBig}
          title={t('library.empty')}
          description={t('library.emptyHint')}
        />
      )}
      {chosen.length > 0 && (
        <section aria-labelledby="library-metrics" className="flex flex-col gap-3">
          <h2 id="library-metrics" className="text-base font-semibold">
            {t('nav')}
          </h2>
          <MetricList metrics={chosen} />
        </section>
      )}
      {published.length > 0 && (
        <section aria-labelledby="library-tables" className="flex flex-col gap-3">
          <h2 id="library-tables" className="text-base font-semibold">
            {t('library.tables')}
          </h2>
          <ul className="divide-y divide-border rounded-lg border border-border">
            {published.map((table) => (
              <li key={`${table.dataSource.ulid}.${table.name}`} className="px-4 py-3">
                <div className="flex flex-wrap items-center gap-2">
                  <Table2 aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
                  <Link
                    to={dictionaryHref(table.dataSource.ulid ?? '', table.name)}
                    className="break-words font-medium hover:underline"
                  >
                    {table.displayName ?? table.name}
                  </Link>
                  {table.kind && (
                    <Badge variant="outline">{tMetadata(`kinds.${table.kind}`)}</Badge>
                  )}
                </div>
                {table.description && (
                  <p className="mt-1 break-words text-sm">{table.description}</p>
                )}
                <p className="mt-1 text-sm text-muted-foreground">{table.dataSource.name}</p>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
