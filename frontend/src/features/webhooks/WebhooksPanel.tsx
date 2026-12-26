import { Webhook as WebhookIcon } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { useDeleteWebhook, useTestWebhook, useTurnWebhook, useWebhooks, type Webhook } from './api';
import { DeliveriesDialog } from './DeliveriesDialog';
import { WebhookDialog } from './WebhookDialog';

/** Settings › Integrations, for administrators: the systems that are told of what happens. */
export function WebhooksPanel() {
  const { t, i18n } = useTranslation('webhooks');
  const query = useWebhooks();
  const turn = useTurnWebhook();
  const remove = useDeleteWebhook();
  const test = useTestWebhook();
  const [editing, setEditing] = useState<Webhook | 'new' | null>(null);
  const [reading, setReading] = useState<Webhook | null>(null);
  const [deleting, setDeleting] = useState<Webhook | null>(null);
  const [opened] = useState(() => Date.now());
  const hooks = query.data?.webhooks ?? [];

  const outcome = (hook: Webhook) => {
    if (test.variables !== hook.ulid || test.isPending || test.isIdle) return null;
    if (test.data?.status === 'delivered') return t('testArrived');
    return t('testFailed', { error: test.data?.error ?? t('unknown') });
  };

  return (
    <section
      id="webhooks"
      aria-labelledby="webhooks-title"
      className="flex scroll-mt-6 flex-col gap-4"
    >
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h3 id="webhooks-title" className="text-base font-semibold">
            {t('title')}
          </h3>
          <p className="max-w-3xl text-sm text-muted-foreground">{t('hint')}</p>
        </div>
        <Button disabled={!query.isSuccess} onClick={() => setEditing('new')}>
          {t('create')}
        </Button>
      </header>

      {query.isPending && <Skeleton className="h-16 w-full" />}
      {query.isError && (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm"
        >
          {t('failed')}
          <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.isSuccess && hooks.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t('empty')}
        </p>
      )}
      {hooks.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {hooks.map((hook) => (
            <li key={hook.ulid} className="flex flex-wrap items-center gap-3 px-4 py-3">
              <WebhookIcon className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
              <div className="min-w-0 flex-1 basis-56">
                <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                  <span className="min-w-0 truncate">{hook.name}</span>
                  <span className="min-w-0 truncate font-mono text-xs font-normal text-muted-foreground">
                    {hook.host}
                  </span>
                  {hook.stoppedFor !== null && (
                    <Badge variant="destructive">{t(`stopped.${hook.stoppedFor}`)}</Badge>
                  )}
                </p>
                <p className="text-xs text-muted-foreground">
                  {[
                    t('eventCount', { count: hook.events.length }),
                    hook.lastDeliveredAt === null
                      ? t('never')
                      : t('last', { at: when(hook.lastDeliveredAt, i18n.language) }),
                    hook.lastError !== null && t('lastError', { error: hook.lastError }),
                    hook.oldSecretUntil !== null &&
                      Date.parse(hook.oldSecretUntil) > opened &&
                      t('oldSecret', { at: when(hook.oldSecretUntil, i18n.language) }),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
                <p role="status" className="text-xs font-medium empty:hidden">
                  {outcome(hook)}
                </p>
              </div>
              <Switch
                aria-label={t('turn', { name: hook.name })}
                checked={hook.enabled}
                disabled={turn.isPending}
                onCheckedChange={(enabled) => turn.mutate({ ulid: hook.ulid, enabled })}
              />
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t('testNamed', { name: hook.name })}
                  disabled={test.isPending}
                  onClick={() => test.mutate(hook.ulid)}
                >
                  {t('test')}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t('historyNamed', { name: hook.name })}
                  onClick={() => setReading(hook)}
                >
                  {t('history')}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t('editNamed', { name: hook.name })}
                  onClick={() => setEditing(hook)}
                >
                  {t('edit')}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t('deleteNamed', { name: hook.name })}
                  onClick={() => setDeleting(hook)}
                >
                  {t('common:delete')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {editing !== null && (
        <WebhookDialog
          webhook={editing === 'new' ? null : editing}
          events={query.data?.events ?? []}
          onClose={() => setEditing(null)}
        />
      )}
      {reading !== null && <DeliveriesDialog webhook={reading} onClose={() => setReading(null)} />}
      <AlertDialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('deleteTitle', { name: deleting?.name ?? '' })}</AlertDialogTitle>
            <AlertDialogDescription>{t('deleteHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (deleting !== null) remove.mutate(deleting.ulid);
                setDeleting(null);
              }}
            >
              {t('common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
