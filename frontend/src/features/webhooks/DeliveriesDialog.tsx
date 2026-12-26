import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { useDeliveries, useResend, type Webhook } from './api';

/** What was sent to a webhook lately, and what it answered. */
export function DeliveriesDialog({ webhook, onClose }: { webhook: Webhook; onClose: () => void }) {
  const { t, i18n } = useTranslation('webhooks');
  const query = useDeliveries(webhook.ulid);
  const resend = useResend(webhook.ulid);

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('historyTitle', { name: webhook.name })}</DialogTitle>
          <DialogDescription className="pr-8">{t('historyHint')}</DialogDescription>
        </DialogHeader>
        {query.isPending && <Skeleton className="h-24 w-full" />}
        {query.isError && (
          <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
            {t('failed')}
            <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
              {t('common:retry')}
            </Button>
          </div>
        )}
        {query.data?.length === 0 && (
          <p className="text-sm text-muted-foreground">{t('historyEmpty')}</p>
        )}
        {query.data !== undefined && query.data.length > 0 && (
          <ul className="flex flex-col divide-y divide-border rounded-lg border">
            {query.data.map((delivery) => (
              <li key={delivery.ulid} className="flex flex-col gap-2 px-4 py-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs">{delivery.event}</span>
                  <Badge variant={delivery.status === 'failed' ? 'destructive' : 'secondary'}>
                    {t(`status.${delivery.status}`)}
                  </Badge>
                  <span className="flex-1 text-xs text-muted-foreground">
                    {[
                      when(delivery.createdAt, i18n.language),
                      t('attempts', { count: delivery.attempts }),
                      delivery.error ??
                        (delivery.httpStatus !== null && `HTTP ${delivery.httpStatus}`),
                      delivery.nextAttemptAt !== null &&
                        t('next', { at: when(delivery.nextAttemptAt, i18n.language) }),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t('resendNamed', {
                      event: delivery.event,
                      at: when(delivery.createdAt, i18n.language),
                    })}
                    disabled={resend.isPending}
                    onClick={() => resend.mutate(delivery.ulid)}
                  >
                    {t('resend')}
                  </Button>
                </div>
                <details>
                  <summary className="cursor-pointer text-xs text-muted-foreground">
                    {t('body')}
                  </summary>
                  <pre className="mt-2 overflow-x-auto rounded-md bg-muted p-3 text-[11px]">
                    {pretty(delivery.body)}
                  </pre>
                </details>
              </li>
            ))}
          </ul>
        )}
      </DialogContent>
    </Dialog>
  );
}

function pretty(body: string): string {
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
}
