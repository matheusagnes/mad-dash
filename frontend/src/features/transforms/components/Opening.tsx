import { LockOpen } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useSay } from '@/features/lake/lib/say';
import { useCurrentRole } from '@/features/organizations/queries';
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
import { toast } from '@/shared/ui/sonner';
import { useOpenTransform } from '../queries';
import type { Transform } from '../types';
import { useProblem } from './ErrorBox';

/** Who sees the table, and the decision of an administrator to show it to more people. */
export function Opening({ made }: { made: Transform }) {
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  const { isAdmin } = useCurrentRole();
  const say = useSay();
  const problem = useProblem();
  const decide = useOpenTransform();
  const { opening } = made;
  const change = (open: boolean) =>
    decide.mutate({ ulid: made.ulid, open }, { onError: (error) => toast.error(problem(error)) });

  return (
    <section className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-4 text-sm">
      <div className="min-w-0 flex-1 basis-64">
        <h2 className="font-semibold">{t('opening.title')}</h2>
        <p className="text-muted-foreground">
          {t(opening ? 'opening.open' : made.ruled ? 'opening.ruled' : 'whoSees')}
        </p>
        {opening && (
          <p className="text-xs text-muted-foreground">
            {t('opening.by', { name: opening.by ?? '—', at: say.moment(opening.at) })}
          </p>
        )}
        {opening && !opening.whole && (
          <p role="status" className="mt-1 text-destructive">
            {t('opening.partly')}
          </p>
        )}
      </div>
      {isAdmin && (!opening || !opening.whole) && (
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button
              variant="outline"
              size="sm"
              disabled={decide.isPending || made.publishedAt === null}
            >
              <LockOpen aria-hidden className="h-4 w-4" />
              {t('opening.button')}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{t('opening.ask', { table: made.label })}</AlertDialogTitle>
              <AlertDialogDescription>{t('opening.askHint')}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
              <AlertDialogAction onClick={() => change(true)}>
                {t('opening.button')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
      {isAdmin && opening && (
        <Button
          variant="outline"
          size="sm"
          disabled={decide.isPending}
          onClick={() => change(false)}
        >
          {t('opening.close')}
        </Button>
      )}
    </section>
  );
}
