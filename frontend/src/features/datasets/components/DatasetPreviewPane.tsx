/**
 * Preview tab — pick up to 2 dimensions (included fields) and exactly one
 * named metric via chips, then run POST /datasets/{ulid}/preview explicitly.
 * Results render as a plain table; envelope errors show code + details and
 * are also bubbled up (onError) so expression 422s reach the field modal.
 * Previews run against the SAVED dataset — unsaved drafts show a hint.
 *
 * meta.fanoutSafe is rendered as a calm trust signal, not an alarm: a green
 * badge naming the deduplicated aliases when a to-many join was compiled
 * away, and a plain amber note when the model still lacks the key that would
 * let the server do it.
 */
import { Play, ShieldCheck } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError, errorKey } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { useModelStore } from '../model-store';
import { useDatasetPreview } from '../queries';

interface DatasetPreviewPaneProps {
  datasetUlid: string | null;
  onError?: (error: ApiError) => void;
}

function formatCell(value: unknown): string {
  if (value === null || value === undefined) return '—';
  if (typeof value === 'object') return JSON.stringify(value);
  return String(value);
}

function chipClass(active: boolean, disabled: boolean): string {
  return [
    'rounded-full border px-3 py-1 text-xs transition-colors',
    active
      ? 'border-primary bg-primary/10 text-foreground'
      : 'border-border text-muted-foreground hover:bg-accent hover:text-accent-foreground',
    disabled ? 'cursor-not-allowed opacity-40' : '',
  ].join(' ');
}

export function DatasetPreviewPane({ datasetUlid, onError }: DatasetPreviewPaneProps) {
  const { t } = useTranslation('models');
  const { t: tErrors } = useTranslation('errors');
  const fields = useModelStore((state) => state.definition.fields);
  const metrics = useModelStore((state) => state.definition.metrics);
  const [dimensions, setDimensions] = useState<string[]>([]);
  const [metric, setMetric] = useState<string | null>(null);
  const preview = useDatasetPreview(datasetUlid);

  if (!datasetUlid) {
    return <p className="text-sm text-muted-foreground">{t('previewTab.saveFirst')}</p>;
  }

  const toggleDimension = (name: string) => {
    setDimensions((current) =>
      current.includes(name)
        ? current.filter((entry) => entry !== name)
        : current.length < 2
          ? [...current, name]
          : current,
    );
  };

  const run = () => {
    if (!metric) return;
    preview.mutate(
      { dimensions, metrics: [metric], limit: 100 },
      {
        onError: (error) => {
          if (error instanceof ApiError) onError?.(error);
        },
      },
    );
  };

  const error = preview.error instanceof ApiError ? preview.error : null;
  const result = preview.data;

  return (
    <div className="flex flex-col gap-4">
      <section className="flex flex-col gap-2">
        <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
          {t('previewTab.dimensions')}
        </h3>
        {fields.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('previewTab.noFields')}</p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {fields.map((field) => {
              const active = dimensions.includes(field.name);
              const disabled = !active && dimensions.length >= 2;
              return (
                <button
                  key={field.name}
                  type="button"
                  aria-pressed={active}
                  disabled={disabled}
                  onClick={() => toggleDimension(field.name)}
                  className={chipClass(active, disabled)}
                >
                  {field.label}
                </button>
              );
            })}
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
          {t('previewTab.metrics')}
        </h3>
        {metrics.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('previewTab.noMetrics')}</p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {metrics.map((entry) => {
              const active = metric === entry.name;
              return (
                <button
                  key={entry.name}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setMetric(active ? null : entry.name)}
                  className={chipClass(active, false)}
                >
                  {entry.label}
                </button>
              );
            })}
          </div>
        )}
      </section>

      <Button className="self-start" disabled={!metric || preview.isPending} onClick={run}>
        <Play aria-hidden className="h-4 w-4" />
        {preview.isPending ? t('previewTab.running') : t('previewTab.run')}
      </Button>

      {error && (
        <div
          role="alert"
          className="flex flex-col gap-2 rounded-lg border border-destructive/50 bg-destructive/5 p-4 text-sm"
        >
          <p className="font-medium text-destructive">
            {tErrors(errorKey(error), { defaultValue: error.message })}
          </p>
          <p className="font-mono text-xs text-muted-foreground">
            {t('previewTab.errorCode')}: {error.code}
          </p>
          {error.details && Object.keys(error.details).length > 0 && (
            <pre className="overflow-x-auto rounded-md bg-muted p-2 font-mono text-xs text-muted-foreground">
              {JSON.stringify(error.details, null, 2)}
            </pre>
          )}
        </div>
      )}

      {!error && !result && !preview.isPending && (
        <p className="text-sm text-muted-foreground">{t('previewTab.empty')}</p>
      )}

      {result && !error && (
        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span>{t('previewTab.rowCount', { count: result.data.rows.length })}</span>
            {result.meta.truncated === true && (
              <Badge variant="outline">{t('previewTab.truncated')}</Badge>
            )}
            {typeof result.meta.execMs === 'number' && <span>{result.meta.execMs} ms</span>}
            {result.meta.fanoutSafe === true && (result.meta.dedupedAliases ?? []).length > 0 && (
              <span
                className="inline-flex items-center gap-1 rounded-full border border-emerald-500/40 bg-emerald-500/5 px-2 py-0.5 text-emerald-700 dark:text-emerald-400"
                title={t('joins.fanoutSafeDetail', {
                  aliases: (result.meta.dedupedAliases ?? []).join(', '),
                })}
              >
                <ShieldCheck aria-hidden className="h-3 w-3" />
                {t('joins.fanoutSafeBadge')}
              </span>
            )}
            {result.meta.fanoutSafe === false && (
              <span className="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/5 px-2 py-0.5 text-amber-700 dark:text-amber-400">
                {t('joins.fanoutUnsafeBadge')}
              </span>
            )}
          </div>
          {result.data.rows.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('previewTab.noRows')}</p>
          ) : (
            <div className="overflow-x-auto rounded-md border border-border">
              <table className="w-full text-sm">
                <thead>
                  <tr className="bg-muted/50">
                    {result.data.columns.map((column) => (
                      <th
                        key={column}
                        scope="col"
                        className="px-3 py-2 text-left font-medium text-muted-foreground"
                      >
                        {column}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {result.data.rows.map((row, rowIndex) => (
                    <tr key={rowIndex} className="border-t border-border">
                      {row.map((cell, cellIndex) => (
                        <td key={cellIndex} className="px-3 py-2 text-foreground">
                          {formatCell(cell)}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
