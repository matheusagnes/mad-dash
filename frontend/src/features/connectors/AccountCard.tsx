import { HeartPulse, LayoutDashboard, MoreHorizontal, RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { when } from '@/features/account/when';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { toast } from '@/shared/ui/sonner';
import {
  explain,
  hasHealth,
  isOpen,
  problem,
  useMakeDashboard,
  useReadNow,
  useRemoveAccount,
  useStopReading,
  type Account,
} from './api';
import { AccountDialog } from './AccountDialog';
import { ConfirmDialog } from './ConfirmDialog';
import { PeriodDialog } from './PeriodDialog';
import { RunsDialog } from './RunsDialog';
import { isReading, stateOf, titleOf, updatedAt, type AccountState } from './state';

const LOOKS: Record<AccountState, 'secondary' | 'destructive' | 'outline'> = {
  paused: 'outline',
  reconnect: 'destructive',
  reading: 'secondary',
  waiting: 'secondary',
  failed: 'destructive',
  ok: 'outline',
  none: 'outline',
};

/** An account that is read here: how it is, and what may be done with it. */
export function AccountCard({ account, service }: { account: Account; service: string }) {
  const { t, i18n } = useTranslation('connectors');
  const readNow = useReadNow();
  const make = useMakeDashboard();
  const navigate = useNavigate();
  const stop = useStopReading();
  const remove = useRemoveAccount();
  const [open, setOpen] = useState<'settings' | 'columns' | 'period' | 'history' | 'remove' | null>(
    null,
  );
  const state = stateOf(account);
  const updated = updatedAt(account);
  const reading = isReading(account);
  const close = () => setOpen(null);
  const failed = { onError: (error: Error) => void toast.error(problem(error, t)) };

  return (
    <li className="flex flex-col gap-3 rounded-lg border bg-card p-4">
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1 basis-56">
          <p className="flex flex-wrap items-center gap-2 text-sm font-semibold">
            <span className="min-w-0 truncate">{account.name}</span>
            <Badge variant={LOOKS[state]}>{t(`states.${state}`)}</Badge>
          </p>
          <p className="text-xs text-muted-foreground">
            {service} ·{' '}
            <Link className="underline" to={`/browse?datasource=${account.dataSource.ulid}`}>
              {account.dataSource.name}
            </Link>{' '}
            {account.customer !== null && <>· {account.customer.name} </>}·{' '}
            {account.enabled ? t('every', { count: account.everyHours }) : t('states.paused')}
          </p>
          <p className="text-xs text-muted-foreground">
            {updated === null
              ? t('neverUpdated')
              : t('updated', { at: when(updated, i18n.language) })}
          </p>
        </div>
        {account.canEdit && updated !== null && hasHealth(account) && (
          <Button asChild size="sm" variant="outline">
            <Link
              to={`/connectors/${account.ulid}/health`}
              aria-label={t('health.of', { name: account.name })}
            >
              <HeartPulse aria-hidden className="h-4 w-4" />
              {t('health.open')}
            </Link>
          </Button>
        )}
        {account.dashboard !== null && (
          <Button asChild size="sm" variant="outline">
            <Link
              to={`/dashboards/${account.dashboard.ulid}`}
              aria-label={t('openDashboardOf', { name: account.name })}
            >
              <LayoutDashboard aria-hidden className="h-4 w-4" />
              {t('openDashboard')}
            </Link>
          </Button>
        )}
        {account.canEdit && (
          <div className="flex items-center gap-2">
            {account.ready && account.dashboard === null && updated !== null && (
              <Button
                size="sm"
                disabled={make.isPending}
                aria-label={t('makeDashboardOf', { name: account.name })}
                onClick={() =>
                  make.mutate(account.ulid, {
                    ...failed,
                    onSuccess: (made) => void navigate(`/dashboards/${made.ulid}`),
                  })
                }
              >
                <LayoutDashboard aria-hidden className="h-4 w-4" />
                {t('makeDashboard')}
              </Button>
            )}
            {reading ? (
              <Button
                size="sm"
                variant="outline"
                disabled={stop.isPending}
                aria-label={t('stopNamed', { name: account.name })}
                onClick={() => stop.mutate(account.ulid, failed)}
              >
                {t('stop')}
              </Button>
            ) : (
              <Button
                size="sm"
                variant="outline"
                disabled={readNow.isPending || !account.enabled || state === 'reconnect'}
                aria-label={t('readNowNamed', { name: account.name })}
                onClick={() => readNow.mutate(account.ulid, failed)}
              >
                <RefreshCw aria-hidden className="h-4 w-4" />
                {t('readNow')}
              </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="sm" variant="ghost" aria-label={t('moreOf', { name: account.name })}>
                  <MoreHorizontal aria-hidden className="h-4 w-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={() => setOpen('settings')}>
                  {t('settings')}
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={!account.enabled || account.tables.every((one) => one.mode === 'daily')}
                  onSelect={() => setOpen('period')}
                >
                  {t('period')}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => setOpen('history')}>
                  {t('history')}
                </DropdownMenuItem>
                <DropdownMenuItem className="text-destructive" onSelect={() => setOpen('remove')}>
                  {t('remove')}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        )}
      </div>

      <ul className="divide-y divide-border border-t">
        {account.tables
          .filter((table) => table.enabled)
          .map((table) => {
            const run = table.lastRun;
            return (
              <li
                key={table.stream}
                className="flex flex-col gap-1 pt-2 text-xs [&:not(:last-child)]:pb-2"
              >
                <span className="flex flex-wrap justify-between gap-x-3">
                  <span className="font-medium">{titleOf(table.stream, account)}</span>
                  <span className="text-muted-foreground" aria-live="polite">
                    {isOpen(run) && run !== null
                      ? `${t(`runStates.${run.status}`)} · ${t('rows', { count: run.rows })}`
                      : table.rows !== null && t('rows', { count: table.rows })}
                  </span>
                </span>
                {run?.error && (
                  <span
                    className={
                      run.status === 'failed' ? 'text-destructive' : 'text-muted-foreground'
                    }
                  >
                    {explain(run.error, run.errorReason, t)}
                    {run.status === 'waiting' &&
                      ` ${t('goesOn', { at: when(run.readyAt, i18n.language) })}`}
                  </span>
                )}
                {account.canChange &&
                  run?.status === 'failed' &&
                  ['connector.columns', 'connector.values'].includes(run.error ?? '') &&
                  account.options?.columns !== undefined && (
                    <Button
                      size="sm"
                      variant="outline"
                      className="self-start"
                      onClick={() => setOpen('columns')}
                    >
                      {t('reviewColumns')}
                    </Button>
                  )}
                {table.missing.length > 0 && (
                  <span className="text-muted-foreground">
                    {t('missingColumns', {
                      names: table.missing.map((name) => titleOf(name, account)).join(', '),
                    })}
                  </span>
                )}
                {account.canChange && table.fresh.length > 0 && (
                  <span className="text-muted-foreground">
                    {t('freshColumns', { names: table.fresh.join(', ') })}
                  </span>
                )}
              </li>
            );
          })}
      </ul>

      {(open === 'settings' || open === 'columns') && (
        <AccountDialog account={account} reviewing={open === 'columns'} onClose={close} />
      )}
      {open === 'period' && <PeriodDialog account={account} onClose={close} />}
      {open === 'history' && <RunsDialog account={account} onClose={close} />}
      {open === 'remove' && (
        <ConfirmDialog
          title={t('removeNamed', { name: account.name })}
          hint={t('removeHint')}
          action={t('remove')}
          busy={remove.isPending}
          error={remove.error}
          onClose={close}
          onConfirm={() => remove.mutate(account.ulid, { onSuccess: close })}
        />
      )}
    </li>
  );
}
