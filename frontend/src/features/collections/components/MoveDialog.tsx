/** Files things in a folder, all of them or none. It is mounted once, see move-store. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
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
import { useMoving } from '../move-store';
import { useMoveItems } from '../queries';
import { CollectionPicker } from './CollectionPicker';
import { openingOf, OpensNotice } from './OpensNotice';

const close = () => useMoving.setState({ moving: null });

export function MoveDialog() {
  const moving = useMoving((state) => state.moving);
  const { t } = useTranslation('common');
  return (
    <Dialog open={moving !== null} onOpenChange={(open) => !open && close()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {moving?.items.length === 1
              ? t('collections.moveOne', { name: moving.items[0]!.name })
              : t('collections.moveMany', { count: moving?.items.length ?? 0 })}
          </DialogTitle>
          <DialogDescription>{t('collections.moveHint')}</DialogDescription>
        </DialogHeader>
        {moving && <MoveForm {...moving} />}
      </DialogContent>
    </Dialog>
  );
}

function MoveForm({
  items,
  from,
  onDone,
}: NonNullable<ReturnType<typeof useMoving.getState>['moving']>) {
  const { t } = useTranslation('common');
  const errorText = useErrorText();
  const [to, setTo] = useState<string | null | undefined>(from);
  const move = useMoveItems();
  const opens = openingOf(move.error);

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (to === undefined || move.isPending) return;
        move.mutate(
          { items, to, confirmed: opens !== null },
          {
            onSuccess: () => {
              toast.success(t('collections.movedMany', { count: items.length }));
              close();
              onDone?.();
            },
            onError: (error) => openingOf(error) === null && toast.error(errorText(error)),
          },
        );
      }}
    >
      <CollectionPicker
        value={to}
        onChange={(next) => {
          setTo(next);
          // The yes was to another folder.
          move.reset();
        }}
        not={items.filter(({ type }) => type === 'collection').map(({ ulid }) => ulid)}
      />
      {opens && <OpensNotice opens={opens} />}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={close}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={to === undefined || to === from || move.isPending}>
          {opens ? t('collections.moveAnyway') : t('collections.moveHere')}
        </Button>
      </DialogFooter>
    </form>
  );
}
