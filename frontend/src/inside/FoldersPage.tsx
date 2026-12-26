import { ChevronRight, Compass, Folder, LayoutDashboard, Plus, Search } from 'lucide-react';
import { lazy, Suspense, useDeferredValue, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { collectionColorVar } from '@/features/collections/colors';
import { useCollections } from '@/features/collections/queries';
import { childrenOf, pathTo } from '@/features/collections/tree';
import { useDashboardList } from '@/features/dashboards/queries';
import { FavoriteStar } from '@/features/governance/components/FavoriteStar';
import { useReach } from '@/features/organizations/queries';
import type { InsideAbility } from '@/features/organizations/types';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { NewDashboardDialog } from './NewDashboardDialog';

const ExplorePage = lazy(async () => ({
  default: (await import('@/features/explore/pages/ExplorePage')).ExplorePage,
}));

export function FoldersPage() {
  const { t } = useTranslation('common');
  const { inside } = useReach();
  if (inside?.includes('browse')) return <Folders inside={inside} />;
  // A page that is only to ask questions starts there.
  if (inside?.includes('ask')) {
    return (
      <Suspense fallback={<Skeleton className="h-64" />}>
        <ExplorePage />
      </Suspense>
    );
  }
  // The other system asked for no dashboard, and the person may not look for one.
  return <EmptyState icon={LayoutDashboard} title={t('inside.nothing')} />;
}

const tile =
  'flex min-w-0 items-center gap-2.5 rounded-lg border bg-card p-3 text-sm font-medium transition-colors hover:border-primary/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

function Folders({ inside }: { inside: InsideAbility[] }) {
  const { t } = useTranslation('common');
  const [isNew, setIsNew] = useState(false);
  const [params] = useSearchParams();
  const folder = params.get('folder');
  const [typed, setTyped] = useState('');
  const search = useDeferredValue(typed.trim());
  const collections = useCollections();
  const all = collections.data ?? [];
  // Looking for something is in all of them.
  const list = useDashboardList(search, search ? '' : (folder ?? ''));
  const path = pathTo(all, folder);
  const folders = search ? [] : childrenOf(all, folder);
  const items = list.data?.items ?? [];
  const failed = collections.isError ? collections : list.isError ? list : null;

  return (
    <div className="mx-auto max-w-6xl space-y-5">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <nav aria-label={t('inside.path')}>
          <ol className="flex flex-wrap items-center gap-1 text-sm">
            <li>
              <Link
                to="/"
                aria-current={path.length === 0 ? 'page' : undefined}
                className="rounded font-semibold focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                {t('inside.title')}
              </Link>
            </li>
            {path.map(({ ulid, name }) => (
              <li key={ulid} className="flex items-center gap-1">
                <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" aria-hidden />
                <Link
                  to={`/?folder=${ulid}`}
                  aria-current={ulid === folder ? 'page' : undefined}
                  className="rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {name}
                </Link>
              </li>
            ))}
          </ol>
        </nav>
        <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
          {inside.includes('ask') && (
            <Button variant="outline" asChild>
              <Link to="/explore?new=1">
                <Compass className="h-4 w-4" aria-hidden /> {t('inside.ask')}
              </Link>
            </Button>
          )}
          {inside.includes('edit') && (
            <Button variant="outline" onClick={() => setIsNew(true)}>
              <Plus className="h-4 w-4" aria-hidden /> {t('inside.new')}
            </Button>
          )}
          <div className="relative w-full sm:w-64">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden
            />
            <Input
              type="search"
              className="pl-8"
              aria-label={t('inside.search')}
              placeholder={t('inside.search')}
              value={typed}
              onChange={(event) => setTyped(event.target.value)}
            />
          </div>
        </div>
      </header>
      {isNew && <NewDashboardDialog folder={folder} onClose={() => setIsNew(false)} />}

      {failed && (
        <EmptyState
          icon={LayoutDashboard}
          title={errorText(failed.error)}
          action={
            <Button variant="outline" onClick={() => void failed.refetch()}>
              {t('retry')}
            </Button>
          }
        />
      )}
      {!failed && list.isPending && (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-14" />
          ))}
        </div>
      )}
      {folders.length > 0 && (
        <ul
          className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3"
          aria-label={t('inside.folders')}
        >
          {folders.map(({ ulid, name, color }) => (
            <li key={ulid}>
              <Link to={`/?folder=${ulid}`} className={tile}>
                <Folder
                  className="h-4 w-4 shrink-0"
                  style={{ color: collectionColorVar(color) }}
                  aria-hidden
                />
                <span className="truncate">{name}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {!failed && list.isSuccess && items.length === 0 && folders.length === 0 && (
        <EmptyState icon={LayoutDashboard} title={t(search ? 'inside.notFound' : 'inside.empty')} />
      )}
      {items.length > 0 && (
        <ul
          className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3"
          aria-label={t('inside.title')}
          aria-busy={list.isFetching}
        >
          {items.map(({ ulid, name, description, favorite }) => (
            <li key={ulid} className="relative">
              <Link to={`/dashboards/${ulid}`} className={`${tile} pr-12`}>
                <LayoutDashboard className="h-4 w-4 shrink-0 text-primary" aria-hidden />
                <span className="min-w-0">
                  <span className="block truncate">{name}</span>
                  {description && (
                    <span className="block truncate text-xs font-normal text-muted-foreground">
                      {description}
                    </span>
                  )}
                </span>
              </Link>
              <span className="absolute right-2 top-1/2 -translate-y-1/2">
                <FavoriteStar
                  type="dashboard"
                  ulid={ulid}
                  name={name}
                  favorite={Boolean(favorite)}
                  always
                />
              </span>
            </li>
          ))}
        </ul>
      )}
      {list.data && list.data.meta.total > items.length && (
        <p role="status" className="text-xs text-muted-foreground">
          {t('inside.more', { shown: items.length, total: list.data.meta.total })}
        </p>
      )}
    </div>
  );
}
