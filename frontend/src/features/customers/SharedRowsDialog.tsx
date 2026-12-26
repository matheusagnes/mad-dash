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
import type { SharedRows } from './api';

interface Props {
  /** Null closes it. */
  opens: SharedRows[] | null;
  onConfirm: () => void;
  onClose: () => void;
}

/** Shows what a change opens to the people of customers, before somebody makes it anyway. */
export function SharedRowsDialog({ opens, onConfirm, onClose }: Props) {
  const { t } = useTranslation('customers');
  return (
    <AlertDialog
      open={opens !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('shared.title')}</AlertDialogTitle>
          <AlertDialogDescription>{t('shared.hint')}</AlertDialogDescription>
        </AlertDialogHeader>
        <ul className="max-h-60 divide-y divide-border overflow-y-auto rounded-md border border-border">
          {opens?.map(({ dataSource, customer, tables }) => (
            <li key={`${dataSource.ulid}${customer.ulid}`} className="break-words p-3 text-sm">
              <span className="font-medium">{customer.name}</span>
              <span className="block text-muted-foreground">
                {tables
                  ? t('shared.tables', { source: dataSource.name, tables: tables.join(', ') })
                  : t('shared.all', { source: dataSource.name })}
              </span>
            </li>
          ))}
        </ul>
        <AlertDialogFooter>
          <AlertDialogCancel>{t('shared.back')}</AlertDialogCancel>
          <AlertDialogAction
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            onClick={onConfirm}
          >
            {t('shared.confirm')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
