/** Makes a dashboard like another one, as a draft of its own. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { CollectionPicker } from '@/features/collections/components/CollectionPicker';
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
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { useDuplicateDashboard } from '../queries';
import type { DashboardSummary } from '../types';

type Copied = Pick<DashboardSummary, 'ulid' | 'name' | 'collection'>;

export function DuplicateDialog({
  dashboard,
  onClose,
}: {
  dashboard: Copied;
  onClose: () => void;
}) {
  const { t } = useTranslation('dash');
  const errorText = useErrorText();
  const navigate = useNavigate();
  const from = dashboard.collection;
  const [name, setName] = useState(() =>
    t('duplicate.name', { name: dashboard.name }).slice(0, 120),
  );
  const [copyCards, setCopyCards] = useState(false);
  // Who only reads the folder cannot leave the copy in it.
  const [folder, setFolder] = useState<string | null | undefined>(
    from?.permissions?.canEdit === false ? undefined : (from?.ulid ?? null),
  );
  const duplicate = useDuplicateDashboard(dashboard.ulid);
  const opens = openingOf(duplicate.error);
  const way = (own: boolean, label: string, hint: string) => (
    <label className="flex cursor-pointer items-start gap-3 rounded-md border p-3 text-sm has-[:checked]:border-primary">
      <input
        type="radio"
        name="copy-cards"
        className="mt-1 accent-primary"
        checked={copyCards === own}
        onChange={() => setCopyCards(own)}
      />
      <span>
        <span className="font-medium">{label}</span>
        <span className="block text-xs text-muted-foreground">{hint}</span>
      </span>
    </label>
  );

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('duplicate.title')}</DialogTitle>
          <DialogDescription>{t('duplicate.description')}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (!name.trim() || folder === undefined || duplicate.isPending) return;
            duplicate.mutate(
              {
                name: name.trim(),
                copyCards,
                collectionUlid: folder,
                ...(opens ? { confirmAccess: true } : {}),
              },
              {
                onSuccess: (copy) => {
                  onClose();
                  void navigate(`/dashboards/${copy.ulid}/edit`);
                },
                onError: (error) => openingOf(error) === null && toast.error(errorText(error)),
              },
            );
          }}
        >
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="copy-name">{t('create.name')}</Label>
            <Input
              id="copy-name"
              maxLength={120}
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </div>
          <div role="radiogroup" aria-label={t('duplicate.cards')} className="grid gap-2">
            {way(false, t('duplicate.same'), t('duplicate.sameHint'))}
            {way(true, t('duplicate.own'), t('duplicate.ownHint'))}
          </div>
          <div className="flex flex-col gap-1.5">
            <span className="text-sm font-medium">{t('duplicate.where')}</span>
            <CollectionPicker
              value={folder}
              onChange={(next) => {
                setFolder(next);
                duplicate.reset();
              }}
            />
          </div>
          {opens && <OpensNotice opens={opens} />}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button
              type="submit"
              disabled={!name.trim() || folder === undefined || duplicate.isPending}
            >
              {opens ? t('duplicate.anyway') : t('duplicate.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
