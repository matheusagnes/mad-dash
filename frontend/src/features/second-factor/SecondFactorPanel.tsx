import { useQueryClient } from '@tanstack/react-query';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { accountKeys, useAccount } from '@/features/account/api';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { authProblem, brokenRule, passwordProblem } from '@/features/auth/password';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useRemoveFactor, useRenewCodes, type Proof } from './api';
import { CodeField } from './CodeField';
import { RecoveryCodes } from './RecoveryCodes';
import { SecondFactorSetup } from './SecondFactorSetup';

/** Settings › My account: the second step of signing in with the password. */
export function SecondFactorPanel() {
  const { t, i18n } = useTranslation('account');
  const client = useQueryClient();
  const account = useAccount();
  const renew = useRenewCodes();
  const remove = useRemoveFactor();
  const [doing, setDoing] = useState<'turning-on' | 'renewing' | 'removing' | null>(null);

  const finish = () => {
    setDoing(null);
    renew.reset();
    remove.reset();
    void client.invalidateQueries({ queryKey: accountKeys.account });
    void client.invalidateQueries({ queryKey: ['account', 'sign-ins'] });
    void client.invalidateQueries({ queryKey: ['account', 'sessions'] });
  };
  const factor = account.data?.secondFactor;
  const byProvider = factor !== undefined && !factor.mine;

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h3 className="flex flex-wrap items-center gap-2 text-base font-semibold">
          {t('factor.title')}
          {factor?.on && <Badge>{t('factor.on')}</Badge>}
        </h3>
        <p className="max-w-prose text-sm text-muted-foreground">{t('factor.hint')}</p>
      </header>
      {account.isPending && <Skeleton className="h-16 w-full max-w-sm" />}
      {account.isError && <LoadFailed retry={() => void account.refetch()} />}
      {byProvider && (
        <p className="max-w-prose text-sm text-muted-foreground">{t('factor.provider')}</p>
      )}
      {factor?.mine && (
        <>
          {doing === null && !factor.on && (
            <Button className="self-start" onClick={() => setDoing('turning-on')}>
              {t('factor.start')}
            </Button>
          )}
          {doing === 'turning-on' && (
            <SecondFactorSetup
              onDone={() => {
                toast.success(t('factor.turnedOn'));
                finish();
              }}
              onCancel={() => setDoing(null)}
            />
          )}
          {doing === null && factor.on && (
            <>
              <p className="text-sm text-muted-foreground">
                {factor.since !== null &&
                  `${t('factor.since', { at: when(factor.since, i18n.language) })} · `}
                <span
                  className={factor.recoveryCodesLeft < 3 ? 'font-medium text-destructive' : ''}
                >
                  {t('factor.left', { count: factor.recoveryCodesLeft })}
                </span>
              </p>
              <div className="flex flex-wrap gap-2">
                <Button variant="outline" onClick={() => setDoing('renewing')}>
                  {t('factor.renew')}
                </Button>
                <Button variant="outline" onClick={() => setDoing('removing')}>
                  {t('factor.turnOff')}
                </Button>
              </div>
            </>
          )}
          {doing === 'renewing' &&
            (renew.data ? (
              <RecoveryCodes codes={renew.data.recoveryCodes} onDone={finish} />
            ) : (
              <ProofForm
                hasPassword={account.data?.hasPassword ?? true}
                hint={t('factor.renewHint')}
                action={t('factor.renew')}
                pending={renew.isPending}
                error={renew.error}
                onSubmit={(proof) => renew.mutate(proof)}
                onCancel={() => {
                  renew.reset();
                  setDoing(null);
                }}
              />
            ))}
          {doing === 'removing' && (
            <ProofForm
              hasPassword={account.data?.hasPassword ?? true}
              hint={t('factor.turnOffHint')}
              action={t('factor.turnOff')}
              pending={remove.isPending}
              error={remove.error}
              onSubmit={(proof) =>
                remove.mutate(proof, {
                  onSuccess: () => {
                    toast.success(t('factor.turnedOff'));
                    finish();
                    void client.invalidateQueries({ queryKey: ['organizations', 'membership'] });
                  },
                })
              }
              onCancel={() => {
                remove.reset();
                setDoing(null);
              }}
            />
          )}
        </>
      )}
    </section>
  );
}

function ProofForm({
  hasPassword,
  hint,
  action,
  pending,
  error,
  onSubmit,
  onCancel,
}: {
  hasPassword: boolean;
  hint: string;
  action: string;
  pending: boolean;
  error: unknown;
  onSubmit: (proof: Proof) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation('account');
  const id = useId();
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const wrong = passwordProblem(error, t, 'currentPassword');
  const ready = (password !== '' || !hasPassword) && code !== '' && !pending;

  return (
    <form
      className="flex max-w-sm flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (ready) onSubmit(hasPassword ? { currentPassword: password, code } : { code });
      }}
    >
      <p className="text-sm">{hint}</p>
      {hasPassword && (
        <div className="flex flex-col gap-2">
          <Label htmlFor={id}>{t('password.current')}</Label>
          <Input
            id={id}
            autoFocus
            type="password"
            autoComplete="current-password"
            aria-invalid={wrong !== null}
            aria-describedby={wrong === null ? undefined : `${id}-wrong`}
            value={password}
            onChange={(event) => setPassword(event.target.value)}
          />
          {wrong !== null && (
            <p id={`${id}-wrong`} role="alert" className="text-sm font-medium text-destructive">
              {wrong}
            </p>
          )}
        </div>
      )}
      <CodeField autoFocus={!hasPassword} value={code} onChange={setCode} error={error} />
      {error !== null && wrong === null && brokenRule(error, 'code') === null && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {authProblem(error, t)}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={!ready}>
          {action}
        </Button>
        <Button type="button" variant="outline" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
      </div>
    </form>
  );
}
