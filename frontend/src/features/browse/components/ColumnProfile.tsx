/**
 * The per-column mini profile under a table preview: null %, distinct count for
 * low-cardinality columns, min/max for numbers and dates.
 *
 * Every number here is SAMPLE-based (the server aggregates over a bounded
 * subquery), so the panel says so once at the top instead of pretending to be
 * authoritative — and the three non-`ok` outcomes each get their own sentence
 * rather than an empty table:
 *   unavailable  → the probe failed or timed out ("perfil indisponível")
 *   skipped_wide → the table is too wide to profile cheaply
 *   loading      → a skeleton, because it arrives after the rows
 */
import { Info } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Skeleton } from '@/shared/ui/skeleton';
import type { ProfileColumn, TableProfile } from '../types';

function percent(value: number | null, locale: string): string {
  if (value === null) return '—';
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(value)}%`;
}

function bound(value: ProfileColumn['min']): string {
  if (value === null || value === undefined) return '—';
  if (typeof value === 'boolean') return String(value);
  return String(value);
}

function Note({ children }: { children: React.ReactNode }) {
  return (
    <p className="flex items-start gap-2 rounded-md border border-dashed border-border px-3 py-2 text-xs text-muted-foreground">
      <Info aria-hidden className="mt-0.5 h-3.5 w-3.5 shrink-0" />
      <span>{children}</span>
    </p>
  );
}

export function ColumnProfile({
  profile,
  loading,
  error,
}: {
  profile: TableProfile | undefined;
  loading: boolean;
  error: boolean;
}) {
  const { t, i18n } = useTranslation('browse');

  if (loading) {
    return (
      <div className="flex flex-col gap-2" data-testid="profile-loading">
        <Skeleton className="h-4 w-40" />
        <Skeleton className="h-24 w-full" />
      </div>
    );
  }

  if (error || !profile) {
    return <Note>{t('profile.unavailable')}</Note>;
  }

  if (profile.status === 'skipped_wide') {
    return (
      <Note>
        {t('profile.skippedWide', {
          columns: profile.meta.columnsCount ?? 0,
          max: profile.meta.skipOverColumns ?? 0,
        })}
      </Note>
    );
  }

  if (profile.status !== 'ok' || profile.columns.length === 0) {
    return <Note>{t('profile.unavailable')}</Note>;
  }

  return (
    <div className="flex flex-col gap-2">
      <Note>
        {t('profile.sampled', { rows: profile.meta.sampleRows ?? 0 })}
        {profile.meta.budgetExceeded ? ` ${t('profile.slow')}` : ''}
      </Note>

      <div className="overflow-x-auto">
        <table className="w-full text-left text-xs">
          <thead className="text-muted-foreground">
            <tr>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('profile.column')}
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('profile.type')}
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('profile.nulls')}
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('profile.distinct')}
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('profile.range')}
              </th>
            </tr>
          </thead>
          <tbody>
            {profile.columns.map((column) => (
              <tr key={column.name} className="border-t border-border">
                <th
                  scope="row"
                  className="max-w-40 truncate px-2 py-1.5 text-left font-normal text-foreground"
                  // Renamed columns still answer to their physical name.
                  title={column.label && column.label !== column.name ? column.name : undefined}
                >
                  {column.label ?? column.name}
                </th>
                <td className="px-2 py-1.5 text-muted-foreground">{t(`types.${column.type}`)}</td>
                <td className="px-2 py-1.5 tabular-nums text-muted-foreground">
                  {percent(column.nullPercent, i18n.language)}
                </td>
                <td className="px-2 py-1.5 tabular-nums text-muted-foreground">
                  {column.distinctCount === null ? '—' : column.distinctCount}
                </td>
                <td className="max-w-56 truncate px-2 py-1.5 text-muted-foreground">
                  {column.min === null && column.max === null
                    ? '—'
                    : `${bound(column.min)} → ${bound(column.max)}`}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
