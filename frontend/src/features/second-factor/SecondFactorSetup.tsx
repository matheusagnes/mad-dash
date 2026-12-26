import { useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { encode } from 'uqr';
import { useAccount } from '@/features/account/api';
import { authProblem, brokenRule, passwordProblem } from '@/features/auth/password';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useBeginFactor, useConfirmFactor } from './api';
import { CodeField } from './CodeField';
import { RecoveryCodes } from './RecoveryCodes';

/** Password, QR code, first code, recovery codes. `onDone` comes after they were read. */
export function SecondFactorSetup({
  onDone,
  onCancel,
}: {
  onDone: () => void;
  onCancel?: () => void;
}) {
  const { t } = useTranslation('account');
  const id = useId();
  const hasPassword = useAccount().data?.hasPassword ?? true;
  const begin = useBeginFactor();
  const confirm = useConfirmFactor();
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');

  if (confirm.data) return <RecoveryCodes codes={confirm.data.recoveryCodes} onDone={onDone} />;

  const cancel = onCancel && (
    <Button type="button" variant="outline" onClick={onCancel}>
      {t('common:cancel')}
    </Button>
  );

  if (!begin.data) {
    const wrong = passwordProblem(begin.error, t, 'currentPassword');
    const ready = (password !== '' || !hasPassword) && !begin.isPending;
    return (
      <form
        className="flex max-w-sm flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (ready) begin.mutate(hasPassword ? password : undefined);
        }}
      >
        <div className="flex flex-col gap-2">
          {hasPassword ? (
            <>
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
            </>
          ) : (
            <p className="text-sm">{t('factor.justSignedIn')}</p>
          )}
          {begin.isError && (
            <p id={`${id}-wrong`} role="alert" className="text-sm font-medium text-destructive">
              {wrong ?? authProblem(begin.error, t)}
            </p>
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={!ready}>
            {t('factor.continue')}
          </Button>
          {cancel}
        </div>
      </form>
    );
  }

  return (
    <form
      className="flex max-w-sm flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (code !== '' && !confirm.isPending) confirm.mutate(code);
      }}
    >
      <p className="text-sm">{t('factor.scan')}</p>
      <QrCode text={begin.data.uri} label={t('factor.qr')} />
      <details className="text-sm">
        <summary className="min-h-6 cursor-pointer font-medium">{t('factor.byHand')}</summary>
        <p className="mt-2 break-all rounded-md border bg-muted/40 p-3 font-mono text-xs">
          {begin.data.secret.match(/.{1,4}/g)?.join(' ')}
        </p>
      </details>
      <CodeField autoFocus recovery={false} value={code} onChange={setCode} error={confirm.error} />
      {confirm.isError && brokenRule(confirm.error, 'code') === null && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {authProblem(confirm.error, t)}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={code === '' || confirm.isPending}>
          {t('factor.turnOn')}
        </Button>
        {cancel}
      </div>
    </form>
  );
}

/** Dark on white in both themes: that is what the cameras expect. */
function QrCode({ text, label }: { text: string; label: string }) {
  const { size, path } = useMemo(() => {
    const code = encode(text, { border: 2 });
    let drawn = '';
    code.data.forEach((row, y) =>
      row.forEach((dark, x) => {
        if (dark) drawn += `M${x} ${y}h1v1h-1z`;
      }),
    );
    return { size: code.size, path: drawn };
  }, [text]);

  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${size} ${size}`}
      shapeRendering="crispEdges"
      className="w-52 rounded-lg border"
    >
      <rect width={size} height={size} fill="#fff" />
      <path d={path} fill="#000" />
    </svg>
  );
}
