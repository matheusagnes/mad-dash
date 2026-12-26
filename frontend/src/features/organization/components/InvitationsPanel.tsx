/**
 * Pending invitations: who has been invited, to what, and until when — with
 * the two actions that matter afterwards (resend the same link, or revoke it).
 *
 * Only PENDING rows exist here: an accepted invitation has become a member
 * and shows up one panel above, and an expired one is dead weight the API
 * already filters out.
 */
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useInvitations, useResendInvitation, useRevokeInvitation } from '../queries';
import type { Invitation } from '../types';
import { InviteDialog } from './InviteDialog';

function formatDate(value: string | null, locale: string): string {
  if (value === null) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleDateString(locale);
}

export function InvitationsPanel() {
  const { t, i18n } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const { data, isPending } = useInvitations();
  const resendMutation = useResendInvitation();
  const revokeMutation = useRevokeInvitation();

  const onError = (failure: unknown) =>
    toast.error(
      tErrors(failure instanceof ApiError ? failure.code : 'http.unexpected', {
        defaultValue: tErrors('http.unexpected'),
      }),
    );

  const resend = (invitation: Invitation) =>
    resendMutation.mutate(invitation.ulid, {
      onSuccess: () => toast.success(t('settings.invitations.resent', { email: invitation.email })),
      onError,
    });

  const revoke = (invitation: Invitation) =>
    revokeMutation.mutate(invitation.ulid, {
      onSuccess: () =>
        toast.success(t('settings.invitations.revoked', { email: invitation.email })),
      onError,
    });

  return (
    <section className="flex flex-col gap-4">
      <header className="flex items-center justify-between gap-4">
        <div>
          <h2 className="text-base font-semibold text-foreground">
            {t('settings.invitations.title')}
          </h2>
          <p className="text-sm text-muted-foreground">{t('settings.invitations.subtitle')}</p>
        </div>
        <InviteDialog />
      </header>

      {isPending ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : (data?.length ?? 0) === 0 ? (
        <EmptyState title={t('settings.invitations.empty')} />
      ) : (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {data?.map((invitation) => (
            <li
              key={invitation.ulid}
              className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
            >
              <div className="min-w-0">
                <p className="truncate text-sm font-medium text-foreground">{invitation.email}</p>
                <p className="text-xs text-muted-foreground">
                  {invitation.customer
                    ? t('customers:of', { name: invitation.customer.name })
                    : t(`settings.members.roles.${invitation.role}`)}{' '}
                  ·{' '}
                  {t('settings.invitations.expiresOn', {
                    date: formatDate(invitation.expiresAt, i18n.language),
                  })}
                </p>
              </div>
              <div className="flex shrink-0 gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={resendMutation.isPending}
                  onClick={() => resend(invitation)}
                >
                  {t('settings.invitations.resend')}
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  className="text-destructive hover:text-destructive"
                  disabled={revokeMutation.isPending}
                  onClick={() => revoke(invitation)}
                >
                  {t('settings.invitations.revoke')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
