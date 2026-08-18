/**
 * "Invite by email" — address + role, nothing else.
 *
 * The form body is a child component so Radix unmounts it with the dialog:
 * every open therefore starts empty without a reset effect, and a cancelled
 * attempt never leaks its address into the next one.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/shared/ui/select';
import { toast } from '@/shared/ui/sonner';
import { useCreateInvitation } from '../queries';
import { ASSIGNABLE_ROLES, type AssignableRole } from '../types';

function InviteForm({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const createMutation = useCreateInvitation();

  const [email, setEmail] = useState('');
  const [role, setRole] = useState<AssignableRole>('viewer');
  const [error, setError] = useState<string | null>(null);

  const trimmed = email.trim();
  const pending = createMutation.isPending;

  const submit = () => {
    if (trimmed === '' || pending) return;
    setError(null);

    createMutation.mutate(
      { email: trimmed, role },
      {
        onSuccess: () => {
          toast.success(t('settings.invitations.sent', { email: trimmed }));
          onDone();
        },
        onError: (failure) => {
          // The backend reports the two interesting refusals as rule keys on
          // the `email` field, which say far more than "check the fields".
          const detail =
            failure instanceof ApiError
              ? (failure.details?.email as string[] | undefined)?.[0]
              : undefined;

          setError(
            detail === 'already_member' || detail === 'already_invited'
              ? t(`settings.invitations.errors.${detail}`)
              : tErrors(failure instanceof ApiError ? failure.code : 'http.unexpected', {
                  defaultValue: tErrors('http.unexpected'),
                }),
          );
        },
      },
    );
  };

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor="invite-email">{t('settings.invitations.email')}</Label>
        <Input
          id="invite-email"
          type="email"
          autoComplete="off"
          autoFocus
          required
          value={email}
          onChange={(event) => setEmail(event.target.value)}
        />
      </div>

      <div className="flex flex-col gap-2">
        <Label htmlFor="invite-role">{t('settings.members.role')}</Label>
        <Select value={role} onValueChange={(next) => setRole(next as AssignableRole)}>
          <SelectTrigger id="invite-role">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {ASSIGNABLE_ROLES.map((option) => (
              <SelectItem key={option} value={option}>
                {t(`settings.members.roles.${option}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {error !== null && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {error}
        </p>
      )}

      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={trimmed === '' || pending}>
          {pending ? t('settings.invitations.sending') : t('settings.invitations.send')}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function InviteDialog() {
  const { t } = useTranslation('common');
  const [open, setOpen] = useState(false);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm">{t('settings.invitations.invite')}</Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('settings.invitations.invite')}</DialogTitle>
          <DialogDescription>{t('settings.invitations.inviteHint')}</DialogDescription>
        </DialogHeader>
        <InviteForm onDone={() => setOpen(false)} />
      </DialogContent>
    </Dialog>
  );
}
