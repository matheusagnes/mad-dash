import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { api } from '@/lib/http';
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
import type { DataAccessInventory } from '../inventory';

/** Whether the organization protects its data, and the way back. */
export function ProtectionStatus({ data }: { data: DataAccessInventory }) {
  const { t } = useTranslation('settings');
  const client = useQueryClient();
  const off = useMutation({
    mutationFn: () => api.delete('/api/v1/organizations/current/row-security'),
    onSuccess: async () => {
      await client.invalidateQueries();
      toast.success(t('protection.off.done'));
    },
  });
  if (!data.enforced)
    return (
      <div className="rounded-lg border bg-muted/40 p-4 text-sm">
        <p className="font-medium">{t('protection.status.off')}</p>
        <p className="mt-1 text-muted-foreground">{t('protection.status.offHint')}</p>
      </div>
    );
  const ruled = data.connections.some((source) => source.review === 'restricted');
  return (
    <div className="space-y-3 rounded-lg border border-primary/40 p-4 text-sm">
      <div>
        <p className="font-medium">{t('protection.status.on')}</p>
        <p className="mt-1 text-muted-foreground">{t('protection.status.onHint')}</p>
      </div>
      {off.isError && (
        <p role="alert" className="text-destructive">
          {t('protection.off.blocked')}
        </p>
      )}
      {ruled ? (
        <p className="text-muted-foreground">{t('protection.off.first')}</p>
      ) : (
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button variant="outline" size="sm" disabled={off.isPending}>
              {t('protection.off.action')}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{t('protection.off.title')}</AlertDialogTitle>
              <AlertDialogDescription>{t('protection.off.hint')}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t('rowPolicy.cancel')}</AlertDialogCancel>
              <AlertDialogAction onClick={() => off.mutate()}>
                {t('protection.off.action')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
    </div>
  );
}
