import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { takeDestination } from './destination';
import { LoginCodeForm } from './LoginCodeForm';
import { useSessionStore } from './session-store';

interface Handoff {
  token: string | null;
  failure: string | null;
  /** For whoever has a second factor here. */
  challenge: string | null;
}

/**
 * Landing page for the OIDC hand-off.
 *
 * The backend finishes the handshake, mints a Sanctum token and bounces the
 * browser here with `#token=…` (or `#error=<code>`). The FRAGMENT is the
 * whole point: it never reaches a server, so the bearer token stays out of
 * access logs, proxy logs and `Referer` headers. This page reads it once,
 * hands it to the session store, and scrubs it from the address bar (and the
 * history entry, so Back cannot replay it) before anything else can copy it.
 *
 * The fragment is captured by a lazy `useState` initializer — during the
 * FIRST render, not in an effect. By the time effects run the URL has already
 * been scrubbed, so reading it there would make a StrictMode double-invoke
 * report a perfectly good sign-in as a failure. The initializer stays pure
 * (it only reads); the scrub itself is the effect's job.
 */
export function SsoCallbackPage() {
  const { t } = useTranslation('auth');
  const { t: tErrors } = useTranslation('errors');
  const navigate = useNavigate();
  const setSession = useSessionStore((state) => state.setSession);
  const adoptToken = useSessionStore((state) => state.adoptToken);

  const [handoff] = useState<Handoff>(() => {
    const fragment = new URLSearchParams(window.location.hash.replace(/^#/, ''));
    return {
      token: fragment.get('token'),
      failure: fragment.get('error'),
      challenge: fragment.get('challenge'),
    };
  });

  // Only set for a token that was accepted by the browser but refused by the
  // API; everything else is derived below.
  const [adoptionFailed, setAdoptionFailed] = useState(false);
  const started = useRef(false);

  useEffect(() => {
    window.history.replaceState(null, '', window.location.pathname);

    if (handoff.token === null || started.current) return;
    started.current = true;

    void adoptToken(handoff.token)
      .then(() => navigate(takeDestination(), { replace: true }))
      .catch(() => setAdoptionFailed(true));
  }, [handoff, adoptToken, navigate]);

  if (handoff.challenge !== null) {
    return (
      <LoginCodeForm
        challenge={handoff.challenge}
        onSession={(session) => {
          if (!('token' in session)) return;
          setSession(session.user, session.token);
          void navigate(takeDestination(), { replace: true });
        }}
        onExpired={() =>
          void navigate('/login', { replace: true, state: { notice: 'account:factor.expired' } })
        }
        onBack={() => void navigate('/login', { replace: true })}
      />
    );
  }

  const error = adoptionFailed
    ? 'auth.unauthenticated'
    : handoff.token === null
      ? (handoff.failure ?? 'sso.failed')
      : null;

  if (error === null) {
    return (
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle as="h1">{t('sso.completing')}</CardTitle>
          <CardDescription>{t('sso.completingHint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <div
            className="mx-auto h-8 w-8 animate-spin rounded-full border-[3px] border-primary/20 border-t-primary"
            role="status"
            aria-label={t('sso.completing')}
          />
        </CardContent>
      </Card>
    );
  }

  return (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{t('sso.failedTitle')}</CardTitle>
        <CardDescription>{t('sso.failedHint')}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <p role="alert" className="text-sm font-medium text-destructive">
          {tErrors(error, { defaultValue: tErrors('http.unexpected') })}
        </p>
        <Button asChild variant="outline">
          <Link to="/login">{t('sso.backToLogin')}</Link>
        </Button>
      </CardContent>
    </Card>
  );
}
