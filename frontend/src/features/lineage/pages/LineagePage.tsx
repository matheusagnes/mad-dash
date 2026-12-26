import { Network, Search, TriangleAlert } from 'lucide-react';
import { lazy, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { LineagePanel } from '../components/LineagePanel';
import { typeLabelKey } from '../lib/visuals';
import { useLineageOverview } from '../queries';

/**
 * The SVG canvas is code-split on top of the route split. The route already
 * keeps this screen out of the studio's main chunk; this second boundary keeps
 * the drawing code out of the *page* chunk too, so arriving with `?node=…`
 * paints the panel immediately and streams the picture in behind it.
 */
const LineageGraphView = lazy(() =>
  import('../components/LineageGraphView').then((module) => ({ default: module.LineageGraphView })),
);

/** `/linhagem` — the workspace map, plus one object's panel when focused. */
export function LineagePage() {
  const { t } = useTranslation('lineage');
  const [searchParams, setSearchParams] = useSearchParams();
  const focus = searchParams.get('node');
  const [term, setTerm] = useState('');
  const query = useLineageOverview();
  const chosen = query.data?.nodes.find((node) => node.id === focus);
  const choose = (id: string | null) =>
    setSearchParams(
      (params) => {
        if (id === null) params.delete('node');
        else params.set('node', id);
        return params;
      },
      { preventScrollReset: true },
    );

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-foreground">{t('page.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('page.subtitle')}</p>
        </div>
        <label className="relative w-full max-w-xs">
          <span className="sr-only">{t('page.search')}</span>
          <Search
            aria-hidden
            className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            value={term}
            onChange={(event) => setTerm(event.target.value)}
            placeholder={t('page.search')}
            className="pl-8"
          />
        </label>
      </header>

      <div className={cn('grid gap-6', focus && 'lg:grid-cols-[minmax(0,1fr)_300px]')}>
        <div className="min-w-0">
          {query.isPending && <Skeleton className="h-96" aria-hidden />}

          {query.isError && (
            <p role="alert" className="text-sm text-destructive">
              {t('panel.error')}
            </p>
          )}

          {query.data && query.data.nodes.length === 0 && (
            <EmptyState
              icon={Network}
              title={t('page.emptyTitle')}
              description={t('page.emptyDescription')}
            />
          )}

          {query.data && query.data.nodes.length > 0 && (
            <div className="flex flex-col gap-3">
              {query.data.truncated && (
                <p className="flex items-center gap-2 text-xs text-amber-600 dark:text-amber-400">
                  <TriangleAlert aria-hidden className="h-3.5 w-3.5" />
                  {t('truncated')}
                </p>
              )}
              <Suspense fallback={<Skeleton className="h-96" aria-hidden />}>
                <LineageGraphView
                  nodes={query.data.nodes}
                  edges={query.data.edges}
                  term={term}
                  chosen={focus}
                  onChoose={choose}
                />
              </Suspense>
            </div>
          )}
        </div>

        {focus && (
          <div className="flex h-fit flex-col gap-3 lg:sticky lg:top-4">
            {chosen && (
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <h2 className="break-words font-semibold">{chosen.name}</h2>
                  <p className="text-xs text-muted-foreground">{t(typeLabelKey(chosen.type))}</p>
                </div>
                {chosen.href && (
                  <Button variant="outline" size="sm" asChild>
                    <Link to={chosen.href}>{t('graph.openObject')}</Link>
                  </Button>
                )}
              </div>
            )}
            <LineagePanel node={focus} isOnMap />
          </div>
        )}
      </div>
    </div>
  );
}
