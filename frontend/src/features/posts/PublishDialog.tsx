import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { ApiError } from '@/lib/http';
import { errorText } from '@/lib/error-text';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { type Post, useConfirmPost } from './api';
import { NetworkMark, TITLES } from './Mark';
import { sayProblem } from './text';
import { sayMoment } from './zone';

/**
 * The only door out: a person reads what goes where and when, and says yes to exactly that. The
 * digest of what is on the screen goes with it, so what changed meanwhile is refused.
 */
export function PublishDialog({
  post,
  zone,
  onClose,
}: {
  post: Post;
  zone: string;
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation('posts');
  const confirm = useConfirmPost(post.ulid);
  // It stays as it was when it opened, whatever is read again behind it.
  const [shown] = useState(() =>
    post.places.filter((place) => place.status === 'draft' || place.status === 'failed'),
  );
  const [at] = useState(post.publishAt);
  const ready = shown.filter((place) => place.problems.length === 0);
  const [chosen, setChosen] = useState(() => new Set(ready.map((place) => place.ulid)));
  const [isOver] = useState(() => at !== null && Date.parse(at) < Date.now());

  return (
    <AlertDialog open onOpenChange={(open) => !open && !confirm.isPending && onClose()}>
      <AlertDialogContent className="max-h-[90dvh] overflow-y-auto">
        <AlertDialogHeader>
          <AlertDialogTitle>{t(at ? 'publish.schedule' : 'publish.now')}</AlertDialogTitle>
          <AlertDialogDescription>
            {at
              ? t('publish.scheduleHint', { at: sayMoment(at, i18n.language, zone) })
              : t('publish.nowHint')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <ul className="flex flex-col gap-2">
          {shown.map((place) => {
            const isReady = place.problems.length === 0;
            return (
              <li key={place.ulid} className="rounded-lg border p-3 text-sm">
                <label className="flex items-start gap-3">
                  <Checkbox
                    className="mt-0.5"
                    checked={chosen.has(place.ulid)}
                    disabled={!isReady || confirm.isPending}
                    onCheckedChange={(checked) => {
                      const next = new Set(chosen);
                      if (checked === true) next.add(place.ulid);
                      else next.delete(place.ulid);
                      setChosen(next);
                    }}
                  />
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-2 font-medium">
                      <NetworkMark network={place.network} />
                      <span className="break-words">
                        {place.profileName} · {TITLES[place.network] ?? place.network}
                      </span>
                    </span>
                    <span className="mt-1 line-clamp-4 whitespace-pre-wrap break-words text-muted-foreground">
                      {place.finalText || t('publish.onlyFiles', { count: post.files.length })}
                    </span>
                  </span>
                </label>
                {!isReady && (
                  <ul className="mt-2 list-disc pl-8 text-destructive">
                    {place.problems.map((one, index) => (
                      <li key={index}>{sayProblem(one, t)}</li>
                    ))}
                  </ul>
                )}
              </li>
            );
          })}
        </ul>
        {shown.length === 0 && <p className="text-sm">{t('publish.nowhere')}</p>}
        {shown.some((place) => place.network === 'tiktok') && (
          <p className="text-xs text-muted-foreground">{t('publish.tiktok')}</p>
        )}
        {isOver && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {t('publish.over')}
          </p>
        )}
        {confirm.isError && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {confirm.error instanceof ApiError && confirm.error.code === 'validation.failed'
              ? t('publish.over')
              : errorText(confirm.error, t('publish.failed'))}
          </p>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={confirm.isPending}>{t('common:cancel')}</AlertDialogCancel>
          <Button
            disabled={confirm.isPending || chosen.size === 0 || isOver}
            onClick={() =>
              confirm.mutate(
                shown
                  .filter((place) => chosen.has(place.ulid))
                  .map(({ ulid, digest }) => ({ ulid, digest })),
                {
                  onSuccess: () => {
                    toast.success(t(at ? 'publish.scheduled' : 'publish.sent'));
                    onClose();
                  },
                },
              )
            }
          >
            {t(
              confirm.isPending ? 'publish.doing' : at ? 'publish.yesSchedule' : 'publish.yesNow',
              {
                count: chosen.size,
              },
            )}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
