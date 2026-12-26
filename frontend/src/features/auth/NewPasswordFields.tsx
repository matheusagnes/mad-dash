import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { usePasswordMin } from './password';

export interface NewPassword {
  password: string;
  confirmation: string;
}

export const noPassword: NewPassword = { password: '', confirmation: '' };

/** A new password, typed twice. The rule is told before it is broken. */
export function NewPasswordFields({
  value,
  onChange,
  problem,
  autoFocus,
}: {
  value: NewPassword;
  onChange: (value: NewPassword) => void;
  /** What the server said about it. */
  problem: string | null;
  autoFocus?: boolean;
}) {
  const { t } = useTranslation('auth');
  const min = usePasswordMin();
  const id = useId();
  const mismatch = value.confirmation !== '' && value.password !== value.confirmation;

  return (
    <>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-password`}>{t('reset.password')}</Label>
        <Input
          id={`${id}-password`}
          type="password"
          autoComplete="new-password"
          autoFocus={autoFocus}
          aria-describedby={`${id}-rule`}
          aria-invalid={problem !== null}
          value={value.password}
          onChange={(event) => onChange({ ...value, password: event.target.value })}
        />
        <p
          id={`${id}-rule`}
          role={problem === null ? undefined : 'alert'}
          className={
            problem === null
              ? 'text-xs text-muted-foreground'
              : 'text-sm font-medium text-destructive'
          }
        >
          {problem ?? t('onboarding:register.passwordHint', { min })}
        </p>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-confirmation`}>{t('reset.confirmation')}</Label>
        <Input
          id={`${id}-confirmation`}
          type="password"
          autoComplete="new-password"
          aria-describedby={mismatch ? `${id}-mismatch` : undefined}
          aria-invalid={mismatch}
          value={value.confirmation}
          onChange={(event) => onChange({ ...value, confirmation: event.target.value })}
        />
        {mismatch && (
          <p id={`${id}-mismatch`} className="text-sm font-medium text-destructive">
            {t('validation.passwordMismatch')}
          </p>
        )}
      </div>
    </>
  );
}
