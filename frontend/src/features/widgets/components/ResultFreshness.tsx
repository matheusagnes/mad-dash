import { useTranslation } from 'react-i18next';

/** What the server could not calculate, among what it says about the answer. */
const WARNINGS = ['comparison_without_period', 'totals_unavailable'];

/** Query-result timestamps, never the saved/published timestamp of its container. */
export function ResultFreshness({
  meta,
}: {
  meta:
    | {
        generatedAt?: unknown;
        materializedAt?: unknown;
        rollup?: { name: string };
        cache?: unknown;
        warnings?: unknown;
      }
    | undefined;
}) {
  const { t, i18n } = useTranslation('builder');
  const format = (value: unknown) => {
    if (typeof value !== 'string') return null;
    const date = new Date(value);
    return Number.isFinite(date.getTime()) ? date.toLocaleString(i18n.language) : null;
  };
  const calculated = format(meta?.generatedAt);
  const stored = format(meta?.materializedAt);
  const warnings = WARNINGS.filter(
    (code) => Array.isArray(meta?.warnings) && meta.warnings.includes(code),
  );
  if (!calculated && !stored && warnings.length === 0) return null;
  return (
    <span className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
      {calculated && <span>{t('freshness.calculated', { at: calculated })}</span>}
      {stored && <span>{t('freshness.stored', { at: stored })}</span>}
      {stored && meta?.rollup && <span>{t('freshness.rollup', { name: meta.rollup.name })}</span>}
      {warnings.map((code) => (
        <span key={code} role="status">
          {t(`freshness.warnings.${code}`)}
        </span>
      ))}
      {meta?.cache === 'hit' && <span>{t('freshness.cached')}</span>}
    </span>
  );
}
