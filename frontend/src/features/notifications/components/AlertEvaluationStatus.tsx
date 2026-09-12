import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { AlertEvaluation } from '../types';

/** A completed check is not a delivery receipt. Keep its outcome and time together. */
export function AlertEvaluationStatus({ evaluation }: { evaluation?: AlertEvaluation | null }) {
  const { t, i18n } = useTranslation('notifications');
  if (!evaluation) return <p className="text-xs text-muted-foreground">{t('health.empty')}</p>;
  const needsAttention = ['failed', 'partial', 'unavailable', 'skipped'].includes(
    evaluation.status,
  );
  const date = new Date(evaluation.finishedAt ?? evaluation.startedAt).toLocaleString(
    i18n.language,
    { dateStyle: 'short', timeStyle: 'short' },
  );
  return (
    <div className="mt-2 space-y-1 rounded-md border bg-muted/30 p-2 text-xs">
      <p
        className={
          needsAttention ? 'font-medium text-amber-700 dark:text-amber-400' : 'font-medium'
        }
      >
        {t(`health.status.${evaluation.status}`)}
      </p>
      <p className="text-muted-foreground">{t('health.at', { date })}</p>
      <details>
        <summary className="w-fit cursor-pointer rounded underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
          {t('health.details')}
        </summary>
        <div className="mt-2 space-y-2 text-muted-foreground">
          <p>
            {t(
              evaluation.reason
                ? `health.reason.${evaluation.reason}`
                : `health.hint.${evaluation.status}`,
            )}
          </p>
          {evaluation.accepted !== undefined && (
            <p>
              {t('health.counts', {
                accepted: evaluation.accepted,
                failed: evaluation.failed ?? 0,
                skipped: evaluation.skipped ?? 0,
              })}
            </p>
          )}
          {['accepted', 'partial'].includes(evaluation.status) && <p>{t('health.receipt')}</p>}
          {['partial', 'skipped'].includes(evaluation.status) ||
          (evaluation.status === 'failed' &&
            (!evaluation.reason || evaluation.reason === 'transport')) ? (
            <Link
              to="/settings/delivery"
              className="inline-flex min-h-9 items-center rounded text-foreground underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {t('health.channels')}
            </Link>
          ) : null}
        </div>
      </details>
    </div>
  );
}
