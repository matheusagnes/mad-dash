import { useMutation } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CodeField } from '@/features/second-factor/CodeField';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { authApi, type AuthSession } from './api';
import { authProblem, brokenRule } from './password';

/** The step after the password, for whoever turned on a second factor. */
export function LoginCodeForm({
  challenge,
  onSession,
  onExpired,
  onBack,
}: {
  challenge: string;
  onSession: (session: AuthSession | { renewal: string }) => void;
  onExpired: () => void;
  onBack: () => void;
}) {
  const { t } = useTranslation('account');
  const [code, setCode] = useState('');
  const answer = useMutation({
    mutationFn: () => authApi.loginCode(challenge, code),
    onSuccess: onSession,
    onError: (error) => {
      if (error instanceof ApiError && error.status === 401) onExpired();
    },
  });

  return (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{t('factor.loginTitle')}</CardTitle>
        <CardDescription>{t('factor.loginHint')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (code !== '' && !answer.isPending) answer.mutate();
          }}
        >
          <CodeField autoFocus value={code} onChange={setCode} error={answer.error} />
          {answer.isError && brokenRule(answer.error, 'code') === null && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {authProblem(answer.error, t)}
            </p>
          )}
          <Button type="submit" disabled={code === '' || answer.isPending}>
            {t('auth:login.submit')}
          </Button>
          <Button type="button" variant="ghost" onClick={onBack}>
            {t('factor.back')}
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}
