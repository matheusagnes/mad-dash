/**
 * /convite/:token — the page an invitation email links to.
 *
 * PUBLIC: it renders outside RequireAuth because the whole point is that the
 * invitee may not have an account yet. Which of the three states it shows is
 * decided by the server preflight plus the local session:
 *
 *   • signed in AS the invited address  → one-click "join";
 *   • signed in as SOMEBODY ELSE        → refuse locally, with the address it
 *     was issued to (the API would answer 422 invitation.email_mismatch, but
 *     saying so before a pointless round trip is kinder);
 *   • signed out                        → create-account form, or a "sign in
 *     to accept" prompt when the address already has an account.
 *
 * Expired / revoked / already-accepted all collapse into one dead end, which
 * is exactly what the API reports — the token must not be probeable.
 */
import { useMutation, useQuery } from '@tanstack/react-query';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { invitationLinkApi } from '../api';

const PASSWORD_MIN = 8;

export function AcceptInvitationPage() {
  const { token = '' } = useParams();
  const { t } = useTranslation('auth');
  const { t: tErrors } = useTranslation('errors');
  const navigate = useNavigate();

  const sessionUser = useSessionStore((state) => state.user);
  const setSession = useSessionStore((state) => state.setSession);

  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [formError, setFormError] = useState<string | null>(null);

  const preview = useQuery({
    queryKey: ['invitation', token],
    queryFn: () => invitationLinkApi.show(token),
    retry: false,
    enabled: token !== '',
  });

  const joinMutation = useMutation({
    mutationFn: () => invitationLinkApi.acceptAsCurrentUser(token),
    onSuccess: () => navigate('/dashboards', { replace: true }),
    onError: (failure) => setFormError(errorKey(failure)),
  });

  const createMutation = useMutation({
    mutationFn: () => invitationLinkApi.acceptAsNewUser(token, { name: name.trim(), password }),
    onSuccess: (session) => {
      setSession(session.user, session.token);
      navigate('/dashboards', { replace: true });
    },
    onError: (failure) => setFormError(errorKey(failure)),
  });

  function errorKey(failure: unknown): string {
    return failure instanceof ApiError ? failure.code : 'http.unexpected';
  }

  const shell = (title: string, description: string, body: ReactNode) => (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">{body}</CardContent>
    </Card>
  );

  if (preview.isPending) {
    return shell(
      t('invite.loading'),
      t('invite.loadingHint'),
      <div
        className="mx-auto h-8 w-8 animate-spin rounded-full border-[3px] border-primary/20 border-t-primary"
        role="status"
        aria-label={t('invite.loading')}
      />,
    );
  }

  // Unknown, revoked, expired or already accepted — indistinguishable by design.
  if (preview.isError || preview.data.expired) {
    return shell(
      t('invite.invalidTitle'),
      t('invite.invalidHint'),
      <Button asChild variant="outline">
        <Link to="/login">{t('invite.backToLogin')}</Link>
      </Button>,
    );
  }

  const invitation = preview.data;
  const organization = invitation.organizationName;

  if (invitation.alreadyMember) {
    return shell(
      t('invite.alreadyMemberTitle', { organization }),
      t('invite.alreadyMemberHint'),
      <Button asChild>
        <Link to="/login">{t('invite.backToLogin')}</Link>
      </Button>,
    );
  }

  // ---- signed in ----------------------------------------------------------

  if (sessionUser !== null) {
    const matches = sessionUser.email.toLowerCase() === invitation.email.toLowerCase();

    if (!matches) {
      return shell(
        t('invite.title', { organization }),
        t('invite.mismatchHint', { invited: invitation.email, current: sessionUser.email }),
        <Button asChild variant="outline">
          <Link to="/login">{t('invite.switchAccount')}</Link>
        </Button>,
      );
    }

    return shell(
      t('invite.title', { organization }),
      t('invite.joinHint', { organization, role: t(`invite.roles.${invitation.role}`) }),
      <>
        {formError !== null && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {tErrors(formError, { defaultValue: tErrors('http.unexpected') })}
          </p>
        )}
        <Button disabled={joinMutation.isPending} onClick={() => joinMutation.mutate()}>
          {joinMutation.isPending ? t('invite.joining') : t('invite.join')}
        </Button>
      </>,
    );
  }

  // ---- signed out ---------------------------------------------------------

  if (invitation.hasAccount) {
    return shell(
      t('invite.title', { organization }),
      t('invite.signInHint', { email: invitation.email }),
      <Button asChild>
        <Link to="/login">{t('invite.signIn')}</Link>
      </Button>,
    );
  }

  const canSubmit = name.trim() !== '' && password.length >= PASSWORD_MIN;

  return shell(
    t('invite.title', { organization }),
    t('invite.createHint', { email: invitation.email, role: t(`invite.roles.${invitation.role}`) }),
    <form
      className="flex flex-col gap-4"
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        setFormError(null);
        if (canSubmit && !createMutation.isPending) createMutation.mutate();
      }}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor="invite-accept-email">{t('invite.email')}</Label>
        {/* Fixed: the token only vouches for THIS mailbox, and the server
            ignores any address in the body anyway. */}
        <Input id="invite-accept-email" value={invitation.email} readOnly disabled />
      </div>

      <div className="flex flex-col gap-2">
        <Label htmlFor="invite-accept-name">{t('invite.name')}</Label>
        <Input
          id="invite-accept-name"
          autoComplete="name"
          autoFocus
          value={name}
          onChange={(event) => setName(event.target.value)}
        />
      </div>

      <div className="flex flex-col gap-2">
        <Label htmlFor="invite-accept-password">{t('invite.password')}</Label>
        <Input
          id="invite-accept-password"
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
        />
        <p className="text-xs text-muted-foreground">{t('validation.passwordMin')}</p>
      </div>

      {formError !== null && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {tErrors(formError, { defaultValue: tErrors('http.unexpected') })}
        </p>
      )}

      <Button type="submit" disabled={!canSubmit || createMutation.isPending}>
        {createMutation.isPending ? t('invite.creating') : t('invite.create')}
      </Button>
    </form>,
  );
}
