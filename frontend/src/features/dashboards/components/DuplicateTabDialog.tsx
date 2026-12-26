/** A dashboard shows each card once, so another tab like this one needs new cards. */
import { useMutation } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { openingOf, OpensNotice } from '@/features/collections/components/OpensNotice';
import { useErrorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { toast } from '@/shared/ui/sonner';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import { isWidgetItem, itemsForTab, MAX_TAB_TITLE } from '../lib/layout';
import type { DashboardTab } from '../types';

export function DuplicateTabDialog({
  tab,
  folder,
  onClose,
}: {
  tab: DashboardTab;
  /** Where a card goes whose folder the author only reads. */
  folder: string | null;
  onClose: () => void;
}) {
  const { t } = useTranslation('dash');
  const errorText = useErrorText();
  const cards = itemsForTab(useEditorStore.getState().draftDoc(), tab.id)
    .filter(isWidgetItem)
    .map(({ widget }) => widget);
  const copy = useMutation({
    mutationFn: async (confirmed: boolean) =>
      cards.length === 0
        ? {}
        : dashboardsApi.copyWidgets(cards, {
            collectionUlid: folder,
            ...(confirmed ? { confirmAccess: true } : {}),
          }),
    onSuccess: (made) => {
      const title = t('duplicate.name', { name: tab.title }).slice(0, MAX_TAB_TITLE);
      useEditorStore.getState().duplicateTab(tab.id, title, made);
      const left = cards.length - Object.keys(made).length;
      if (left > 0) toast.warning(t('tabs.duplicateLeft', { count: left }));
      onClose();
    },
    onError: (error) => openingOf(error) === null && toast.error(errorText(error)),
  });
  const opens = openingOf(copy.error);

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('tabs.duplicateTitle', { tab: tab.title })}</DialogTitle>
          <DialogDescription>{t('tabs.duplicateHint', { count: cards.length })}</DialogDescription>
        </DialogHeader>
        {opens && <OpensNotice opens={opens} />}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common:cancel')}
          </Button>
          <Button disabled={copy.isPending} onClick={() => copy.mutate(opens !== null)}>
            {opens ? t('duplicate.anyway') : t('tabs.duplicate')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
