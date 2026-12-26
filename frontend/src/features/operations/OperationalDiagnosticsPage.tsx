import { useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useTranslation } from 'react-i18next';
import { RefreshCw } from 'lucide-react';
import { AlertsModal } from '@/features/notifications/components/AlertsModal';
import { SubscriptionsModal } from '@/features/notifications/components/SubscriptionsModal';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  operationCategories,
  useOperationalDiagnostics,
  type OperationCategory,
  type OperationalDiagnostic,
} from './api';

const paths: Record<OperationCategory, string> = {
  connections: '/connections',
  localUpdates: '/models',
  lake: '/lake',
  transforms: '/transforms',
  tests: '/models',
  alerts: '/widgets',
  reports: '/dashboards',
};
const states = ['attention', 'unverified', 'running', 'recorded_ok', 'all'];

export function OperationalDiagnosticsPage() {
  const [params, setParams] = useSearchParams();
  const supplied = params.get('category');
  const category = operationCategories.includes(supplied as OperationCategory)
    ? (supplied as OperationCategory)
    : 'connections';
  const state = states.includes(params.get('state') ?? '') ? params.get('state')! : 'attention';
  const search = (params.get('search') ?? '').slice(0, 100);
  const rawPage = Number(params.get('page') ?? 1);
  const page = Number.isSafeInteger(rawPage) && rawPage > 0 ? rawPage : 1;
  const query = useOperationalDiagnostics(category, state, search, page);
  const [editing, setEditing] = useState<OperationalDiagnostic | null>(null);
  const { t, i18n } = useTranslation('operations');
  const total = Number(query.data?.meta?.total ?? 0);
  const organization = query.data?.meta?.organization as { name: string } | undefined;
  const change = (key: string, value: string) => {
    setEditing(null);
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.set(key, value);
        if (key !== 'page') next.delete('page');
        return next;
      },
      { replace: true },
    );
  };
  const close = (open: boolean) => {
    if (!open) {
      setEditing(null);
      void query.refetch();
    }
  };

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-5">
      <Link to="/operations" className="w-fit text-sm text-primary underline underline-offset-4">
        {t('diagnostics.back')}
      </Link>
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="break-words text-xl font-bold">{t('diagnostics.title')}</h1>
          {!query.isError && organization && (
            <p className="mt-2 break-words text-sm font-medium">{organization.name}</p>
          )}
        </div>
        <Button
          variant="outline"
          aria-label={t('refresh')}
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          <RefreshCw aria-hidden className="h-4 w-4 sm:mr-2" />
          <span className="hidden sm:inline">{t('refresh')}</span>
        </Button>
      </header>
      <p className="max-w-3xl text-sm text-muted-foreground">{t('diagnostics.boundary')}</p>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <label className="flex min-w-0 flex-col gap-2 text-sm font-medium">
          {t('diagnostics.category')}
          <select
            className="h-11 min-w-0 rounded-md border border-input bg-background px-2 sm:px-3"
            value={category}
            onChange={(event) => change('category', event.target.value)}
          >
            {operationCategories.map((value) => (
              <option value={value} key={value}>
                {t(`signals.${value}`)}
              </option>
            ))}
          </select>
        </label>
        <label className="flex min-w-0 flex-col gap-2 text-sm font-medium">
          {t('diagnostics.state')}
          <select
            className="h-11 min-w-0 rounded-md border border-input bg-background px-2 sm:px-3"
            value={state}
            onChange={(event) => change('state', event.target.value)}
          >
            {states.map((value) => (
              <option value={value} key={value}>
                {t(`diagnostics.states.${value}`)}
              </option>
            ))}
          </select>
        </label>
        <label className="col-span-2 flex min-w-0 flex-col gap-2 text-sm font-medium sm:col-span-1">
          {t('diagnostics.search')}
          <Input
            className="h-11"
            value={search}
            maxLength={100}
            onChange={(event) => change('search', event.target.value)}
          />
        </label>
      </div>
      {query.isError ? (
        <div role="alert" className="rounded-lg border border-destructive p-4">
          <p>{t('diagnostics.failed')}</p>
          <Button variant="outline" className="mt-3" onClick={() => void query.refetch()}>
            {t('retry')}
          </Button>
        </div>
      ) : query.isPending ? (
        <Skeleton className="h-60 w-full" />
      ) : (
        <>
          <p role="status" className="text-sm text-muted-foreground">
            {t('diagnostics.total', { count: total })}
          </p>
          {query.data?.data.length === 0 ? (
            <div className="rounded-xl border border-dashed p-6">
              <h2 className="font-semibold">{t('diagnostics.empty')}</h2>
              <p className="mt-2 text-sm text-muted-foreground">{t('diagnostics.emptyHelp')}</p>
            </div>
          ) : (
            query.data?.data.map((item) => (
              <article
                key={item.ulid}
                className="rounded-xl border border-border bg-card p-4 sm:p-5"
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <h2 className="min-w-0 break-words text-base font-semibold">{item.name}</h2>
                  <span className="rounded-md bg-muted px-2 py-1 text-xs">
                    {t(`diagnostics.states.${item.state}`)}
                  </span>
                </div>
                {(category === 'alerts' || category === 'reports') && (
                  <p className="mt-1 text-xs text-muted-foreground">
                    {t('diagnostics.reference', { reference: item.ulid.slice(-8) })}
                  </p>
                )}
                <p className="mt-3 text-sm">{t(`diagnostics.codes.${item.code}`)}</p>
                <p className="mt-2 text-xs text-muted-foreground">
                  {item.checkedAt
                    ? t('diagnostics.checkedAt', {
                        date: new Date(item.checkedAt).toLocaleString(i18n.language, {
                          dateStyle: 'short',
                          timeStyle: 'short',
                        }),
                      })
                    : t('diagnostics.noTimestamp')}
                </p>
                <div className="mt-3 flex flex-wrap gap-3">
                  <Button variant="outline" asChild>
                    <Link
                      to={`${paths[category]}/${item.resourceUlid}${category === 'tests' ? '/tests' : ''}`}
                    >
                      {t('diagnostics.open')}
                    </Link>
                  </Button>
                  {item.canEdit && (category === 'alerts' || category === 'reports') && (
                    <Button onClick={() => setEditing(item)}>
                      {t(
                        category === 'alerts'
                          ? 'diagnostics.editAlerts'
                          : 'diagnostics.editReports',
                      )}
                    </Button>
                  )}
                </div>
              </article>
            ))
          )}
          {total > 25 && (
            <nav aria-label={t('pagination')} className="flex flex-wrap items-center gap-3">
              <Button
                variant="outline"
                disabled={page === 1}
                onClick={() => change('page', String(page - 1))}
              >
                {t('previous')}
              </Button>
              <span className="text-sm">{t('page', { page })}</span>
              <Button
                variant="outline"
                disabled={page * 25 >= total}
                onClick={() => change('page', String(page + 1))}
              >
                {t('next')}
              </Button>
            </nav>
          )}
        </>
      )}
      <p className="text-xs text-muted-foreground">{t('diagnostics.recorded')}</p>
      {editing && !query.isError && category === 'alerts' && (
        <AlertsModal
          open
          onOpenChange={close}
          widgetUlid={editing.resourceUlid}
          widgetName={editing.name}
        />
      )}
      {editing && !query.isError && category === 'reports' && (
        <SubscriptionsModal open onOpenChange={close} dashboardUlid={editing.resourceUlid} />
      )}
    </div>
  );
}
