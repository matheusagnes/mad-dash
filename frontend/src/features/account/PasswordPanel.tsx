import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NewPasswordFields, noPassword } from '@/features/auth/NewPasswordFields';
import { authProblem, passwordProblem, usePasswordMin } from '@/features/auth/password';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useAccount, useChangePassword } from './api';
import { LoadFailed } from './LoadFailed';

export function PasswordPanel() {
  const { t } = useTranslation('account');
  const account = useAccount();
  const change = useChangePassword();
  const min = usePasswordMin();
  const id = useId();
  const [current, setCurrent] = useState('');
  const [value, setValue] = useState(noPassword);

  const wrong = passwordProblem(change.error, t, 'currentPassword');
  const problem = passwordProblem(change.error, t);
  const ready =
    current !== '' && [...value.password].length >= min && value.password === value.confirmation;

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h3 className="text-base font-semibold">{t('password.title')}</h3>
        {account.data?.canChangePassword && (
          <p className="text-sm text-muted-foreground">{t('password.hint')}</p>
        )}
      </header>
      {account.isPending && <Skeleton className="h-24 w-full max-w-sm" />}
      {account.isError && <LoadFailed retry={() => void account.refetch()} />}
      {account.data && !account.data.canChangePassword && (
        <p className="max-w-prose text-sm text-muted-foreground">
          {t(account.data.hasPassword ? 'password.elsewhere' : 'password.none')}
        </p>
      )}
      {account.data?.canChangePassword && (
        <form
          className="flex max-w-sm flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (!ready || change.isPending) return;
            change.mutate(
              { currentPassword: current, password: value.password },
              {
                onSuccess: () => {
                  setCurrent('');
                  setValue(noPassword);
                  toast.success(t('password.changed'));
                },
              },
            );
          }}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor={id}>{t('password.current')}</Label>
            <Input
              id={id}
              type="password"
              autoComplete="current-password"
              aria-invalid={wrong !== null}
              aria-describedby={wrong === null ? undefined : `${id}-wrong`}
              value={current}
              onChange={(event) => setCurrent(event.target.value)}
            />
            {wrong !== null && (
              <p id={`${id}-wrong`} role="alert" className="text-sm font-medium text-destructive">
                {wrong}
              </p>
            )}
          </div>
          <NewPasswordFields value={value} onChange={setValue} problem={problem} />
          {change.isError && wrong === null && problem === null && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {authProblem(change.error, t)}
            </p>
          )}
          <Button type="submit" className="self-start" disabled={!ready || change.isPending}>
            {t('password.submit')}
          </Button>
        </form>
      )}
    </section>
  );
}
