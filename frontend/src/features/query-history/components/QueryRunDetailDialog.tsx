/**
 * One audited execution, in full — the only screen in the studio that shows a
 * SQL statement that is not in an editor.
 *
 * The statement arrives from `/query-runs/{id}`, which serves it to the person
 * who ran it and to an admin, and to nobody else. When the server withholds it
 * the dialog says so plainly instead of rendering an empty code block: a blank
 * box reads as "there was no query", which would be wrong.
 *
 * The driver error is gated the same way and shown next to it, because "it
 * failed" without the message is the least useful half of an audit row.
 */
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { useQueryRun } from '../queries';

interface Props {
  runId: number | null;
  onClose: () => void;
}

export function QueryRunDetailDialog({ runId, onClose }: Props) {
  const { t, i18n } = useTranslation('queryHistory');
  const { t: tErrors } = useTranslation('errors');
  const query = useQueryRun(runId);
  const run = query.isSuccess && !query.isFetching ? query.data : undefined;

  return (
    <Dialog
      open={runId !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('detail.title')}</DialogTitle>
          <DialogDescription>
            {run?.createdAt === null || run?.createdAt === undefined
              ? t('detail.subtitle')
              : new Date(run.createdAt).toLocaleString(i18n.language)}
          </DialogDescription>
        </DialogHeader>

        {(query.isPending || query.isFetching) && runId !== null && (
          <div className="flex flex-col gap-2" aria-hidden>
            <Skeleton className="h-6 w-full" />
            <Skeleton className="h-24 w-full" />
          </div>
        )}

        {query.isError && (
          <p role="alert" className="text-sm text-destructive">
            {query.error instanceof ApiError
              ? tErrors(query.error.code, { defaultValue: tErrors('http.unexpected') })
              : tErrors('http.unexpected')}
          </p>
        )}

        {run !== undefined && (
          <div className="flex flex-col gap-4">
            {run.detailsRestricted && (
              <p role="status" className="rounded-md border bg-muted/40 p-3 text-sm">
                {t('detailsRestricted')}
              </p>
            )}
            <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-3">
              <Field label={t('detail.status')}>
                <Badge variant={run.status === 'error' ? 'destructive' : 'secondary'}>
                  {t(`status.${run.status}`)}
                </Badge>
              </Field>
              <Field label={t('detail.source')}>{t(`sources.${run.source}`, run.source)}</Field>
              <Field label={t('detail.dataSource')}>
                {run.dataSource?.name ?? t('unknownSource')}
              </Field>
              <Field label={t('detail.user')}>{run.user?.name ?? t('detail.anonymous')}</Field>
              <Field label={t('detail.rows')}>{run.rowCount ?? '—'}</Field>
              <Field label={t('detail.duration')}>
                {run.execMs === null ? '—' : t('ms', { ms: run.execMs })}
              </Field>
              <Field label={t('detail.bindings')}>{run.bindingsCount ?? '—'}</Field>
              <Field label={t('detail.cache')}>
                {run.cacheHit ? t('detail.cacheHit') : t('detail.cacheMiss')}
              </Field>
              {run.widget !== null && (
                <Field label={t('detail.widget')}>{run.widget.name ?? '—'}</Field>
              )}
            </dl>

            {run.errorCode !== null && (
              <p className="text-sm text-destructive">
                {tErrors(run.errorCode, { defaultValue: tErrors('http.unexpected') })}
                {run.errorHint !== null && ` — ${t(`hints.${run.errorHint}`, run.errorHint)}`}
              </p>
            )}

            <div className="flex flex-col gap-1.5">
              <span className="text-xs font-medium text-muted-foreground">
                {t('detail.statement')}
              </span>
              {run.statement === null ? (
                <p className="text-sm text-muted-foreground">{t('detail.statementHidden')}</p>
              ) : (
                <pre className="max-h-64 overflow-auto rounded-md border border-border bg-muted/40 p-3 font-mono text-xs text-foreground">
                  {run.statement}
                </pre>
              )}
            </div>

            {run.error !== null && (
              <div className="flex flex-col gap-1.5">
                <span className="text-xs font-medium text-muted-foreground">
                  {t('detail.driverMessage')}
                </span>
                <pre className="max-h-40 overflow-auto rounded-md border border-border bg-muted/40 p-3 font-mono text-xs text-destructive">
                  {run.error}
                </pre>
              </div>
            )}

            <p className="text-xs text-muted-foreground">{t('detail.bindingsNote')}</p>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** `<dt>/<dd>` so each value is announced with its own label. */
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm text-foreground">{children}</dd>
    </div>
  );
}
