import { useId, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { passkeyProblem } from '@/features/auth/passkey';
import { brokenRule, passwordProblem } from '@/features/auth/password';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import type { Proof } from './api';
import { CodeField } from './CodeField';

/** What a person says again before changing how the account opens. */
export function ProofForm({
  hasPassword,
  hasFactor = true,
  children,
  hint,
  action,
  pending,
  error,
  onSubmit,
  onCancel,
}: {
  hasPassword: boolean;
  hasFactor?: boolean;
  /** Goes before the password. */
  children?: ReactNode;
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
  const ready = (password !== '' || !hasPassword) && (code !== '' || !hasFactor) && !pending;

  return (
    <form
      className="flex max-w-sm flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (ready) {
          onSubmit({
            ...(hasPassword && { currentPassword: password }),
            ...(hasFactor && { code }),
          });
        }
      }}
    >
      <p className="text-sm">{hint}</p>
      {children}
      {hasPassword && (
        <div className="flex flex-col gap-2">
          <Label htmlFor={id}>{t('password.current')}</Label>
          <Input
            id={id}
            autoFocus={children === undefined}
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
      {hasFactor && (
        <CodeField
          autoFocus={!hasPassword && children === undefined}
          value={code}
          onChange={setCode}
          error={error}
        />
      )}
      {!hasPassword && <p className="text-sm text-muted-foreground">{t('factor.justSignedIn')}</p>}
      {error !== null && wrong === null && brokenRule(error, 'code') === null && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {passkeyProblem(error, t)}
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
