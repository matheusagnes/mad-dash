/** Asks for a presentation of a dashboard, with the filters as they are. */
import { Loader2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import type { FilterValues } from '@/shared/filters/filters';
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
import { useCreateStudy, useFailure } from './queries';

export function PresentDialog({
  dashboard,
  filters,
  onClose,
}: {
  dashboard: string;
  filters: FilterValues;
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation('studies');
  const id = useId();
  const navigate = useNavigate();
  const failure = useFailure();
  const create = useCreateStudy();
  const [wish, setWish] = useState('');

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            create.mutate(
              {
                dashboard,
                filters,
                locale: i18n.language,
                ...(wish.trim() && { question: wish.trim() }),
              },
              { onSuccess: ({ ulid }) => void navigate(`/studies/${ulid}`) },
            );
          }}
        >
          <DialogHeader>
            <DialogTitle>{t('presenting.title')}</DialogTitle>
            <DialogDescription>{t('presenting.description')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={id}>{t('presenting.wish')}</Label>
            <Input
              id={id}
              value={wish}
              maxLength={500}
              placeholder={t('presenting.wishPlaceholder')}
              onChange={(event) => setWish(event.target.value)}
            />
          </div>
          {create.isError && (
            <p role="alert" className="text-sm text-destructive">
              {failure(create.error)}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
              {t('presenting.start')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
