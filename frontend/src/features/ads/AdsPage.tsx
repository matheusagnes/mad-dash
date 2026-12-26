import { Megaphone, Plus, Settings2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { CHANGE_STATUSES, useAdAccounts, useAdChanges } from './api';
import { ChangeStatus } from './ChangeStatus';

/** /campaigns — what was proposed and changed in the ads. */
export function AdsPage() {
  const { t, i18n } = useTranslation('ads');
  const { isAdmin } = useCurrentRole();
  const [query, setQuery] = useSearchParams();
  const status = query.get('status') ?? '';
  const accounts = useAdAccounts();
  const changes = useAdChanges(status);
  const all = changes.data?.pages.flatMap((page) => page.data) ?? [];
  const isClosed = accounts.data !== undefined && !accounts.data.some((one) => one.enabled);

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h1 className="text-xl font-semibold">{t('nav')}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          {isAdmin && (
            <Button variant="outline" asChild>
              <Link to="/campaigns/accounts">
                <Settings2 aria-hidden className="h-4 w-4" />
                {t('accounts.title')}
              </Link>
            </Button>
          )}
          {!isClosed && (
            <Button asChild>
              <Link to="/campaigns/new">
                <Plus aria-hidden className="h-4 w-4" />
                {t('new')}
              </Link>
            </Button>
          )}
        </div>
      </header>
      {isClosed && (
        <p className="rounded-lg border p-4 text-sm">{t(isAdmin ? 'closedAdmin' : 'closed')}</p>
      )}
      <label className="flex flex-wrap items-center gap-2 text-sm">
        {t('status')}
        <select
          className="h-9 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          value={status}
          onChange={(event) =>
            setQuery(event.target.value ? { status: event.target.value } : {}, { replace: true })
          }
        >
          <option value="">{t('all')}</option>
          {CHANGE_STATUSES.map((one) => (
            <option key={one} value={one}>
              {t(`statuses.${one}`)}
            </option>
          ))}
        </select>
      </label>
      {changes.isPending && <Skeleton className="h-40 w-full" />}
      {changes.isError && <LoadFailed retry={() => void changes.refetch()} />}
      {changes.isSuccess && all.length === 0 && (
        <EmptyState icon={Megaphone} title={t('empty')} description={t('emptyHint')} />
      )}
      {all.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border">
          {all.map((change) => (
            <li key={change.ulid} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-3">
              <div className="min-w-0 flex-1 basis-56">
                <Link
                  to={`/campaigns/${change.ulid}`}
                  className="break-words text-sm font-medium hover:underline"
                >
                  {t(`does.${change.kind}`, { name: change.found.name })}
                </Link>
                <p className="break-words text-xs text-muted-foreground">
                  {[
                    change.accountName,
                    change.customer?.name,
                    change.confirmedBy
                      ? t('confirmedBy', { name: change.confirmedBy })
                      : change.proposedBy && t('proposedBy', { name: change.proposedBy }),
                    change.createdAt && when(change.createdAt, i18n.language),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              </div>
              <ChangeStatus status={change.status} />
            </li>
          ))}
        </ul>
      )}
      {changes.hasNextPage && (
        <Button
          variant="outline"
          className="self-center"
          disabled={changes.isFetchingNextPage}
          onClick={() => void changes.fetchNextPage()}
        >
          {t('more')}
        </Button>
      )}
    </div>
  );
}
