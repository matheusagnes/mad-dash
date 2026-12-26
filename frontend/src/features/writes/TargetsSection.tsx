/** The tables and procedures of a connection that people may write in. */
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import type { ListedTarget } from './api';
import { useRemoveWriteTarget, useWriteTargets } from './queries';
import { TargetDialog } from './TargetDialog';

export function TargetsSection({ ulid }: { ulid: string }) {
  const { t } = useTranslation('writing');
  const query = useWriteTargets();
  const remove = useRemoveWriteTarget();
  const [editing, setEditing] = useState<ListedTarget | 'table' | 'procedure' | null>(null);
  const [removing, setRemoving] = useState<ListedTarget | null>(null);
  const targets = query.data?.filter(({ dataSource }) => dataSource.ulid === ulid) ?? [];

  return (
    <section
      aria-label={t('targets.title')}
      className="flex flex-col gap-3 rounded-lg border border-border p-4"
    >
      <div>
        <h2 className="text-sm font-semibold">{t('targets.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('targets.hint')}</p>
      </div>
      {query.isPending && <Skeleton className="h-16" />}
      {query.isError && (
        <div role="alert" className="flex items-center gap-2 text-sm">
          <span>{errorText(query.error)}</span>
          <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.isSuccess && targets.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('targets.empty')}</p>
      )}
      {targets.length > 0 && (
        <ul className="divide-y divide-border rounded-md border border-border">
          {targets.map((target) => (
            <li key={target.ulid} className="flex flex-wrap items-center gap-2 p-3">
              <span className="min-w-40 flex-1">
                <span className="block truncate text-sm font-medium">{target.name}</span>
                <span className="block truncate text-xs text-muted-foreground">
                  {t(`targets.${target.kind}`)} · {target.settings?.subject} ·{' '}
                  {t('targets.people', {
                    count:
                      (target.settings?.users.length ?? 0) + (target.settings?.groups.length ?? 0),
                  })}
                </span>
              </span>
              <Button size="sm" variant="outline" onClick={() => setEditing(target)}>
                {t('common:edit')}
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="text-destructive hover:text-destructive"
                onClick={() => setRemoving(target)}
              >
                {t('common:delete')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={() => setEditing('table')}>
          <Plus aria-hidden className="h-4 w-4" /> {t('targets.addTable')}
        </Button>
        <Button size="sm" variant="outline" onClick={() => setEditing('procedure')}>
          <Plus aria-hidden className="h-4 w-4" /> {t('targets.addProcedure')}
        </Button>
      </div>
      {editing && (
        <TargetDialog
          source={ulid}
          kind={typeof editing === 'string' ? editing : editing.kind}
          target={typeof editing === 'string' ? undefined : editing}
          taken={targets.flatMap(({ settings }) => (settings ? [settings.subject] : []))}
          onClose={() => setEditing(null)}
        />
      )}
      <AlertDialog open={removing !== null} onOpenChange={(open) => !open && setRemoving(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('targets.remove', { name: removing?.name })}</AlertDialogTitle>
            <AlertDialogDescription>{t('targets.removeHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() =>
                removing &&
                remove.mutate(removing.ulid, { onError: (error) => toast.error(errorText(error)) })
              }
            >
              {t('common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
