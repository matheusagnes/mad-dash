import { Undo2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useSay } from '../lib/say';
import { useGoBack, useRuns } from '../queries';
import type { LakeRun, LakeTable } from '../types';
import { ErrorBox, useProblem } from './ErrorBox';

const PAGE = 20;

/** Every time a table was copied, and the way back to how one of them left it. */
export function Runs({ table }: { table: LakeTable }) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const [page, setPage] = useState(1);
  const runs = useRuns(table, page);

  return (
    <section className="flex flex-col gap-3">
      <h2 className="text-sm font-semibold">{t('runs.title')}</h2>
      {runs.isPending && <Skeleton className="h-24" />}
      {runs.isError && <ErrorBox error={runs.error} retry={runs.refetch} />}
      {runs.isSuccess && runs.data.runs.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('runs.none')}</p>
      )}
      {runs.isSuccess && runs.data.runs.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border text-sm">
          {runs.data.runs.map((run) => (
            <li key={run.ulid} className="flex flex-col gap-0.5 px-3 py-2">
              <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="tabular-nums">{say.moment(run.createdAt)}</span>
                <span className="font-medium">{t(`runs.status.${run.status}`)}</span>
                <span className="text-xs text-muted-foreground">
                  {t(run.scheduled ? 'runs.scheduled' : 'runs.asked')} ·{' '}
                  {t(`mode.short.${run.kind}`)} · {say.rows(run.rowsRead)}
                </span>
              </span>
              {run.kind === 'back' && (
                <span className="text-xs text-muted-foreground">
                  {t('versions.from', { when: say.moment(run.from) })}
                </span>
              )}
              {run.period && (
                <span className="text-xs text-muted-foreground">
                  {t('again.of', { column: run.period.column })}
                </span>
              )}
              {run.receipt && run.receipt.removed > 0 && (
                <span className="text-xs text-muted-foreground">
                  {t('runs.removed', {
                    count: run.receipt.removed,
                    rows: say.count(run.receipt.removed),
                  })}
                </span>
              )}
              {run.error && run.status === 'failed' && (
                <span className="text-xs text-destructive">
                  {t(`problems.${run.error}`, { defaultValue: t('problems.other') })}
                </span>
              )}
              {run.back && <GoBack table={table} run={run} />}
            </li>
          ))}
        </ul>
      )}
      {runs.isSuccess && runs.data.total > PAGE && (
        <div className="flex justify-end gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={page === 1}
            onClick={() => setPage(page - 1)}
          >
            {t('runs.newer')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={page * PAGE >= runs.data.total}
            onClick={() => setPage(page + 1)}
          >
            {t('runs.older')}
          </Button>
        </div>
      )}
    </section>
  );
}

/** Nothing is read from the database, and the schedule stops: it would bring the rows of now again. */
function GoBack({ table, run }: { table: LakeTable; run: LakeRun }) {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const say = useSay();
  const problem = useProblem();
  const back = useGoBack();
  const when = say.moment(run.from ?? run.finishedAt);
  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button
          size="sm"
          variant="outline"
          className="mt-1 self-start"
          aria-label={t('versions.backTo', { when })}
          disabled={back.isPending || table.state === 'running'}
        >
          <Undo2 aria-hidden className="h-4 w-4" />
          {t('versions.back')}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('versions.title', { when })}</AlertDialogTitle>
          <AlertDialogDescription>
            {t('versions.says', { rows: say.rows(run.receipt?.rows ?? null) })}{' '}
            {t(table.schedule ? 'versions.stops' : 'versions.stays')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
          <AlertDialogAction
            onClick={() =>
              back.mutate(
                { ulid: table.ulid, run: run.ulid },
                {
                  onSuccess: () => toast.success(t('versions.asked')),
                  onError: (error) => toast.error(problem(error)),
                },
              )
            }
          >
            {t('versions.back')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
