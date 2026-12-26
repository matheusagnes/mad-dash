import { zodResolver } from '@hookform/resolvers/zod';
import { Fingerprint } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate } from 'react-router';
import { z } from 'zod';
import { ApiError, apiUrl } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/shared/ui/form';
import { Input } from '@/shared/ui/input';
import { authApi, type AuthSession } from './api';
import { useCaptcha } from './Captcha';
import { keepDestination } from './destination';
import { LoginCodeForm } from './LoginCodeForm';
import { enterWithPasskey, passkeyProblem, passkeysWork } from './passkey';
import { authProblem, useAuthOptions } from './password';
import { useRenewal } from './renewal';
import { referralQuery } from './referral';
import { useSessionStore } from './session-store';

const names = { google: 'Google', microsoft: 'Microsoft', github: 'GitHub' };

export function LoginPage() {
  const { t } = useTranslation('auth');
  const navigate = useNavigate();
  const location = useLocation();
  const setSession = useSessionStore((state) => state.setSession);
  const ended = useSessionStore((state) => state.ended);
  const notice = (location.state as { notice?: string } | null)?.notice;
  const from = (location.state as { from?: string } | null)?.from;
  useEffect(() => keepDestination(from), [from]);
  const [formError, setFormError] = useState<string | null>(null);
  const [challenge, setChallenge] = useState<string | null>(null);

  // Instance-level OIDC config. Unauthenticated and effectively static, so it
  // is fetched once and never refetched; a failure simply hides the button
  // (an install without SSO is the common case, not an error worth showing).
  const { data: sso } = useAuthOptions();
  const social = sso?.social ?? [];
  const passkeys = sso?.passkeys === true && passkeysWork();
  const [asking, setAsking] = useState(false);

  const captcha = useCaptcha();
  const renew = useRenewal();

  const schema = z.object({
    email: z.email(t('validation.emailInvalid')),
    password: z.string().min(1, t('validation.passwordRequired')),
  });

  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: { email: '', password: '' },
  });

  const enter = (session: AuthSession | { renewal: string }) => {
    if ('renewal' in session) {
      renew(session.renewal);
      return;
    }
    setSession(session.user, session.token);
    navigate(from ?? '/dashboards', { replace: true });
  };

  const onSubmit = form.handleSubmit(async (values) => {
    setFormError(null);
    try {
      const answer = await authApi.login({ ...values, ...captcha.answer });
      if ('challenge' in answer) {
        form.resetField('password');
        captcha.again();
        setChallenge(answer.challenge);
      } else enter(answer);
    } catch (error) {
      captcha.again();
      const wrong = error instanceof ApiError && error.code === 'auth.unauthenticated';
      setFormError(wrong ? t('errors:auth.invalid_credentials') : authProblem(error, t));
    }
  });

  const onPasskey = async () => {
    setFormError(null);
    setAsking(true);
    try {
      enter(await enterWithPasskey());
    } catch (error) {
      setFormError(passkeyProblem(error, t));
    } finally {
      setAsking(false);
    }
  };

  if (challenge !== null) {
    return (
      <LoginCodeForm
        challenge={challenge}
        onSession={enter}
        onBack={() => setChallenge(null)}
        onExpired={() => {
          setChallenge(null);
          setFormError(t('account:factor.expired'));
        }}
      />
    );
  }

  return (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{t('login.title')}</CardTitle>
        <CardDescription>{t('login.subtitle')}</CardDescription>
      </CardHeader>
      <CardContent>
        {(notice !== undefined || ended) && (
          <p role="status" className="mb-4 rounded-md border bg-muted/40 p-3 text-sm">
            {notice !== undefined ? t(notice) : t('errors:auth.session_expired')}
          </p>
        )}
        <Form {...form}>
          <form
            onSubmit={(event) => void onSubmit(event)}
            className="flex flex-col gap-4"
            noValidate
          >
            <FormField
              control={form.control}
              name="email"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('login.email')}</FormLabel>
                  <FormControl>
                    <Input type="email" autoComplete="email" autoFocus {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="password"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('login.password')}</FormLabel>
                  <FormControl>
                    <Input type="password" autoComplete="current-password" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            {captcha.field}
            {formError && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {formError}
              </p>
            )}

            <Button type="submit" disabled={form.formState.isSubmitting || captcha.waiting}>
              {form.formState.isSubmitting ? t('login.submitting') : t('login.submit')}
            </Button>
            <Link
              to="/forgot-password"
              className="self-center text-sm font-medium text-primary hover:underline"
            >
              {t('login.forgot')}
            </Link>
          </form>
        </Form>

        {(passkeys ||
          sso?.enabled === true ||
          (sso?.saml?.length ?? 0) > 0 ||
          social.length > 0) && (
          <>
            <div className="my-5 flex items-center gap-3">
              <span className="h-px flex-1 bg-border" />
              <span className="text-xs uppercase tracking-wide text-muted-foreground">
                {t('login.or')}
              </span>
              <span className="h-px flex-1 bg-border" />
            </div>

            <div className="flex flex-col gap-2">
              {passkeys && (
                <Button
                  type="button"
                  variant="outline"
                  className="w-full"
                  disabled={asking}
                  onClick={() => void onPasskey()}
                >
                  <Fingerprint className="h-4 w-4" aria-hidden="true" />
                  {t(asking ? 'login.passkeyWaiting' : 'login.passkey')}
                </Button>
              )}

              {/* A real navigation, not fetch: the identity provider takes the
                  tab over and hands it back to /sso/callback. */}
              {sso?.enabled === true && (
                <Button
                  type="button"
                  variant="outline"
                  className="w-full"
                  onClick={() => {
                    window.location.href = apiUrl('/api/v1/auth/oidc/redirect');
                  }}
                >
                  {t('login.ssoSubmit', { label: sso.label })}
                </Button>
              )}

              {social.map((provider) => (
                <Button
                  key={provider}
                  type="button"
                  variant="outline"
                  className="w-full"
                  onClick={() => {
                    window.location.href = apiUrl(
                      `/api/v1/auth/social/${provider}/redirect${referralQuery()}`,
                    );
                  }}
                >
                  {t('login.ssoSubmit', { label: names[provider] })}
                </Button>
              ))}

              {/* One button per organization with SAML: the federation is
                  per-workspace, and nothing about an anonymous visitor tells
                  us which one is theirs. */}
              {(sso?.saml ?? []).map((option) => (
                <Button
                  key={option.loginUrl}
                  type="button"
                  variant="outline"
                  className="w-full"
                  onClick={() => {
                    window.location.href = option.loginUrl;
                  }}
                >
                  {t('login.samlSubmit', { name: option.name })}
                </Button>
              ))}
            </div>
          </>
        )}

        {sso?.registrationEnabled !== false && (
          <p className="mt-4 text-center text-sm text-muted-foreground">
            {t('login.noAccount')}{' '}
            <Link to="/register" className="font-medium text-primary hover:underline">
              {t('login.registerLink')}
            </Link>
          </p>
        )}
      </CardContent>
    </Card>
  );
}
