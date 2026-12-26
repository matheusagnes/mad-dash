import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { explain, useRuns, type Account } from './api';
import { titleOf } from './state';

export function RunsDialog({ account, onClose }: { account: Account; onClose: () => void }) {
  const { t, i18n } = useTranslation('connectors');
  const runs = useRuns(account.ulid);
  const stream = (table: string) =>
    account.tables.find((one) => one.name === table)?.stream ?? table;

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('historyOf', { name: account.name })}</DialogTitle>
          <DialogDescription className="pr-8">{t('historyHint')}</DialogDescription>
        </DialogHeader>
        {runs.isPending && <Skeleton className="h-32 w-full" />}
        {runs.isError && <LoadFailed retry={() => void runs.refetch()} />}
        {runs.data?.length === 0 && <p className="text-sm">{t('noHistory')}</p>}
        <ul className="divide-y divide-border">
          {runs.data?.map((run) => (
            <li key={run.ulid} className="flex flex-col gap-1 py-3 text-sm">
              <span className="flex flex-wrap justify-between gap-x-3">
                <span className="font-medium">
                  {titleOf(stream(run.table), account)} · {t(`runStates.${run.status}`)}
                </span>
                <time
                  className="text-xs leading-5 text-muted-foreground"
                  dateTime={run.finishedAt ?? run.startedAt ?? run.readyAt}
                >
                  {when(run.finishedAt ?? run.startedAt ?? run.readyAt, i18n.language)}
                </time>
              </span>
              <span className="text-xs text-muted-foreground">
                {t(`kinds.${run.kind}`)} · {t('rows', { count: run.rows })}
              </span>
              {run.error !== null && (
                <span className="text-xs text-destructive">
                  {explain(run.error, run.errorReason, t)}
                </span>
              )}
              {run.notes.map((note) => (
                <span key={note} className="text-xs text-muted-foreground">
                  {t(`runNotes.${note}`)}
                </span>
              ))}
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  );
}
