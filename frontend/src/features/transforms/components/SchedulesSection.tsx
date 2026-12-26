/** When the tables are made by themselves: each schedule takes the ones with its labels. */
import { Pencil, Play, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSay } from '@/features/lake/lib/say';
import { RhythmFields } from '@/features/lake/components/RhythmFields';
import { useLake } from '@/features/lake/queries';
import type { Rhythm } from '@/features/lake/types';
import { useCurrentOrganization } from '@/features/settings/queries';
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogForm,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useRemoveSchedule, useSaveSchedule, useSchedules, useStartSchedule } from '../queries';
import type { Schedule } from '../types';
import { ErrorBox, useProblem } from './ErrorBox';
import { Tags, TagsField } from './TagsField';

export function SchedulesSection({ tags }: { tags: string[] }) {
  const { t } = useTranslation('transforms');
  const all = useSchedules(true);
  const [editing, setEditing] = useState<Schedule | 'new' | null>(null);

  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-base font-semibold">{t('times.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('times.subtitle')}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => setEditing('new')}>
          <Plus aria-hidden className="h-4 w-4" />
          {t('times.add')}
        </Button>
      </div>
      {all.isPending && <Skeleton className="h-20" />}
      {all.isError && <ErrorBox error={all.error} retry={all.refetch} />}
      {all.isSuccess && all.data.length === 0 && (
        <p className="rounded-lg border border-dashed border-border p-4 text-sm text-muted-foreground">
          {t('times.none')}
        </p>
      )}
      {all.isSuccess && all.data.length > 0 && (
        <ul className="flex flex-col gap-3">
          {all.data.map((one) => (
            <Row key={one.ulid} one={one} edit={() => setEditing(one)} />
          ))}
        </ul>
      )}
      {editing && (
        <ScheduleDialog
          one={editing === 'new' ? null : editing}
          tags={tags}
          onClose={() => setEditing(null)}
        />
      )}
    </section>
  );
}

function Row({ one, edit }: { one: Schedule; edit: () => void }) {
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  const say = useSay();
  const problem = useProblem();
  const start = useStartSchedule();
  const remove = useRemoveSchedule();
  const wrong = (error: unknown) => toast.error(problem(error));
  const { last } = one;
  const running = (last?.open ?? 0) > 0;

  return (
    <li className="flex flex-col gap-2 rounded-lg border border-border p-4 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h3 className="min-w-0 break-words font-semibold">{one.name}</h3>
        {one.tags.length > 0 ? (
          <Tags tags={one.tags} />
        ) : (
          <span className="text-xs text-muted-foreground">{t('times.all')}</span>
        )}
        <div className="ml-auto flex gap-1">
          <Button
            variant="ghost"
            size="sm"
            disabled={start.isPending || running || one.tables.length === 0}
            onClick={() => start.mutate(one.ulid, { onError: wrong })}
          >
            <Play aria-hidden className="h-4 w-4" />
            {t('run.now')}
          </Button>
          <Button
            variant="ghost"
            size="icon"
            aria-label={t('times.edit', { name: one.name })}
            onClick={edit}
          >
            <Pencil aria-hidden className="h-4 w-4" />
          </Button>
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t('times.remove', { name: one.name })}
                disabled={remove.isPending}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{t('times.removeTitle', { name: one.name })}</AlertDialogTitle>
                <AlertDialogDescription>{t('times.removeHint')}</AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                <AlertDialogAction onClick={() => remove.mutate(one.ulid, { onError: wrong })}>
                  {t('remove.button')}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        </div>
      </div>
      <p>
        {say.rhythm(one.schedule)}
        {one.nextAt && ` · ${t('times.next', { at: say.moment(one.nextAt) })}`}
      </p>
      <p className="break-words text-xs text-muted-foreground">
        {one.tables.length > 0
          ? t('times.tables', { tables: one.tables.map(({ label }) => label).join(', ') })
          : t('times.noTables')}
      </p>
      {last && (
        <p role="status" className="text-xs text-muted-foreground">
          {running
            ? t('times.running', { count: last.open })
            : t('times.last', { at: say.moment(last.at), made: last.made, failed: last.failed })}
        </p>
      )}
    </li>
  );
}

function ScheduleDialog({
  one,
  tags: known,
  onClose,
}: {
  one: Schedule | null;
  tags: string[];
  onClose: () => void;
}) {
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  const problem = useProblem();
  const save = useSaveSchedule(one?.ulid ?? null);
  const lake = useLake();
  const timezone = useCurrentOrganization().data?.timezone ?? 'America/Sao_Paulo';
  const [name, setName] = useState(one?.name ?? '');
  const [tags, setTags] = useState(one?.tags ?? []);
  const [schedule, setSchedule] = useState<Rhythm | null>(
    one ? one.schedule : { kind: 'daily', hour: 6, weekday: null, monthday: null, timezone },
  );

  return (
    <Dialog open onOpenChange={(open) => !open && !save.isPending && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t(one ? 'times.editTitle' : 'times.add')}</DialogTitle>
          <DialogDescription>{t('times.dialogHint')}</DialogDescription>
        </DialogHeader>
        <DialogForm
          onSubmit={() => {
            if (name.trim() === '' || save.isPending) return;
            save.mutate({ name: name.trim(), tags, schedule }, { onSuccess: onClose });
          }}
        >
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="schedule-name">{t('times.name')}</Label>
            <Input
              id="schedule-name"
              maxLength={120}
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </div>
          <TagsField
            id="schedule-tags"
            label={t('times.tags')}
            hint={t('times.tagsHint')}
            value={tags}
            known={known}
            onChange={setTags}
          />
          <RhythmFields
            value={schedule}
            shortest={lake.data?.shortestMinutes ?? 15}
            timezone={timezone}
            onChange={setSchedule}
          />
          {save.isError && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(save.error)}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {tCommon('cancel')}
            </Button>
            <Button type="submit" disabled={name.trim() === '' || save.isPending}>
              {t('save')}
            </Button>
          </DialogFooter>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}
