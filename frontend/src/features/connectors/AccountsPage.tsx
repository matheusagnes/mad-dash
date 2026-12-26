import { Plug, Plus } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError, errorKey } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { AccountCard } from './AccountCard';
import { useAccounts, useApps, useConnections, useServices } from './api';
import { AppDialog } from './AppDialog';
import { ConnectionRow } from './ConnectionRow';

/** The accounts of other services that are read here, and what they are read through. */
export function AccountsPage() {
  const { t } = useTranslation('connectors');
  const { role, isAdmin } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const services = useServices();
  const accounts = useAccounts();
  const connections = useConnections(canEdit);
  // A reading finds out that a connection stopped, and only the accounts are asked for while they are read.
  const states = accounts.data?.map((account) => account.connection.status).join();
  const { refetch } = connections;
  useEffect(() => {
    if (canEdit && states?.includes('reconnect')) void refetch();
  }, [canEdit, states, refetch]);
  const apps = useApps(isAdmin);
  const hidden =
    accounts.error instanceof ApiError && accounts.error.status === 403 ? accounts.error : null;
  const [setting, setSetting] = useState<string | null>(null);
  const find = (name: string) => services.data?.find((one) => one.name === name);
  const add = (
    <Button asChild>
      <Link to="/connectors/new">
        <Plus aria-hidden className="h-4 w-4" />
        {t('new')}
      </Link>
    </Button>
  );

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-8">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0 flex-1 basis-64">
          <h1 className="text-xl font-semibold">{t('title')}</h1>
          <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {canEdit && !hidden && add}
      </header>

      <section aria-label={t('title')} className="flex flex-col gap-3">
        {accounts.isPending && <Skeleton className="h-36 w-full" />}
        {accounts.isError &&
          (hidden ? (
            <p role="alert" className="rounded-lg border p-4 text-sm">
              {t(`errors:${errorKey(hidden)}`)}
            </p>
          ) : (
            <LoadFailed retry={() => void accounts.refetch()} />
          ))}
        {accounts.data?.length === 0 && (
          <EmptyState
            icon={Plug}
            title={t('emptyTitle')}
            description={t(canEdit ? 'emptyHint' : 'emptyViewer')}
            action={canEdit && add}
          />
        )}
        {accounts.data !== undefined && accounts.data.length > 0 && (
          <ul className="flex flex-col gap-3">
            {accounts.data.map((account) => (
              <AccountCard
                key={account.ulid}
                account={account}
                service={find(account.connector)?.title ?? account.connector}
              />
            ))}
          </ul>
        )}
      </section>

      {canEdit && (
        <section aria-labelledby="connector-connections" className="flex flex-col gap-3">
          <div>
            <h2 id="connector-connections" className="text-base font-semibold">
              {t('connections')}
            </h2>
            <p className="text-sm text-muted-foreground">
              {t(isAdmin ? 'connectionsAll' : 'connectionsMine')}
            </p>
          </div>
          {connections.isPending && <Skeleton className="h-16 w-full" />}
          {connections.isError && <LoadFailed retry={() => void connections.refetch()} />}
          {connections.data?.length === 0 && (
            <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
              {t('noConnections')}
            </p>
          )}
          {connections.data !== undefined && connections.data.length > 0 && (
            <ul className="flex flex-col divide-y divide-border rounded-lg border">
              {connections.data.map((connection) => (
                <ConnectionRow
                  key={connection.ulid}
                  connection={connection}
                  service={find(connection.connector)}
                />
              ))}
            </ul>
          )}
        </section>
      )}

      {isAdmin && (
        <section aria-labelledby="connector-apps" className="flex flex-col gap-3">
          <div>
            <h2 id="connector-apps" className="text-base font-semibold">
              {t('appsTitle')}
            </h2>
            <p className="text-sm text-muted-foreground">{t('appsHint')}</p>
          </div>
          {apps.isPending && <Skeleton className="h-16 w-full" />}
          {apps.isError && <LoadFailed retry={() => void apps.refetch()} />}
          {apps.data !== undefined && (
            <ul className="flex flex-col divide-y divide-border rounded-lg border">
              {apps.data.map((app) => (
                <li key={app.app} className="flex flex-wrap items-center gap-3 px-4 py-3">
                  <span className="min-w-0 flex-1 text-sm font-medium">
                    {t(`apps.${app.app}.name`)}
                  </span>
                  <Badge variant={app.from === '' ? 'outline' : 'secondary'}>
                    {t(`appStates.${app.from || 'none'}`)}
                  </Badge>
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t('setNamed', { app: t(`apps.${app.app}.name`) })}
                    onClick={() => setSetting(app.app)}
                  >
                    {t('app.set')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
      {setting !== null && <AppDialog app={setting} onClose={() => setSetting(null)} />}
    </div>
  );
}
