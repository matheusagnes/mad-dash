import { useTranslation } from 'react-i18next';

/** Query-result timestamps, never the saved/published timestamp of its container. */
export function ResultFreshness({
  meta,
}: {
  meta: { generatedAt?: unknown; materializedAt?: unknown; cache?: unknown } | undefined;
}) {
  const { t, i18n } = useTranslation('builder');
  const format = (value: unknown) => {
    if (typeof value !== 'string') return null;
    const date = new Date(value);
    return Number.isFinite(date.getTime()) ? date.toLocaleString(i18n.language) : null;
  };
  const calculated = format(meta?.generatedAt);
  const stored = format(meta?.materializedAt);
  if (!calculated && !stored) return null;
  return (
    <span className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
      {calculated && <span>{t('freshness.calculated', { at: calculated })}</span>}
      {stored && <span>{t('freshness.stored', { at: stored })}</span>}
      {meta?.cache === 'hit' && <span>{t('freshness.cached')}</span>}
    </span>
  );
}
