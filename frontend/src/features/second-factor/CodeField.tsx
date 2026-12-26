import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { brokenRule } from '@/features/auth/password';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';

/** A code of the app, or a recovery code when `recovery` lets the person choose it. */
export function CodeField({
  value,
  onChange,
  error,
  recovery = true,
  autoFocus = false,
}: {
  value: string;
  onChange: (value: string) => void;
  error: unknown;
  recovery?: boolean;
  autoFocus?: boolean;
}) {
  const { t } = useTranslation('account');
  const id = useId();
  const [spare, setSpare] = useState(false);
  // What was said about a code is not about the next one.
  const [seen, setSeen] = useState<unknown>(null);
  const wrong = error !== seen && brokenRule(error, 'code') !== null;
  const change = (next: string) => {
    setSeen(error);
    onChange(next);
  };

  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t(spare ? 'factor.recoveryCode' : 'factor.code')}</Label>
      <Input
        key={String(spare)}
        id={id}
        autoFocus={autoFocus || spare}
        autoComplete="one-time-code"
        autoCapitalize="none"
        spellCheck={false}
        inputMode={spare ? 'text' : 'numeric'}
        maxLength={40}
        className="font-mono tracking-widest"
        aria-invalid={wrong}
        aria-describedby={wrong ? `${id}-hint ${id}-wrong` : `${id}-hint`}
        value={value}
        onChange={(event) => change(event.target.value)}
      />
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t(spare ? 'factor.recoveryHint' : 'factor.codeHint')}
      </p>
      {wrong && (
        <p id={`${id}-wrong`} role="alert" className="text-sm font-medium text-destructive">
          {t(spare ? 'factor.wrongRecovery' : 'factor.wrongCode')}
        </p>
      )}
      {recovery && (
        <Button
          type="button"
          variant="link"
          className="h-auto min-h-6 self-start p-0 text-sm"
          onClick={() => {
            setSpare(!spare);
            change('');
          }}
        >
          {t(spare ? 'factor.useApp' : 'factor.useRecovery')}
        </Button>
      )}
    </div>
  );
}
