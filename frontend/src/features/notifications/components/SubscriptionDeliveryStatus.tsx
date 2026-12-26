import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { SubscriptionDelivery } from '../types';

export function SubscriptionDeliveryStatus({
  delivery,
  dashboardUlid,
}: {
  delivery?: SubscriptionDelivery | null;
  dashboardUlid: string;
}) {
  const { t, i18n } = useTranslation('notifications');
  if (!delivery)
    return <p className="mt-2 text-xs text-muted-foreground">{t('deliveryHealth.empty')}</p>;
  const attention = ['failed', 'partial', 'skipped'].includes(delivery.status);
  const date = new Date(delivery.finishedAt ?? delivery.startedAt).toLocaleString(i18n.language, {
    dateStyle: 'short',
    timeStyle: 'short',
  });
  return (
    <div className="mt-2 space-y-1 rounded-md border bg-muted/30 p-2 text-xs">
      <p className={attention ? 'font-medium text-amber-700 dark:text-amber-400' : 'font-medium'}>
        {t(`deliveryHealth.status.${delivery.status}`)}
      </p>
      <p className="text-muted-foreground">{t('health.at', { date })}</p>
      <details>
        <summary className="w-fit cursor-pointer rounded underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
          {t('health.details')}
        </summary>
        <div className="mt-2 space-y-2 text-muted-foreground">
          <p>
            {t(
              delivery.reason
                ? `deliveryHealth.reason.${delivery.reason}`
                : `deliveryHealth.hint.${delivery.status}`,
            )}
          </p>
          {delivery.version !== undefined && (
            <p>{t('deliveryHealth.version', { version: delivery.version })}</p>
          )}
          {delivery.renderedWidgets !== undefined && (
            <p>
              {t('deliveryHealth.reportCounts', {
                rendered: delivery.renderedWidgets,
                unavailable: delivery.unavailableWidgets ?? 0,
                omitted: delivery.omittedWidgets ?? 0,
              })}
            </p>
          )}
          {!!delivery.attachmentWarnings && (
            <p>{t('deliveryHealth.attachments', { count: delivery.attachmentWarnings })}</p>
          )}
          {!!delivery.unsaid && <p>{t('deliveryHealth.unsaid', { count: delivery.unsaid })}</p>}
          {delivery.pdfFailed && <p>{t('deliveryHealth.pdfFailed')}</p>}
          {delivery.accepted !== undefined && (
            <p>
              {t('health.counts', {
                accepted: delivery.accepted,
                failed: delivery.failed ?? 0,
                skipped: delivery.skipped ?? 0,
              })}
            </p>
          )}
          {delivery.accepted === undefined && delivery.reason === 'transport' && (
            <p>{t('deliveryHealth.uncertain')}</p>
          )}
          {(delivery.accepted ?? 0) > 0 && <p>{t('health.receipt')}</p>}
          {(delivery.reason === 'transport' || delivery.reason === 'disabled_channels') && (
            <Link
              to="/settings/delivery"
              className="inline-flex min-h-9 items-center rounded text-foreground underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {t('health.channels')}
            </Link>
          )}
          {(delivery.reason === 'report' ||
            delivery.reason === 'content' ||
            delivery.reason === 'filters' ||
            delivery.reason === 'unpublished') && (
            <Link
              to={`/dashboards/${dashboardUlid}/edit`}
              className="inline-flex min-h-9 items-center rounded text-foreground underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {t('deliveryHealth.dashboard')}
            </Link>
          )}
        </div>
      </details>
    </div>
  );
}
