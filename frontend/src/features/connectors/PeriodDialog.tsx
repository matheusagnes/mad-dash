import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { problem, useReadAgain, type Account } from './api';

const day = (back: number) => new Date(Date.now() - back * 86_400_000).toISOString().slice(0, 10);

/** Reads a period again, for numbers that the service corrected or that are missing. */
export function PeriodDialog({ account, onClose }: { account: Account; onClose: () => void }) {
  const { t } = useTranslation('connectors');
  const again = useReadAgain();
  const id = useId();
  const [from, setFrom] = useState(() => day(30));
  const [to, setTo] = useState(() => day(0));

  return (
    <Dialog open onOpenChange={(open) => !open && !again.isPending && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('periodTitle', { name: account.name })}</DialogTitle>
          <DialogDescription className="pr-8">{t('periodHint')}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            again.mutate(
              { ulid: account.ulid, from, to },
              {
                onSuccess: () => {
                  toast.success(t('asked'));
                  onClose();
                },
              },
            );
          }}
        >
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-from`}>{t('from')}</Label>
              <Input
                id={`${id}-from`}
                type="date"
                required
                max={to}
                value={from}
                onChange={(event) => setFrom(event.target.value)}
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-to`}>{t('to')}</Label>
              <Input
                id={`${id}-to`}
                type="date"
                required
                min={from}
                value={to}
                onChange={(event) => setTo(event.target.value)}
              />
            </div>
          </div>
          {account.tables.some((table) => table.mode === 'daily') && (
            <p className="text-xs text-muted-foreground">{t('periodDaily')}</p>
          )}
          {again.isError && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(again.error, t)}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" disabled={again.isPending} onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={again.isPending || from === '' || to === ''}>
              {t('readAgain')}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
