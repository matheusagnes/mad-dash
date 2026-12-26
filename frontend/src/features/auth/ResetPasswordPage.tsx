import { useMutation } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate } from 'react-router';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { authApi } from './api';
import { NewPasswordFields, noPassword } from './NewPasswordFields';
import { authProblem, passwordProblem, usePasswordMin } from './password';
import { useSessionStore } from './session-store';

/**
 * Where the link of the email leads. Its secret comes after `#`, which no server sees, and
 * leaves the address bar as soon as it is read.
 */
export function ResetPasswordPage() {
  const { t } = useTranslation('auth');
  const navigate = useNavigate();
  const clearSession = useSessionStore((state) => state.clearSession);
  const min = usePasswordMin();
  const expired = (useLocation().state as { expired?: boolean } | null)?.expired === true;
  const [secret] = useState(() =>
    new URLSearchParams(window.location.hash.replace(/^#/, '')).get('token'),
  );
  const [value, setValue] = useState(noPassword);

  useEffect(() => {
    window.history.replaceState(window.history.state, '', window.location.pathname);
  }, []);

  const save = useMutation({
    mutationFn: () => authApi.resetPassword(secret ?? '', value.password),
    onSuccess: () => {
      // Whoever was signed in here was signed out by the change too.
      clearSession();
      void navigate('/login', { replace: true, state: { notice: 'reset.done' } });
    },
  });

  const used = save.error instanceof ApiError && save.error.code === 'auth.reset_invalid';
  if (secret === null || used) {
    return (
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle as="h1">{t('reset.invalidTitle')}</CardTitle>
          <CardDescription role="alert">{t('reset.invalidHint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <Button asChild className="w-full">
            <Link to="/forgot-password">{t('reset.again')}</Link>
          </Button>
        </CardContent>
      </Card>
    );
  }

  const problem = passwordProblem(save.error, t);
  const ready = [...value.password].length >= min && value.password === value.confirmation;

  return (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{t('reset.title')}</CardTitle>
        <CardDescription>
          {expired && `${t('reset.expired')} `}
          {t('reset.subtitle')}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (ready && !save.isPending) save.mutate();
          }}
        >
          <NewPasswordFields value={value} onChange={setValue} problem={problem} autoFocus />
          {save.isError && problem === null && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {authProblem(save.error, t)}
            </p>
          )}
          <Button type="submit" disabled={!ready || save.isPending}>
            {t(save.isPending ? 'reset.submitting' : 'reset.submit')}
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}
