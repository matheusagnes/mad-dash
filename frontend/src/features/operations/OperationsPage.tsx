import { Activity, AlertTriangle, RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { useUpdateMonitoring } from '@/features/organization/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useOperationalHealth, type OperationalHealth } from './api';

function HealthCard({
  item,
  open,
  pending,
}: {
  item: OperationalHealth;
  open: (ulid: string, path: string) => void;
  pending: boolean;
}) {
  const { t } = useTranslation('operations');
  const running =
    item.lake.running +
    item.transforms.running +
    item.tests.running +
    item.alerts.running +
    item.reports.running;
  const sections = [
    {
      key: 'connections',
      count: item.connections.total,
      issue: item.connections.failed,
      unknown: item.connections.unverified,
      path: '/operations/details?category=connections',
    },
    {
      key: 'localUpdates',
      count: item.localUpdates.total,
      issue: item.localUpdates.failed + item.localUpdates.stale,
      unknown: item.localUpdates.unverified,
      path: '/operations/details?category=localUpdates',
    },
    // Few organizations have copies, and the others would not know what it is about.
    ...(item.lake.total > 0
      ? [
          {
            key: 'lake',
            count: item.lake.total,
            issue: item.lake.needsReview,
            unknown: item.lake.unverified,
            path: '/operations/details?category=lake',
          },
        ]
      : []),
    ...(item.transforms.total > 0
      ? [
          {
            key: 'transforms',
            count: item.transforms.total,
            issue: item.transforms.needsReview,
            unknown: item.transforms.unverified,
            path: '/operations/details?category=transforms',
          },
        ]
      : []),
    ...(item.tests.total > 0
      ? [
          {
            key: 'tests',
            count: item.tests.total,
            issue: item.tests.needsReview,
            unknown: item.tests.unverified,
            path: '/operations/details?category=tests',
          },
        ]
      : []),
    {
      key: 'alerts',
      count: item.alerts.total,
      issue: item.alerts.needsReview,
      unknown: item.alerts.unverified,
      path: '/operations/details?category=alerts',
    },
    {
      key: 'reports',
      count: item.reports.total,
      issue: item.reports.needsReview,
      unknown: item.reports.unverified,
      path: '/operations/details?category=reports',
    },
  ];
  return (
    <article className="rounded-xl border border-border bg-card p-4 sm:p-5">
      <header className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <h2 className="break-words text-lg font-semibold">{item.name}</h2>
        <span className="inline-flex items-center gap-2 rounded-md bg-muted px-3 py-1 text-sm">
          {item.status === 'attention' && (
            <AlertTriangle aria-hidden className="h-4 w-4 text-destructive" />
          )}
          {t(`status.${item.status}`)}
        </span>
      </header>
      <div className="grid grid-cols-2 gap-2 sm:gap-3 xl:grid-cols-4">
        {sections.map(({ key, count, issue, unknown, path }) => (
          <section key={key} className="rounded-lg border border-border p-3">
            <h3 className="text-sm font-medium sm:text-base">{t(`signals.${key}`)}</h3>
            <p className="mt-2 text-2xl font-semibold tabular-nums">
              {issue}
              <span className="ml-2 text-xs font-normal text-muted-foreground">
                {t('needReview')}
              </span>
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('coverage', { count, unknown })}
            </p>
            <Button
              variant="link"
              className="mt-1 h-auto min-h-11 whitespace-normal px-0 text-left"
              disabled={pending}
              onClick={() =>
                open(
                  item.ulid,
                  `${path}&state=${issue > 0 ? 'attention' : unknown > 0 ? 'unverified' : 'all'}`,
                )
              }
            >
              {t('openSignal', { signal: t(`signals.${key}`) })}
            </Button>
          </section>
        ))}
      </div>
      {running > 0 && (
        <p className="mt-3 text-sm text-muted-foreground">{t('running', { count: running })}</p>
      )}
    </article>
  );
}

export function OperationsPage() {
  const { t } = useTranslation('operations');
  const { t: errors } = useTranslation('errors');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [switching, setSwitching] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const query = useOperationalHealth(search, page);
  const { isAdmin, can } = useCurrentRole();
  const user = useSessionStore((state) => state.user);
  const monitoring = useUpdateMonitoring();
  const navigate = useNavigate();
  const open = async (ulid: string, path: string) => {
    setSwitching(true);
    setFailure(null);
    try {
      await useSessionStore.getState().chooseOrganization(ulid);
      navigate(path);
    } catch (error) {
      setFailure(errors(error instanceof ApiError ? error.code : 'http.unexpected'));
      setSwitching(false);
    }
  };
  const total = Number(query.data?.meta?.total ?? 0);
  const items = [...(query.data?.data ?? [])].sort(
    (a, b) => b.issues - a.issues || a.name.localeCompare(b.name),
  );
  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-xl font-bold">
            <Activity aria-hidden className="h-5 w-5" />
            {t('title')}
          </h1>
          <p className="mt-2 max-w-3xl text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        <Button
          variant="outline"
          disabled={query.isFetching}
          onClick={() => {
            void query.refetch();
          }}
        >
          <RefreshCw aria-hidden className="mr-2 h-4 w-4" />
          {t('refresh')}
        </Button>
      </header>
      {can('monitoring') && (
        <nav aria-label={t('center.title')} className="grid gap-3 sm:grid-cols-3">
          {[
            { to: '/operations/content', key: 'content' },
            { to: '/operations/work', key: 'work' },
            ...(isAdmin ? [{ to: '/settings/security', key: 'security' }] : []),
          ].map(({ to, key }) => (
            <Link
              key={key}
              to={to}
              className="rounded-xl border border-border bg-card p-4 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <span className="block text-sm font-semibold">{t(`${key}.title`)}</span>
              <span className="mt-1 block text-xs text-muted-foreground">{t(`${key}.card`)}</span>
            </Link>
          ))}
        </nav>
      )}
      <details className="text-sm">
        <summary className="min-h-11 cursor-pointer py-3 font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-ring">
          {t('interpret')}
        </summary>
        <p className="mb-3 text-muted-foreground">{t('boundary')}</p>
        <ul className="list-disc space-y-2 pl-5 text-muted-foreground">
          <li>{t('connectionHelp')}</li>
          <li>{t('localHelp')}</li>
          <li>{t('deliveryHelp')}</li>
        </ul>
      </details>
      {isAdmin && (
        <Link
          className="w-fit text-sm text-primary underline underline-offset-4"
          to="/settings/team"
        >
          {t('manage')}
        </Link>
      )}
      <label className="flex max-w-md flex-col gap-2 text-sm font-medium">
        {t('search')}
        <Input
          value={search}
          maxLength={100}
          onChange={(event) => {
            setSearch(event.target.value);
            setPage(1);
          }}
        />
      </label>
      {failure && (
        <p role="alert" className="text-sm text-destructive">
          {failure}
        </p>
      )}
      {query.isError ? (
        <div role="alert" className="rounded-lg border border-destructive p-4">
          <p>{t('loadFailed')}</p>
          <Button
            variant="outline"
            className="mt-3"
            onClick={() => {
              void query.refetch();
            }}
          >
            {t('retry')}
          </Button>
        </div>
      ) : query.isPending ? (
        <Skeleton className="h-60 w-full" />
      ) : query.data?.data.length === 0 ? (
        <div className="rounded-xl border border-dashed border-border p-8">
          <h2 className="font-semibold">{t(search ? 'noMatches' : 'emptyTitle')}</h2>
          <p className="mt-2 max-w-2xl text-sm text-muted-foreground">
            {t(search ? 'searchHelp' : isAdmin ? 'emptyHelpAdmin' : 'emptyHelp')}
          </p>
          {isAdmin && !search && user && (
            <Button
              className="mt-4"
              disabled={monitoring.isPending}
              onClick={() =>
                monitoring.mutate(
                  { ulid: user.ulid, enabled: true },
                  { onError: (error) => toast.error(errorText(error)) },
                )
              }
            >
              {t('follow')}
            </Button>
          )}
        </div>
      ) : (
        <>
          <p className="text-sm text-muted-foreground" role="status">
            {t('total', { count: total })}
          </p>
          {items.map((item) => (
            <HealthCard
              key={item.ulid}
              item={item}
              open={(ulid, path) => {
                void open(ulid, path);
              }}
              pending={switching}
            />
          ))}
        </>
      )}
      {total > 25 && (
        <nav aria-label={t('pagination')} className="flex items-center gap-3">
          <Button variant="outline" disabled={page === 1} onClick={() => setPage(page - 1)}>
            {t('previous')}
          </Button>
          <span className="text-sm">{t('page', { page })}</span>
          <Button variant="outline" disabled={page * 25 >= total} onClick={() => setPage(page + 1)}>
            {t('next')}
          </Button>
        </nav>
      )}
      <p className="text-xs text-muted-foreground">{t('refreshHint')}</p>
      {isAdmin && (
        <Link
          to="/operations/runtime"
          className="w-fit py-3 text-sm text-primary underline underline-offset-4"
        >
          {t('runtime.title')}
        </Link>
      )}
    </div>
  );
}
