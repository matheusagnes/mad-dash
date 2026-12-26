import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { toast } from 'sonner';
import { useCreateDashboard } from '@/features/dashboards/queries';
import { errorText } from '@/lib/error-text';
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

export function NewDashboardDialog({
  folder,
  onClose,
}: {
  folder: string | null;
  onClose: () => void;
}) {
  const { t } = useTranslation('common');
  const navigate = useNavigate();
  const create = useCreateDashboard();
  const [name, setName] = useState('');

  const save = () =>
    create.mutate(
      { name: name.trim(), ...(folder ? { collectionUlid: folder } : {}) },
      {
        onSuccess: ({ ulid }) => void navigate(`/dashboards/${ulid}/edit`),
        onError: (error) => toast.error(errorText(error)),
      },
    );

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-sm">
        <form
          className="space-y-4"
          onSubmit={(event) => {
            event.preventDefault();
            save();
          }}
        >
          <DialogHeader>
            <DialogTitle>{t('inside.new')}</DialogTitle>
            <DialogDescription className="sr-only">{t('inside.newName')}</DialogDescription>
          </DialogHeader>
          <Input
            autoFocus
            required
            maxLength={255}
            aria-label={t('inside.newName')}
            placeholder={t('inside.newName')}
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button type="submit" disabled={name.trim() === '' || create.isPending}>
              {t('inside.create')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
