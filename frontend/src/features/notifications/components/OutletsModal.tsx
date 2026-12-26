import { ExternalLink, Pencil, Plus, Send, TableProperties, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problem } from '@/features/connectors/api';
import { ConfirmDialog } from '@/features/connectors/ConfirmDialog';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { toast } from '@/shared/ui/sonner';
import {
  useOutlets,
  useRemoveOutlet,
  useSendOutlet,
  useToggleOutlet,
  type Outlet,
} from '../outlets';
import { scheduleLabel, scheduleOf } from '../schedule';
import { OutletForm } from './OutletForm';

/** The part of the address that opens this dialog. */
export const OUTLETS_OPEN = 'outlets';

/** This page, with the dialog open. */
function here(): string {
  const query = new URLSearchParams(window.location.search);
  query.set(OUTLETS_OPEN, '1');
  return `${window.location.pathname}?${query.toString()}`;
}

function HowItWent({ outlet }: { outlet: Outlet }) {
  const { t, i18n } = useTranslation('notifications');
  const { delivery } = outlet;
  if (delivery === null) {
    return <p className="text-xs text-muted-foreground">{t('outlets.never')}</p>;
  }
  const at = new Date(delivery.finishedAt ?? delivery.startedAt).toLocaleString(i18n.language, {
    dateStyle: 'short',
    timeStyle: 'short',
  });
  if (delivery.status === 'accepted') {
    return (
      <p className="text-xs text-muted-foreground">
        {t('outlets.sent', { at, count: outlet.rows ?? 0 })}
      </p>
    );
  }
  if (delivery.status !== 'failed') {
    return (
      <p className="text-xs text-muted-foreground">
        {t(delivery.status === 'started' ? 'outlets.sending' : 'outlets.hidden')}
      </p>
    );
  }
  const reason = delivery.reason ?? '';
  return (
    <p className="text-xs font-medium text-destructive">
      {t('outlets.failed', { at })}{' '}
      {t(`outlets.reasons.${reason}`, {
        defaultValue: t(`errors:connector.${reason}`, {
          defaultValue: t('outlets.reasons.query'),
        }),
      })}
    </p>
  );
}

/** Where all the rows of a card are kept at other services. Mount it only while it is open. */
export function OutletsModal({
  widgetUlid,
  widgetName,
  onOpenChange,
  onCloseAutoFocus,
}: {
  widgetUlid: string;
  widgetName: string;
  onOpenChange: (open: boolean) => void;
  onCloseAutoFocus?: (event: Event) => void;
}) {
  const { t } = useTranslation('notifications');
  const list = useOutlets(widgetUlid);
  const toggle = useToggleOutlet(widgetUlid);
  const send = useSendOutlet(widgetUlid);
  const remove = useRemoveOutlet(widgetUlid);
  const [editing, setEditing] = useState<Outlet | 'new' | null>(null);
  const [removing, setRemoving] = useState<Outlet | null>(null);
  const failed = { onError: (error: Error) => void toast.error(problem(error, t)) };

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent
        className="flex max-h-[90dvh] max-w-2xl flex-col overflow-hidden"
        onCloseAutoFocus={onCloseAutoFocus}
      >
        <DialogHeader>
          <DialogTitle>{t('outlets.title')}</DialogTitle>
          <DialogDescription className="pr-8">{t('outlets.description')}</DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
          <p className="text-sm text-muted-foreground">{t('outlets.access')}</p>
          {list.isPending && <Skeleton className="h-20" />}
          {list.isError && (
            <p role="alert" className="text-xs text-destructive">
              {t('errors.loadFailed')}
            </p>
          )}
          {list.data?.length === 0 && editing === null && (
            <p className="py-4 text-center text-xs text-muted-foreground">{t('outlets.empty')}</p>
          )}
          {list.data && list.data.length > 0 && (
            <ul className="space-y-2">
              {list.data.map((outlet) => (
                <li
                  key={outlet.ulid}
                  className="flex flex-wrap items-start gap-x-3 gap-y-2 rounded-md border p-3"
                >
                  <TableProperties
                    aria-hidden
                    className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground"
                  />
                  <div className="min-w-0 flex-1 basis-48 space-y-1">
                    {outlet.needsAccessReview && (
                      <p className="text-xs text-amber-700 dark:text-amber-400">
                        {t('executionReview')}
                      </p>
                    )}
                    <p className="break-words text-sm font-medium">{outlet.name}</p>
                    <p className="break-words text-xs text-muted-foreground">
                      {[
                        outlet.service,
                        outlet.table,
                        outlet.customer?.name,
                        outlet.enabled ? scheduleLabel(scheduleOf(outlet), t) : t('outlets.paused'),
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </p>
                    <HowItWent outlet={outlet} />
                    {outlet.url !== null && (
                      <a
                        href={outlet.url}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex min-h-9 items-center gap-1 rounded text-xs underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                      >
                        {t('outlets.open', { service: outlet.service })}
                        <ExternalLink aria-hidden className="h-3 w-3" />
                      </a>
                    )}
                  </div>
                  <div className="flex items-center gap-1">
                    <Switch
                      aria-label={t('outlets.toggle', { name: outlet.name })}
                      checked={outlet.enabled}
                      disabled={toggle.isPending}
                      onCheckedChange={(enabled) =>
                        toggle.mutate({ ulid: outlet.ulid, enabled }, failed)
                      }
                    />
                    <Button
                      variant="ghost"
                      size="icon"
                      title={t('outlets.sendNow')}
                      aria-label={t('outlets.sendNowNamed', { name: outlet.name })}
                      disabled={send.isPending || outlet.delivery?.status === 'started'}
                      onClick={() =>
                        send.mutate(outlet.ulid, {
                          ...failed,
                          onSuccess: () => toast.success(t('outlets.asked')),
                        })
                      }
                    >
                      <Send aria-hidden className="h-4 w-4" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('outlets.edit', { name: outlet.name })}
                      onClick={() => setEditing(outlet)}
                    >
                      <Pencil aria-hidden className="h-4 w-4" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('outlets.remove', { name: outlet.name })}
                      onClick={() => setRemoving(outlet)}
                    >
                      <Trash2 aria-hidden className="h-4 w-4" />
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )}
          {editing === null ? (
            list.isSuccess && (
              <Button variant="outline" size="sm" onClick={() => setEditing('new')}>
                <Plus aria-hidden className="h-4 w-4" />
                {t('outlets.add')}
              </Button>
            )
          ) : (
            <OutletForm
              key={editing === 'new' ? 'new' : editing.ulid}
              widgetUlid={widgetUlid}
              widgetName={widgetName}
              outlet={editing === 'new' ? null : editing}
              back={here()}
              onDone={() => setEditing(null)}
            />
          )}
        </div>
      </DialogContent>
      {removing !== null && (
        <ConfirmDialog
          title={t('outlets.removeTitle', { name: removing.name })}
          hint={t('outlets.removeHint', { service: removing.service })}
          action={t('common:delete')}
          busy={remove.isPending}
          error={remove.error}
          onConfirm={() => remove.mutate(removing.ulid, { onSuccess: () => setRemoving(null) })}
          onClose={() => setRemoving(null)}
        />
      )}
    </Dialog>
  );
}
