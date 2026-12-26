/**
 * The right pane of /browse: what one table actually contains.
 *
 * Layout order is the order of the questions a person asks: what is in it
 * (rows), what shape is it (column types + row estimate), how healthy is it
 * (the profile), and then the two things worth doing with it — model it, or
 * let X-ray draw a dashboard from it.
 *
 * The profile is a SEPARATE request fired next to the preview, so the rows
 * paint immediately and a slow or unprofilable table degrades to a sentence
 * instead of an empty screen.
 */
import { BookOpen, Boxes, Loader2, Sparkles, Table2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import type { TableAddress } from '../api';
import { modelLabels, xrayLabels } from '../lib/labels';
import {
  useCreateModelFromTable,
  useGenerateXray,
  useTablePreview,
  useTableProfile,
} from '../queries';
import { dictionaryHref } from '../DictionaryPage';
import { ColumnProfile } from './ColumnProfile';

/** A cell as text: the API sends typed JSON, the table shows strings. */
function cell(value: unknown): string {
  if (value === null || value === undefined) return '';
  if (typeof value === 'object') return '—';
  return String(value);
}

function errorMessage(
  error: unknown,
  fallback: string,
  translate: (key: string, options?: Record<string, unknown>) => string,
): string {
  if (error instanceof ApiError) {
    const reason = (error.details ?? {}).reason;
    if (typeof reason === 'string') {
      return translate(`errors.${reason}`, { defaultValue: errorText(error) });
    }
    return errorText(error);
  }
  return fallback;
}

export function TableDetail({ address }: { address: TableAddress }) {
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const { t } = useTranslation('browse');
  const { t: tXray } = useTranslation('xray');
  // The metadata namespace owns the copy about hidden columns and remaps.
  const { t: tMeta } = useTranslation('metadata');
  const navigate = useNavigate();

  const preview = useTablePreview(address);
  // Only profile a table whose rows we could actually read.
  const profile = useTableProfile(address, preview.isSuccess);

  const createModel = useCreateModelFromTable();
  const generate = useGenerateXray();

  const busy = createModel.isPending || generate.isPending;

  const onCreateModel = () => {
    createModel.mutate(
      // The vocabulary the generated metric labels are composed from — the
      // xray namespace owns it, and "criar modelo" needs the same words.
      { ...address, name: address.table, labels: modelLabels(tXray) },
      {
        onSuccess: (dataset) => {
          toast.success(t('actions.modelCreated', { name: dataset.name }));
          void navigate(`/models/${dataset.ulid}`);
        },
        onError: (error) => toast.error(errorMessage(error, t('actions.modelFailed'), t as never)),
      },
    );
  };

  const onXray = () => {
    generate.mutate(
      {
        ...address,
        name: tXray('generatedName', { table: address.table }),
        modelName: address.table,
        labels: xrayLabels(tXray),
      },
      {
        onSuccess: (result) => {
          toast.success(tXray('done'));
          void navigate(`/dashboards/${result.dashboardUlid}/edit`);
        },
        onError: (error) => toast.error(errorMessage(error, tXray('failed'), t as never)),
      },
    );
  };

  if (preview.isLoading) {
    return (
      <div className="flex flex-col gap-3" data-testid="preview-loading">
        <Skeleton className="h-6 w-48" />
        <Skeleton className="h-40 w-full" />
      </div>
    );
  }

  if (preview.isError) {
    return (
      <EmptyState
        icon={Table2}
        title={t('preview.errorTitle')}
        description={errorMessage(preview.error, t('preview.errorTitle'), t as never)}
        action={
          <Button variant="outline" onClick={() => void preview.refetch()}>
            {t('common:retry')}
          </Button>
        }
      />
    );
  }

  const data = preview.data;
  if (!data) return null;

  const rowEstimate = data.meta.rowEstimate;

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-0">
          {/* The admin's display name headlines the pane; the physical name
              stays visible underneath, because it is what people type in SQL
              and what a model field refers to. */}
          <h2 className="truncate text-lg font-semibold text-foreground">
            {data.table.displayName ?? data.table.name}
          </h2>
          <p className="text-xs text-muted-foreground">
            {[
              data.table.displayName ? data.table.name : null,
              data.table.dataSource.name,
              data.table.schema,
            ]
              .filter(Boolean)
              .join(' · ')}
          </p>
          {data.table.description && (
            <p className="mt-0.5 text-xs text-muted-foreground">{data.table.description}</p>
          )}
        </div>
        <span className="flex-1" />
        <Button variant="outline" asChild>
          <Link to={dictionaryHref(address.datasource, address.table)}>
            <BookOpen aria-hidden className="h-4 w-4" />
            {t('dictionary.nav')}
          </Link>
        </Button>
        {canEdit && (
          <Button variant="outline" disabled={busy} onClick={onCreateModel}>
            {createModel.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Boxes className="h-4 w-4" />
            )}
            {t('actions.createModel')}
          </Button>
        )}
        {canEdit && (
          <Button disabled={busy} onClick={onXray}>
            {generate.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Sparkles className="h-4 w-4" />
            )}
            {t('actions.xray')}
          </Button>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <Badge variant="secondary">{t('table.columns', { count: data.columns.length })}</Badge>
        {rowEstimate !== null && (
          <Badge variant="outline">{t('table.rowEstimate', { count: rowEstimate })}</Badge>
        )}
        {data.table.type === 'view' && <Badge variant="outline">{t('table.view')}</Badge>}
      </div>

      {generate.isPending && (
        <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 aria-hidden className="h-4 w-4 animate-spin" /> {tXray('progress')}
        </p>
      )}

      <section className="flex flex-col gap-2">
        <h3 className="text-sm font-semibold text-foreground">
          {t('preview.title', { count: data.rows.length })}
        </h3>
        <div className="overflow-x-auto rounded-lg border border-border">
          <table
            aria-label={t('preview.title', { count: data.rows.length })}
            className="w-full text-left text-xs"
          >
            <thead className="bg-secondary/50 text-muted-foreground">
              <tr>
                {data.columns.map((column) => (
                  <th
                    key={column.name}
                    scope="col"
                    className="whitespace-nowrap px-2 py-1.5 font-medium"
                  >
                    <span className="block text-foreground" title={column.description ?? undefined}>
                      {column.label ?? column.name}
                    </span>
                    {/* Renamed columns keep their physical name on screen — it
                        is what a model field and a hand-written query use. */}
                    <span className="block font-mono font-normal">
                      {column.label && column.label !== column.name
                        ? `${column.name} · ${t(`types.${column.type}`)}`
                        : t(`types.${column.type}`)}
                      {column.fk && ` → ${column.fk.table}.${column.fk.labelColumn}`}
                    </span>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {data.rows.map((row, rowIndex) => (
                // Rows have no identity of their own — index is the only key.
                <tr key={rowIndex} className="border-t border-border">
                  {data.columns.map((column, columnIndex) => (
                    <td key={column.name} className="max-w-64 truncate px-2 py-1.5">
                      {cell(row[columnIndex])}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {data.rows.length === 0 && (
          <p className="text-xs text-muted-foreground">{t('preview.empty')}</p>
        )}
        {(data.meta.hiddenColumns ?? 0) > 0 && (
          <p className="text-xs text-muted-foreground">
            {tMeta('hiddenColumns', { count: data.meta.hiddenColumns })}
          </p>
        )}
        {data.meta.truncated && (
          <p className="text-xs text-muted-foreground">
            {t('preview.truncated', { count: data.meta.limit })}
          </p>
        )}
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-sm font-semibold text-foreground">{t('profile.title')}</h3>
        <ColumnProfile loading={profile.isLoading} error={profile.isError} profile={profile.data} />
      </section>
    </div>
  );
}
