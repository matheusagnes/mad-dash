import { useRef, useState } from 'react';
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
} from '@/shared/ui/alert-dialog';
import { BrokenRefs, brokenRefsOf, type BrokenRef } from './BrokenRefs';

/**
 * Asks before a model is saved with something that changes the widgets of other people.
 *
 * The page saves with `anyway: false`, and the server refuses when widgets would lose something
 * or have other numbers. `catches` takes the error, and tells whether it was that one. Then the
 * dialog names the widgets, and `insist` is one click away.
 */
export function useDatasetSaveGuard() {
  const { t } = useTranslation('lineage');
  const [broken, setBroken] = useState<BrokenRef[] | null>(null);
  const insistRef = useRef<() => void>(undefined);

  const catches = (error: unknown, insist: () => void): boolean => {
    const refs = brokenRefsOf(error);
    insistRef.current = insist;
    setBroken(refs);
    return refs !== null;
  };

  const dialog = (
    <AlertDialog open={broken !== null} onOpenChange={(open) => !open && setBroken(null)}>
      <AlertDialogContent data-testid="dataset-save-guard">
        <AlertDialogHeader>
          <AlertDialogTitle>{t('saveGuard.title')}</AlertDialogTitle>
          <AlertDialogDescription>
            {t('saveGuard.description', { count: broken?.length ?? 0 })}
          </AlertDialogDescription>
        </AlertDialogHeader>

        <BrokenRefs broken={broken ?? []} />

        <AlertDialogFooter>
          <AlertDialogCancel>{t('saveGuard.cancel')}</AlertDialogCancel>
          <AlertDialogAction onClick={() => insistRef.current?.()}>
            {t('saveGuard.confirm')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );

  return { catches, dialog };
}
