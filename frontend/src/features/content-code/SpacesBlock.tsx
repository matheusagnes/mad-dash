import { Loader2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { when } from '@/features/account/when';
import { useSpaceOf } from '@/features/organizations/queries';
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
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  useBringSpace,
  useCompareSpace,
  useCreateSpace,
  useEnterSpace,
  useEraseSpace,
  useSpaces,
  type Direction,
  type Space,
} from './api';
import { problemOf } from './problem';
import { Choice, PlanList } from './ReviewContent';

/** Copies of the content to change apart, and what goes from one side to the other. */
export function SpacesBlock() {
  const { t } = useTranslation('contentCode');
  const { isSpace, isPending } = useSpaceOf();
  const query = useSpaces(!isPending && !isSpace);

  if (isSpace) return <p className="text-sm">{t('spaces.insideHint')}</p>;
  if (query.isPending) return <Skeleton className="h-16 w-full" />;
  if (query.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        {t('spaces.failed')}
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      {query.data.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('spaces.none')}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-border rounded-md border border-border">
          {query.data.map((space) => (
            <SpaceRow key={space.ulid} space={space} />
          ))}
        </ul>
      )}
      <NewSpace />
    </div>
  );
}

function NewSpace() {
  const { t } = useTranslation('contentCode');
  const create = useCreateSpace();
  const id = useId();
  const [name, setName] = useState('');

  return (
    <form
      className="flex flex-col gap-2"
      onSubmit={(event) => {
        event.preventDefault();
        if (name.trim() === '' || create.isPending) return;
        create.mutate(name.trim(), { onSuccess: () => setName('') });
      }}
    >
      <Label htmlFor={id}>{t('spaces.name')}</Label>
      <div className="flex flex-wrap gap-2">
        <Input
          id={id}
          className="min-w-0 flex-1 basis-60"
          maxLength={60}
          aria-describedby={`${id}-hint`}
          value={name}
          onChange={(event) => setName(event.target.value)}
        />
        <Button type="submit" variant="outline" disabled={name.trim() === '' || create.isPending}>
          {create.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
          {t('spaces.create')}
        </Button>
      </div>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t('spaces.nameHint')}
      </p>
      {create.isError && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(create.error, t)}
        </p>
      )}
    </form>
  );
}

function SpaceRow({ space }: { space: Space }) {
  const { t, i18n } = useTranslation('contentCode');
  const navigate = useNavigate();
  const enter = useEnterSpace();
  const erase = useEraseSpace();
  const [to, setTo] = useState<Direction | null>(null);
  const [erasing, setErasing] = useState(false);
  const error = enter.error ?? erase.error;

  return (
    <li className="flex flex-col gap-3 p-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 text-sm">
          <p className="break-words font-medium">{space.name}</p>
          <p className="text-xs text-muted-foreground">
            {t('spaces.made', {
              name: space.createdBy ?? t('spaces.somebody'),
              at: space.createdAt === null ? '' : when(space.createdAt, i18n.language),
            })}
          </p>
          {space.leftOut.length > 0 && (
            <details className="mt-1 text-xs">
              <summary className="cursor-pointer">
                {t('spaces.leftOut', { count: space.leftOut.length })}
              </summary>
              <p className="mt-1 text-muted-foreground">{t('spaces.leftOutHint')}</p>
              <ul className="mt-1 list-disc pl-5">
                {space.leftOut.map((one) => (
                  <li key={one} className="break-all">
                    {one}
                  </li>
                ))}
              </ul>
            </details>
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            disabled={enter.isPending}
            onClick={() =>
              // Not in the options of mutate: this is gone from the screen before they run.
              void enter.mutateAsync(space.ulid).then(
                () => navigate('/home'),
                () => undefined, // the error is on the screen
              )
            }
          >
            {t('spaces.enter')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            aria-expanded={to === 'home'}
            onClick={() => setTo(to === 'home' ? null : 'home')}
          >
            {t('spaces.bringHome')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            aria-expanded={to === 'copy'}
            onClick={() => setTo(to === 'copy' ? null : 'copy')}
          >
            {t('spaces.bringCopy')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={erase.isPending}
            onClick={() => setErasing(true)}
          >
            {t('spaces.erase')}
          </Button>
        </div>
      </div>
      {error !== null && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(error, t)}
        </p>
      )}
      {to !== null && <Bring key={to} space={space} to={to} onDone={() => setTo(null)} />}
      <AlertDialog open={erasing} onOpenChange={setErasing}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('spaces.eraseTitle', { name: space.name })}</AlertDialogTitle>
            <AlertDialogDescription>{t('spaces.eraseHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => erase.mutate(space.ulid)}>
              {t('spaces.erase')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </li>
  );
}

/** Nothing goes before somebody has read what would, and chosen what to do with each conflict. */
function Bring({ space, to, onDone }: { space: Space; to: Direction; onDone: () => void }) {
  const { t } = useTranslation('contentCode');
  const compare = useCompareSpace(space.ulid);
  const bring = useBringSpace(space.ulid);
  const [take, setTake] = useState<string[]>([]);
  const [publish, setPublish] = useState(false);
  const busy = compare.isPending || bring.isPending;
  const read = compare.data;
  const error = compare.error ?? bring.error;
  const changes =
    read === undefined
      ? 0
      : read.plan.counts.created + read.plan.counts.updated + read.plan.counts.removed;
  const look = (files: string[]) => {
    bring.reset();
    compare.mutate({ to, take: files });
  };

  return (
    <div className="flex flex-col gap-3 border-t border-border pt-3">
      <p className="text-xs text-muted-foreground">
        {t(to === 'home' ? 'spaces.homeHint' : 'spaces.copyHint')}
      </p>
      {to === 'home' && (
        <Choice
          checked={publish}
          disabled={busy}
          label={t('publish')}
          hint={t('publishHint')}
          onChange={setPublish}
        />
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="outline" disabled={busy} onClick={() => look(take)}>
          {compare.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
          {t('review')}
        </Button>
        {read !== undefined && (
          <Button
            size="sm"
            disabled={!read.plan.canApply || changes === 0 || busy}
            onClick={() =>
              bring.mutate(
                { to, take, review: read.plan.review, publish },
                {
                  onSuccess: ({ plan }) => {
                    toast.success(
                      t('applied', {
                        created: plan.counts.created,
                        updated: plan.counts.updated,
                        removed: plan.counts.removed,
                      }),
                    );
                    onDone();
                  },
                },
              )
            }
          >
            {bring.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
            {t('apply')}
          </Button>
        )}
      </div>
      {error !== null && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(error, t)}
        </p>
      )}
      {read !== undefined && read.conflicts.length > 0 && (
        <fieldset className="flex flex-col gap-2 rounded-md border border-border p-3">
          <legend className="px-1 text-sm font-medium">
            {t('spaces.conflicts', { count: read.conflicts.length })}
          </legend>
          <p className="text-xs text-muted-foreground">
            {t(to === 'home' ? 'spaces.conflictsHome' : 'spaces.conflictsCopy')}
          </p>
          {read.conflicts.map(({ file, taken }) => (
            <label key={file} className="flex cursor-pointer items-start gap-2 text-sm">
              <input
                type="checkbox"
                className="mt-1 accent-primary"
                checked={taken}
                disabled={busy}
                onChange={(event) => {
                  const next = event.target.checked
                    ? [...take, file]
                    : take.filter((one) => one !== file);
                  setTake(next);
                  look(next);
                }}
              />
              <span className="min-w-0 break-all">{file}</span>
            </label>
          ))}
        </fieldset>
      )}
      {read !== undefined &&
        (read.plan.canApply && changes === 0 && read.conflicts.length === 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('spaces.nothing')}
          </p>
        ) : (
          <PlanList plan={read.plan} />
        ))}
    </div>
  );
}
