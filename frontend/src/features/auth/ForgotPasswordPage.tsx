import { useMutation } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { authApi } from './api';
import { useCaptcha } from './Captcha';
import { authProblem, useAuthOptions } from './password';

/**
 * The answer never says whether the address has an account, so neither does this page. An
 * installation without email says so instead of promising a link that cannot come.
 */
export function ForgotPasswordPage() {
  const { t } = useTranslation('auth');
  const options = useAuthOptions();
  const [email, setEmail] = useState('');
  const captcha = useCaptcha();
  const send = useMutation({
    mutationFn: () => authApi.forgotPassword({ email: email.trim(), ...captcha.answer }),
    onError: captcha.again,
  });

  if (options.isPending) return <Skeleton className="h-56 w-full max-w-sm" />;

  const unavailable = options.data?.passwordReset === false;
  const hint = unavailable
    ? t('forgot.unavailableHint')
    : send.isSuccess
      ? t('forgot.sentHint', { email: email.trim() })
      : t('forgot.subtitle');

  return (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{t(send.isSuccess ? 'forgot.sentTitle' : 'forgot.title')}</CardTitle>
        <CardDescription role={send.isSuccess ? 'status' : undefined}>{hint}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {!unavailable && !send.isSuccess && (
          <form
            className="flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (!send.isPending) send.mutate();
            }}
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor="forgot-email">{t('login.email')}</Label>
              <Input
                id="forgot-email"
                type="email"
                autoComplete="email"
                autoFocus
                required
                value={email}
                onChange={(event) => setEmail(event.target.value)}
              />
            </div>
            {captcha.field}
            {send.isError && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {authProblem(send.error, t)}
              </p>
            )}
            <Button type="submit" disabled={send.isPending || captcha.waiting}>
              {t(send.isPending ? 'forgot.submitting' : 'forgot.submit')}
            </Button>
          </form>
        )}
        <Button asChild variant="outline">
          <Link to="/login">{t('forgot.back')}</Link>
        </Button>
      </CardContent>
    </Card>
  );
}
