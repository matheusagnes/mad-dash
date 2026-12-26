import { useTranslation } from 'react-i18next';
import { MemberFactor } from '@/features/second-factor/MemberFactor';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { SessionList } from './SessionList';

export function MemberSessionsDialog({
  member,
  onClose,
}: {
  member: { ulid: string; name: string } | null;
  onClose: () => void;
}) {
  const { t } = useTranslation('account');
  return (
    <Dialog open={member !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('sessions.manageNamed', { name: member?.name ?? '' })}</DialogTitle>
          <DialogDescription className="pr-8">{t('sessions.memberHint')}</DialogDescription>
        </DialogHeader>
        {member !== null && (
          <>
            <SessionList of={member.ulid} />
            <MemberFactor ulid={member.ulid} />
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
