/** The account that whoever is signed in asks with. The one of the organization is in Settings. */
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { AccountForm } from './AccountForm';

export function AiSettings({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('assistant');
  const { isAdmin } = useCurrentRole();

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t('settings.title')}</DialogTitle>
          <DialogDescription>{t('settings.description')}</DialogDescription>
        </DialogHeader>
        <AccountForm owner="person" enabled={open} />
        {isAdmin && (
          <p className="border-t border-border pt-3 text-sm text-muted-foreground">
            {t('settings.organization')}{' '}
            <Link
              to="/settings/assistant"
              className="font-medium text-primary underline-offset-4 hover:underline"
              onClick={() => onOpenChange(false)}
            >
              {t('settings.organizationLink')}
            </Link>
          </p>
        )}
      </DialogContent>
    </Dialog>
  );
}
