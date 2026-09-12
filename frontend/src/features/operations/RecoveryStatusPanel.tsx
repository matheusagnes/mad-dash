import { useTranslation } from 'react-i18next';
import type { RecoverySnapshot } from './recovery-status';

export function RecoveryStatusPanel({ value }: { value: RecoverySnapshot }) {
  const { t, i18n } = useTranslation('operations');
  const date = (at: string) => new Date(at).toLocaleString(i18n.resolvedLanguage);
  return (
    <section className="space-y-3" aria-labelledby="recovery-title">
      <h2 id="recovery-title" className="text-lg font-semibold">
        {t('recovery.title')}
      </h2>
      <div className="grid gap-4 sm:grid-cols-2">
        <article className="min-w-0 space-y-3 rounded-xl border border-border bg-card p-4">
          <h3 className="font-semibold">{t('recovery.backup')}</h3>
          <p className={`font-medium ${value.state === 'stale' ? 'text-destructive' : ''}`}>
            {t(`recovery.backupStates.${value.state}`)}
          </p>
          {value.createdAt && (
            <p className="text-sm text-muted-foreground">
              {t('recovery.created', { date: date(value.createdAt) })}
            </p>
          )}
          {value.checkedAt && (
            <p className="text-sm text-muted-foreground">
              {t('recovery.checked', { date: date(value.checkedAt) })}
            </p>
          )}
          {value.maxAgeHours !== null && (
            <p className="text-sm text-muted-foreground">
              {t('recovery.window', { hours: value.maxAgeHours })}
            </p>
          )}
          <p className="text-sm">{t(`recovery.backupHelp.${value.state}`)}</p>
        </article>
        <article className="min-w-0 space-y-3 rounded-xl border border-border bg-card p-4">
          <h3 className="font-semibold">{t('recovery.drill')}</h3>
          <p
            className={`font-medium ${['failed', 'stale'].includes(value.drill.state) ? 'text-destructive' : ''}`}
          >
            {t(`recovery.drillStates.${value.drill.state}`)}
          </p>
          {value.drill.finishedAt && (
            <p className="text-sm text-muted-foreground">
              {t('recovery.finished', { date: date(value.drill.finishedAt) })}
            </p>
          )}
          {value.drill.maxAgeHours !== null && (
            <p className="text-sm text-muted-foreground">
              {t('recovery.window', { hours: value.drill.maxAgeHours })}
            </p>
          )}
          <p className="text-sm">{t(`recovery.drillHelp.${value.drill.state}`)}</p>
        </article>
      </div>
      <p className="text-sm text-muted-foreground">{t('recovery.limits')}</p>
    </section>
  );
}
