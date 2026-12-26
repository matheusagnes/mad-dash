/**
 * Read-only results table for the SQL run (≤ preview cap rows, so no
 * virtualization). Column headers carry a type glyph; footer shows row
 * count, execution time and the truncation notice.
 */
import { Binary, Braces, Calendar, Clock, Hash, Type } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { tableRegionLabel } from '@/shared/blocks/accessibility';
import type { ColumnType, SqlRunResult } from '../../types';

const TYPE_GLYPHS: Record<ColumnType, LucideIcon> = {
  number: Hash,
  string: Type,
  boolean: Binary,
  date: Calendar,
  datetime: Clock,
  json: Braces,
  binary: Braces,
};

function cellText(value: unknown): string {
  if (value === null || value === undefined) return '';
  if (typeof value === 'object') {
    const marker = value as { __binary?: boolean };
    return marker.__binary === true ? '(binary)' : JSON.stringify(value);
  }
  return String(value);
}

export function ResultsGrid({ result }: { result: SqlRunResult }) {
  const { t } = useTranslation('builder');

  if (result.columns.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('sql.noColumns')}</p>;
  }

  return (
    <div className="flex min-h-0 flex-col gap-1.5">
      <div
        role="region"
        tabIndex={0}
        aria-label={tableRegionLabel('table')}
        className="min-h-0 overflow-auto rounded-md border border-border focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
      >
        <table className="w-full min-w-max border-collapse text-sm">
          <thead className="sticky top-0 z-10 bg-muted">
            <tr>
              {result.columns.map((col) => {
                const Glyph = TYPE_GLYPHS[col.type] ?? Type;
                return (
                  <th
                    key={col.name}
                    scope="col"
                    className="whitespace-nowrap border-b border-border px-3 py-1.5 text-left font-medium text-foreground"
                  >
                    <span className="inline-flex items-center gap-1.5">
                      <Glyph aria-hidden className="h-3 w-3 text-muted-foreground" />
                      {col.name}
                    </span>
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {result.rows.map((row, i) => (
              <tr key={i} className="border-b border-border/60 last:border-0 hover:bg-muted/40">
                {result.columns.map((col, j) => (
                  <td
                    key={col.name}
                    className={`max-w-[320px] truncate px-3 py-1.5 ${
                      col.type === 'number' ? 'text-right font-mono tabular-nums' : 'text-left'
                    }`}
                    title={cellText(row[j])}
                  >
                    {cellText(row[j])}
                  </td>
                ))}
              </tr>
            ))}
            {result.rows.length === 0 && (
              <tr>
                <td
                  colSpan={result.columns.length}
                  className="px-3 py-6 text-center text-muted-foreground"
                >
                  {t('sql.noRows')}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-muted-foreground">
        {t('sql.rowCount', { count: result.rowCount })}
        {result.execMs !== null && ` · ${t('sql.execMs', { ms: result.execMs })}`}
        {result.truncated && ` · ${t('sql.truncated')}`}
      </p>
    </div>
  );
}
